package db

import (
	"fmt"
	"sync"
	"testing"
)

func newTestDB(t *testing.T) *DB {
	t.Helper()
	d, err := InitDB(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestCreateAdminUserNoOverwrite(t *testing.T) {
	d := newTestDB(t)
	if _, err := d.CreateAdminUser("admin", "goodpassword"); err != nil {
		t.Fatal(err)
	}
	// second create for same username must FAIL, not reset password
	if _, err := d.CreateAdminUser("admin", "attacker"); err == nil {
		t.Fatal("must not overwrite existing user")
	}
	// original password still works
	if _, err := d.AuthenticateUser("admin", "goodpassword"); err != nil {
		t.Fatal("original password should still work", err)
	}
	// attacker password does not
	if _, err := d.AuthenticateUser("admin", "attacker"); err == nil {
		t.Fatal("attacker password must not work")
	}
}

func TestCreateInitialAdminUserOnlyAllowsOneWinner(t *testing.T) {
	d := newTestDB(t)
	const attempts = 8
	var wg sync.WaitGroup
	results := make(chan error, attempts)
	for i := range attempts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := d.CreateInitialAdminUser(fmt.Sprintf("admin-%d", i), "goodpassword")
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)

	winners := 0
	for err := range results {
		if err == nil {
			winners++
		}
	}
	if winners != 1 || !d.HasUsers() {
		t.Fatalf("got %d initial admin winners, want exactly one", winners)
	}
}

func TestCreateAdminUserMinPassword(t *testing.T) {
	d := newTestDB(t)
	if _, err := d.CreateAdminUser("admin", "short"); err == nil {
		t.Fatal("too short password rejected")
	}
	if _, err := d.CreateAdminUser("admin", string(make([]byte, 73))); err == nil {
		t.Fatal(">72 byte password rejected")
	}
}

func TestHasUsers(t *testing.T) {
	d := newTestDB(t)
	if d.HasUsers() {
		t.Fatal("no users yet")
	}
	if _, err := d.CreateAdminUser("admin", "goodpassword"); err != nil {
		t.Fatal(err)
	}
	if !d.HasUsers() {
		t.Fatal("should have users")
	}
}

func TestUpdateUserPasswordBumpsTokenVersion(t *testing.T) {
	d := newTestDB(t)
	u, err := d.CreateAdminUser("admin", "goodpassword")
	if err != nil {
		t.Fatal(err)
	}
	v0, _ := d.GetTokenVersion(u.ID)
	if err := d.UpdateUserPassword("admin", "goodpassword", "newpassword1"); err != nil {
		t.Fatal(err)
	}
	v1, _ := d.GetTokenVersion(u.ID)
	if v1 != v0+1 {
		t.Fatalf("token_version not bumped: %d -> %d", v0, v1)
	}
	// old password no longer works
	if _, err := d.AuthenticateUser("admin", "goodpassword"); err == nil {
		t.Fatal("old password should fail")
	}
	// new works
	if _, err := d.AuthenticateUser("admin", "newpassword1"); err != nil {
		t.Fatal("new password should work", err)
	}
}

func TestUpdateUserPasswordRequiresOld(t *testing.T) {
	d := newTestDB(t)
	_, _ = d.CreateAdminUser("admin", "goodpassword")
	if err := d.UpdateUserPassword("admin", "wrong", "newpassword1"); err == nil {
		t.Fatal("wrong old password must fail")
	}
}

func TestValidateAndConsumeJoinTokenSingleUse(t *testing.T) {
	d := newTestDB(t)
	if err := d.CreateJoinToken("tok123", 60); err != nil {
		t.Fatal(err)
	}
	if !d.ValidateAndConsumeJoinToken("tok123", "node1") {
		t.Fatal("first consume should succeed")
	}
	if d.ValidateAndConsumeJoinToken("tok123", "node2") {
		t.Fatal("second consume must fail (single use)")
	}
	if d.ValidateAndConsumeJoinToken("nonexistent", "node3") {
		t.Fatal("unknown token must fail")
	}
}

func TestGetNodeSecret(t *testing.T) {
	d := newTestDB(t)
	_ = d.UpsertNode(Node{ID: "n1", Name: "n1", SecretToken: "sekret", Status: "online"})
	sec, err := d.GetNodeSecret("n1")
	if err != nil || sec != "sekret" {
		t.Fatalf("got %q err %v", sec, err)
	}
	if _, err := d.GetNodeSecret("missing"); err == nil {
		t.Fatal("missing node should error")
	}
}

func TestSetNodeStatus(t *testing.T) {
	d := newTestDB(t)
	_ = d.UpsertNode(Node{ID: "n1", Name: "n1", SecretToken: "x", Status: "online"})
	_ = d.SetNodeStatus("n1", "offline")
	n, _ := d.GetNode("n1")
	if n.Status != "offline" {
		t.Fatalf("status %q", n.Status)
	}
}

func TestUpsertNodeUpdatesOnlyLegacyDefaultMasterName(t *testing.T) {
	for _, tc := range []struct{ id, previous, want string }{
		{"local-master", "atlas (Master)", "atlas"},
		{"local-master", "Primary host (Master)", "Primary host (Master)"},
		{"worker", "atlas (Master)", "atlas (Master)"},
	} {
		t.Run(tc.previous+"/"+tc.id, func(t *testing.T) {
			d := newTestDB(t)
			node := Node{ID: tc.id, Name: tc.previous, Status: "online", IsMaster: tc.id == "local-master"}
			if err := d.UpsertNode(node); err != nil {
				t.Fatal(err)
			}
			node.Name = "atlas"
			if err := d.UpsertNode(node); err != nil {
				t.Fatal(err)
			}
			got, err := d.GetNode(tc.id)
			if err != nil || got.Name != tc.want || got.IsMaster != node.IsMaster {
				t.Fatalf("got name=%q master=%t, err=%v", got.Name, got.IsMaster, err)
			}
		})
	}
}
