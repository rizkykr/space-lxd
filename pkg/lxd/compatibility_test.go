package lxd

import (
	"slices"
	"testing"
	"time"
)

func TestEvaluateCompatibility_ReadyHost(t *testing.T) {
	report := evaluateCompatibility(hostProbe{
		lxdAvailable: true,
		storagePools: []StoragePool{{Name: "default", Driver: "zfs"}},
		networks:     []LXDNetwork{{Name: "lxdbr0", Type: "bridge"}},
		uidMap:       "0 0 4294967295\n",
		gidMap:       "0 0 4294967295\n",
		detectVirt:   "bare-metal",
		hasKVM:       true,
		hasFuse:      true,
		checkedAt:    time.Unix(1700000000, 0).UTC(),
	})

	if report.OverallStatus != "ready" {
		t.Fatalf("expected overall_status=ready, got %q", report.OverallStatus)
	}
	if !report.Capabilities.CanCreateContainer || !report.Capabilities.CanCreateVM || !report.Capabilities.CanNesting {
		t.Fatalf("expected full capabilities, got %+v", report.Capabilities)
	}
	if len(report.Capabilities.SafeTemplates) != 5 {
		t.Fatalf("expected 5 safe templates, got %v", report.Capabilities.SafeTemplates)
	}
	if report.Capabilities.SafeDefaults.StoragePool != "default" || report.Capabilities.SafeDefaults.Network != "lxdbr0" {
		t.Fatalf("unexpected safe defaults: %+v", report.Capabilities.SafeDefaults)
	}
}

func TestEvaluateCompatibility_NestedContainerWithoutKVMOrFuse(t *testing.T) {
	report := evaluateCompatibility(hostProbe{
		lxdAvailable: true,
		storagePools: []StoragePool{{Name: "local", Driver: "dir"}},
		networks:     []LXDNetwork{{Name: "lxdbr0", Type: "bridge"}},
		uidMap:       "0 100000 65536\n65536 200000 65536\n",
		gidMap:       "0 100000 65536\n65536 200000 65536\n",
		detectVirt:   "container",
		hasKVM:       false,
		hasFuse:      false,
		checkedAt:    time.Unix(1700000000, 0).UTC(),
	})

	if report.OverallStatus != "partial" {
		t.Fatalf("expected overall_status=partial, got %q", report.OverallStatus)
	}
	if !report.Capabilities.CanCreateContainer {
		t.Fatalf("expected CanCreateContainer=true")
	}
	if report.Capabilities.CanCreateVM {
		t.Fatalf("expected CanCreateVM=false")
	}
	if report.Capabilities.CanNesting {
		t.Fatalf("expected CanNesting=false without /dev/fuse in container")
	}
	for _, tpl := range []string{"none", "nginx", "python"} {
		if !slices.Contains(report.Capabilities.SafeTemplates, tpl) {
			t.Fatalf("expected %q in SafeTemplates, got %v", tpl, report.Capabilities.SafeTemplates)
		}
	}
	if _, ok := report.Capabilities.BlockedTemplates["docker"]; !ok {
		t.Fatalf("expected docker to be in BlockedTemplates")
	}
	if _, ok := report.Capabilities.BlockedTemplates["nodejs"]; !ok {
		t.Fatalf("expected nodejs to be in BlockedTemplates")
	}
}

func TestEvaluateCompatibility_ProxmoxCTInsufficientUIDs(t *testing.T) {
	report := evaluateCompatibility(hostProbe{
		lxdAvailable: true,
		storagePools: []StoragePool{{Name: "default", Driver: "dir"}},
		networks:     []LXDNetwork{{Name: "lxdbr0", Type: "bridge"}},
		uidMap:       "0 100000 65536\n",
		gidMap:       "0 100000 65536\n",
		detectVirt:   "container",
		hasKVM:       false,
		hasFuse:      false,
		checkedAt:    time.Unix(1700000000, 0).UTC(),
	})

	if report.OverallStatus != "blocked" {
		t.Fatalf("expected overall_status=blocked, got %q", report.OverallStatus)
	}
	if report.Capabilities.CanCreateContainer || report.Capabilities.CanUnprivileged {
		t.Fatalf("expected unprivileged containers blocked, got %+v", report.Capabilities)
	}
	if len(report.Capabilities.SafeTemplates) != 0 {
		t.Fatalf("expected no safe templates when blocked, got %v", report.Capabilities.SafeTemplates)
	}
}
