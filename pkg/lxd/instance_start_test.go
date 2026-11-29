package lxd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstanceStartFromRuntimeWhenLXDProvidesNoTimestamp(t *testing.T) {
	proc := t.TempDir()
	dir := filepath.Join(proc, "42")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	stat := "42 (container ) init) S " + strings.Repeat("0 ", 18) + "1250 0\n"
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0600); err != nil {
		t.Fatal(err)
	}

	boot := time.Date(2025, 1, 15, 12, 0, 0, 0, time.UTC)
	sampledAt := boot.Add(time.Minute).UnixMilli()
	read := func(pid int64) time.Time { return procInstanceStart(proc, pid, 100, boot) }

	for _, input := range []string{"", "0001-01-01T00:00:00Z", "invalid", "2099-01-01T00:00:00Z"} {
		if got := instanceLastStartedAt(input, 42, sampledAt, read); got != "2025-01-15T12:00:12.5Z" {
			t.Errorf("fallback for %q produced %q", input, got)
		}
	}
	if got := instanceLastStartedAt("", 0, sampledAt, read); got != "" {
		t.Fatalf("stopped instance without metadata produced %q", got)
	}
	if got := instanceLastStartedAt("", 99, sampledAt, read); got != "" {
		t.Fatalf("missing runtime produced %q", got)
	}

	// The same PID and tick offset after a host reboot must yield the new boot's timestamp.
	boot = boot.Add(24 * time.Hour)
	if got := instanceLastStartedAt("", 42, boot.Add(time.Minute).UnixMilli(), read); got != "2025-01-16T12:00:12.5Z" {
		t.Fatalf("start timestamp after reboot = %q", got)
	}
}
