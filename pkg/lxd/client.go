package lxd

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

type LXD struct {
	Telemetry         *InstanceTelemetry `json:"telemetry,omitempty"`
	PreviousTelemetry *InstanceTelemetry `json:"previous_telemetry,omitempty"`
	Name              string             `json:"name"`
	Type              string             `json:"type"`   // "container" or "virtual-machine"
	Status            string             `json:"status"` // "Running", "Stopped", "Frozen"
	IPv4              string             `json:"ipv4"`
	RAMUsedMB         int64              `json:"ram_used_mb"`
	RAMLimitMB        int64              `json:"ram_limit_mb"`
	CPUCores          int                `json:"cpu_cores"`
	CPUUsagePct       float64            `json:"cpu_usage_pct"`
	DiskGB            int                `json:"disk_gb"`
	Autostart         bool               `json:"autostart"`
	OSImage           string             `json:"os_image"`
	OSName            string             `json:"os_name"`
	OSRelease         string             `json:"os_release"`
	OSArchitecture    string             `json:"os_architecture"`
	Timezone          string             `json:"timezone"`
	CreatedAt         string             `json:"created_at"`
	LastStartedAt     string             `json:"last_started_at,omitempty"`
	TemplatePreset    string             `json:"template_preset"`
	StoragePool       string             `json:"storage_pool"`
	Network           string             `json:"network"`
	Privileged        bool               `json:"privileged"`
	Nesting           bool               `json:"nesting"`
	MemorySwap        bool               `json:"memory_swap"`
	Config            map[string]string  `json:"config,omitempty"`
}

// InstanceTelemetry carries cumulative counters sampled by the local LXD client.
type InstanceTelemetry struct {
	SampledAtMS int64  `json:"sampled_at_ms"`
	PID         int64  `json:"pid,omitempty"`
	CPUUsageNS  *int64 `json:"cpu_usage_ns,omitempty"`
	RXBytes     *int64 `json:"rx_bytes,omitempty"`
	TXBytes     *int64 `json:"tx_bytes,omitempty"`
}

type Instance = LXD

type HostStats struct {
	Hostname        string  `json:"hostname"`
	IP              string  `json:"ip"`
	OS              string  `json:"os"`
	Kernel          string  `json:"kernel"`
	Uptime          string  `json:"uptime"`
	LoadAvg         string  `json:"load_avg"`
	CPUCores        int     `json:"cpu_cores"`
	CPUUsagePct     float64 `json:"cpu_usage_pct"`
	RAMTotalMB      int64   `json:"ram_total_mb"`
	RAMUsedMB       int64   `json:"ram_used_mb"`
	StorageTotalGB  float64 `json:"storage_total_gb"`
	StorageUsedGB   float64 `json:"storage_used_gb"`
	StorageUsagePct float64 `json:"storage_usage_pct"`
	NetRxBytes      uint64  `json:"net_rx_bytes"`
	NetTxBytes      uint64  `json:"net_tx_bytes"`
}

type Client struct {
	SocketPath string
	httpClient *http.Client
	mu         sync.Mutex
	lastCPU    cpuSample // previous /proc/stat reading for usage deltas
}

func NewClient(socketPath string) *Client {
	if socketPath == "" {
		socketPath = DetectLXDSocket()
	}

	httpClient := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return net.Dial("unix", socketPath)
			},
		},
		Timeout: 5 * time.Second,
	}

	return &Client{
		SocketPath: socketPath,
		httpClient: httpClient,
	}
}

// execTimeout bounds every external command (os/exec has no default timeout).
const execTimeout = 60 * time.Second

// runCmd runs name+args without a shell, with a timeout. Returns combined output.
func runCmd(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

// runCmdOut runs name+args without a shell, with a timeout. Returns stdout.
func runCmdRun(name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Run()
}

func runCmdOut(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

// validName reports whether s is a safe LXD instance/snapshot name (no shell metachars, no leading dash).
var nameRe = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-_]*[a-zA-Z0-9])?$`)

func validName(s string) bool { return len(s) <= 63 && nameRe.MatchString(s) }

// ValidInstanceName validates an LXD instance name before passing it to lxc.
func ValidInstanceName(s string) bool { return validName(s) }

// imageRe accepts remote aliases and fingerprints such as "ubuntu:24.04",
// "images:debian/13" or "sha256:abc123" while rejecting shell metacharacters
// and leading dashes (argument injection into lxc).
var imageRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:._/@+-]*$`)

// ValidImage reports whether s is a safe LXD image reference.
func ValidImage(s string) bool { return len(s) <= 200 && imageRe.MatchString(s) }

// ParseSSHKey validates a single authorized-key line and returns it normalized
// (no trailing comment/newline) for safe injection into cloud-init / authorized_keys.
func ParseSSHKey(k string) (string, error) {
	k = strings.TrimSpace(k)
	if k == "" {
		return "", fmt.Errorf("empty ssh key")
	}
	if strings.ContainsAny(k, "\r\n") {
		return "", fmt.Errorf("ssh key must be a single line")
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k))
	if err != nil {
		return "", fmt.Errorf("invalid ssh public key: %w", err)
	}
	out := string(ssh.MarshalAuthorizedKey(pub))
	return strings.TrimSpace(out), nil
}

func FindLXCBin() string {
	paths := []string{"/snap/bin/lxc", "/usr/bin/lxc", "/usr/local/bin/lxc"}
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("lxc"); err == nil {
		return p
	}
	return "lxc"
}

