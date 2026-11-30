package lxd

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

type CompatibilityCheck struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Status      string `json:"status"` // "pass", "warn", "fail"
	Detail      string `json:"detail"`
	Remediation string `json:"remediation,omitempty"`
}

type SafeDefaults struct {
	Type           string `json:"type"`
	Privileged     bool   `json:"privileged"`
	Nesting        bool   `json:"nesting"`
	MemorySwap     bool   `json:"memory_swap"`
	StoragePool    string `json:"storage_pool"`
	Network        string `json:"network"`
	TemplatePreset string `json:"template_preset"`
}

type CompatibilityCapabilities struct {
	CanCreateContainer bool              `json:"can_create_container"`
	CanCreateVM        bool              `json:"can_create_vm"`
	CanUnprivileged    bool              `json:"can_unprivileged"`
	CanPrivileged      bool              `json:"can_privileged"`
	CanNesting         bool              `json:"can_nesting"`
	RecommendedType    string            `json:"recommended_type"`
	SafeTemplates      []string          `json:"safe_templates"`
	BlockedTemplates   map[string]string `json:"blocked_templates"`
	SafeDefaults       SafeDefaults      `json:"safe_defaults"`
}

type CompatibilityReport struct {
	NodeID          string                    `json:"node_id,omitempty"`
	NodeName        string                    `json:"node_name,omitempty"`
	CheckedAt       string                    `json:"checked_at"`
	OverallStatus   string                    `json:"overall_status"` // "ready", "partial", "blocked"
	HostEnvironment string                    `json:"host_environment"` // "bare-metal", "vm", "container"
	UIDNonRootCount uint64                    `json:"uid_non_root_count"`
	GIDNonRootCount uint64                    `json:"gid_non_root_count"`
	StoragePools    []StoragePool             `json:"storage_pools"`
	Networks        []LXDNetwork              `json:"networks"`
	Checks          []CompatibilityCheck      `json:"checks"`
	Capabilities    CompatibilityCapabilities `json:"capabilities"`
}

type hostProbe struct {
	lxdAvailable    bool
	storagePools    []StoragePool
	networks        []LXDNetwork
	uidMap          string
	gidMap          string
	detectVirt      string
	hasKVM          bool
	hasFuse         bool
	checkedAt       time.Time
}

func (c *Client) GetCompatibility() CompatibilityReport {
	probe := hostProbe{
		lxdAvailable: c.IsAvailable(),
		hasKVM:       charDeviceExists("/dev/kvm"),
		hasFuse:      charDeviceExists("/dev/fuse"),
		detectVirt:   detectVirtualization(),
		checkedAt:    time.Now().UTC(),
	}
	if b, err := os.ReadFile("/proc/1/uid_map"); err == nil {
		probe.uidMap = string(b)
	}
	if b, err := os.ReadFile("/proc/1/gid_map"); err == nil {
		probe.gidMap = string(b)
	}
	if probe.lxdAvailable {
		probe.storagePools, _ = c.ListStoragePools()
		probe.networks, _ = c.ListNetworks()
	}
	return evaluateCompatibility(probe)
}

func charDeviceExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func detectVirtualization() string {
	if out, err := exec.Command("systemd-detect-virt").Output(); err == nil {
		v := strings.TrimSpace(string(out))
		if v != "" && v != "none" {
			switch v {
			case "lxc", "lxc-libvirt", "docker", "podman", "systemd-nspawn", "openvz":
				return "container"
			default:
				return "vm"
			}
		}
		if v == "none" {
			return "bare-metal"
		}
	}
	if data, err := os.ReadFile("/proc/1/environ"); err == nil {
		if strings.Contains(string(data), "container=") {
			return "container"
		}
	}
	return "bare-metal"
}

