package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"lxd-manager-dashboard/pkg/config"
	"lxd-manager-dashboard/pkg/db"
)

func TestInitAdminPreservesExistingCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	var output bytes.Buffer
	if err := initAdmin(path, &output); err != nil {
		t.Fatal(err)
	}
	password, found := strings.CutPrefix(strings.TrimSpace(output.String()), "Username: admin\nPassword: ")
	if !found || len(password) != 48 {
		t.Fatal("expected initial admin username and random password")
	}

	output.Reset()
	if err := initAdmin(path, &output); err != nil {
		t.Fatal(err)
	}
	if output.Len() != 0 {
		t.Fatal("reinstall reported new credentials")
	}

	database, err := db.InitDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.AuthenticateUser("admin", password); err != nil {
		t.Fatalf("initial password stopped working: %v", err)
	}
}

func TestShellQuote(t *testing.T) {
	if shellQuote("a b") != `'a b'` {
		t.Fatal(shellQuote("a b"))
	}
	// single quote escaped
	if shellQuote("a'b") != `'a'\''b'` {
		t.Fatal(shellQuote("a'b"))
	}
	// injection attempt stays inside quotes
	if got := shellQuote("x' ; evil"); got != `'x'\'' ; evil'` {
		t.Fatalf("got %q", got)
	}
}

func TestValidMasterURL(t *testing.T) {
	good := []string{"http://1.2.3.4:9090", "https://master.example.com", "https://master.ts.net"}
	bad := []string{"", "ftp://x", "not a url", "http://x y", "http://x';evil", `http://x"`, "http://x$x", "http://x;evil", "http://x|evil", "http://x&evil", "http://x\nevil", "http://user@host", "javascript:alert(1)", "http://x("}
	for _, g := range good {
		if !validMasterURL(g) {
			t.Fatalf("should accept %q", g)
		}
	}
	for _, b := range bad {
		if validMasterURL(b) {
			t.Fatalf("should reject %q", b)
		}
	}
}

func TestOriginAllowed(t *testing.T) {
	s := &Server{}
	// same origin
	r := httptest.NewRequest(http.MethodGet, "http://localhost:9090/x", nil)
	r.Header.Set("Origin", "http://localhost:9090")
	r.Host = "localhost:9090"
	if !s.originAllowed("http://localhost:9090", r) {
		t.Fatal("same-origin should be allowed")
	}
	if s.originAllowed("http://evil.com", r) {
		t.Fatal("cross-origin should not be allowed by default")
	}
	// explicit allowlist
	s2 := &Server{cfg: config.MasterConfig{AllowedOrigins: []string{"https://app.example.com"}}}
	if !s2.originAllowed("https://app.example.com", r) {
		t.Fatal("explicit allowed origin")
	}
	if s2.originAllowed("http://evil.com", r) {
		t.Fatal("non-listed origin rejected")
	}
}