// DetectLXDSocket returns the local LXD/Incus daemon socket path,
// probing the snap, native LXD, and Incus locations in order.
func DetectLXDSocket() string {
	candidates := []string{
		"/var/snap/lxd/common/lxd/unix.socket",
		"/var/lib/lxd/unix.socket",
		"/var/lib/incus/unix.socket",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return "/var/snap/lxd/common/lxd/unix.socket"
}

func (c *Client) IsAvailable() bool {
	if _, err := os.Stat(c.SocketPath); os.IsNotExist(err) {
		return false
	}
	resp, err := c.httpClient.Get("http://unix/1.0")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// GetHostStats samples host telemetry without spawning subprocesses:// agents run this every 2 seconds and the previous nproc/free/df/uptime/uname
// pipeline cost more CPU than the stats were worth. Command fallbacks remain
// for hosts without the corresponding /proc or syscall data.
func (c *Client) GetHostStats() HostStats {
	info := c.staticHostInfo()

	var totalMB, usedMB int64
	if total, used, ok := readMeminfo(); ok {
		totalMB, usedMB = total, used
	} else if out, err := runCmdOut("free", "-m"); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if fields := strings.Fields(line); len(fields) >= 3 && fields[0] == "Mem:" {
				totalMB, _ = strconv.ParseInt(fields[1], 10, 64)
				usedMB, _ = strconv.ParseInt(fields[2], 10, 64)
			}
		}
	}

	var storageTotalGB, storageUsedGB, storagePct float64
	if total, used, pct, ok := storageUsage("/"); ok {
		storageTotalGB, storageUsedGB, storagePct = total, used, pct
	} else if out, err := runCmdOut("df", "-BG", "/"); err == nil {
		lines := strings.Split(string(out), "\n")
		if len(lines) >= 2 {
			fields := strings.Fields(lines[1])
			if len(fields) >= 5 {
				totalStr := strings.TrimSuffix(fields[1], "G")
				usedStr := strings.TrimSuffix(fields[2], "G")
				pctStr := strings.TrimSuffix(fields[4], "%")

				storageTotalGB, _ = strconv.ParseFloat(totalStr, 64)
				storageUsedGB, _ = strconv.ParseFloat(usedStr, 64)
				storagePct, _ = strconv.ParseFloat(pctStr, 64)
			}
		}
	}

	uptimeStr, ok := readProcUptime()
	if !ok {
		if out, err := runCmdOut("uptime", "-p"); err == nil {
			uptimeStr = strings.TrimPrefix(strings.TrimSpace(string(out)), "up ")
		} else {
			uptimeStr = "0m"
		}
	}

	loadAvg := "0.00"
	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		if parsed := parseProcLoadAvg(string(data)); parsed != "" {
			loadAvg = parsed
		}
	}

	netRx, netTx := getNetCounters()

	return HostStats{
		Hostname:        info.hostname,
		IP:              c.hostPrimaryIP(),
		OS:              info.osName,
		Kernel:          info.kernel,
		Uptime:          uptimeStr,
		LoadAvg:         loadAvg,
		CPUCores:        info.cores,
		CPUUsagePct:     c.cpuUsagePct(),
		RAMTotalMB:      totalMB,
		RAMUsedMB:       usedMB,
		StorageTotalGB:  storageTotalGB,
		StorageUsedGB:   storageUsedGB,
		StorageUsagePct: storagePct,
		NetRxBytes:      netRx,
		NetTxBytes:      netTx,
	}
}

// cpuUsageFromTop is the last resort when /proc/stat cannot be read.
func (c *Client) cpuUsageFromTop() float64 {
	out, err := runCmdOut("sh", "-c", "top -bn1 | grep 'Cpu(s)' | awk '{print $2}'")
	if err != nil {
		return 0
	}
	pct, _ := strconv.ParseFloat(strings.TrimSpace(out), 64)
	return clampPercent(pct)
}

// getNetCounters sums receive/transmit byte counters across all non-loopback
// interfaces from /proc/net/dev (used for real-time network rate calculation).
func getNetCounters() (rx, tx uint64) {
	data, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		iface := strings.TrimSpace(parts[0])
		if iface == "lo" {
			continue
		}
		fields := strings.Fields(parts[1])
		if len(fields) < 9 {
			continue
		}
		if v, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
			rx += v
		}
		if v, err := strconv.ParseUint(fields[8], 10, 64); err == nil {
			tx += v
		}
	}
	return rx, tx
}

