package main

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/gorilla/websocket"

	"lxd-manager-dashboard/pkg/auth"
	"lxd-manager-dashboard/pkg/bench"
	"lxd-manager-dashboard/pkg/config"
	"lxd-manager-dashboard/pkg/db"
	"lxd-manager-dashboard/pkg/lxd"
	"lxd-manager-dashboard/pkg/updater"
	"lxd-manager-dashboard/pkg/ws"
)

type NodeSnapshot struct {
	db.Node
	Instances        []lxd.LXD `json:"instances"`
	InventoryPending bool      `json:"inventory_pending,omitempty"`
	AgentRevision    string    `json:"agent_revision,omitempty"`
	NetRxBytes       uint64    `json:"net_rx_bytes"`
	NetTxBytes       uint64    `json:"net_tx_bytes"`
}

var masterRevision = func() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && setting.Value != "" {
				return setting.Value
			}
		}
	}
	return "development"
}()

type Server struct {
	cfg       config.MasterConfig
	db        *db.DB
	hub       *ws.Hub
	upgrader  websocket.Upgrader
	dashConns sync.Map // *websocket.Conn -> bool

	clusterMu     sync.Mutex
	clusterClient *lxd.Client
	clusterSnap   []NodeSnapshot
	clusterAt     time.Time
	hostStats     lxd.HostStats
	hostStatsAt   time.Time

	versionMu   sync.Mutex
	versionInfo *updater.VersionInfo
	versionAt   time.Time

	tsMu   sync.Mutex // guards the Tailscale probe cache
	tsAt   time.Time
	tsIP   string
	tsName string

	imageCatalogMu sync.Mutex
	imageCatalog   imageCatalogResponse
	imageCatalogAt time.Time

	authLimiter   *auth.RateLimiter
	reportLimiter *auth.RateLimiter
}

const clusterSnapshotTTL = 2 * time.Second

// tailscaleProbeTTL caches the Tailscale probe: it spawns two `tailscale`
// invocations per call and only changes when the mesh membership changes.
const tailscaleProbeTTL = 5 * time.Minute

func main() {
	if len(os.Args) == 3 && os.Args[1] == "init-admin" {
		if err := initAdmin(os.Args[2], os.Stdout); err != nil {
			log.Fatalf("Failed to initialize admin: %v", err)
		}
		return
	}

	cfg := config.LoadMasterConfig()
	tlsConfigured := cfg.TLSCertFile != "" || cfg.TLSKeyFile != ""

	// Dynamic Port Fallback (Try 9090 -> 9091 -> 9092 ...)
	startPort, _ := strconv.Atoi(cfg.Port)
	if startPort <= 0 {
		startPort = 9090
	}

	var listener net.Listener
	finalPort := startPort
	portCount := 50
	if os.Getenv("SPACE_LXD_FIXED_PORT") == "1" {
		portCount = 1
	}
	for p := startPort; p < startPort+portCount; p++ {
		l, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
		if err == nil {
			listener = l
			finalPort = p
			break
		}
	}

	if listener == nil {
		log.Fatalf("❌ Could not bind to any port starting from %d", startPort)
	}

	cfg.Port = fmt.Sprintf("%d", finalPort)
	if os.Getenv("MASTER_PUBLIC_URL") == "" {
		scheme := "http"
		if tlsConfigured {
			scheme = "https"
		}
		cfg.MasterPublic = fmt.Sprintf("%s://localhost:%d", scheme, finalPort)
	}

	log.Printf("🚀 Starting Space LXD Master | Listening on port %s", cfg.Port)

	database, err := db.InitDB(cfg.DBPath)
	if err != nil {
		log.Fatalf("❌ Failed to initialize database: %v", err)
	}
	_ = database.PruneOldData(90, 7)

	hub := ws.NewHub()

	srv := &Server{
		cfg: cfg,
		db:  database,
		hub: hub,
	}
	srv.upgrader = websocket.Upgrader{CheckOrigin: srv.checkWSOrigin}
	srv.authLimiter = auth.NewRateLimiter(10, time.Minute)
	srv.reportLimiter = auth.NewRateLimiter(120, time.Minute)

	// Register Local Master Node in DB
	srv.clusterClient = lxd.NewClient(cfg.LXDSocket)
	masterHost := srv.clusterClient.GetHostStats()
	srv.hostStats, srv.hostStatsAt = masterHost, time.Now()
	_ = database.UpsertNode(db.Node{
		ID:              "local-master",
		Name:            masterHost.Hostname,
		IP:              masterHost.IP,
		Status:          "online",
		OSName:          masterHost.OS,
		Kernel:          masterHost.Kernel,
		Uptime:          masterHost.Uptime,
		LoadAvg:         masterHost.LoadAvg,
		CPUCores:        masterHost.CPUCores,
		CPUUsagePct:     masterHost.CPUUsagePct,
		RAMTotalMB:      masterHost.RAMTotalMB,
		RAMUsedMB:       masterHost.RAMUsedMB,
		StorageTotalGB:  masterHost.StorageTotalGB,
		StorageUsedGB:   masterHost.StorageUsedGB,
		StorageUsagePct: masterHost.StorageUsagePct,
		SecretToken:     auth.GenerateRandomToken(32),
		IsMaster:        true,
	})

	// Start Dashboard Live Broadcast Loop
	go srv.startDashboardBroadcaster()

	// Start Database Maintenance (prune + backup) Loop
	go srv.startDBMaintenance()

	// HTTP Routes
	mux := http.NewServeMux()

	// Auth & API
	mux.HandleFunc("/api/auth/status", srv.handleAuthStatus)
	mux.HandleFunc("/api/auth/setup", srv.handleAuthSetup)
	mux.HandleFunc("/api/auth/login", srv.handleLogin)
	mux.HandleFunc("/api/auth/logout", srv.handleLogout)
	mux.HandleFunc("/api/csp-report", srv.handleCSPReport)
	mux.HandleFunc("/api/auth/change-password", srv.handleChangePassword)
	mux.HandleFunc("/api/nodes", srv.handleGetNodes)
	mux.HandleFunc("/api/nodes/join-token", srv.handleCreateJoinToken)
	mux.HandleFunc("/api/nodes/register", srv.handleAgentRegister)
	mux.HandleFunc("/api/nodes/endpoints", srv.handleGetEndpoints)
	mux.HandleFunc("/api/nodes/", srv.handleNodeAction)
	mux.HandleFunc("/api/compatibility", srv.handleGetCompatibility)
	mux.HandleFunc("/api/storage-pools", srv.handleGetStoragePools)
	mux.HandleFunc("/api/networks", srv.handleGetNetworks)
	mux.HandleFunc("/api/images", srv.handleImageCatalog)
	mux.HandleFunc("/api/logs", srv.handleGetAuditLogs)
	mux.HandleFunc("/api/ssh-keys", srv.handleSSHKeys)
	mux.HandleFunc("/api/settings", srv.handleSettings)
	mux.HandleFunc("/api/system/version", srv.handleSystemVersion)
	mux.HandleFunc("/api/system/update", srv.handleSystemUpdate)

	// WebSockets
	mux.HandleFunc("/ws/agent", srv.handleWSAgent)
	mux.HandleFunc("/ws/dashboard", srv.handleWSDashboard)
	mux.HandleFunc("/ws/terminal", srv.handleWSTerminal)
	mux.HandleFunc("/ws/node-terminal", srv.handleWSNodeTerminal)

	// Downloads & Scripts
	mux.HandleFunc("/join.sh", srv.handleServeJoinScript)
	mux.HandleFunc("/upgrade-agent.sh", srv.handleServeUpgradeAgentScript)
	mux.HandleFunc("/downloads/lxd-manager-agent", srv.handleDownloadAgent)
	mux.HandleFunc("/download/agent", srv.handleDownloadAgent)

	// Static Web Dashboard SPA
	repoDir := srv.getRepoPath()
	mux.Handle("/", dashboardFiles(filepath.Join(repoDir, "web", "dist")))

	log.Printf("🌐 Master Dashboard ready at: %s", cfg.MasterPublic)

	handler := srv.securityHeadersMiddleware(srv.corsMiddleware(srv.gzipMiddleware(auth.JWTMiddleware(srv.cfg.JWTSecret, srv.maxBodyMiddleware(mux), srv.tokenRevoked))))

	// Fiber (fasthttp) web framework; keep existing net/http handlers via adaptor.
	app := fiber.New(fiber.Config{ServerHeader: "space-lxd"})
	srv.configureFiberServer(app)

	app.All("/*", adaptor.HTTPHandler(handler))

	if tlsConfigured {
		cert, err := tls.LoadX509KeyPair(srv.cfg.TLSCertFile, srv.cfg.TLSKeyFile)
		if err != nil {
			log.Fatalf("Failed to load dashboard TLS certificate: %v", err)
		}
		log.Printf("🔒 TLS enabled")
		tlsListener := tls.NewListener(listener, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
		if err := app.Listener(tlsListener); err != nil {
			log.Fatalf("❌ HTTP Server stopped: %v", err)
		}
		return
	}
	log.Printf("⚠️  Serving plain HTTP. Put a TLS reverse proxy in front, or set TLS_CERT_FILE/TLS_KEY_FILE, in production.")
	if err := app.Listener(listener); err != nil {
		log.Fatalf("❌ HTTP Server stopped: %v", err)
	}
}

func initAdmin(dbPath string, output io.Writer) error {
	database, err := db.InitDB(dbPath)
	if err != nil {
		return err
	}
	defer database.Close()

	var count int
	if err := database.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	username := "admin"
	password := auth.GenerateRandomToken(24)
	if _, err := database.CreateInitialAdminUser(username, password); err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "Username: %s\nPassword: %s\n", username, password)
	return err
}

