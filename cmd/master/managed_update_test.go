package main

import (
	"os"
	"path/filepath"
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