func (c *Client) ListInstances() ([]LXD, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.IsAvailable() {
		return c.listInstancesFallback()
	}

	body, err := c.getAPI("/1.0/instances?recursion=2")
	if err != nil {
		return nil, err
	}

	var apiResp struct {
		StatusCode int `json:"status_code"`
		Metadata   []struct {
			Name       string            `json:"name"`
			Type       string            `json:"type"`
			Status     string            `json:"status"`
			Config     map[string]string `json:"config"`
			LastUsedAt string            `json:"last_used_at"`
			State      *struct {
				PID int64 `json:"pid"`
				CPU struct {
					Usage *int64 `json:"usage"`
				} `json:"cpu"`
				Memory  map[string]interface{} `json:"memory"`
				Network map[string]struct {
					Type     string `json:"type"`
					Counters struct {
						RX *int64 `json:"bytes_received"`
						TX *int64 `json:"bytes_sent"`
					} `json:"counters"`
					Addresses []struct {
						Family  string `json:"family"`
						Address string `json:"address"`
					} `json:"addresses"`
				} `json:"network"`
			} `json:"state"`
		} `json:"metadata"`
	}

	if err := json.Unmarshal(body, &apiResp); err != nil {
		return nil, err
	}

	instances := make([]LXD, 0, len(apiResp.Metadata))
	sampledAt := time.Now().UnixMilli()
	bootTime := sync.OnceValue(procBootTime)
	runtimeStart := func(pid int64) time.Time {
		return procInstanceStart("/proc", pid, procClockTicks(), bootTime())
	}
	for _, item := range apiResp.Metadata {
		ipv4 := "-"
		ramUsed := int64(0)
		var telemetry *InstanceTelemetry
		if item.State != nil {
			telemetry = &InstanceTelemetry{SampledAtMS: sampledAt, PID: item.State.PID}
			if usage := item.State.CPU.Usage; usage != nil && *usage >= 0 {
				telemetry.CPUUsageNS = usage
			}
			var rx, tx int64
			for name, netItem := range item.State.Network {
				if name != "lo" && netItem.Type != "loopback" {
					if netItem.Counters.RX != nil && *netItem.Counters.RX >= 0 {
						rx += *netItem.Counters.RX
						telemetry.RXBytes = &rx
					}
					if netItem.Counters.TX != nil && *netItem.Counters.TX >= 0 {
						tx += *netItem.Counters.TX
						telemetry.TXBytes = &tx
					}
				}
				for _, addr := range netItem.Addresses {
					if addr.Family == "inet" && addr.Address != "127.0.0.1" {
						ipv4 = addr.Address
						break
					}
				}
			}
			if usage, ok := item.State.Memory["usage"].(float64); ok {
				ramUsed = int64(usage / (1024 * 1024))
			}
		}

		instType := item.Type
		if instType == "" {
			instType = "container"
		}

		autostart := item.Config["boot.autostart"] == "true"
		cores, _ := strconv.Atoi(item.Config["limits.cpu"])
		if cores == 0 {
			cores = 1
		}
		memMB := parseMemMB(item.Config["limits.memory"])

		osImage := recordedImageName(item.Config)

		osName := item.Config["image.os"]
		if osName == "" {
			osName = "Linux"
		}
		osRelease := item.Config["image.release"]
		osArch := item.Config["image.architecture"]
		tz := item.Config["environment.TZ"]
		createdAt := item.Config["user.space_lxd.created_at"]
		templatePreset := item.Config["user.space_lxd.template_preset"]
		storagePool := item.Config["user.space_lxd.storage_pool"]
		network := item.Config["user.space_lxd.network"]
		privileged := item.Config["security.privileged"] == "true"
		nesting := item.Config["security.nesting"] == "true"
		memorySwap := item.Config["limits.memory.swap"] != "false"
		diskGB, _ := strconv.Atoi(item.Config["user.space_lxd.disk_gb"])

		var pid int64
		if telemetry != nil && (strings.EqualFold(item.Status, "running") || strings.EqualFold(item.Status, "frozen")) {
			pid = telemetry.PID
		}

		instances = append(instances, LXD{
			LastStartedAt:  instanceLastStartedAt(item.LastUsedAt, pid, sampledAt, runtimeStart),
			Telemetry:      telemetry,
			Name:           item.Name,
			Type:           instType,
			Status:         item.Status,
			IPv4:           ipv4,
			RAMUsedMB:      ramUsed,
			RAMLimitMB:     memMB,
			CPUCores:       cores,
			DiskGB:         diskGB,
			Autostart:      autostart,
			OSImage:        osImage,
			OSName:         osName,
			OSRelease:      osRelease,
			OSArchitecture: osArch,
			Timezone:       tz,
			CreatedAt:      createdAt,
			TemplatePreset: templatePreset,
			StoragePool:    storagePool,
			Network:        network,
			Privileged:     privileged,
			Nesting:        nesting,
			MemorySwap:     memorySwap,
			Config:         item.Config,
		})
	}

	return instances, nil
}

var ubuntuLTSVersion = regexp.MustCompile(`^[0-9]{2}\.04(?:\.[0-9]+)?$`)

func recordedImageName(config map[string]string) string {
	requested := config["user.space_lxd.image"]
	if requested == "ubuntu:lts" {
		// LXD persists these properties from the image it actually launched.
		if version := config["image.version"]; ubuntuLTSVersion.MatchString(version) {
			return "Ubuntu " + version + " LTS"
		}
	}
	if requested != "" && requested != "ubuntu:lts" {
		return requested
	}
	if description := config["image.description"]; description != "" {
		return description
	}
	if osName := config["image.os"]; osName != "" {
		if release := config["image.release"]; release != "" {
			return osName + ":" + release
		}
		return osName
	}
	if requested != "" {
		return requested
	}
	return "Linux"
}

func (c *Client) listInstancesFallback() ([]LXD, error) {
	lxcBin := FindLXCBin()
	out, err := runCmdOut(lxcBin, "list", "-c", "n,s,4,t", "--format", "csv")
	if err != nil {
		return []LXD{}, err
	}

	instances := []LXD{}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) >= 3 {
			name := strings.TrimSpace(parts[0])
			status := strings.TrimSpace(parts[1])
			ipField := strings.TrimSpace(parts[2])
			ip := "-"
			if fields := strings.Fields(ipField); len(fields) > 0 {
				ip = fields[0]
			}
			instType := "container"
			instances = append(instances, LXD{
				Name:       name,
				Type:       instType,
				Status:     status,
				IPv4:       ip,
				CPUCores:   0,
				RAMLimitMB: 0,
			})
		}
	}
	return instances, nil
}

func (c *Client) StartInstance(name string) error {
	if !validName(name) {
		return fmt.Errorf("invalid instance name %q", name)
	}
	lxcBin := FindLXCBin()
	out, err := runCmd(lxcBin, "start", name)
	if err != nil {
		return fmt.Errorf("failed to start LXD '%s': %s", name, out)
	}
	return nil
}

func (c *Client) StopInstance(name string) error {
	if !validName(name) {
		return fmt.Errorf("invalid instance name %q", name)
	}
	lxcBin := FindLXCBin()
	out, err := runCmd(lxcBin, "stop", name, "--timeout", "30")
	if err != nil {
		return fmt.Errorf("failed to stop LXD '%s': %s", name, out)
	}
	return nil
}

func (c *Client) DeleteInstance(name string) error {
	if !validName(name) {
		return fmt.Errorf("invalid instance name %q", name)
	}
	lxcBin := FindLXCBin()
	out, err := runCmd(lxcBin, "delete", name, "--force")
	if err != nil {
		return fmt.Errorf("failed to delete LXD '%s': %s", name, out)
	}
	return nil
}

func (c *Client) RestartInstance(name string) error {
	if !validName(name) {
		return fmt.Errorf("invalid instance name %q", name)
	}
	lxcBin := FindLXCBin()
	out, err := runCmd(lxcBin, "restart", name)
	if err != nil {
		return fmt.Errorf("failed to restart LXD '%s': %s", name, out)
	}
	return nil
}