// configureFiberServer sets the fasthttp server limits that back the
// net/http handlers served through the adaptor.
func (s *Server) configureFiberServer(app *fiber.App) {
	app.Server().ReadTimeout = 30 * time.Second
	app.Server().WriteTimeout = 60 * time.Second
	app.Server().IdleTimeout = 120 * time.Second
	app.Server().MaxRequestBodySize = 4 << 20
	app.Server().ReadBufferSize = 16 * 1024
	app.Server().WriteBufferSize = 16 * 1024
	app.Server().DisableHeaderNamesNormalizing = false
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz            *gzip.Writer
	headerWritten bool
}

func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.headerWritten {
		return
	}
	w.headerWritten = true
	w.Header().Del("Content-Length")
	w.ResponseWriter.WriteHeader(code)
}

func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	if !w.headerWritten {
		w.WriteHeader(http.StatusOK)
	}
	return w.gz.Write(b)
}

func (w *gzipResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *gzipResponseWriter) Flush() {
	if w.gz != nil {
		_ = w.gz.Flush()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// gzipMiddleware compresses static & JSON responses. Streaming endpoints
// (launch stream, system update, WebSockets) are skipped to keep flush working.
func (s *Server) gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") ||
			strings.HasPrefix(r.URL.Path, "/ws/") ||
			strings.HasPrefix(r.URL.Path, "/api/system/update") ||
			r.URL.Query().Get("stream") == "true" {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		gz := gzip.NewWriter(w)
		defer gz.Close()
		next.ServeHTTP(&gzipResponseWriter{ResponseWriter: w, gz: gz}, r)
	})
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		w.Header().Add("Vary", "Origin")
		if origin != "" && s.originAllowed(origin, r) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) originAllowed(origin string, r *http.Request) bool {
	for _, o := range s.cfg.AllowedOrigins {
		if o == origin || o == "*" {
			return true
		}
	}
	// same-origin
	if origin == "http://"+r.Host || origin == "https://"+r.Host {
		return true
	}
	return false
}

func (s *Server) securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; require-trusted-types-for 'script'; trusted-types 'none'; report-uri /api/csp-report; report-to csp")
		h.Set("Reporting-Endpoints", `csp="/api/csp-report"`)
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cross-Origin-Opener-Policy", "same-origin")
		}
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		if r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// maxBodyMiddleware caps request body size for /api/* (websockets excluded).
func (s *Server) maxBodyMiddleware(next http.Handler) http.Handler {
	const maxBody = 4 << 20
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		}
		next.ServeHTTP(w, r)
	})
}

// tokenRevoked rejects tokens whose token_version is stale.
func (s *Server) tokenRevoked(c *auth.Claims) bool {
	if c == nil {
		return true
	}
	v, err := s.db.GetTokenVersion(c.UserID)
	return err != nil || v != c.TokenVersion
}

