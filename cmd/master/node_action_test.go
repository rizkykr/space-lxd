package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"lxd-manager-dashboard/pkg/config"
	"lxd-manager-dashboard/pkg/db"
	"lxd-manager-dashboard/pkg/lxd"
	"lxd-manager-dashboard/pkg/ws"
)

// newTestServer wires the minimum a node action needs: a temp SQLite DB and a
// local LXD client bound to a socket that does not exist, so actions that
// reach LXD fail honestly instead of touching the host's daemon.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	database, err := db.InitDB(filepath.Join(t.TempDir(), "master.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := database.UpsertNode(db.Node{ID: "worker-1", Name: "Worker One", Status: "online"}); err != nil {
		t.Fatal(err)
	}
	return &Server{
		cfg:           config.MasterConfig{},
		db:            database,
		hub:           ws.NewHub(),
		clusterClient: lxd.NewClient(filepath.Join(t.TempDir(), "missing.socket")),
	}
}

func postNodeAction(t *testing.T, s *Server, nodeID, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/nodes/"+nodeID+"/action", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.handleNodeAction(rec, r)
	return rec
}

func TestNodeActionRejectsInjectedNames(t *testing.T) {
	s := newTestServer(t)
	for _, body := range []string{
		`{"action":"start","name":"web; rm -rf /"}`,
		`{"action":"launch","name":"-evil"}`,
		`{"action":"create_snapshot","name":"web","snap_name":"a/b"}`,
		`{"action":"launch","name":"web","image":"ubuntu:24.04 ; id"}`,
	} {
		rec := postNodeAction(t, s, "local-master", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s returned %d, want 400", body, rec.Code)
		}
	}
}

func TestNodeActionRejectsBadPaths(t *testing.T) {
	s := newTestServer(t)
	r := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{"action":"start"}`))
	rec := httptest.NewRecorder()
	s.handleNodeAction(rec, r)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("pathless call returned %d, want 400", rec.Code)
	}
	if rec := postNodeAction(t, s, "local-master", "not json"); rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed body returned %d, want 400", rec.Code)
	}
}

func TestNodeManagementActions(t *testing.T) {
	s := newTestServer(t)

	if rec := postNodeAction(t, s, "worker-1", `{"action":"rename_node","new_name":"Bad/Name"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("rename with path characters returned %d", rec.Code)
	}
	if rec := postNodeAction(t, s, "worker-1", `{"action":"rename_node","new_name":""}`); rec.Code != http.StatusBadRequest {
		t.Errorf("empty rename returned %d", rec.Code)
	}
	rec := postNodeAction(t, s, "worker-1", `{"action":"rename_node","new_name":"worker-renamed"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename returned %d: %s", rec.Code, rec.Body.String())
	}
	if node, _ := s.db.GetNode("worker-1"); node.Name != "worker-renamed" {
		t.Fatalf("rename did not persist: %q", node.Name)
	}

	if rec := postNodeAction(t, s, "worker-1", `{"action":"update_node_domain","custom_ip_domain":"worker-1.ts.net"}`); rec.Code != http.StatusOK {
		t.Fatalf("update_node_domain returned %d", rec.Code)
	}
	if node, _ := s.db.GetNode("worker-1"); node.CustomIPDomain != "worker-1.ts.net" {
		t.Fatalf("domain did not persist: %q", node.CustomIPDomain)
	}

	// delete_node must never touch the master, and needs explicit confirmation.
	if rec := postNodeAction(t, s, "local-master", `{"action":"delete_node","confirm":"local-master"}`); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "refusing") {
		t.Fatalf("master delete returned %d %s", rec.Code, rec.Body.String())
	}
	if rec := postNodeAction(t, s, "worker-1", `{"action":"delete_node"}`); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "confirmation") {
		t.Fatalf("unconfirmed delete returned %d %s", rec.Code, rec.Body.String())
	}
	if _, err := s.db.GetNode("worker-1"); err != nil {
		t.Fatal("node was deleted without confirmation")
	}
}

func TestRemoteActionWithoutAgentFailsHonestly(t *testing.T) {
	s := newTestServer(t)
	rec := postNodeAction(t, s, "worker-1", `{"action":"start","name":"web"}`)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "not connected") {
		t.Fatalf("offline agent returned %d %s", rec.Code, rec.Body.String())
	}
}

func TestLocalMasterActions(t *testing.T) {
	s := newTestServer(t)
	// get_hardware is local-only and must not depend on the LXD daemon.
	rec := postNodeAction(t, s, "local-master", `{"action":"get_hardware"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "hostname") {
		t.Fatalf("get_hardware returned %d %s", rec.Code, rec.Body.String())
	}
	// get_compatibility reports failures instead of a fake "ready".
	rec = postNodeAction(t, s, "local-master", `{"action":"get_compatibility"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "local-master") {
		t.Fatalf("get_compatibility returned %d %s", rec.Code, rec.Body.String())
	}
	// unknown actions must not be silently reported as ok.
	rec = postNodeAction(t, s, "local-master", `{"action":"fly_to_the_moon"}`)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "unknown action") {
		t.Fatalf("unknown action returned %d %s", rec.Code, rec.Body.String())
	}
	// start against the missing daemon fails loudly.
	rec = postNodeAction(t, s, "local-master", `{"action":"start","name":"web"}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("start without daemon returned %d %s", rec.Code, rec.Body.String())
	}
}