func (c *Client) PauseInstance(name string) error {
	if !validName(name) {
		return fmt.Errorf("invalid instance name %q", name)
	}
	lxcBin := FindLXCBin()
	out, err := runCmd(lxcBin, "pause", name)
	if err != nil {
		return fmt.Errorf("failed to pause LXD '%s': %s", name, out)
	}
	return nil
}

func (c *Client) ResumeInstance(name string) error {
	if !validName(name) {
		return fmt.Errorf("invalid instance name %q", name)
	}
	lxcBin := FindLXCBin()
	out, err := runCmd(lxcBin, "start", name)
	if err != nil {
		return fmt.Errorf("failed to resume LXD '%s': %s", name, out)
	}
	return nil
}

func GetSystemTimezone() string {
	if data, err := os.ReadFile("/etc/timezone"); err == nil {
		tz := strings.TrimSpace(string(data))
		if tz != "" {
			return tz
		}
	}
	if target, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if idx := strings.Index(target, "zoneinfo/"); idx != -1 {
			return target[idx+len("zoneinfo/"):]
		}
	}
	loc := time.Now().Location().String()
	if loc != "" && loc != "Local" {
		return loc
	}
	return "UTC"
}

type LaunchOptions struct {
	Name           string
	Image          string
	Type           string
	RAMGB          int
	CPUCores       int
	DiskGB         int
	Autostart      bool
	SSHKey         string
	TemplatePreset string
	StoragePool    string
	Network        string
	Privileged     bool
	Nesting        bool
	CPUAllowance   string
	MemorySwap     bool
}

func (c *Client) LaunchInstance(opts LaunchOptions) error {
	return c.LaunchInstanceStream(opts, nil)
}