// ── HTTP API Handlers ───────────────────────────────────────────────

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	var user any
	if claims := auth.BrowserSession(r, s.cfg.JWTSecret, s.tokenRevoked); claims != nil {
		user = map[string]any{"id": claims.UserID, "username": claims.Username, "role": claims.Role}
	}
	hasAdmin := s.db.HasUsers()
	masterPub := s.db.GetSetting("master_public_url", s.cfg.MasterPublic)
	lang := s.db.GetSetting("language", "en")
	theme := s.db.GetSetting("theme", "system")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"setup_completed": hasAdmin,
		"user":            user,
		"master_public":   masterPub,
		"language":        lang,
		"theme":           theme,
	})
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Origin") != "" && !auth.SameOrigin(r) {
		http.Error(w, "Forbidden origin", http.StatusForbidden)
		return
	}
	// Only allow first-time setup. Never overwrite an existing admin.
	if s.db.HasUsers() {
		http.Error(w, "setup already completed", http.StatusForbidden)
		return
	}
	var req struct {
		Username     string `json:"username"`
		Password     string `json:"password"`
		MasterPublic string `json:"master_public"`
		Language     string `json:"language"`
		Theme        string `json:"theme"`
		Timezone     string `json:"timezone"`
		DefaultRAM   string `json:"default_ram_gb"`
		DefaultCPU   string `json:"default_cpu_cores"`
		DefaultDisk  string `json:"default_disk_gb"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Username == "" || req.Password == "" {
		http.Error(w, "Invalid username or password", http.StatusBadRequest)
		return
	}

	masterPublic := ""
	if req.MasterPublic != "" {
		if !validMasterURL(req.MasterPublic) {
			http.Error(w, "invalid master_public URL", http.StatusBadRequest)
			return
		}
		masterPublic = strings.TrimRight(req.MasterPublic, "/")
	}

	_, err := s.db.CreateInitialAdminUser(req.Username, req.Password)
	if err != nil {
		http.Error(w, "Failed to create admin user: "+err.Error(), http.StatusBadRequest)
		return
	}

	if masterPublic != "" {
		s.cfg.MasterPublic = masterPublic
	}

	// Persist optional initial configuration chosen during the setup wizard
	if req.Language != "" {
		_ = s.db.SetSetting("language", req.Language)
	}
	if req.Theme != "" {
		_ = s.db.SetSetting("theme", req.Theme)
	}
	if req.Timezone != "" {
		_ = s.db.SetSetting("global_timezone", req.Timezone)
	}
	if req.DefaultRAM != "" {
		_ = s.db.SetSetting("default_ram_gb", req.DefaultRAM)
	}
	if req.DefaultCPU != "" {
		_ = s.db.SetSetting("default_cpu_cores", req.DefaultCPU)
	}
	if req.DefaultDisk != "" {
		_ = s.db.SetSetting("default_disk_gb", req.DefaultDisk)
	}
	if masterPublic != "" {
		_ = s.db.SetSetting("master_public_url", masterPublic)
	}

	// No token returned; caller should POST /api/auth/login.
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func validMasterURL(u string) bool {
	if u == "" || strings.ContainsAny(u, "\r\n'\"\\ $;&|()<>") {
		return false
	}
	parsed, err := url.Parse(strings.TrimSpace(u))
	if err != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	if parsed.Host == "" {
		return false
	}
	// no userinfo tricks, no shell metachars in host
	if parsed.User != nil {
		return false
	}
	if strings.ContainsAny(parsed.Host, " \t\n\r'\"\\$&;|<>") {
		return false
	}
	return true
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Username    string `json:"username"`
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Username == "" || req.OldPassword == "" || req.NewPassword == "" {
		http.Error(w, "Invalid body", http.StatusBadRequest)
		return
	}

	// require an authenticated session and that you change your own password
	if claims, ok := auth.ClaimsFrom(r); !ok || claims.Username != req.Username {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := s.db.UpdateUserPassword(req.Username, req.OldPassword, req.NewPassword); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "message": "Password updated"})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Origin") != "" && !auth.SameOrigin(r) {
		http.Error(w, "Forbidden origin", http.StatusForbidden)
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if s.authLimiter != nil && !s.authLimiter.Allow(ip) {
		http.Error(w, "too many attempts, slow down", http.StatusTooManyRequests)
		return
	}

	user, err := s.db.AuthenticateUser(req.Username, req.Password)
	if err != nil {
		http.Error(w, "Invalid username or password", http.StatusUnauthorized)
		return
	}

	token, err := auth.GenerateToken(user.ID, user.Username, user.Role, s.cfg.JWTSecret, user.TokenVersion)
	if err != nil {
		http.Error(w, "Failed to generate token", http.StatusInternalServerError)
		return
	}

	setSessionCookie(w, r, token, int(auth.TokenTTL/time.Second))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"user": user})
}

func (s *Server) handleGetNodes(w http.ResponseWriter, r *http.Request) {
	snapshot := s.getClusterSnapshot()
	if snapshot == nil {
		http.Error(w, "Cluster snapshot unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(snapshot)
}

// getClusterSnapshot returns the cached cluster-wide node+instance snapshot,
// rebuilt at most once per clusterSnapshotTTL to avoid hammering LXD & exec.
func (s *Server) getClusterSnapshot() []NodeSnapshot {
	s.clusterMu.Lock()
	defer s.clusterMu.Unlock()
	if s.clusterSnap != nil && time.Since(s.clusterAt) < clusterSnapshotTTL {
		return s.clusterSnap
	}
	started := time.Now()
	next := s.buildClusterSnapshot()
	if next != nil {
		attachTelemetryBaseline(s.clusterSnap, next)
		s.clusterSnap, s.clusterAt = next, started
	}
	return next
}

// Keep the previous distinct sample so new dashboard viewers can calculate rates on arrival.
type instanceLocation struct{ nodeID, name string }

func attachTelemetryBaseline(previous, current []NodeSnapshot) {
	prior := make(map[instanceLocation]lxd.LXD)
	for _, node := range previous {
		for _, instance := range node.Instances {
			if instance.Telemetry != nil && strings.EqualFold(instance.Status, "running") {
				prior[instanceLocation{node.ID, instance.Name}] = instance
			}
		}
	}
	for _, node := range current {
		for i := range node.Instances {
			instance := &node.Instances[i]
			last := prior[instanceLocation{node.ID, instance.Name}]
			if instance.Telemetry == nil || last.Telemetry == nil || !strings.EqualFold(instance.Status, "running") ||
				instance.Telemetry.PID != last.Telemetry.PID {
				continue
			}
			switch {
			case instance.Telemetry.SampledAtMS > last.Telemetry.SampledAtMS:
				instance.PreviousTelemetry = last.Telemetry
			case instance.Telemetry.SampledAtMS == last.Telemetry.SampledAtMS:
				instance.PreviousTelemetry = last.PreviousTelemetry
			}
		}
	}
}

func (s *Server) buildClusterSnapshot() []NodeSnapshot {
	nodes, err := s.db.GetAllNodes()
	if err != nil {
		return nil
	}

	result := make([]NodeSnapshot, 0, len(nodes))
	for _, n := range nodes {
		insts := []lxd.LXD{}
		var netRx, netTx uint64
		var inventoryPending bool
		var agentRevision string
		if agent, ok := s.hub.GetAgent(n.ID); ok {
			// copy dynamic fields under lock (no data race)
			heartbeat, heartbeatReceived := agent.Snapshot()
			hb := heartbeat.HostStats
			agentRevision = heartbeat.AgentRevision
			inventoryPending = !heartbeatReceived
			n.Status = "online"
			n.CPUUsagePct = hb.CPUUsagePct
			n.RAMUsedMB = hb.RAMUsedMB
			n.RAMTotalMB = hb.RAMTotalMB
			n.CPUCores = hb.CPUCores
			n.StorageTotalGB = hb.StorageTotalGB
			n.StorageUsedGB = hb.StorageUsedGB
			n.StorageUsagePct = hb.StorageUsagePct
			n.OSName = hb.OS
			n.Kernel = hb.Kernel
			n.Uptime = hb.Uptime
			n.LoadAvg = hb.LoadAvg
			if hb.IP != "" {
				n.IP = hb.IP
			}
			netRx = hb.NetRxBytes
			netTx = hb.NetTxBytes
			insts = heartbeat.Instances
		} else if n.IsMaster {
			n.Status = "online"
			client := s.clusterClient
			if time.Since(s.hostStatsAt) >= 5*time.Second {
				s.hostStats = client.GetHostStats()
				s.hostStatsAt = time.Now()
			}
			stats := s.hostStats
			n.CPUUsagePct = stats.CPUUsagePct
			n.RAMUsedMB = stats.RAMUsedMB
			n.RAMTotalMB = stats.RAMTotalMB
			n.CPUCores = stats.CPUCores
			n.StorageTotalGB = stats.StorageTotalGB
			n.StorageUsedGB = stats.StorageUsedGB
			n.StorageUsagePct = stats.StorageUsagePct
			n.OSName = stats.OS
			n.Kernel = stats.Kernel
			n.Uptime = stats.Uptime
			n.LoadAvg = stats.LoadAvg
			if stats.IP != "" {
				n.IP = stats.IP
			}
			netRx = stats.NetRxBytes
			netTx = stats.NetTxBytes
			instances, err := client.ListInstances()
			if err == nil {
				insts = instances
			} else {
				insts = nil
			}
		} else if !n.IsMaster {
			n.Status = "offline"
		}
		result = append(result, NodeSnapshot{
			Node:             n,
			Instances:        insts,
			InventoryPending: inventoryPending,
			AgentRevision:    agentRevision,
			NetRxBytes:       netRx,
			NetTxBytes:       netTx,
		})
	}
	return result
}

func (s *Server) handleCreateJoinToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	masterHost := joinMasterOrigin(r, s.db.GetSetting("master_public_url", s.cfg.MasterPublic))
	if !validMasterURL(masterHost) {
		http.Error(w, "master_public_url is not a valid http(s) URL", http.StatusInternalServerError)
		return
	}

	tokenStr := auth.GenerateRandomToken(16)
	if err := s.db.CreateJoinToken(tokenStr, 60); err != nil {
		http.Error(w, "Failed to create join token", http.StatusInternalServerError)
		return
	}

	endpoints := []string{masterHost}
	for _, endpoint := range s.discoverMasterEndpoints() {
		if endpoint != masterHost {
			endpoints = append(endpoints, endpoint)
		}
	}
	eps := strings.Join(endpoints, ",")
	// shell-quote every interpolated value; the result is meant to run as root.
	joinCommand := fmt.Sprintf("curl -fsSL %s | sudo bash -s -- --master %s --endpoints %s --token %s",
		shellQuote(masterHost+"/join.sh"), shellQuote(masterHost), shellQuote(eps), shellQuote(tokenStr))

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"token":        tokenStr,
		"expires_in":   "60 minutes",
		"join_command": joinCommand,
		"endpoints":    eps,
	})
}

func joinMasterOrigin(r *http.Request, configured string) string {
	origin := r.Header.Get("Origin")
	if auth.SameOrigin(r) && validMasterURL(origin) {
		return origin
	}
	return strings.TrimRight(configured, "/")
}

// handleGetEndpoints returns the candidate master URLs workers can reach,
// used by join.sh to auto-probe the fastest reachable path (public IP, LAN, Tailscale, or domain).
func (s *Server) handleGetEndpoints(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"endpoints": s.discoverMasterEndpoints(),
	})
}

// discoverMasterEndpoints builds the prioritized list of URLs the master
// believes it is reachable at: configured public URL, Tailscale, then local IPs.
func (s *Server) discoverMasterEndpoints() []string {
	var eps []string
	seen := map[string]bool{}
	add := func(u string) {
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		eps = append(eps, u)
	}

	// 1. Configured public URL (domain / MagicDNS hostname), if any
	masterPub := s.db.GetSetting("master_public_url", s.cfg.MasterPublic)
	if masterPub == "" {
		masterPub = s.cfg.MasterPublic
	}
	add(masterPub)

	port := s.cfg.Port
	if port == "" {
		port = "9090"
	}

	// 2. Tailscale: MagicDNS hostname + 100.x.y.z IP (works behind NAT/CGNAT)
	tsIP, tsName := s.cachedTailscale()
	if tsIP != "" {
		add(fmt.Sprintf("http://%s:%s", tsIP, port))
	}
	if tsName != "" {
		add(fmt.Sprintf("http://%s:%s", tsName, port))
	}

	// 3. All local non-loopback IPv4 (public & private LAN)
	for _, ip := range getLocalIPs() {
		add(fmt.Sprintf("http://%s:%s", ip, port))
	}

	return eps
}

// cachedTailscale returns the node's Tailscale identity, probing at most once
// per tailscaleProbeTTL (including negative results, so hosts without
// Tailscale do not pay for a timeout on every endpoint discovery).
func (s *Server) cachedTailscale() (ip, name string) {
	s.tsMu.Lock()
	defer s.tsMu.Unlock()
	if time.Since(s.tsAt) < tailscaleProbeTTL {
		return s.tsIP, s.tsName
	}
	s.tsIP, s.tsName = detectTailscale()
	s.tsAt = time.Now()
	return s.tsIP, s.tsName
}

// detectTailscale returns the node's Tailscale IPv4 and MagicDNS hostname (if any).
func detectTailscale() (ip, name string) {
	ctxTS, cancelTS := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelTS()
	out, err := exec.CommandContext(ctxTS, "tailscale", "ip", "-4").Output()
	if err == nil {
		first := strings.TrimSpace(strings.Split(strings.TrimSpace(string(out)), "\n")[0])
		if first != "" {
			ip = first
		}
	}
	out2, err2 := exec.CommandContext(ctxTS, "tailscale", "status", "--json").Output()
	if err2 == nil {
		var st struct {
			MagicDNSSuffix string `json:"MagicDNSSuffix"`
			Self           struct {
				DNSName string `json:"DNSName"`
			} `json:"Self"`
		}
		if json.Unmarshal(out2, &st) == nil {
			if st.Self.DNSName != "" {
				name = strings.TrimSuffix(st.Self.DNSName, ".")
			} else if st.MagicDNSSuffix != "" {
				if h, err := os.Hostname(); err == nil {
					name = fmt.Sprintf("%s.%s", h, st.MagicDNSSuffix)
				}
			}
		}
	}
	return ip, name
}

// getLocalIPs enumerates all non-loopback IPv4 addresses on the host.
func getLocalIPs() []string {
	var ips []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return ips
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.To4() == nil {
				continue
			}
			ips = append(ips, ip.String())
		}
	}
	return ips
}

func (s *Server) handleAgentRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Token          string `json:"token"`
		NodeID         string `json:"node_id"`
		NodeName       string `json:"node_name"`
		CustomIPDomain string `json:"custom_ip_domain"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid body", http.StatusBadRequest)
		return
	}

	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" || nodeID == "local-master" {
		http.Error(w, "invalid node id", http.StatusBadRequest)
		return
	}
	if !s.db.ValidateAndConsumeJoinToken(req.Token, nodeID) {
		http.Error(w, "Invalid or expired join token", http.StatusForbidden)
		return
	}

	secretToken := auth.GenerateRandomToken(32)

	customDomain := strings.TrimSpace(req.CustomIPDomain)
	err := s.db.UpsertNode(db.Node{
		ID:             nodeID,
		Name:           req.NodeName,
		IP:             r.RemoteAddr,
		CustomIPDomain: customDomain,
		Status:         "offline",
		SecretToken:    secretToken,
		IsMaster:       false,
	})
	if err != nil {
		http.Error(w, "Failed to register node", http.StatusInternalServerError)
		return
	}

	log.Printf("✅ Node registered -> ID: %s | Name: %s", nodeID, req.NodeName)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":       "registered",
		"secret_token": secretToken,
		"node_id":      nodeID,
	})
}

