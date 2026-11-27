package updater

import "testing"

func TestGetCurrentCommit(t *testing.T) {
	// on a git repo returns non-empty; on a non-repo returns fallback v1.0.0
	c := GetCurrentCommit(t.TempDir())
	if c != "v1.0.0" && c == "" {
		t.Fatalf("got %q", c)
	}
}

func TestCheckForUpdatesNoNetwork(t *testing.T) {
	// no network / not a repo must not error
	info, err := CheckForUpdates(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if info == nil {
		t.Fatal("nil info")
	}
	if info.HasUpdate && info.LatestCommit == "" {
		t.Fatal("HasUpdate without LatestCommit")
	}
}