func (c *Client) LaunchInstanceStream(opts LaunchOptions, logFn func(string)) error {
	name, image, instType := opts.Name, opts.Image, opts.Type
	if !validName(name) {
		return fmt.Errorf("invalid instance name %q", name)
	}
	image = strings.TrimSpace(image)
	if image == "" {
		image = "ubuntu:lts"
	}
	if !ValidImage(image) {
		return fmt.Errorf("invalid image %q", image)
	}
	templatePreset, err := normalizeTemplatePreset(opts.TemplatePreset)
	if err != nil {
		return err
	}
	ramGB, cpuCores, diskGB := opts.RAMGB, opts.CPUCores, opts.DiskGB
	autostart := opts.Autostart
	sshKey := opts.SSHKey

	isVM := instType == "virtual-machine"
	if isVM {
		opts.Privileged = false
		opts.Nesting = false
	} else if templatePreset == "docker" || templatePreset == "nodejs" {
		opts.Nesting = true
	}
	if templatePreset == "docker" || templatePreset == "nodejs" {
		if reason := c.GetCompatibility().Capabilities.BlockedTemplates[templatePreset]; reason != "" {
			return fmt.Errorf("template_preset %q is not supported on this host: %s", templatePreset, reason)
		}
	}

	if !isVM && !opts.Privileged {
		if failure := checkUnprivilegedContainerHost(); failure != "" {
			return fmt.Errorf("Gagal launch LXD '%s': %s", name, ExplainLaunchFailure(failure))
		}
	}

	lxcBin := FindLXCBin()

	if logFn != nil {
		logFn(fmt.Sprintf("📡 Connecting to Agent Host Server for launch '%s'...", name))
	}

	// Detect Agent Host System Timezone for Global Inheritance
	nodeTZ := GetSystemTimezone()
	if _, err := time.LoadLocation(nodeTZ); err != nil {
		nodeTZ = "UTC" // reject anything not a real zoneinfo name before shelling/YAML
	}
	if logFn != nil {
		logFn(fmt.Sprintf("🌐 Deteksi timezone agent host: %s", nodeTZ))
	}

	// Construct Cloud-Init User Data
	var userDataParts []string
	userDataParts = append(userDataParts, "#cloud-config")
	if nodeTZ != "" {
		userDataParts = append(userDataParts, "timezone: "+nodeTZ)
	}

	cleanSSHKey := ""
	if strings.TrimSpace(sshKey) != "" {
		var kerr error
		cleanSSHKey, kerr = ParseSSHKey(sshKey)
		if kerr != nil {
			return fmt.Errorf("invalid ssh_key: %w", kerr)
		}
		// key is normalized (single line, no comment); safe as a YAML plain scalar
		userDataParts = append(userDataParts, "ssh_authorized_keys:", "  - "+cleanSSHKey)
		if logFn != nil {
			logFn(fmt.Sprintf("🔑 Injeksi SSH Authorized Public Key (%d bytes)", len(cleanSSHKey)))
		}
	}

	var postRunCmd string
	prepareDockerStorage := !isVM && opts.Nesting && (templatePreset == "none" || templatePreset == "docker")
	switch templatePreset {
	case "docker":
		postRunCmd = "apt-get update && apt-get install -y ca-certificates curl && curl -fsSL https://get.docker.com -o /run/space-lxd-docker.sh && sh /run/space-lxd-docker.sh && apt-get install -y docker-compose-plugin && systemctl enable --now docker && timeout 120 docker run --rm hello-world"
	case "nginx":
		postRunCmd = "apt-get update && apt-get install -y nginx"
	case "nodejs":
		postRunCmd = "curl -fsSL https://deb.nodesource.com/setup_22.x | bash - && apt-get install -y nodejs git && npm install -g pm2"
	case "python":
		postRunCmd = "apt-get update && apt-get install -y python3 python3-pip python3-venv && python3 -m pip install --break-system-packages fastapi uvicorn"
	}

	if prepareDockerStorage || postRunCmd != "" {
		userDataParts = append(userDataParts, "runcmd:")
	}
	if prepareDockerStorage {
		userDataParts = append(userDataParts, "  - |")
		for _, line := range strings.Split("set -e\n(\n"+dockerStorageSetup+")", "\n") {
			userDataParts = append(userDataParts, "    "+line)
		}
	}
	if postRunCmd != "" {
		userDataParts = append(userDataParts, fmt.Sprintf("  - %s", postRunCmd))
		if logFn != nil {
			logFn(fmt.Sprintf("📦 Preset template Cloud-Init: %s", templatePreset))
		}
	}

	args := []string{
		"launch", image, name,
		"-c", fmt.Sprintf("limits.memory=%dGB", ramGB),
		"-c", fmt.Sprintf("limits.cpu=%d", cpuCores),
	}

	args = append(args, instanceLaunchConfig(opts, nodeTZ)...)

	if strings.TrimSpace(opts.StoragePool) != "" {
		args = append(args, "--storage", strings.TrimSpace(opts.StoragePool))
	}

	if strings.TrimSpace(opts.Network) != "" {
		args = append(args, "--network", strings.TrimSpace(opts.Network))
	}

	if len(userDataParts) > 1 {
		cloudConfigStr := strings.Join(userDataParts, "\n")
		args = append(args, "-c", fmt.Sprintf("user.user-data=%s", cloudConfigStr))
	}

	if diskGB > 0 {
		args = append(args, "-d", fmt.Sprintf("root,size=%dGB", diskGB))
	}
	if autostart {
		args = append(args, "-c", "boot.autostart=true")
	}

	// Persist creation metadata and specs
	args = append(args,
		"-c", fmt.Sprintf("user.space_lxd.image=%s", image),
		"-c", fmt.Sprintf("user.space_lxd.created_at=%s", time.Now().UTC().Format(time.RFC3339)),
		"-c", fmt.Sprintf("user.space_lxd.type=%s", instType),
		"-c", fmt.Sprintf("user.space_lxd.ram_gb=%d", ramGB),
		"-c", fmt.Sprintf("user.space_lxd.cpu_cores=%d", cpuCores),
		"-c", fmt.Sprintf("user.space_lxd.disk_gb=%d", diskGB),
		"-c", fmt.Sprintf("user.space_lxd.template_preset=%s", templatePreset),
		"-c", fmt.Sprintf("user.space_lxd.storage_pool=%s", strings.TrimSpace(opts.StoragePool)),
		"-c", fmt.Sprintf("user.space_lxd.network=%s", strings.TrimSpace(opts.Network)),
		"-c", fmt.Sprintf("user.space_lxd.privileged=%t", opts.Privileged),
		"-c", fmt.Sprintf("user.space_lxd.nesting=%t", opts.Nesting),
	)

	if logFn != nil {
		logFn(fmt.Sprintf("🚀 Launching '%s' from '%s'...", name, image))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, lxcBin, args...).CombinedOutput()
	if err == nil {
		if templatePreset != "none" || prepareDockerStorage {
			if logFn != nil {
				logFn("⏳ Menunggu Cloud-Init menyelesaikan konfigurasi instance...")
			}
			if err := waitForTemplateSetup(name, templatePreset, logFn); err != nil {
				return fmt.Errorf("instance %q sudah berjalan, tetapi template %q belum siap: %w", name, templatePreset, err)
			}
		}
		if logFn != nil {
			if templatePreset == "none" {
				logFn(fmt.Sprintf("✅ Instance '%s' berhasil dibuat dan diluncurkan!", name))
			} else {
				logFn(fmt.Sprintf("✅ Instance '%s' dan template %s sudah siap.", name, templatePreset))
			}
		}
		c.postLaunchSetup(name, cleanSSHKey, nodeTZ)
		return nil
	}
	lastOut := strings.TrimSpace(string(out))
	if ctx.Err() != nil {
		return fmt.Errorf("launch LXD %q from %q: %w", name, image, ctx.Err())
	}
	if lastOut == "" {
		lastOut = err.Error()
	}

	if strings.Contains(lastOut, "storage pool") {
		return fmt.Errorf("LXD storage pool belum terkonfigurasi pada node. Jalankan: sudo lxd init --auto")
	}
	if strings.Contains(lastOut, "Permission denied") || strings.Contains(lastOut, "socket") {
		return fmt.Errorf("Akses LXD socket ditolak / daemon mati. Jalankan: sudo snap restart lxd")
	}
	// Honest failure: never fabricate a "simulation mode" success.
	return fmt.Errorf("Gagal launch LXD '%s': %s", name, ExplainLaunchFailure(lastOut))
}

const templateSetupTimeout = 10 * time.Minute

// Probe the guest's actual mount before Docker is installed, including on clean instances.
const dockerStorageSetup = `set -eu
config=/etc/docker/daemon.json
[ ! -e "$config" ] || exit 0
mkdir -p /var/lib/containerd
probe=$(mktemp -d /var/lib/containerd/.overlay-check.XXXXXX)
mkdir "$probe/lower" "$probe/upper" "$probe/work" "$probe/merged"
printf base > "$probe/lower/file"
overlay_ok=false
if mount -t overlay overlay -o "lowerdir=$probe/lower,upperdir=$probe/upper,workdir=$probe/work,userxattr,index=off" "$probe/merged"; then
  # Exercise copy-up and whiteout creation before trusting the mount.
  if [ -f "$probe/merged/file" ] && printf changed >> "$probe/merged/file" &&
     [ "$(cat "$probe/lower/file")" = base ] && rm "$probe/merged/file" &&
     [ ! -e "$probe/merged/file" ]; then
    overlay_ok=true
  fi
  umount "$probe/merged"
fi
rm -rf -- "$probe"
if [ "$overlay_ok" = false ]; then
  echo 'OverlayFS probe failed; configuring Docker to use vfs.'
  mkdir -p /etc/docker
  (set -C; printf '%s\n' '{"features":{"containerd-snapshotter":false},"storage-driver":"vfs"}' > "$config")
fi
`