func (s *Server) handleNodeAction(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 3 {
		http.Error(w, "Invalid endpoint", http.StatusBadRequest)
		return
	}
	nodeID := parts[2]

	req, err := parseNodeActionRequest(r)
	if err != nil {
		http.Error(w, "Invalid body", http.StatusBadRequest)
		return
	}

	nodeID = strings.TrimSpace(nodeID)
	// validate instance/snapshot names before passing to lxc (no arg injection)
	if req.Name != "" && !lxd.ValidInstanceName(req.Name) {
		http.Error(w, "invalid instance name", http.StatusBadRequest)
		return
	}
	if req.Image != "" && !lxd.ValidImage(req.Image) {
		http.Error(w, "invalid image", http.StatusBadRequest)
		return
	}
	if req.SnapName != "" && !lxd.ValidInstanceName(req.SnapName) {
		http.Error(w, "invalid snapshot name", http.StatusBadRequest)
		return
	}
	if req.Action == "launch" && !lxd.ValidInstanceName(req.Name) {
		http.Error(w, "invalid instance name", http.StatusBadRequest)
		return
	}
	if req.Action == "launch" {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	}

	log.Printf("🎮 Action '%s' requested for LXD '%s' on Node '%s'", req.Action, req.Name, nodeID)

	if s.handleNodeManagement(w, nodeID, req) {
		return
	}

	if nodeID == "local-master" {
		lxdClient := s.clusterClient
		var err error
		switch req.Action {
		case "start":
			err = lxdClient.StartInstance(req.Name)
			if err == nil {
				_ = s.db.LogAuditAction("START_LXD", req.Name, "Started LXD container on Master")
			}
		case "stop":
			err = lxdClient.StopInstance(req.Name)
			if err == nil {
				_ = s.db.LogAuditAction("STOP_LXD", req.Name, "Stopped LXD container on Master")
			}
		case "restart":
			err = lxdClient.RestartInstance(req.Name)
			if err == nil {
				_ = s.db.LogAuditAction("RESTART_LXD", req.Name, "Restarted LXD container on Master")
			}
		case "pause":
			err = lxdClient.PauseInstance(req.Name)
			if err == nil {
				_ = s.db.LogAuditAction("PAUSE_LXD", req.Name, "Paused LXD container on Master")
			}
		case "resume":
			err = lxdClient.ResumeInstance(req.Name)
			if err == nil {
				_ = s.db.LogAuditAction("RESUME_LXD", req.Name, "Resumed LXD container on Master")
			}
		case "delete":
			err = lxdClient.DeleteInstance(req.Name)
			if err == nil {
				_ = s.db.LogAuditAction("DELETE_LXD", req.Name, "Deleted LXD container on Master")
			}
		case "update_config":
			err = lxdClient.UpdateInstanceConfig(req.Name, req.RAMGB, req.CPUCores, req.Autostart)
			if err == nil {
				_ = s.db.LogAuditAction("UPDATE_CONFIG", req.Name, fmt.Sprintf("Updated RAM: %dGB, Cores: %d", req.RAMGB, req.CPUCores))
			}
		case "create_snapshot":
			err = lxdClient.CreateSnapshot(req.Name, req.SnapName)
			if err == nil {
				_ = s.db.LogAuditAction("CREATE_SNAPSHOT", req.Name, fmt.Sprintf("Created snapshot '%s'", req.SnapName))
			}
		case "restore_snapshot":
			err = lxdClient.RestoreSnapshot(req.Name, req.SnapName)
			if err == nil {
				_ = s.db.LogAuditAction("RESTORE_SNAPSHOT", req.Name, fmt.Sprintf("Restored snapshot '%s'", req.SnapName))
			}
		case "delete_snapshot":
			err = lxdClient.DeleteSnapshot(req.Name, req.SnapName)
			if err == nil {
				_ = s.db.LogAuditAction("DELETE_SNAPSHOT", req.Name, fmt.Sprintf("Deleted snapshot '%s'", req.SnapName))
			}
		case "update_snapshot_schedule":
			err = lxdClient.UpdateSnapshotSchedule(req.Name, req.SnapEnabled, req.SnapCron, req.RetentionDays)
			if err == nil {
				_ = s.db.LogAuditAction("UPDATE_SNAPSHOT_SCHEDULE", req.Name, fmt.Sprintf("Updated snapshot schedule: %s", req.SnapCron))
			}
		case "get_snapshots":
			snapData, snapErr := lxdClient.GetInstanceSnapshotsAndSchedule(req.Name)
			if snapErr != nil {
				http.Error(w, snapErr.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(snapData)
			return
		case "get_hardware":
			hw := bench.GetHardwareInfo()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(hw)
			return
		case "get_compatibility":
			compat := lxdClient.GetCompatibility()
			compat.NodeID = "local-master"
			compat.NodeName = s.nodeDisplayName("local-master")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(compat)
			return
		case "benchmark":
			result, err := bench.RunBenchmark()
			if err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(result)
			return
		case "launch":
			ramGB := req.RAMGB
			if ramGB == 0 {
				ramGB = 2
			}
			cpuCores := req.CPUCores
			if cpuCores == 0 {
				cpuCores = 2
			}
			img := req.Image
			if img == "" {
				img = "ubuntu:lts"
			}
			instType := req.Type
			if instType == "" {
				instType = "container"
			}

			if r.URL.Query().Get("stream") == "true" {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Header().Set("Cache-Control", "no-store")
				_ = http.NewResponseController(w).SetWriteDeadline(time.Time{}) // long stream
				flusher, ok := w.(http.Flusher)

				logFn := func(msg string) {
					fmt.Fprintf(w, "%s\n", msg)
					if ok {
						flusher.Flush()
					}
				}

				err = lxdClient.LaunchInstanceStream(lxd.LaunchOptions{
					Name:           req.Name,
					Image:          img,
					Type:           instType,
					RAMGB:          ramGB,
					CPUCores:       cpuCores,
					DiskGB:         req.DiskGB,
					Autostart:      req.Autostart,
					SSHKey:         req.SSHKey,
					TemplatePreset: req.TemplatePreset,
					StoragePool:    req.StoragePool,
					Network:        req.Network,
					Privileged:     req.Privileged,
					Nesting:        req.Nesting,
					CPUAllowance:   req.CPUAllowance,
					MemorySwap:     req.MemorySwap,
				}, logFn)
				if err != nil {
					logFn(fmt.Sprintf("❌ Error: %s", err.Error()))
					return
				}
				_ = s.db.LogAuditAction("LAUNCH_LXD", req.Name, fmt.Sprintf("Launched LXD %s '%s' on Master (Image: %s, RAM: %dGB)", instType, req.Name, img, ramGB))
				if req.TemplatePreset != "" && req.TemplatePreset != "none" {
					logFn(fmt.Sprintf("✅ SUCCESS: Instance '%s' dan template %s terverifikasi siap.", req.Name, req.TemplatePreset))
				} else {
					logFn(fmt.Sprintf("✅ SUCCESS: LXD container '%s' successfully created!", req.Name))
				}
				return
			}

			err = lxdClient.LaunchInstance(lxd.LaunchOptions{
				Name:           req.Name,
				Image:          img,
				Type:           instType,
				RAMGB:          ramGB,
				CPUCores:       cpuCores,
				DiskGB:         req.DiskGB,
				Autostart:      req.Autostart,
				SSHKey:         req.SSHKey,
				TemplatePreset: req.TemplatePreset,
				StoragePool:    req.StoragePool,
				Network:        req.Network,
				Privileged:     req.Privileged,
				Nesting:        req.Nesting,
				CPUAllowance:   req.CPUAllowance,
				MemorySwap:     req.MemorySwap,
			})
			if err == nil {
				_ = s.db.LogAuditAction("LAUNCH_LXD", req.Name, fmt.Sprintf("Launched LXD %s '%s' on Master (Image: %s)", instType, req.Name, img))
			}
		default:
			err = fmt.Errorf("unknown action '%s'", req.Action)
		}

		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		return
	}

	s.dispatchRemoteNodeAction(w, r, nodeID, req)
}

// nodeActionRequest is the JSON body accepted by POST /api/nodes/{id}/action.
type nodeActionRequest struct {
	Action         string `json:"action"` // start, stop, delete, launch, rename_node, update_node_domain, etc.
	Name           string `json:"name"`
	NewName        string `json:"new_name"`
	CustomIPDomain string `json:"custom_ip_domain"`
	Image          string `json:"image"`
	Type           string `json:"type"`
	RAMGB          int    `json:"ram_gb"`
	CPUCores       int    `json:"cpu_cores"`
	DiskGB         int    `json:"disk_gb"`
	Autostart      bool   `json:"autostart"`
	SSHKey         string `json:"ssh_key"`
	TemplatePreset string `json:"template_preset"`
	StoragePool    string `json:"storage_pool"`
	Network        string `json:"network"`
	Privileged     bool   `json:"privileged"`
	Nesting        bool   `json:"nesting"`
	CPUAllowance   string `json:"cpu_allowance"`
	MemorySwap     bool   `json:"memory_swap"`
	SnapName       string `json:"snap_name"`
	SnapEnabled    bool   `json:"snap_enabled"`
	SnapCron       string `json:"snap_cron"`
	RetentionDays  int    `json:"retention_days"`
	Confirm        string `json:"confirm"`
}

func parseNodeActionRequest(r *http.Request) (nodeActionRequest, error) {
	var req nodeActionRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	return req, err
}

// handleNodeManagement serves node-level actions (rename, IP/domain, delete).
// It reports whether it handled the request.
func (s *Server) handleNodeManagement(w http.ResponseWriter, nodeID string, req nodeActionRequest) bool {
	switch req.Action {
	case "rename_node":
		newName := strings.TrimSpace(req.NewName)
		if newName == "" {
			http.Error(w, "Nama baru tidak boleh kosong", http.StatusBadRequest)
			return true
		}
		if !validNodeName(newName) {
			http.Error(w, "invalid node name", http.StatusBadRequest)
			return true
		}
		if err := s.db.UpdateNodeName(nodeID, newName); err != nil {
			http.Error(w, "Gagal mengubah nama node: "+err.Error(), http.StatusInternalServerError)
			return true
		}
		_ = s.db.LogAuditAction("RENAME_NODE", nodeID, fmt.Sprintf("Renamed node to '%s'", newName))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "message": "Nama node berhasil diperbarui"})
		return true
	case "update_node_domain":
		customDomain := strings.TrimSpace(req.CustomIPDomain)
		if err := s.db.UpdateNodeIPDomain(nodeID, customDomain); err != nil {
			http.Error(w, "Gagal mengubah IP/Domain node: "+err.Error(), http.StatusInternalServerError)
			return true
		}
		_ = s.db.LogAuditAction("UPDATE_NODE_DOMAIN", nodeID, fmt.Sprintf("Set custom IP/Domain to '%s'", customDomain))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "message": "Domain/IP Custom node berhasil diperbarui"})
		return true
	case "delete_node":
		// Hard safety: never purge the master node.
		if nodeID == "local-master" {
			http.Error(w, "refusing to delete the local master node", http.StatusBadRequest)
			return true
		}
		// Require explicit server-side confirmation matching the node id.
		if strings.TrimSpace(req.Confirm) != nodeID {
			http.Error(w, "confirmation required: set confirm to the node id", http.StatusBadRequest)
			return true
		}
		log.Printf("🗑️ Request deleting Node '%s' and purging all its LXD containers...", nodeID)

		// 1. Purge all LXD containers on the node; stop on first error.
		purged := 0
		if agent, ok := s.hub.GetAgent(nodeID); ok {
			heartbeat, _ := agent.Snapshot()
			for _, inst := range heartbeat.Instances {
				if _, err := s.hub.SendRPC(nodeID, "delete", ws.RPCReqPayload{Name: inst.Name}, 15*time.Second); err != nil {
					http.Error(w, fmt.Sprintf("failed to delete instance '%s': %v", inst.Name, err), http.StatusInternalServerError)
					return true
				}
				purged++
			}
		}

		// 2. Remove Node entry from DB only after successful purge.
		if err := s.db.DeleteNode(nodeID); err != nil {
			http.Error(w, "Gagal menghapus node dari database: "+err.Error(), http.StatusInternalServerError)
			return true
		}
		_ = s.db.LogAuditAction("DELETE_NODE", nodeID, fmt.Sprintf("Deleted worker node and purged %d containers", purged))

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "message": "Node dan seluruh LXD container di dalamnya berhasil dihapus"})
		return true
	}
	return false
}

