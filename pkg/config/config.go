package config

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"os"
	"path/filepath"
	"strings"

	"lxd-manager-dashboard/pkg/auth"
	"lxd-manager-dashboard/pkg/lxd"
)

type MasterConfig struct {
	Port           string
	DBPath         string
	DBBackupDir    string
	JWTSecret      string
	LXDSocket      string
	MasterPublic   string // e.g. http://master-ip:9090 or https://domain.com
	TLSCertFile    string
	TLSKeyFile     string
	AllowedOrigins []string // CORS; empty => same-origin only
}

type AgentConfig struct {
	MasterURL   string
	NodeID      string
	NodeName    string
	AgentSecret string
	LXDSocket   string
}

func LoadMasterConfig() MasterConfig {
	port := os.Getenv("PORT")
	if port == "" {
		port = "9090"
	}
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "lxd-manager.db"
	}
	dbBackupDir := os.Getenv("DB_BACKUP_DIR")
	if dbBackupDir == "" {
		dbBackupDir = "backups"
	}
	jwtSecret := resolveJWTSecret(os.Getenv("JWT_SECRET"), dbPath)
	lxdSocket := os.Getenv("LXD_SOCKET")
	if lxdSocket == "" {
		lxdSocket = lxd.DetectLXDSocket()
	}
	masterPublic := os.Getenv("MASTER_PUBLIC_URL")
	if masterPublic == "" {
		masterPublic = "http://localhost:" + port
	}

	var origins []string
	if raw := os.Getenv("ALLOWED_ORIGINS"); raw != "" {
		for _, o := range strings.Split(raw, ",") {
			if o = strings.TrimSpace(o); o != "" {
				origins = append(origins, o)
			}
		}
	}

	return MasterConfig{
		Port:           port,
		DBPath:         dbPath,
		DBBackupDir:    dbBackupDir,
		JWTSecret:      jwtSecret,
		LXDSocket:      lxdSocket,
		MasterPublic:   masterPublic,
		TLSCertFile:    os.Getenv("TLS_CERT_FILE"),
		TLSKeyFile:     os.Getenv("TLS_KEY_FILE"),
		AllowedOrigins: origins,
	}
}

// resolveJWTSecret returns a strong secret. Order: env JWT_SECRET (must be >=
// MinSecretLength) > persisted random file next to the DB > generate + persist.
// No hardcoded default.
func resolveJWTSecret(env, dbPath string) string {
	if env != "" {
		if len(env) < auth.MinSecretLength {
			log.Fatalf("JWT_SECRET is too short: need at least %d bytes", auth.MinSecretLength)
		}
		return env
	}

	secretPath := filepath.Join(filepath.Dir(dbPath), ".jwt_secret")
	if data, err := os.ReadFile(secretPath); err == nil {
		s := strings.TrimSpace(string(data))
		if len(s) >= auth.MinSecretLength {
			return s
		}
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		log.Fatalf("crypto/rand unavailable: %v", err)
	}
	secret := hex.EncodeToString(buf) // 64 chars
	if err := os.MkdirAll(filepath.Dir(secretPath), 0o700); err == nil {
		_ = os.WriteFile(secretPath, []byte(secret), 0o600)
	}
	log.Printf("Generated a random JWT secret at %s (set JWT_SECRET to override)", secretPath)
	return secret
}

func LoadAgentConfig() AgentConfig {
	masterURL := os.Getenv("MASTER_URL")
	if masterURL == "" {
		masterURL = "http://localhost:9090"
	}
	nodeID := os.Getenv("NODE_ID")
	if nodeID == "" {
		nodeID = "local-node"
	}
	nodeName := os.Getenv("NODE_NAME")
	if nodeName == "" {
		nodeName = "Master Node (Local)"
	}
	// No hardcoded default secret; must match the per-node token issued at registration.
	secret := os.Getenv("AGENT_SECRET")
	lxdSocket := os.Getenv("LXD_SOCKET")
	if lxdSocket == "" {
		lxdSocket = lxd.DetectLXDSocket()
	}

	return AgentConfig{
		MasterURL:   masterURL,
		NodeID:      nodeID,
		NodeName:    nodeName,
		AgentSecret: secret,
		LXDSocket:   lxdSocket,
	}
}