func waitForTemplateSetup(name, preset string, logFn func(string)) error {
	check := templateReadinessCheck(preset)
	if check == "" {
		return fmt.Errorf("no readiness check for template %q", preset)
	}

	ctx, cancel := context.WithTimeout(context.Background(), templateSetupTimeout)
	defer cancel()

	statusLogAt := time.Now().Add(30 * time.Second)
	for {
		cmd := exec.CommandContext(ctx, FindLXCBin(), "exec", name, "--", "cloud-init", "status")
		out, err := cmd.CombinedOutput()
		status := cloudInitState(string(out))
		if ctx.Err() != nil {
			return fmt.Errorf("timeout menunggu Cloud-Init: %w", ctx.Err())
		}
		if err == nil && status == "done" {
			break
		}
		if status == "error" || status == "unknown" || (err != nil && status != "not run" && status != "running") {
			return fmt.Errorf("Cloud-Init gagal: %s", strings.TrimSpace(string(out)))
		}
		if logFn != nil && time.Now().After(statusLogAt) {
			logFn("⏳ Cloud-Init masih mengonfigurasi instance...")
			statusLogAt = time.Now().Add(30 * time.Second)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout menunggu Cloud-Init: %w", ctx.Err())
		case <-time.After(5 * time.Second):
		}
	}

	if logFn != nil {
		logFn("🔎 Memverifikasi kesiapan instance...")
	}
	readyBy := time.NewTimer(45 * time.Second)
	defer readyBy.Stop()
	for {
		probeCtx, stopProbe := context.WithTimeout(ctx, 15*time.Second)
		cmd := exec.CommandContext(probeCtx, FindLXCBin(), "exec", name, "--", "sh", "-c", check)
		out, err := cmd.CombinedOutput()
		stopProbe()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout memverifikasi template %q: %s", preset, strings.TrimSpace(string(out)))
		case <-readyBy.C:
			return fmt.Errorf("template %q belum siap: %s", preset, strings.TrimSpace(string(out)))
		case <-time.After(2 * time.Second):
		}
	}
}

func cloudInitState(output string) string {
	for _, line := range strings.Split(strings.ToLower(output), "\n") {
		state, ok := strings.CutPrefix(strings.TrimSpace(line), "status:")
		if !ok {
			continue
		}
		state = strings.TrimSpace(state)
		switch state {
		case "done", "error", "not run", "running":
			return state
		}
	}
	return "unknown"
}

func templateReadinessCheck(preset string) string {
	switch preset {
	case "none":
		return "true"
	case "docker":
		return "command -v docker >/dev/null || { echo 'docker is missing'; exit 1; }; docker compose version >/dev/null || { echo 'Docker Compose plugin is missing'; exit 1; }; systemctl is-active --quiet docker || { echo 'docker service is not active'; exit 1; }; docker info >/dev/null"
	case "nginx":
		return "command -v nginx >/dev/null || { echo 'nginx is missing'; exit 1; }; systemctl is-active --quiet nginx || { echo 'nginx service is not active'; exit 1; }"
	case "nodejs":
		return "command -v node >/dev/null || { echo 'node is missing'; exit 1; }; command -v npm >/dev/null || { echo 'npm is missing'; exit 1; }; command -v pm2 >/dev/null || { echo 'pm2 is missing'; exit 1; }"
	case "python":
		return "python3 -c 'import fastapi, uvicorn'"
	default:
		return ""
	}
}

func instanceLaunchConfig(opts LaunchOptions, nodeTZ string) []string {
	if opts.Type == "virtual-machine" {
		return []string{"--vm"}
	}
	args := []string{
		"-c", "environment.TZ=" + nodeTZ,
		"-c", fmt.Sprintf("security.privileged=%t", opts.Privileged),
		"-c", fmt.Sprintf("limits.memory.swap=%t", opts.MemorySwap),
	}
	if opts.Nesting {
		args = append(args, "-c", "security.nesting=true",
			"-c", "security.syscalls.intercept.mknod=true",
			"-c", "security.syscalls.intercept.setxattr=true")
	}
	if strings.TrimSpace(opts.CPUAllowance) != "" {
		allowance := strings.TrimSpace(opts.CPUAllowance)
		if !strings.HasSuffix(allowance, "%") {
			allowance += "%"
		}
		args = append(args, "-c", fmt.Sprintf("limits.cpu.allowance=%s", allowance))
	}

	return args
}

func ExplainLaunchFailure(message string) string {
	const hint = "Host LXD belum menyediakan alokasi UID/GID untuk container unprivileged."
	if strings.Contains(message, hint) ||
		!strings.Contains(strings.ToLower(message), "doesn't have a uid/gid allocation") {
		return message
	}
	return message + "\n" + hint +
		" Periksa /proc/1/uid_map dan /proc/1/gid_map di node tujuan; untuk LXD non-Snap, periksa juga /etc/subuid dan /etc/subgid." +
		" Jika node berjalan di CT Proxmox, periksa juga delegasi UID/GID dari host Proxmox atau gunakan node LXD di VM Proxmox."
}

func (c *Client) postLaunchSetup(name, cleanSSHKey, nodeTZ string) {
	lxcBin := FindLXCBin()
	go func() {
		time.Sleep(2 * time.Second)
		if nodeTZ != "" {
			if _, err := time.LoadLocation(nodeTZ); err == nil && safeZoneName(nodeTZ) {
				// nodeTZ is validated; sh -c string contains no user data
				tzCmd := fmt.Sprintf("ln -sf /usr/share/zoneinfo/%s /etc/localtime && echo '%s' > /etc/timezone", nodeTZ, nodeTZ)
				_ = runCmdRun(lxcBin, "exec", name, "--", "sh", "-c", tzCmd)
			}
		}

		if cleanSSHKey != "" {
			// key passed via stdin; sh -c string has no user data; no shell quoting issues
			ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
			defer cancel()
			cmd := exec.CommandContext(ctx, lxcBin, "exec", name, "--", "sh", "-c", "mkdir -p /root/.ssh && cat >> /root/.ssh/authorized_keys && chmod 600 /root/.ssh/authorized_keys")
			cmd.Stdin = strings.NewReader(cleanSSHKey + "\n")
			_ = cmd.Run()
		}
	}()

}

