package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadManagedUpdateStatus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status")
	if got := readManagedUpdateStatus(path); got.State != "idle" {
		t.Fatalf("missing status = %+v", got)
	}
	for _, state := range []string{"running", "failed", "succeeded"} {
		if err := os.WriteFile(path, []byte("test-invocation "+state+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if got := readManagedUpdateStatus(path); got.ID != "test-invocation" || got.State != state {
			t.Fatalf("saved %q, got %+v", state, got)
		}
	}
}

func TestReadManagedUpdateLog(t *testing.T) {
	directory := t.TempDir()
	id := strings.Repeat("a", 32)
	log := strings.Repeat("Build step\n", 3000) + "Master API ready\n"
	if err := os.WriteFile(filepath.Join(directory, id+".log"), []byte(log), 0600); err != nil {
		t.Fatal(err)
	}
	got := readManagedUpdateLog(directory, id)
	if len(got) > 24<<10 || !strings.HasPrefix(got, "Build step\n") || !strings.HasSuffix(got, "Master API ready") {
		t.Fatalf("unexpected update log tail (%d bytes)", len(got))
	}
	if got := readManagedUpdateLog(directory, "../status"); got != "" {
		t.Fatal("invalid invocation ID returned a log")
	}
	statusPath := filepath.Join(directory, "status")
	if err := os.WriteFile(statusPath, []byte(id+" failed timeout\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if status := readManagedUpdateStatus(statusPath); status.Result != "timeout" {
		t.Fatalf("unexpected status: %+v", status)
	}
}
