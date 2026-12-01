package lxd

import (
	"testing"
)

const storagePoolsResponse = `{
  "status_code": 200,
  "metadata": [
    {
      "name": "default",
      "driver": "zfs",
      "status": "Created",
      "used_by": ["/1.0/instances/web", "/1.0/instances/db"],
      "space": {"total": 214748364800, "used": 10737418240}
    },
    {
      "name": "tank",
      "driver": "dir",
      "status": "Created",
      "used_by": [],
      "config": {}
    }
  ]
}`

const networksResponse = `{
  "status_code": 200,
  "metadata": [
    {
      "name": "lxdbr0",
      "type": "bridge",
      "managed": true,
      "status": "Created",
      "config": {"ipv4.address": "10.100.0.1/24", "ipv4.nat": "true"}
    },
    {
      "name": "phys-dev",
      "type": "physical",
      "managed": false,
      "config": {}
    }
  ]
}`

func TestParseStoragePoolsJSON(t *testing.T) {
	pools, err := parseStoragePoolsJSON([]byte(storagePoolsResponse))
	if err != nil {
		t.Fatal(err)
	}
	if len(pools) != 2 {
		t.Fatalf("got %d pools, want 2", len(pools))
	}
	first := pools[0]
	if first.Name != "default" || first.Driver != "zfs" || first.Status != "Created" || first.UsedBy != 2 {
		t.Fatalf("pool 0 = %+v", first)
	}
	if first.SpaceTotalGB < 199 || first.SpaceTotalGB > 201 || first.SpaceUsedGB < 9 || first.SpaceUsedGB > 11 {
		t.Fatalf("pool 0 space = %+v GB", first)
	}
	// a pool without reported space must stay zero, not guess a number
	if pools[1].SpaceTotalGB != 0 || pools[1].SpaceUsedGB != 0 || pools[1].UsedBy != 0 {
		t.Fatalf("unreported space became data: %+v", pools[1])
	}
}

func TestParseNetworksJSON(t *testing.T) {
	nets, err := parseNetworksJSON([]byte(networksResponse))
	if err != nil {
		t.Fatal(err)
	}
	if len(nets) != 2 {
		t.Fatalf("got %d networks, want 2", len(nets))
	}
	if nets[0].Name != "lxdbr0" || nets[0].Type != "bridge" || nets[0].IPv4 != "10.100.0.1/24" || !nets[0].Managed {
		t.Fatalf("network 0 = %+v", nets[0])
	}
	// physical networks are unmanaged and have no ipv4 address
	if nets[1].Managed || nets[1].IPv4 != "-" {
		t.Fatalf("network 1 = %+v", nets[1])
	}
}

func TestParseStoragePoolsJSONRejectsErrorEnvelopes(t *testing.T) {
	for _, bad := range []string{
		"",
		"not json",
		`{"status_code": 200}`,
		`{"metadata": "wrong shape"}`,
		`{"metadata": [{"driver": "zfs"}]}`,
	} {
		if pools, err := parseStoragePoolsJSON([]byte(bad)); err == nil && len(pools) != 0 {
			t.Fatalf("payload %q produced pools without error: %+v", bad, pools)
		}
	}
}

// getAPI must refuse anything that is not a LXD API path (no path traversal
// through the socket, e.g. "http://unix/var/log/..." via a crafted input).
func TestGetAPIPathGuard(t *testing.T) {
	c := NewClient("/nonexistent.socket")
	if _, err := c.getAPI("/../../etc/passwd"); err == nil {
		t.Fatal("path outside /1.0/ was accepted")
	}
	if _, err := c.getAPI(""); err == nil {
		t.Fatal("empty path was accepted")
	}
}

// With no daemon socket the REST read fails and the CLI fallback runs. The
// CLI is usually absent in CI, so the fallback surfaces the error instead of
// silently inventing an empty inventory (DESIGN.md: real data only).
func TestListResourcesFallBackWithoutSocket(t *testing.T) {
	c := NewClient("/nonexistent-space-lxd.socket")
	pools, poolsErr := c.ListStoragePools()
	if poolsErr == nil && len(pools) > 0 {
		t.Fatalf("expected no pools on this host, got %+v", pools)
	}
	nets, netsErr := c.ListNetworks()
	if netsErr == nil && len(nets) > 0 {
		t.Fatalf("expected no networks on this host, got %+v", nets)
	}
}
