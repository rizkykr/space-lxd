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
	Name           string            `json:"name"`
	Type           string            `json:"type"`   // "container" or "virtual-machine"
	Status         string            `json:"status"` // "Running", "Stopped", "Frozen"
	IPv4           string            `json:"ipv4"`
	RAMUsedMB      int64             `json:"ram_used_mb"`
	RAMLimitMB     int64             `json:"ram_limit_mb"`
	CPUCores       int               `json:"cpu_cores"`
	CPUUsagePct    float64           `json:"cpu_usage_pct"`
	DiskGB         int               `json:"disk_gb"`
	Autostart      bool              `json:"autostart"`
	OSImage        string            `json:"os_image"`
	OSName         string            `json:"os_name"`
	OSRelease      string            `json:"os_release"`
	OSArchitecture string            `json:"os_architecture"`
	Timezone       string            `json:"timezone"`
	CreatedAt      string            `json:"created_at"`
	TemplatePreset string            `json:"template_preset"`
	StoragePool    string            `json:"storage_pool"`
	Network        string            `json:"network"`
	Privileged     bool              `json:"privileged"`
	Nesting        bool              `json:"nesting"`
	MemorySwap     bool              `json:"memory_swap"`
	Config         map[string]string `json:"config,omitempty"`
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

func (c *Client) GetHostStats() HostStats {
	hostname, _ := os.Hostname()

	cores := 1
	if out, err := runCmdOut("nproc"); err == nil {
		if val, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil && val > 0 {
			cores = val
		}
	}

	var totalMB, usedMB int64
	if out, err := runCmdOut("free", "-m"); err == nil {
		lines := strings.Split(string(out), "\n")
		for _, line := range lines {
			if strings.HasPrefix(line, "Mem:") {
				fields := strings.Fields(line)
				if len(fields) >= 3 {
					totalMB, _ = strconv.ParseInt(fields[1], 10, 64)
					usedMB, _ = strconv.ParseInt(fields[2], 10, 64)
				}
			}
		}
	}

	var storageTotalGB, storageUsedGB, storagePct float64
	if out, err := runCmdOut("df", "-BG", "/"); err == nil {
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

	uptimeStr := "0m"
	if out, err := runCmdOut("uptime", "-p"); err == nil {
		uptimeStr = strings.TrimPrefix(strings.TrimSpace(string(out)), "up ")
	}

	loadAvg := "0.00"
	if out, err := runCmdOut("cat", "/proc/loadavg"); err == nil {
		fields := strings.Fields(string(out))
		if len(fields) >= 3 {
			loadAvg = fmt.Sprintf("%s %s %s", fields[0], fields[1], fields[2])
		}
	}

	cpuPct := 0.0
	if out, err := runCmdOut("sh", "-c", "top -bn1 | grep 'Cpu(s)' | awk '{print $2}'"); err == nil {
		cpuPct, _ = strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	}

	osName := "Linux"
	if out, err := runCmdOut("sh", "-c", "grep PRETTY_NAME /etc/os-release | cut -d= -f2 | tr -d '\"'"); err == nil && len(out) > 0 {
		osName = strings.TrimSpace(string(out))
	}

	kernel := ""
	if out, err := runCmdOut("uname", "-r"); err == nil {
		kernel = strings.TrimSpace(string(out))
	}

	primaryIP := "127.0.0.1"
	if out, err := runCmdOut("hostname", "-I"); err == nil {
		fields := strings.Fields(string(out))
		if len(fields) > 0 {
			primaryIP = fields[0]
		}
	}

	netRx, netTx := getNetCounters()

	return HostStats{
		Hostname:        hostname,
		IP:              primaryIP,
		OS:              osName,
		Kernel:          kernel,
		Uptime:          uptimeStr,
		LoadAvg:         loadAvg,
		CPUCores:        cores,
		CPUUsagePct:     cpuPct,
		RAMTotalMB:      totalMB,
		RAMUsedMB:       usedMB,
		StorageTotalGB:  storageTotalGB,
		StorageUsedGB:   storageUsedGB,
		StorageUsagePct: storagePct,
		NetRxBytes:      netRx,
		NetTxBytes:      netTx,
	}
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

	resp, err := c.httpClient.Get("http://unix/1.0/instances?recursion=2")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var apiResp struct {
		StatusCode int `json:"status_code"`
		Metadata   []struct {
			Name   string            `json:"name"`
			Type   string            `json:"type"`
			Status string            `json:"status"`
			Config map[string]string `json:"config"`
			State  *struct {
				CPU     map[string]interface{} `json:"cpu"`
				Memory  map[string]interface{} `json:"memory"`
				Network map[string]struct {
					Addresses []struct {
						Family  string `json:"family"`
						Address string `json:"address"`
					} `json:"addresses"`
				} `json:"network"`
			} `json:"state"`
		} `json:"metadata"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return nil, err
	}

	var instances []LXD
	for _, item := range apiResp.Metadata {
		ipv4 := "-"
		ramUsed := int64(0)
		if item.State != nil {
			for _, netItem := range item.State.Network {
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

		osImage := item.Config["user.space_lxd.image"]
		if osImage == "" {
			if desc := item.Config["image.description"]; desc != "" {
				osImage = desc
			} else if osName := item.Config["image.os"]; osName != "" {
				osImage = osName
				if rel := item.Config["image.release"]; rel != "" {
					osImage += ":" + rel
				}
			} else {
				osImage = "Linux"
			}
		}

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

		instances = append(instances, LXD{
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

func (c *Client) listInstancesFallback() ([]LXD, error) {
	lxcBin := FindLXCBin()
	out, err := runCmdOut(lxcBin, "list", "-c", "n,s,4,t", "--format", "csv")
	if err != nil {
		return []LXD{}, err
	}

	var instances []LXD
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

func normalizeImage(img string) string {
	img = strings.TrimSpace(img)
	if img == "" {
		return "ubuntu:24.04"
	}
	if strings.HasPrefix(img, "ubuntu:") || strings.HasPrefix(img, "images:") {
		return img
	}
	if strings.Contains(img, ":") {
		return "images:" + strings.Replace(img, ":", "/", 1)
	}
	return img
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

func getImageCandidates(image string) []string {
	img := strings.TrimSpace(image)
	if img == "" {
		return []string{"ubuntu:24.04"}
	}

	var candidates []string
	candidates = append(candidates, img)

	if strings.Contains(img, "alpine") {
		candidates = append(candidates, "images:alpine/edge", "images:alpine/3.24", "images:alpine/3.23", "images:alpine/3.22", "images:alpine/edge/cloud")
	}

	if strings.HasPrefix(img, "images:") {
		clean := strings.TrimPrefix(img, "images:")
		candidates = append(candidates, "images:"+clean)
		candidates = append(candidates, "images:"+clean+"/cloud")

		parts := strings.Split(clean, "/")
		if len(parts) > 0 && parts[0] != "" {
			candidates = append(candidates, "images:"+parts[0]+"/edge")
			candidates = append(candidates, "images:"+parts[0])
		}
	} else if strings.HasPrefix(img, "ubuntu:") {
		candidates = append(candidates, img)
	} else {
		slash := strings.Replace(img, ":", "/", 1)
		candidates = append(candidates, "images:"+slash)
		candidates = append(candidates, "images:"+slash+"/cloud")

		parts := strings.Split(slash, "/")
		if len(parts) > 0 && parts[0] != "" {
			candidates = append(candidates, "images:"+parts[0]+"/edge")
			candidates = append(candidates, "images:"+parts[0])
		}
		candidates = append(candidates, "ubuntu:"+img)
	}

	return candidates
}

func (c *Client) EnsureImageDownloaded(image string) error {
	return c.EnsureImageDownloadedWithStream(image, nil)
}

func (c *Client) EnsureImageDownloadedWithStream(image string, logFn func(string)) error {
	lxcBin := FindLXCBin()
	candidates := getImageCandidates(image)

	if logFn != nil {
		logFn(fmt.Sprintf("🔍 Memeriksa cache image lokal pada host untuk '%s'...", image))
	}

	// Check if already in local host image store
	out, err := runCmd(lxcBin, "image", "list", "--format", "json")
	if err == nil {
		outStr := string(out)
		for _, cand := range candidates {
			cleanAlias := strings.TrimPrefix(strings.TrimPrefix(cand, "images:"), "ubuntu:")
			if cleanAlias != "" && (strings.Contains(outStr, cleanAlias) || strings.Contains(outStr, image)) {
				if logFn != nil {
					logFn(fmt.Sprintf("✅ Image '%s' telah tersedia di local cache host.", cand))
				}
				return nil
			}
		}
	}

	if logFn != nil {
		logFn(fmt.Sprintf("📦 Image '%s' belum ada di local cache. Mengunduh dari remote server...", image))
	}

	// Explicitly copy/pull image from remote server to local storage
	var lastCopyErr error
	for _, cand := range candidates {
		aliasName := strings.ReplaceAll(strings.TrimPrefix(strings.TrimPrefix(cand, "images:"), "ubuntu:"), "/", "-")
		if logFn != nil {
			logFn(fmt.Sprintf("⬇️ Executing: %s image copy %s local: --alias %s", lxcBin, cand, aliasName))
		}
		ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
		cmd := exec.CommandContext(ctx, lxcBin, "image", "copy", cand, "local:", "--alias", aliasName)
		outCopy, errCopy := cmd.CombinedOutput()
		cancel()
		if errCopy == nil {
			if logFn != nil {
				logFn(fmt.Sprintf("✅ Sukses mengunduh dan meng-cache image '%s' ke local host.", cand))
			}
			return nil
		}
		lastCopyErr = fmt.Errorf("%s (output: %s)", errCopy.Error(), strings.TrimSpace(string(outCopy)))
		if logFn != nil {
			logFn(fmt.Sprintf("⚠️ Candidate '%s' gagal: %s", cand, strings.TrimSpace(string(outCopy))))
		}
	}

	return lastCopyErr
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
	if strings.TrimSpace(image) != "" && strings.HasPrefix(strings.TrimSpace(image), "-") {
		return fmt.Errorf("invalid image %q", image)
	}
	ramGB, cpuCores, diskGB := opts.RAMGB, opts.CPUCores, opts.DiskGB
	autostart := opts.Autostart
	sshKey, templatePreset := opts.SSHKey, opts.TemplatePreset

	// Nested containers (Docker/Podman inside LXD) require security.nesting.
	if templatePreset == "docker" || templatePreset == "nodejs" {
		opts.Nesting = true
	}

	lxcBin := FindLXCBin()

	if logFn != nil {
		logFn(fmt.Sprintf("📡 Connecting to Agent Host Server for launch '%s'...", name))
	}

	// Step 1: Pre-download / pull image to local host cache if not present
	_ = c.EnsureImageDownloadedWithStream(image, logFn)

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
	switch templatePreset {
	case "docker":
		postRunCmd = "curl -fsSL https://get.docker.com | sh && apt-get update && apt-get install -y docker-compose-plugin"
	case "nginx":
		postRunCmd = "apt-get update && apt-get install -y nginx"
	case "nodejs":
		postRunCmd = "curl -fsSL https://deb.nodesource.com/setup_22.x | bash - && apt-get install -y nodejs git && npm install -g pm2"
	case "python":
		postRunCmd = "apt-get update && apt-get install -y python3 python3-pip python3-venv && python3 -m pip install --break-system-packages fastapi uvicorn"
	}

	if postRunCmd != "" {
		userDataParts = append(userDataParts, "runcmd:", fmt.Sprintf("  - %s", postRunCmd))
		if logFn != nil {
			logFn(fmt.Sprintf("📦 Preset template Cloud-Init: %s", templatePreset))
		}
	}

	args := []string{
		"launch", "TARGET_IMG_PLACEHOLDER", name,
		"-c", fmt.Sprintf("limits.memory=%dGB", ramGB),
		"-c", fmt.Sprintf("limits.cpu=%d", cpuCores),
		"-c", "environment.TZ=" + nodeTZ,
	}

	if instType == "virtual-machine" {
		args = append(args, "--vm")
	}

	if opts.Nesting {
		args = append(args,
			"-c", "security.nesting=true",
			"-c", "security.syscalls.intercept.mknod=true",
			"-c", "security.syscalls.intercept.setxattr=true",
		)
	}

	if opts.Privileged {
		args = append(args, "-c", "security.privileged=true")
	}

	if strings.TrimSpace(opts.StoragePool) != "" {
		args = append(args, "--storage", strings.TrimSpace(opts.StoragePool))
	}

	if strings.TrimSpace(opts.Network) != "" {
		args = append(args, "--network", strings.TrimSpace(opts.Network))
	}

	if strings.TrimSpace(opts.CPUAllowance) != "" {
		allowance := strings.TrimSpace(opts.CPUAllowance)
		if !strings.HasSuffix(allowance, "%") {
			allowance += "%"
		}
		args = append(args, "-c", fmt.Sprintf("limits.cpu.allowance=%s", allowance))
	}

	swapVal := "true"
	if !opts.MemorySwap {
		swapVal = "false"
	}
	args = append(args, "-c", fmt.Sprintf("limits.memory.swap=%s", swapVal))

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

	candidates := getImageCandidates(image)
	var lastOut string

	for _, cand := range candidates {
		args[1] = cand
		cmdStr := fmt.Sprintf("%s launch %s %s -c limits.memory=%dGB -c limits.cpu=%d -c security.nesting=true", lxcBin, cand, name, ramGB, cpuCores)
		if logFn != nil {
			logFn(fmt.Sprintf("🚀 Executing: %s", cmdStr))
		}

		out, err := runCmd(lxcBin, args...)
		lastOut = strings.TrimSpace(out)
		if err == nil {
			if logFn != nil {
				logFn(fmt.Sprintf("✅ Instance '%s' berhasil dibuat dan diluncurkan!", name))
			}
			c.postLaunchSetup(name, cleanSSHKey, templatePreset, nodeTZ)
			return nil
		}
		if logFn != nil && lastOut != "" {
			logFn(fmt.Sprintf("⚠️ Command output: %s", lastOut))
		}
		if !strings.Contains(lastOut, "couldn't be found") && !strings.Contains(lastOut, "not found") {
			break
		}
	}

	if strings.Contains(lastOut, "storage pool") {
		return fmt.Errorf("LXD storage pool belum terkonfigurasi pada node. Jalankan: sudo lxd init --auto")
	}
	if strings.Contains(lastOut, "Permission denied") || strings.Contains(lastOut, "socket") {
		return fmt.Errorf("Akses LXD socket ditolak / daemon mati. Jalankan: sudo snap restart lxd")
	}
	// Honest failure: never fabricate a "simulation mode" success.
	return fmt.Errorf("Gagal launch LXD '%s': %s", name, lastOut)
}

func (c *Client) postLaunchSetup(name, cleanSSHKey, templatePreset, nodeTZ string) {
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

	var postRunCmd string
	switch templatePreset {
	case "docker":
		postRunCmd = "curl -fsSL https://get.docker.com | sh && apt-get update && apt-get install -y docker-compose-plugin"
	case "nginx":
		postRunCmd = "apt-get update && apt-get install -y nginx"
	case "nodejs":
		postRunCmd = "curl -fsSL https://deb.nodesource.com/setup_22.x | bash - && apt-get install -y nodejs git && npm install -g pm2"
	case "python":
		postRunCmd = "apt-get update && apt-get install -y python3 python3-pip python3-venv && python3 -m pip install --break-system-packages fastapi uvicorn"
	}

	if postRunCmd != "" {
		go func() {
			time.Sleep(5 * time.Second)
			_ = runCmdRun(lxcBin, "exec", name, "--", "sh", "-c", postRunCmd)
		}()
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
	Name   string `json:"name"`
	Driver string `json:"driver"`
	Used   string `json:"used"`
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

func (c *Client) ListStoragePools() ([]StoragePool, error) {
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
				Used:   "Active",
			})
		}
	}
	return pools, nil
}

func (c *Client) ListNetworks() ([]LXDNetwork, error) {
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
				Name:    name,
				Type:    netType,
				IPv4:    ipv4,
				Managed: true,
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