func normalizeTemplatePreset(preset string) (string, error) {
	switch preset {
	case "", "none":
		return "none", nil
	case "docker", "nginx", "nodejs", "python":
		return preset, nil
	default:
		return "", fmt.Errorf("invalid template_preset %q", preset)
	}
}

func safeZoneName(tz string) bool {
	if tz == "" || strings.ContainsAny(tz, "\r\n'\"\\ $;&|()<>") {
		return false
	}
	if tz == "." || tz == ".." || strings.Contains(tz, "..") {
		return false
	}
	return true
}

type Snapshot struct {
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type StoragePool struct {
	Name         string  `json:"name"`
	Driver       string  `json:"driver"`
	Status       string  `json:"status,omitempty"`
	UsedBy       int     `json:"used_by"`                  // instances/volumes referencing the pool
	SpaceTotalGB float64 `json:"space_total_gb,omitempty"` // 0 when LXD does not report it
	SpaceUsedGB  float64 `json:"space_used_gb,omitempty"`
}

type LXDNetwork struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	IPv4    string `json:"ipv4"`
	Managed bool   `json:"managed"`
}

func (c *Client) CreateSnapshot(instanceName, snapName string) error {
	if !validName(instanceName) || !validName(snapName) {
		return fmt.Errorf("invalid instance or snapshot name")
	}
	lxcBin := FindLXCBin()
	out, err := runCmd(lxcBin, "snapshot", instanceName, snapName)
	if err != nil {
		return fmt.Errorf("failed to create snapshot: %s", string(out))
	}
	return nil
}

func (c *Client) ListSnapshots(instanceName string) ([]Snapshot, error) {
	if !validName(instanceName) {
		return []Snapshot{}, fmt.Errorf("invalid instance name %q", instanceName)
	}
	lxcBin := FindLXCBin()
	out, err := runCmdOut(lxcBin, "query", "/1.0/instances/"+instanceName+"/snapshots?recursion=1")
	if err == nil {
		var snaps []struct {
			Name    string    `json:"name"`
			Created time.Time `json:"created_at"`
		}
		if json.Unmarshal([]byte(out), &snaps) == nil {
			res := []Snapshot{}
			for _, sp := range snaps {
				nm := sp.Name
				if idx := strings.LastIndex(nm, "/"); idx != -1 {
					nm = nm[idx+1:]
				}
				res = append(res, Snapshot{Name: nm, CreatedAt: sp.Created})
			}
			return res, nil
		}
	}
	out, err = runCmdOut(lxcBin, "info", instanceName)
	if err != nil {
		return []Snapshot{}, err
	}
	var snapshots []Snapshot
	inSnapSection := false
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Snapshots:") {
			inSnapSection = true
			continue
		}
		if inSnapSection {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "Documentation:") {
				break
			}
			parts := strings.Fields(trimmed)
			if len(parts) >= 1 {
				snapshots = append(snapshots, Snapshot{Name: parts[0]})
			}
		}
	}
	return snapshots, nil
}

type SnapshotConfig struct {
	Enabled       bool       `json:"enabled"`
	ScheduleCron  string     `json:"schedule_cron"`
	RetentionDays int        `json:"retention_days"`
	Snapshots     []Snapshot `json:"snapshots"`
}

func (c *Client) UpdateSnapshotSchedule(instanceName string, enabled bool, scheduleCron string, retentionDays int) error {
	if !validName(instanceName) {
		return fmt.Errorf("invalid instance name %q", instanceName)
	}
	lxcBin := FindLXCBin()
	if !enabled || strings.TrimSpace(scheduleCron) == "" {
		if err := runCmdRun(lxcBin, "config", "unset", instanceName, "snapshots.schedule"); err != nil {
			return fmt.Errorf("unset snapshots.schedule: %w", err)
		}
		if err := runCmdRun(lxcBin, "config", "unset", instanceName, "snapshots.expiry"); err != nil {
			return fmt.Errorf("unset snapshots.expiry: %w", err)
		}
		return nil
	}

	cronStr := strings.TrimSpace(scheduleCron)
	if !validCron(cronStr) {
		return fmt.Errorf("invalid snapshots.schedule %q", cronStr)
	}
	expiryStr := fmt.Sprintf("%dd", retentionDays)
	if retentionDays <= 0 {
		expiryStr = "7d"
	}

	if err := runCmdRun(lxcBin, "config", "set", instanceName, "snapshots.schedule", cronStr); err != nil {
		return fmt.Errorf("set snapshots.schedule: %w", err)
	}
	if err := runCmdRun(lxcBin, "config", "set", instanceName, "snapshots.expiry", expiryStr); err != nil {
		return fmt.Errorf("set snapshots.expiry: %w", err)
	}
	if err := runCmdRun(lxcBin, "config", "set", instanceName, "snapshots.schedule.stopped", "true"); err != nil {
		return fmt.Errorf("set snapshots.schedule.stopped: %w", err)
	}
	return nil
}

// validCron loosely checks a 5-field shortened cron expression.
func validCron(s string) bool {
	fields := strings.Fields(s)
	if len(fields) != 5 {
		return false
	}
	for _, f := range fields {
		for _, r := range f {
			if !(r == '*' || r == ',' || r == '-' || r == '/' || (r >= '0' && r <= '9')) {
				return false
			}
		}
	}
	return true
}

func (c *Client) GetInstanceSnapshotsAndSchedule(instanceName string) (SnapshotConfig, error) {
	lxcBin := FindLXCBin()
	cfg := SnapshotConfig{
		Enabled:       false,
		ScheduleCron:  "0 0 * * *",
		RetentionDays: 7,
		Snapshots:     []Snapshot{},
	}

	outConfig, err := runCmdOut(lxcBin, "config", "get", instanceName, "snapshots.schedule")
	if err == nil {
		sched := strings.TrimSpace(string(outConfig))
		if sched != "" {
			cfg.Enabled = true
			cfg.ScheduleCron = sched
		}
	}

	outExpiry, err := runCmdOut(lxcBin, "config", "get", instanceName, "snapshots.expiry")
	if err == nil {
		exp := strings.TrimSpace(string(outExpiry))
		if strings.HasSuffix(exp, "d") {
			days, _ := strconv.Atoi(strings.TrimSuffix(exp, "d"))
			if days > 0 {
				cfg.RetentionDays = days
			}
		}
	}

	snaps, _ := c.ListSnapshots(instanceName) // best-effort; config still returned
	cfg.Snapshots = snaps

	return cfg, nil
}