// dispatchRemoteNodeAction forwards an action to a worker node through its
// agent WebSocket. A launch can stream progress line-by-line to the browser.
func (s *Server) dispatchRemoteNodeAction(w http.ResponseWriter, r *http.Request, nodeID string, req nodeActionRequest) {
	payload := ws.RPCReqPayload{
		Name:           req.Name,
		Image:          req.Image,
		Type:           req.Type,
		RAMGB:          req.RAMGB,
		CPUCores:       req.CPUCores,
		DiskGB:         req.DiskGB,
		Autostart:      req.Autostart,
		SSHKey:         req.SSHKey,
		TemplatePreset: req.TemplatePreset,
		StoragePool:    req.StoragePool,
		Network:        req.Network,
		Privileged:     req.Privileged,
		Nesting:        req.Nesting,
		CPUAllowance:   req.CPUAllowance,
		MemorySwap:     req.MemorySwap,
		SnapName:       req.SnapName,
		SnapEnabled:    req.SnapEnabled,
		SnapCron:       req.SnapCron,
		RetentionDays:  req.RetentionDays,
	}
	rpcTimeout := 30 * time.Second
	if req.Action == "launch" {
		rpcTimeout = 16 * time.Minute
	}
	if req.Action == "benchmark" {
		rpcTimeout = 40 * time.Second
	}

	if req.Action == "launch" && r.URL.Query().Get("stream") == "true" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{}) // long stream
		flusher, ok := w.(http.Flusher)

		logFn := func(msg string) {
			fmt.Fprintf(w, "%s\n", msg)
			if ok {
				flusher.Flush()
			}
		}

		logFn(fmt.Sprintf("📡 Mengirim instruksi RPC Launch ke Worker Node '%s'...", nodeID))
		logFn(fmt.Sprintf("📦 Menyiapkan LXD %s '%s' (Image: %s, RAM: %dGB, Cores: %d)...", req.Type, req.Name, req.Image, req.RAMGB, req.CPUCores))
		if req.TemplatePreset != "" && req.TemplatePreset != "none" {
			logFn(fmt.Sprintf("⏳ Menunggu Cloud-Init menyelesaikan template %s dan memverifikasi layanannya...", req.TemplatePreset))
		}

		type launchResult struct {
			resp *ws.WSMessage
			err  error
		}
		result := make(chan launchResult, 1)
		go func() {
			resp, err := s.hub.SendRPC(nodeID, req.Action, payload, rpcTimeout)
			result <- launchResult{resp: resp, err: err}
		}()
		progress := time.NewTicker(30 * time.Second)
		defer progress.Stop()
		var resp *ws.WSMessage
		var err error
		waiting := true
		for waiting {
			select {
			case completed := <-result:
				resp, err = completed.resp, completed.err
				waiting = false
			case <-progress.C:
				if req.TemplatePreset != "" && req.TemplatePreset != "none" {
					logFn(fmt.Sprintf("⏳ Worker masih memasang dan memverifikasi template %s...", req.TemplatePreset))
				}
			}
		}
		if err != nil {
			logFn(fmt.Sprintf("❌ Error RPC Agent: %s", err.Error()))
			return
		}

		if resp.Error != "" {
			logFn(fmt.Sprintf("❌ Launch Error: %s", lxd.ExplainLaunchFailure(resp.Error)))
			return
		}

		if req.TemplatePreset != "" && req.TemplatePreset != "none" {
			logFn(fmt.Sprintf("✅ SUCCESS: Instance '%s' dan template %s terverifikasi siap di Worker Node.", req.Name, req.TemplatePreset))
		} else {
			logFn(fmt.Sprintf("✅ SUCCESS: LXD container '%s' successfully created on Worker Node!", req.Name))
		}
		_ = s.db.LogAuditAction("LAUNCH_LXD", req.Name, fmt.Sprintf("Launched LXD '%s' on Worker Node '%s'", req.Name, nodeID))
		return
	}

	resp, err := s.hub.SendRPC(nodeID, req.Action, payload, rpcTimeout)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Hardware info, compatibility & benchmark responses return their payload directly.
	if req.Action == "get_hardware" || req.Action == "get_compatibility" || req.Action == "benchmark" {
		if resp.Error != "" {
			if req.Action == "get_compatibility" && strings.Contains(resp.Error, "unknown action") {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(outdatedAgentCompatibilityReport(nodeID, s.nodeDisplayName(nodeID)))
				return
			}
			status := http.StatusBadGateway
			if resp.Error == bench.ErrBenchmarkRunning.Error() {
				status = http.StatusConflict
			}
			http.Error(w, resp.Error, status)
			return
		}
		if len(resp.Payload) > 0 {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(resp.Payload)
			return
		}
	}

	if req.Action == "launch" && resp.Error != "" {
		resp.Error = lxd.ExplainLaunchFailure(resp.Error)
	}

	if resp.Error == "" {
		_ = s.db.LogAuditAction(strings.ToUpper(req.Action)+"_LXD", req.Name, fmt.Sprintf("Executed '%s' on Worker Node '%s'", req.Action, nodeID))
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleGetStoragePools(w http.ResponseWriter, r *http.Request) {
	pools, _ := s.clusterClient.ListStoragePools()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(pools)
}

func (s *Server) handleGetNetworks(w http.ResponseWriter, r *http.Request) {
	nets, _ := s.clusterClient.ListNetworks()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(nets)
}

func (s *Server) nodeDisplayName(nodeID string) string {
	nodes, err := s.db.GetAllNodes()
	if err == nil {
		for _, n := range nodes {
			if n.ID == nodeID && n.Name != "" {
				return n.Name
			}
		}
	}
	if nodeID == "local-master" {
		return "Master Node"
	}
	return nodeID
}

func outdatedAgentCompatibilityReport(nodeID, nodeName string) lxd.CompatibilityReport {
	return lxd.CompatibilityReport{
		NodeID:        nodeID,
		NodeName:      nodeName,
		CheckedAt:     time.Now().UTC().Format(time.RFC3339),
		OverallStatus: "outdated_agent",
		Checks: []lxd.CompatibilityCheck{
			{
				ID:          "agent_version",
				Label:       "Worker Agent Version",
				Status:      "warn",
				Detail:      "The worker agent on this node is running an older version that does not support host compatibility checks yet.",
				Remediation: "Bootstrap automatic worker updates once: copy the matching amd64/arm64 agent binary and /opt/space-lxd/scripts/upgrade-agent.sh from Master, then run: sudo bash ./upgrade-agent.sh ./lxd-manager-agent.",
			},
		},
	}
}

func (s *Server) handleGetCompatibility(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.db.GetAllNodes()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	results := make([]lxd.CompatibilityReport, len(nodes))
	var wg sync.WaitGroup
	for i, n := range nodes {
		wg.Add(1)
		go func(idx int, node db.Node) {
			defer wg.Done()
			if node.ID == "local-master" || node.IsMaster {
				rep := s.clusterClient.GetCompatibility()
				rep.NodeID = node.ID
				rep.NodeName = node.Name
				results[idx] = rep
				return
			}
			if _, ok := s.hub.GetAgent(node.ID); ok {
				resp, err := s.hub.SendRPC(node.ID, "get_compatibility", ws.RPCReqPayload{}, 10*time.Second)
				if err == nil && strings.Contains(resp.Error, "unknown action") {
					results[idx] = outdatedAgentCompatibilityReport(node.ID, node.Name)
					return
				}
				if err == nil && resp.Error == "" && len(resp.Payload) > 0 {
					var rep lxd.CompatibilityReport
					if json.Unmarshal(resp.Payload, &rep) == nil {
						rep.NodeID = node.ID
						rep.NodeName = node.Name
						results[idx] = rep
						return
					}
				}
			}
			results[idx] = lxd.CompatibilityReport{
				NodeID:        node.ID,
				NodeName:      node.Name,
				CheckedAt:     time.Now().UTC().Format(time.RFC3339),
				OverallStatus: "offline",
				Checks: []lxd.CompatibilityCheck{
					{
						ID:          "agent_online",
						Label:       "Worker Agent Connection",
						Status:      "fail",
						Detail:      "Worker node is currently offline or unreachable.",
						Remediation: "Ensure lxd-manager-agent is running on the worker node and connected to Master.",
					},
				},
			}
		}(i, n)
	}
	wg.Wait()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(results)
}

func (s *Server) handleGetAuditLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := s.db.GetAuditLogs()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(logs)
}