func evaluateCompatibility(p hostProbe) CompatibilityReport {
	report := CompatibilityReport{
		CheckedAt:       p.checkedAt.Format(time.RFC3339),
		HostEnvironment: p.detectVirt,
		StoragePools:    p.storagePools,
		Networks:        p.networks,
	}
	if report.HostEnvironment == "" {
		report.HostEnvironment = "bare-metal"
	}
	if report.StoragePools == nil {
		report.StoragePools = []StoragePool{}
	}
	if report.Networks == nil {
		report.Networks = []LXDNetwork{}
	}

	uidCount, uidOK := mappedNonRootIDs(p.uidMap)
	gidCount, gidOK := mappedNonRootIDs(p.gidMap)
	report.UIDNonRootCount = uidCount
	report.GIDNonRootCount = gidCount

	// If uid_map shows a restricted namespace (< 4B IDs) and detectVirt said bare-metal, refine to container.
	if uidOK && uidCount < 1_000_000_000 && report.HostEnvironment == "bare-metal" {
		report.HostEnvironment = "container"
	}

	var checks []CompatibilityCheck

	// 1. LXD Daemon
	if p.lxdAvailable {
		checks = append(checks, CompatibilityCheck{
			ID:     "lxd_daemon",
			Label:  "LXD / Incus Daemon",
			Status: "pass",
			Detail: "LXD socket is reachable and responding.",
		})
	} else {
		checks = append(checks, CompatibilityCheck{
			ID:          "lxd_daemon",
			Label:       "LXD / Incus Daemon",
			Status:      "fail",
			Detail:      "LXD daemon is not reachable or lxc CLI is unavailable.",
			Remediation: "Ensure LXD is installed and running (e.g., sudo systemctl start snap.lxd.daemon or sudo lxd init --auto).",
		})
	}

	// 2. Storage Pools
	hasStorage := len(p.storagePools) > 0
	if hasStorage {
		names := make([]string, 0, len(p.storagePools))
		for _, sp := range p.storagePools {
			names = append(names, sp.Name)
		}
		checks = append(checks, CompatibilityCheck{
			ID:     "storage_pool",
			Label:  "Storage Pool",
			Status: "pass",
			Detail: fmt.Sprintf("Available storage pool(s): %s.", strings.Join(names, ", ")),
		})
	} else {
		checks = append(checks, CompatibilityCheck{
			ID:          "storage_pool",
			Label:       "Storage Pool",
			Status:      "fail",
			Detail:      "No LXD storage pool configured.",
			Remediation: "Initialize LXD storage with: sudo lxd init --auto",
		})
	}

	// 3. Network Bridges
	hasNetwork := len(p.networks) > 0
	if hasNetwork {
		names := make([]string, 0, len(p.networks))
		for _, nw := range p.networks {
			names = append(names, nw.Name)
		}
		checks = append(checks, CompatibilityCheck{
			ID:     "network_bridge",
			Label:  "Network Bridge",
			Status: "pass",
			Detail: fmt.Sprintf("Available network(s): %s.", strings.Join(names, ", ")),
		})
	} else {
		checks = append(checks, CompatibilityCheck{
			ID:          "network_bridge",
			Label:       "Network Bridge",
			Status:      "fail",
			Detail:      "No LXD network bridge configured.",
			Remediation: "Create a managed bridge (e.g., lxdbr0) via: sudo lxd init --auto",
		})
	}

	// 4. Unprivileged Container UID/GID Allocation
	canUnprivileged := true
	if (uidOK && uidCount < unprivilegedIDRangeSize) || (gidOK && gidCount < unprivilegedIDRangeSize) {
		canUnprivileged = false
		checks = append(checks, CompatibilityCheck{
			ID:          "unprivileged_ct",
			Label:       "Unprivileged Container UID/GID Map",
			Status:      "fail",
			Detail:      fmt.Sprintf("Host namespace exposes %d non-root UIDs and %d non-root GIDs; unprivileged containers require at least %d.", uidCount, gidCount, unprivilegedIDRangeSize),
			Remediation: "On Proxmox CT, delegate additional subordinate UID/GID ranges from the Proxmox host or run this LXD node inside a Linux VM.",
		})
	} else {
		detail := "Host UID/GID namespace supports unprivileged containers."
		if uidOK && gidOK {
			detail = fmt.Sprintf("Host namespace exposes %d non-root UIDs and %d non-root GIDs.", uidCount, gidCount)
		}
		checks = append(checks, CompatibilityCheck{
			ID:     "unprivileged_ct",
			Label:  "Unprivileged Container UID/GID Map",
			Status: "pass",
			Detail: detail,
		})
	}

	// 5. Privileged container support
	canPrivileged := report.HostEnvironment != "container" || (uidOK && uidCount >= 1_000_000_000)

	// 6. KVM / Virtual Machine support
	canCreateVM := p.lxdAvailable && hasStorage && hasNetwork && p.hasKVM
	if p.hasKVM {
		checks = append(checks, CompatibilityCheck{
			ID:     "kvm_vm",
			Label:  "KVM Hardware Virtualization (/dev/kvm)",
			Status: "pass",
			Detail: "/dev/kvm is present; LXD virtual machines are supported.",
		})
	} else {
		checks = append(checks, CompatibilityCheck{
			ID:          "kvm_vm",
			Label:       "KVM Hardware Virtualization (/dev/kvm)",
			Status:      "warn",
			Detail:      "/dev/kvm is not available; LXD Virtual Machines cannot run on this host.",
			Remediation: "Enable nested virtualization / KVM on the hypervisor if VMs are needed, or use LXD containers.",
		})
	}

	// 7. Nesting & Docker/Node.js Readiness
	canCreateContainer := p.lxdAvailable && hasStorage && hasNetwork && canUnprivileged
	canNesting := canCreateContainer
	if !canCreateContainer {
		canNesting = false
		checks = append(checks, CompatibilityCheck{
			ID:          "nesting_docker",
			Label:       "Container Nesting & Docker/Node.js",
			Status:      "fail",
			Detail:      "Container creation is blocked on this host, so nested templates (Docker, Node.js) are unavailable.",
			Remediation: "Resolve the LXD daemon, storage, network, or UID/GID allocation issues first.",
		})
	} else if report.HostEnvironment == "container" && !p.hasFuse {
		canNesting = false
		checks = append(checks, CompatibilityCheck{
			ID:          "nesting_docker",
			Label:       "Container Nesting & Docker/Node.js",
			Status:      "warn",
			Detail:      "Running inside a container without /dev/fuse; nested Docker/Node.js workloads may fail. Clean, Nginx, and Python templates remain safe.",
			Remediation: "Enable /dev/fuse and nesting on the parent container host, or choose Clean / Nginx / Python templates.",
		})
	} else {
		checks = append(checks, CompatibilityCheck{
			ID:     "nesting_docker",
			Label:  "Container Nesting & Docker/Node.js",
			Status: "pass",
			Detail: "Host supports security.nesting=true for Docker and Node.js templates.",
		})
	}

	// Compute Safe Templates & Blocked Templates
	safeTemplates := []string{}
	blockedTemplates := map[string]string{}

	if !canCreateContainer && !canCreateVM {
		for _, tpl := range []string{"none", "nginx", "python", "nodejs", "docker"} {
			blockedTemplates[tpl] = "Host cannot launch containers or VMs until compatibility issues are resolved."
		}
	} else {
		// Clean, Nginx, and Python do not require nesting.
		safeTemplates = append(safeTemplates, "none", "nginx", "python")
		if canCreateVM || canNesting {
			safeTemplates = append(safeTemplates, "nodejs", "docker")
		} else {
			blockedTemplates["docker"] = "Docker template requires container nesting (/dev/fuse & nesting support), which is restricted on this host."
			blockedTemplates["nodejs"] = "Node.js + PM2 template enables container nesting, which is restricted on this host."
		}
	}

	recommendedType := ""
	if canCreateContainer {
		recommendedType = "container"
	} else if canCreateVM {
		recommendedType = "virtual-machine"
	}

	defaultPool := ""
	if len(p.storagePools) > 0 {
		defaultPool = p.storagePools[0].Name
	}
	defaultNet := ""
	for _, nw := range p.networks {
		if nw.Name == "lxdbr0" {
			defaultNet = nw.Name
			break
		}
	}
	if defaultNet == "" && len(p.networks) > 0 {
		defaultNet = p.networks[0].Name
	}

	defaultTemplate := "none"
	if len(safeTemplates) > 0 {
		defaultTemplate = safeTemplates[0]
	}

	overallStatus := "ready"
	if !p.lxdAvailable || !hasStorage || !hasNetwork || (!canCreateContainer && !canCreateVM) {
		overallStatus = "blocked"
	} else if !canCreateVM || !canCreateContainer || !canNesting || !canPrivileged {
		overallStatus = "partial"
	}

	report.OverallStatus = overallStatus
	report.Checks = checks
	report.Capabilities = CompatibilityCapabilities{
		CanCreateContainer: canCreateContainer,
		CanCreateVM:        canCreateVM,
		CanUnprivileged:    canUnprivileged,
		CanPrivileged:      canPrivileged,
		CanNesting:         canNesting,
		RecommendedType:    recommendedType,
		SafeTemplates:      safeTemplates,
		BlockedTemplates:   blockedTemplates,
		SafeDefaults: SafeDefaults{
			Type:           recommendedType,
			Privileged:     false,
			Nesting:        false,
			MemorySwap:     true,
			StoragePool:    defaultPool,
			Network:        defaultNet,
			TemplatePreset: defaultTemplate,
		},
	}

	return report
}