func (c *Client) DeleteSnapshot(instanceName, snapName string) error {
	if !validName(instanceName) || !validName(snapName) {
		return fmt.Errorf("invalid instance or snapshot name")
	}
	lxcBin := FindLXCBin()
	out, err := runCmd(lxcBin, "delete", instanceName+"/"+snapName)
	if err != nil {
		return fmt.Errorf("failed to delete snapshot: %s", string(out))
	}
	return nil
}

func (c *Client) RestoreSnapshot(instanceName, snapName string) error {
	if !validName(instanceName) || !validName(snapName) {
		return fmt.Errorf("invalid instance or snapshot name")
	}
	lxcBin := FindLXCBin()
	out, err := runCmd(lxcBin, "restore", instanceName, snapName)
	if err != nil {
		return fmt.Errorf("failed to restore snapshot: %s", string(out))
	}
	return nil
}

func (c *Client) UpdateInstanceConfig(name string, ramGB, cpuCores int, autostart bool) error {
	if !validName(name) {
		return fmt.Errorf("invalid instance name %q", name)
	}
	if ramGB < 1 || cpuCores < 1 {
		return fmt.Errorf("ramGB and cpuCores must be >= 1")
	}
	lxcBin := FindLXCBin()
	if err := runCmdRun(lxcBin, "config", "set", name, "limits.memory", fmt.Sprintf("%dGB", ramGB)); err != nil {
		return fmt.Errorf("set limits.memory: %w", err)
	}
	if err := runCmdRun(lxcBin, "config", "set", name, "limits.cpu", fmt.Sprintf("%d", cpuCores)); err != nil {
		return fmt.Errorf("set limits.cpu: %w", err)
	}
	autostartStr := "false"
	if autostart {
		autostartStr = "true"
	}
	if err := runCmdRun(lxcBin, "config", "set", name, "boot.autostart", autostartStr); err != nil {
		return fmt.Errorf("set boot.autostart: %w", err)
	}
	return nil
}

// ListStoragePools returns the host's LXD storage pools. It reads the REST
// API when the socket is reachable and falls back to `lxc storage list`.
func (c *Client) ListStoragePools() ([]StoragePool, error) {
	if c.IsAvailable() {
		if pools, err := c.listStoragePoolsREST(); err == nil {
			return pools, nil
		}
	}
	return c.listStoragePoolsFallback()
}

func (c *Client) listStoragePoolsFallback() ([]StoragePool, error) {
	pools := []StoragePool{}
	lxcBin := FindLXCBin()
	out, err := runCmdOut(lxcBin, "storage", "list", "--format", "csv")
	if err != nil {
		return pools, err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for _, line := range lines {
		parts := strings.Split(line, ",")
		if len(parts) >= 2 && strings.TrimSpace(parts[0]) != "" {
			pools = append(pools, StoragePool{
				Name:   strings.TrimSpace(parts[0]),
				Driver: strings.TrimSpace(parts[1]),
			})
		}
	}
	return pools, nil
}

// ListNetworks returns the host's LXD networks from the REST API when the
// socket is reachable, falling back to `lxc network list`.
func (c *Client) ListNetworks() ([]LXDNetwork, error) {
	if c.IsAvailable() {
		if nets, err := c.listNetworksREST(); err == nil {
			return nets, nil
		}
	}
	return c.listNetworksFallback()
}

func (c *Client) listNetworksFallback() ([]LXDNetwork, error) {
	nets := []LXDNetwork{}
	lxcBin := FindLXCBin()
	out, err := runCmdOut(lxcBin, "network", "list", "--format", "csv")
	if err != nil {
		return nets, err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for _, line := range lines {
		parts := strings.Split(line, ",")
		if len(parts) >= 2 && strings.TrimSpace(parts[0]) != "" {
			name := strings.TrimSpace(parts[0])
			netType := strings.TrimSpace(parts[1])
			ipv4 := "-"
			if len(parts) >= 4 && strings.TrimSpace(parts[3]) != "" {
				ipv4 = strings.TrimSpace(parts[3])
			}
			nets = append(nets, LXDNetwork{
				Name: name,
				Type: netType,
				IPv4: ipv4,
			})
		}
	}
	return nets, nil
}

// parseMemMB converts an LXD limits.memory value (KiB/MiB/GiB/TiB, plain bytes,
// or "NGB"/"NGiB") to megabytes. Unparseable/percentage/empty -> 0.
func parseMemMB(v string) int64 {
	v = strings.TrimSpace(v)
	if v == "" || strings.HasSuffix(v, "%") {
		return 0
	}
	type unit struct {
		suffix string
		factor float64
	}
	units := []unit{
		{"KiB", 1.0 / 1024}, {"KB", 1.0 / 1024},
		{"MiB", 1}, {"MB", 1},
		{"GiB", 1024}, {"GB", 1024}, {"G", 1024},
		{"TiB", 1024 * 1024}, {"TB", 1024 * 1024},
		{"B", 1.0 / (1024 * 1024)},
	}
	for _, u := range units {
		if strings.HasSuffix(v, u.suffix) {
			n, err := strconv.ParseFloat(strings.TrimSuffix(v, u.suffix), 64)
			if err != nil {
				return 0
			}
			return int64(n * u.factor)
		}
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		if n >= 1024*1024 {
			return n / (1024 * 1024)
		}
		return n
	}
	if n, err := strconv.ParseFloat(v, 64); err == nil {
		return int64(n * 1024)
	}
	return 0
}