func (s *Server) handleSSHKeys(w http.ResponseWriter, r *http.Request) {
	if r.Method == "DELETE" {
		idStr := r.URL.Query().Get("id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}
		if err := s.db.DeleteSSHKey(id); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		return
	}
	if r.Method == "PUT" {
		id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		var req struct {
			Name      string `json:"name"`
			PublicKey string `json:"public_key"`
		}
		if err != nil || id <= 0 || json.NewDecoder(r.Body).Decode(&req) != nil || req.Name == "" || req.PublicKey == "" {
			http.Error(w, "Invalid id, name or public key", http.StatusBadRequest)
			return
		}
		normalized, err := lxd.ParseSSHKey(req.PublicKey)
		if err != nil {
			http.Error(w, "invalid public key: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := s.db.UpdateSSHKey(id, req.Name, normalized); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		return
	}
	if r.Method == "POST" {
		var req struct {
			Name      string `json:"name"`
			PublicKey string `json:"public_key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" || req.PublicKey == "" {
			http.Error(w, "Invalid name or public key", http.StatusBadRequest)
			return
		}
		normalized, kerr := lxd.ParseSSHKey(req.PublicKey)
		if kerr != nil {
			http.Error(w, "invalid public key: "+kerr.Error(), http.StatusBadRequest)
			return
		}
		if err := s.db.AddSSHKey(req.Name, normalized); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		return
	}

	keys, err := s.db.GetSSHKeys()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(keys)
}

// ── WebSockets Handlers ─────────────────────────────────────────────

func (s *Server) handleWSAgent(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("WS Upgrade error: %v", err)
		return
	}
	_ = conn.SetWriteDeadline(time.Time{})

	var regMsg ws.WSMessage
	if err := conn.ReadJSON(&regMsg); err != nil {
		conn.Close()
		return
	}

	if regMsg.Type != ws.MsgRegister {
		conn.Close()
		return
	}

	var regPayload struct {
		SecretToken string `json:"secret_token"`
		NodeID      string `json:"node_id"`
		NodeName    string `json:"node_name"`
	}
	_ = json.Unmarshal(regMsg.Payload, &regPayload)

	nodeID := strings.TrimSpace(regPayload.NodeID)
	// Reject empty id, master impersonation, and unauthenticated/wrong-secret agents.
	if nodeID == "" || nodeID == "local-master" {
		conn.Close()
		return
	}
	secret, err := s.db.GetNodeSecret(nodeID)
	if err != nil || secret == "" || subtle.ConstantTimeCompare([]byte(secret), []byte(regPayload.SecretToken)) != 1 {
		log.Printf("Rejected agent registration for node %q", nodeID)
		conn.Close()
		return
	}

	agent := s.hub.RegisterAgentConn(nodeID, regPayload.NodeName, conn)
	_ = s.db.TouchNode(nodeID)
	defer func() {
		s.hub.UnregisterAgentConn(nodeID, conn)
		_ = s.db.SetNodeStatus(nodeID, "offline")
	}()

	// Server-side keepalive: agent expects ping/pong; ensure half-open conns die.
	conn.SetReadLimit(ws.WSReadLimit)
	_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		return nil
	})
	pingTicker := time.NewTicker(30 * time.Second)
	defer pingTicker.Stop()
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-pingTicker.C:
				_ = conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(10*time.Second))
			case <-done:
				return
			}
		}
	}()

	for {
		var msg ws.WSMessage
		if err := conn.ReadJSON(&msg); err != nil {
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		s.hub.HandleAgentMessage(agent, msg)
		if msg.Type == ws.MsgHeartbeat {
			s.maybeUpdateAgent(agent)
		}
	}
}

func (s *Server) maybeUpdateAgent(agent *ws.AgentConnection) {
	heartbeat, received := agent.Snapshot()
	if !received || heartbeat.AgentRevision == "" || heartbeat.AgentRevision == masterRevision || !validGitRevision(masterRevision) {
		return
	}
	if heartbeat.AgentArch != "amd64" && heartbeat.AgentArch != "arm64" {
		return
	}
	if !agent.RequestUpdate(masterRevision, time.Now()) {
		return
	}
	artifact, err := agentArtifactPath(s.getRepoPath(), heartbeat.AgentArch)
	if err != nil {
		log.Printf("Cannot update worker %s: %v", agent.NodeID, err)
		agent.UpdateFailed(masterRevision, time.Now())
		return
	}
	file, err := os.Open(artifact)
	if err != nil {
		log.Printf("Cannot open worker update artifact for %s: %v", agent.NodeID, err)
		agent.UpdateFailed(masterRevision, time.Now())
		return
	}
	hash := sha256.New()
	_, err = io.Copy(hash, file)
	_ = file.Close()
	if err != nil {
		log.Printf("Cannot checksum worker update artifact for %s: %v", agent.NodeID, err)
		agent.UpdateFailed(masterRevision, time.Now())
		return
	}
	payload, err := json.Marshal(ws.AgentUpdatePayload{Revision: masterRevision, SHA256: hex.EncodeToString(hash.Sum(nil)), Arch: heartbeat.AgentArch})
	if err == nil {
		err = s.hub.SendWSMessage(agent.NodeID, ws.WSMessage{Type: ws.MsgUpdateAgent, NodeID: agent.NodeID, Payload: payload})
	}
	if err != nil {
		log.Printf("Cannot request worker update for %s: %v", agent.NodeID, err)
		agent.UpdateFailed(masterRevision, time.Now())
	}
}

func (s *Server) handleWSDashboard(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer closeOnSessionExpiry(r, conn)()
	_ = conn.SetWriteDeadline(time.Time{}) // hijacked; not bound by http.Server.WriteTimeout
	conn.SetReadLimit(ws.WSReadLimit)
	// Push the cached snapshot before registering the connection: afterwards
	// the broadcaster may write to it from another goroutine, and a fresh
	// dashboard must not wait for the next 2s broadcast tick to show data.
	if snapshot := s.getClusterSnapshot(); snapshot != nil {
		if payload, err := json.Marshal(snapshot); err == nil {
			_ = conn.WriteMessage(websocket.TextMessage, payload)
		}
	}
	s.dashConns.Store(conn, true)
	defer func() {
		s.dashConns.Delete(conn)
		conn.Close()
	}()

	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			break
		}
	}
}

func (s *Server) startDashboardBroadcaster() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		if s.hasDashConnections() {
			snapshot := s.getClusterSnapshot()
			if snapshot == nil {
				continue
			}
			payload, err := json.Marshal(snapshot)
			if err != nil {
				continue
			}
			s.dashConns.Range(func(key, value interface{}) bool {
				c := key.(*websocket.Conn)
				_ = c.WriteMessage(websocket.TextMessage, payload)
				return true
			})
		}
	}
}

func (s *Server) hasDashConnections() bool {
	has := false
	s.dashConns.Range(func(key, value interface{}) bool {
		has = true
		return false
	})
	return has
}

func (s *Server) handleWSTerminal(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer closeOnSessionExpiry(r, conn)()
	_ = conn.SetWriteDeadline(time.Time{})
	defer conn.Close()
	conn.SetReadLimit(ws.WSReadLimit)
	size := ws.ParseTerminalSize(r.URL.Query().Get("cols"), r.URL.Query().Get("rows"))
	binaryOutput := r.URL.Query().Has("cols") && r.URL.Query().Has("rows")
	var sizePayload json.RawMessage
	if binaryOutput {
		sizePayload, _ = json.Marshal(size)
	}

	instName := r.URL.Query().Get("name")
	nodeID := r.URL.Query().Get("nodeId")

	if instName == "" {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("Error: LXD instance name required\r\n"))
		return
	}
	if !lxd.ValidInstanceName(instName) {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("Error: invalid LXD instance name\r\n"))
		return
	}

	lxcBin := lxd.FindLXCBin()
	var cmd *exec.Cmd

	// Check if target node is a remote worker node
	isWorker := false
	var workerIP string
	if nodeID != "" && nodeID != "local-master" {
		nodes, _ := s.db.GetAllNodes()
		for _, n := range nodes {
			if (n.ID == nodeID || n.Name == nodeID) && !n.IsMaster {
				isWorker = true
				nodeID = n.ID // Normalize to real Node ID
				workerIP = n.IP
				if strings.TrimSpace(n.CustomIPDomain) != "" {
					workerIP = strings.TrimSpace(n.CustomIPDomain)
				}
				break
			}
		}
	}

	if isWorker {
		sessionID := ws.NewSessionID("term_")

		s.hub.RegisterTermSession(sessionID, conn, nodeID)
		defer s.hub.UnregisterTermSession(sessionID)

		// 1. Send TERM_OPEN to Worker Agent over Agent WebSocket
		openMsg := ws.WSMessage{
			Type:    ws.MsgTermOpen,
			NodeID:  nodeID,
			ReqID:   sessionID,
			Action:  instName,
			Payload: sizePayload,
		}

		if err := s.hub.SendWSMessage(nodeID, openMsg); err != nil {
			// Fallback to SSH exec if Agent WS is unavailable
			cleanIP := workerIP
			if idx := strings.Index(cleanIP, ":"); idx != -1 {
				cleanIP = cleanIP[:idx]
			}
			// no SSH host injection: no userinfo, no whitespace/metachars, no leading dash
			if cleanIP == "" || strings.HasPrefix(cleanIP, "-") || strings.ContainsAny(cleanIP, "@ \t\n\r'\"\\$&;|<>`/") {
				_ = conn.WriteMessage(websocket.TextMessage, []byte("\x1b[31mInvalid worker IP; cannot SSH.\x1b[0m\r\n"))
				return
			}

			sshOpts := []string{
				"-o", "StrictHostKeyChecking=accept-new",
				"-o", "UserKnownHostsFile=" + filepath.Join(os.TempDir(), "space-lxd-known_hosts"),
				"-o", "ConnectTimeout=10",
				"-t",
				fmt.Sprintf("space-lxd@%s", cleanIP),
				"lxc", "exec", instName, "--", "/bin/sh", "-c", "if [ -x /bin/bash ]; then exec /bin/bash; elif [ -x /usr/bin/bash ]; then exec /usr/bin/bash; elif [ -x /bin/ash ]; then exec /bin/ash; else exec /bin/sh; fi",
			}
			// instance name validated; no shell injection into the remote command.
			ctxSSH, cancelSSH := context.WithCancel(context.Background())
			defer cancelSSH()
			cmd = exec.CommandContext(ctxSSH, "ssh", sshOpts...)
			cmd.Env = append(os.Environ(), "TERM=xterm-256color")

			ptmx, ptyErr := startTerminal(cmd, size)
			if ptyErr != nil {
				_ = conn.WriteMessage(websocket.TextMessage, []byte(fmt.Sprintf("\r\nFailed to start terminal: %v\r\n", ptyErr)))
				return
			}
			bridgeTerminal(conn, ptmx, cmd, binaryOutput)
			return
		}

		// Read browser input -> send TERM_DATA to Agent WS
		defer func() {
			closeMsg := ws.WSMessage{
				Type:   ws.MsgTermClose,
				NodeID: nodeID,
				ReqID:  sessionID,
			}
			_ = s.hub.SendWSMessage(nodeID, closeMsg)
		}()

		s.relayTerminalInput(conn, nodeID, sessionID)
		return
	}

	// Target LXD is on local master node -> Execute universal shell launcher (supports Alpine, Ubuntu, Debian, CentOS, Arch)
	shellScript := "if [ -x /bin/bash ]; then exec /bin/bash; elif [ -x /usr/bin/bash ]; then exec /usr/bin/bash; elif [ -x /bin/ash ]; then exec /bin/ash; else exec /bin/sh; fi"
	ctxTerm, cancelTerm := context.WithCancel(context.Background())
	defer cancelTerm()
	cmd = exec.CommandContext(ctxTerm, lxcBin, "exec", instName, "--", "/bin/sh", "-c", shellScript)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")

	ptmx, err := startTerminal(cmd, size)
	if err != nil {
		// Fallback to simple sh if needed
		cmd = exec.CommandContext(ctxTerm, lxcBin, "exec", instName, "--", "sh")
		cmd.Env = append(os.Environ(), "TERM=xterm-256color")
		ptmx, err = startTerminal(cmd, size)
	}

	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(fmt.Sprintf("\r\nFailed to start terminal: %v\r\n", err)))
		return
	}

	bridgeTerminal(conn, ptmx, cmd, binaryOutput)
}

