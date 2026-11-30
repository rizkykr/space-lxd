package lxd

import "testing"

func TestMappedNonRootIDs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mapping string
		count   uint64
		ok      bool
	}{
		{"host", "0 0 4294967295", 4294967294, true},
		{"standard Proxmox map", "0 100000 65536", 65535, true},
		{"delegated additional IDs", "0 100000 65536\n65536 200000 65536", 131071, true},
		{"root only", "0 100000 1", 0, true},
		{"invalid", "0 0", 0, false},
		{"empty", "", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			count, ok := mappedNonRootIDs(tc.mapping)
			if count != tc.count || ok != tc.ok {
				t.Fatalf("got (%d, %t), want (%d, %t)", count, ok, tc.count, tc.ok)
			}
		})
	}
}
