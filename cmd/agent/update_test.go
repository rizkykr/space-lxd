package main

import (
	"strings"
	"testing"

	"lxd-manager-dashboard/pkg/ws"
)

func TestValidAgentUpdate(t *testing.T) {
	valid := ws.AgentUpdatePayload{
		Revision: strings.Repeat("a", 40),
		SHA256:   strings.Repeat("b", 64),
		Arch:     "amd64",
	}
	if !validAgentUpdate(valid) {
		t.Fatal("expected valid update request")
	}
	for _, invalid := range []ws.AgentUpdatePayload{
		{Revision: "../" + strings.Repeat("a", 37), SHA256: valid.SHA256, Arch: valid.Arch},
		{Revision: valid.Revision, SHA256: strings.Repeat("z", 64), Arch: valid.Arch},
		{Revision: valid.Revision, SHA256: valid.SHA256, Arch: "386"},
	} {
		if validAgentUpdate(invalid) {
			t.Fatalf("accepted invalid update request: %+v", invalid)
		}
	}
}