// handleWSNodeTerminal opens a PTY shell on the host node.
// For worker nodes: tunnels direct host bash PTY shell over Agent WebSocket.
// For master node: spawns a local bash shell on Master host.
func (s *Server) handleWSNodeTerminal(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer closeOnSessionExpiry(r, conn)()
	_ = conn.SetWriteDeadline(time.Time{})
	defer conn.Close()
	conn.SetReadLimit(ws.WSReadLimit)
	size := ws.ParseTerminalSize(r.URL.Query().Get("cols"), r.URL.Query().Get("rows"))
	binaryOutput := r.URL.Query().Has("cols") && r.URL.Query().Has("rows")
	var sizePayload json.RawMessage
	if binaryOutput {
		sizePayload, _ = json.Marshal(size)
	}

	nodeID := r.URL.Query().Get("nodeId")

	// Resolve the worker ID before relaying the shell.
	nodes, _ := s.db.GetAllNodes()
	isMasterNode := true
	for _, n := range nodes {
		if (n.ID == nodeID || n.Name == nodeID) && !n.IsMaster {
			isMasterNode = false
			nodeID = n.ID // Normalize ID
			break
		}
	}

	if !isMasterNode {
		sessionID := ws.NewSessionID("host_term_")

		s.hub.RegisterTermSession(sessionID, conn, nodeID)
		defer s.hub.UnregisterTermSession(sessionID)

		openMsg := ws.WSMessage{
			Type:    ws.MsgHostTermOpen,
			Payload: sizePayload,
			NodeID:  nodeID,
			ReqID:   sessionID,
		}

		if err := s.hub.SendWSMessage(nodeID, openMsg); err != nil {
			_ = conn.WriteMessage(websocket.TextMessage, []byte(fmt.Sprintf("\r\n\x1b[31m❌ Worker Node Agent WS disconnect: %v\x1b[0m\r\n", err)))
			return
		}

		defer func() {
			closeMsg := ws.WSMessage{
				Type:   ws.MsgTermClose,
				NodeID: nodeID,
				ReqID:  sessionID,
			}
			_ = s.hub.SendWSMessage(nodeID, closeMsg)
		}()

		s.relayTerminalInput(conn, nodeID, sessionID)
		return
	}

	// Spawn local bash on the master host
	ctxHost, cancelHost := context.WithCancel(context.Background())
	defer cancelHost()
	cmd := exec.CommandContext(ctxHost, "bash")
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	ptmx, err := startTerminal(cmd, size)
	if err != nil {
		cmd = exec.CommandContext(ctxHost, "sh")
		cmd.Env = append(os.Environ(), "TERM=xterm-256color")
		ptmx, err = startTerminal(cmd, size)
	}
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(fmt.Sprintf("\r\nFailed to start host terminal: %v\r\n", err)))
		return
	}
	bridgeTerminal(conn, ptmx, cmd, binaryOutput)
}

