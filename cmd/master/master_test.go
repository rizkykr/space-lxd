package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lxd-manager-dashboard/pkg/auth"
	"lxd-manager-dashboard/pkg/config"
	"lxd-manager-dashboard/pkg/db"
	"lxd-manager-dashboard/pkg/lxd"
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

func TestAgentRegisterLeavesNodeOfflineUntilAgentConnects(t *testing.T) {
	database, err := db.InitDB(filepath.Join(t.TempDir(), "master.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := database.CreateJoinToken("join-token", 30); err != nil {
		t.Fatal(err)
	}

	srv := &Server{db: database}
	req := httptest.NewRequest(http.MethodPost, "/api/nodes/register", strings.NewReader(`{"token":"join-token","node_id":"worker-1","node_name":"Worker 1"}`))
	rec := httptest.NewRecorder()
	srv.handleAgentRegister(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("registration returned %d: %s", rec.Code, rec.Body.String())
	}

	node, err := database.GetNode("worker-1")
	if err != nil {
		t.Fatal(err)
	}
	if node.Status != "offline" {
		t.Fatalf("newly registered node status = %q; want offline until its agent connects", node.Status)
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

func TestAgentArtifactPathSelectsArchitecture(t *testing.T) {
	repo := t.TempDir()
	artifact := filepath.Join(repo, "bin", "lxd-manager-agent-linux-arm64")
	if err := os.MkdirAll(filepath.Dir(artifact), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artifact, []byte("agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := agentArtifactPath(repo, "arm64")
	if err != nil || got != artifact {
		t.Fatalf("agentArtifactPath() = %q, %v; want %q", got, err, artifact)
	}
	if _, err := agentArtifactPath(repo, "386"); err == nil {
		t.Fatal("unsupported architecture should be rejected")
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

func TestCheckWSOriginRequiresBrowserOrigin(t *testing.T) {
	s := &Server{}
	for _, tt := range []struct {
		path string
		want bool
	}{
		{path: "/ws/agent", want: true},
		{path: "/ws/dashboard", want: false},
		{path: "/ws/terminal", want: false},
	} {
		r := httptest.NewRequest(http.MethodGet, "http://localhost"+tt.path, nil)
		if got := s.checkWSOrigin(r); got != tt.want {
			t.Errorf("checkWSOrigin(%s, no Origin) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

func TestSecurityHeadersProtectPrivateAPIWithoutDisablingStaticCache(t *testing.T) {
	s := &Server{}
	handler := s.securityHeadersMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, path := range []string{"/api/nodes", "/assets/dashboard.js"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		csp := rec.Header().Get("Content-Security-Policy")
		for _, directive := range []string{"object-src 'none'", "base-uri 'none'", "form-action 'self'", "require-trusted-types-for 'script'", "trusted-types 'none'", "report-to csp"} {
			if !strings.Contains(csp, directive) {
				t.Errorf("%s missing %s", path, directive)
			}
		}
		if got, want := rec.Header().Get("Cache-Control") == "no-store", strings.HasPrefix(path, "/api/"); got != want {
			t.Errorf("%s no-store = %v, want %v", path, got, want)
		}
	}
}

func TestBrowserSessionLifecycle(t *testing.T) {
	database, err := db.InitDB(filepath.Join(t.TempDir(), "master.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.CreateAdminUser("admin", "test-password"); err != nil {
		t.Fatal(err)
	}
	s := &Server{db: database, cfg: config.MasterConfig{JWTSecret: strings.Repeat("k", 32)}}
	const origin = "https://dashboard.example"
	request := func(method, path, requestOrigin string, cookie *http.Cookie, body string) *http.Request {
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		r.Header.Set("Origin", requestOrigin)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		return r
	}
	login := httptest.NewRecorder()
	s.handleLogin(login, request(http.MethodPost, "/api/auth/login", origin, nil, `{"username":"admin","password":"test-password"}`))
	cookies := login.Result().Cookies()
	if login.Code != http.StatusOK || len(cookies) != 1 || strings.Contains(login.Body.String(), "\"token\"") {
		t.Fatalf("unexpected login response: status %d, cookies %d", login.Code, len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != auth.SessionCookie || !cookie.HttpOnly || !cookie.Secure || cookie.MaxAge <= 0 ||
		cookie.SameSite != http.SameSiteStrictMode || cookie.Domain != "" || cookie.Path != "/" {
		t.Fatal("session cookie attributes are incorrect")
	}

	protected := auth.JWTMiddleware(s.cfg.JWTSecret, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := auth.ClaimsFrom(r)
		if !ok || claims.Username != "admin" {
			t.Error("missing session identity")
		}
		w.WriteHeader(http.StatusNoContent)
	}), s.tokenRevoked)
	for _, tt := range []struct {
		method, path, origin string
		cookie               *http.Cookie
		want                 int
	}{
		{http.MethodGet, "/api/nodes", "", cookie, http.StatusNoContent},
		{http.MethodPost, "/api/settings", origin, cookie, http.StatusNoContent},
		{http.MethodPost, "/api/settings", "https://other.example", cookie, http.StatusUnauthorized},
		{http.MethodPost, "/api/settings", "", cookie, http.StatusForbidden},
		{http.MethodGet, "/ws/dashboard", origin, cookie, http.StatusNoContent},
		{http.MethodGet, "/ws/terminal", "", cookie, http.StatusForbidden},
		{http.MethodGet, "/ws/dashboard?token=" + cookie.Value, origin, nil, http.StatusUnauthorized},
	} {
		response := httptest.NewRecorder()
		protected.ServeHTTP(response, request(tt.method, tt.path, tt.origin, tt.cookie, ""))
		if response.Code != tt.want {
			t.Errorf("%s %s returned %d, want %d", tt.method, strings.Split(tt.path, "?")[0], response.Code, tt.want)
		}
	}

	status := httptest.NewRecorder()
	s.handleAuthStatus(status, request(http.MethodGet, "/api/auth/status", "", cookie, ""))
	if !strings.Contains(status.Body.String(), `"username":"admin"`) {
		t.Error("status did not restore signed-in user")
	}
	logout := httptest.NewRecorder()
	s.handleLogout(logout, request(http.MethodPost, "/api/auth/logout", origin, cookie, ""))
	cleared := logout.Result().Cookies()
	if logout.Code != http.StatusNoContent || len(cleared) != 1 || cleared[0].MaxAge >= 0 {
		t.Fatal("logout did not expire the cookie")
	}
}

func TestCSPReportAcceptsBrowserFormats(t *testing.T) {
	s := &Server{}
	for _, tt := range []struct {
		contentType, body string
		want              int
	}{
		{"application/csp-report", `{"csp-report":{"effective-directive":"script-src"}}`, http.StatusNoContent},
		{"application/reports+json", `[{"type":"csp-violation","body":{"effectiveDirective":"require-trusted-types-for"}}]`, http.StatusNoContent},
		{"application/csp-report", "{", http.StatusBadRequest},
		{"application/csp-report", strings.Repeat(" ", 16<<10+1), http.StatusRequestEntityTooLarge},
		{"text/plain", "hello", http.StatusUnsupportedMediaType},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/csp-report", strings.NewReader(tt.body))
		r.Header.Set("Content-Type", tt.contentType)
		response := httptest.NewRecorder()
		s.handleCSPReport(response, r)
		if response.Code != tt.want {
			t.Errorf("%s returned %d, want %d", tt.contentType, response.Code, tt.want)
		}
	}
}

func TestTelemetryBaselineSurvivesDuplicateSnapshots(t *testing.T) {
	snapshot := func(at, pid int64) []NodeSnapshot {
		return []NodeSnapshot{{Node: db.Node{ID: "node"}, Instances: []lxd.LXD{{
			Name: "web", Status: "Running", Telemetry: &lxd.InstanceTelemetry{SampledAtMS: at, PID: pid},
		}}}}
	}
	first, second, duplicate, restarted := snapshot(1000, 42), snapshot(3000, 42), snapshot(3000, 42), snapshot(5000, 43)
	attachTelemetryBaseline(first, second)
	attachTelemetryBaseline(second, duplicate)
	attachTelemetryBaseline(duplicate, restarted)
	if duplicate[0].Instances[0].PreviousTelemetry != first[0].Instances[0].Telemetry {
		t.Fatal("duplicate snapshot lost the previous distinct sample")
	}
	if restarted[0].Instances[0].PreviousTelemetry != nil {
		t.Fatal("restart reused counters from the previous process")
	}
}

func TestDashboardFilesCacheOnlyFingerprintedAssets(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"index.html":              "<!doctype html><title>Space LXD</title>",
		"theme-init.js":           "void 0",
		"assets/main-AbC_1234.js": "void 0",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	handler := dashboardFiles(dir)
	for _, tc := range []struct {
		path, accept, cache string
		code                int
	}{
		{"/lxds/master/demo.example", "text/html", "no-cache", http.StatusOK},
		{"/theme-init.js", "", "no-cache", http.StatusOK},
		{"/assets/main-AbC_1234.js", "", "public, max-age=31536000, immutable", http.StatusOK},
		{"/assets/missing.js", "text/html", "", http.StatusNotFound},
		{"/src/main.jsx", "", "", http.StatusNotFound},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Header.Set("Accept", tc.accept)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.code || rec.Header().Get("Cache-Control") != tc.cache {
			t.Errorf("%s: got %d with Cache-Control %q", tc.path, rec.Code, rec.Header().Get("Cache-Control"))
		}
	}
}

func TestJoinMasterOrigin(t *testing.T) {
	const configured = "http://192.168.97.6:9090/"
	for _, tt := range []struct{ requestURL, origin, want string }{
		{"http://100.65.88.99:9090", "http://100.65.88.99:9090", "http://100.65.88.99:9090"},
		{"http://dashboard.example", "https://dashboard.example", "https://dashboard.example"},
		{"https://[fd00::1]:9090", "https://[fd00::1]:9090", "https://[fd00::1]:9090"},
		{"https://dashboard.example", "https://other.example", "http://192.168.97.6:9090"},
		{"https://dashboard.example", "http://dashboard.example", "http://192.168.97.6:9090"},
		{"http://dashboard.example", "", "http://192.168.97.6:9090"},
	} {
		r := httptest.NewRequest(http.MethodPost, tt.requestURL+"/api/nodes/join-token", nil)
		r.Header.Set("Origin", tt.origin)
		r.Header.Set("X-Forwarded-Host", "unused.example")
		if got := joinMasterOrigin(r, configured); got != tt.want {
			t.Errorf("join origin for %q and %q = %q, want %q", tt.requestURL, tt.origin, got, tt.want)
		}
	}
}