func (s *Server) handleServeJoinScript(w http.ResponseWriter, r *http.Request) {
	joinPath := filepath.Join(".", "scripts", "join.sh")
	content, err := os.ReadFile(joinPath)
	if err != nil {
		http.Error(w, "join.sh not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write(content)
}

func (s *Server) handleServeUpgradeAgentScript(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	content, err := os.ReadFile(filepath.Join(s.getRepoPath(), "scripts", "upgrade-agent.sh"))
	if err != nil {
		http.Error(w, "upgrade-agent.sh not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(content)
}

func (s *Server) handleDownloadAgent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	arch := r.URL.Query().Get("arch")
	if arch == "" {
		arch = runtime.GOARCH
	}
	agentBin, err := agentArtifactPath(s.getRepoPath(), arch)
	if err != nil {
		http.Error(w, "Agent binary not ready: "+err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=lxd-manager-agent")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, agentBin)
}

func validGitRevision(revision string) bool {
	if len(revision) != 40 {
		return false
	}
	_, err := hex.DecodeString(revision)
	return err == nil
}

func agentArtifactPath(repoPath, arch string) (string, error) {
	if arch != "amd64" && arch != "arm64" {
		return "", fmt.Errorf("unsupported worker architecture %q", arch)
	}
	paths := []string{filepath.Join(repoPath, "bin", "lxd-manager-agent-linux-"+arch)}
	if arch == runtime.GOARCH {
		paths = append(paths, filepath.Join(repoPath, "bin", "lxd-manager-agent"), filepath.Join(repoPath, "lxd-manager-agent"), filepath.Join(".", "bin", "lxd-manager-agent"))
	}
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return path, nil
		}
	}
	return "", fmt.Errorf("no built agent binary for linux/%s", arch)
}

func (s *Server) startDBMaintenance() {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for range ticker.C {
		s.runDBMaintenance()
	}
}

func (s *Server) runDBMaintenance() {
	if err := s.db.PruneOldData(90, 7); err != nil {
		log.Printf("⚠️ DB prune failed: %v", err)
	}
	if err := s.dbBackup(); err != nil {
		log.Printf("⚠️ DB backup failed: %v", err)
	}
}

func (s *Server) dbBackup() error {
	dir := s.cfg.DBBackupDir
	if dir == "" {
		dir = "backups"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := fmt.Sprintf("lxd-manager-%s.db", time.Now().Format("20060102-150405"))
	path := filepath.Join(dir, name)
	if err := s.db.Backup(path); err != nil {
		return err
	}
	log.Printf("💾 Database backup written: %s", path)

	// Keep only the 7 most recent backups
	matches, _ := filepath.Glob(filepath.Join(dir, "lxd-manager-*.db"))
	if len(matches) > 7 {
		sort.Strings(matches)
		for _, old := range matches[:len(matches)-7] {
			_ = os.Remove(old)
		}
	}
	return nil
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		settings := s.db.GetAllSettings()
		if _, exists := settings["master_public_url"]; !exists {
			settings["master_public_url"] = s.cfg.MasterPublic
		}
		if _, exists := settings["global_timezone"]; !exists {
			settings["global_timezone"] = lxd.GetSystemTimezone()
		}
		if _, exists := settings["default_ram_gb"]; !exists {
			settings["default_ram_gb"] = "2"
		}
		if _, exists := settings["default_cpu_cores"]; !exists {
			settings["default_cpu_cores"] = "2"
		}
		if _, exists := settings["default_disk_gb"]; !exists {
			settings["default_disk_gb"] = "20"
		}
		if _, exists := settings["language"]; !exists {
			settings["language"] = "en"
		}
		if _, exists := settings["theme"]; !exists {
			settings["theme"] = "system"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(settings)
		return
	}

	if r.Method == "POST" {
		var req map[string]string
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid body", http.StatusBadRequest)
			return
		}
		for k, v := range req {
			if !allowedSettingKey(k) {
				http.Error(w, "unknown setting key: "+k, http.StatusBadRequest)
				return
			}
			if k == "master_public_url" && v != "" {
				if !validMasterURL(v) {
					http.Error(w, "invalid master_public_url", http.StatusBadRequest)
					return
				}
				v = strings.TrimRight(v, "/")
				s.cfg.MasterPublic = v
			}
			_ = s.db.SetSetting(k, v)
		}
		_ = s.db.LogAuditAction("UPDATE_SETTINGS", "global", "Updated global cluster settings")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		return
	}

	http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
}

func (s *Server) getRepoPath() string {
	if path, err := os.Getwd(); err == nil && fileExists(filepath.Join(path, "scripts", "build.sh")) {
		return path
	}
	if fileExists("/opt/space-lxd/scripts/build.sh") {
		return "/opt/space-lxd"
	}
	path, _ := os.Getwd()
	return path
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (s *Server) handleSystemVersion(w http.ResponseWriter, r *http.Request) {
	s.versionMu.Lock()
	defer s.versionMu.Unlock()

	repoPath := s.getRepoPath()
	// Cache GitHub API checks across dashboard tabs.
	if s.versionInfo == nil || time.Since(s.versionAt) >= 60*time.Second {
		info, err := updater.CheckForUpdates(repoPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.versionInfo = info
		s.versionAt = time.Now()
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		*updater.VersionInfo
		DashboardUpdateEnabled bool `json:"dashboard_update_enabled"`
	}{
		VersionInfo:            s.versionInfo,
		DashboardUpdateEnabled: !fileExists(filepath.Join(repoPath, ".space-lxd-managed")) || managedDashboardUpdatesEnabled(),
	})
}

func (s *Server) handleSystemUpdate(w http.ResponseWriter, r *http.Request) {
	repoPath := s.getRepoPath()
	if fileExists(filepath.Join(repoPath, ".space-lxd-managed")) {
		s.handleManagedSystemUpdate(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{}) // long stream

	flusher, flusherOk := w.(http.Flusher)

	logFn := func(msg string) {
		_, _ = fmt.Fprintln(w, msg)
		if flusherOk {
			flusher.Flush()
		}
	}

	err := updater.ApplyUpdate(repoPath, logFn)
	if err != nil {
		logFn("❌ Update error: " + err.Error())
	} else {
		s.versionMu.Lock()
		s.versionInfo = nil
		s.versionAt = time.Time{}
		s.versionMu.Unlock()

		logFn("SPACE_LXD_UPDATE_COMPLETE")
	}
}

func (s *Server) checkWSOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return r.URL.Path == "/ws/agent" // agents are non-browser clients and don't send Origin
	}
	return s.originAllowed(origin, r)
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func allowedSettingKey(k string) bool {
	switch k {
	case "language", "theme", "master_public_url", "global_timezone",
		"default_ram_gb", "default_cpu_cores", "default_disk_gb":
		return true
	}
	return false
}

func validNodeName(s string) bool {
	if s == "" || len(s) > 64 || strings.HasPrefix(s, "-") || strings.Contains(s, "..") {
		return false
	}
	// no shell/path injection, no whitespace, no userinfo tricks
	return !strings.ContainsAny(s, ` /\:$;|&<>`+"'"+"\t\n\r"+"\""+"\x60")
}
