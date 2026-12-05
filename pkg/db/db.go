package db

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

// MinPasswordLength is the minimum admin password length.
const MinPasswordLength = 8

type Node struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	IP              string    `json:"ip"`
	CustomIPDomain  string    `json:"custom_ip_domain"`
	Status          string    `json:"status"` // "online", "offline", "syncing"
	OSName          string    `json:"os_name"`
	Kernel          string    `json:"kernel"`
	Uptime          string    `json:"uptime"`
	LoadAvg         string    `json:"load_avg"`
	CPUCores        int       `json:"cpu_cores"`
	CPUUsagePct     float64   `json:"cpu_usage_pct"`
	RAMTotalMB      int64     `json:"ram_total_mb"`
	RAMUsedMB       int64     `json:"ram_used_mb"`
	StorageTotalGB  float64   `json:"storage_total_gb"`
	StorageUsedGB   float64   `json:"storage_used_gb"`
	StorageUsagePct float64   `json:"storage_usage_pct"`
	SecretToken     string    `json:"-"`
	IsMaster        bool      `json:"is_master"`
	LastSeen        time.Time `json:"last_seen"`
	CreatedAt       time.Time `json:"created_at"`
}

type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	Role         string    `json:"role"`
	CreatedAt    time.Time `json:"created_at"`
	TokenVersion int64     `json:"-"`
}

type JoinToken struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Used      bool      `json:"used"`
	NodeID    string    `json:"node_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type AuditLog struct {
	ID        int64     `json:"id"`
	Action    string    `json:"action"`
	Target    string    `json:"target"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"created_at"`
}

type SSHKey struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	PublicKey string    `json:"public_key"`
	CreatedAt time.Time `json:"created_at"`
}

type DB struct {
	*sql.DB
}

func InitDB(dbPath string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite database: %w", err)
	}

	// Robustness: single serialized connection (single-process master) avoids
	// "database is locked" write contention entirely, and busy_timeout backs up
	// any rare transient contention from other tooling.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	_, _ = sqlDB.Exec("PRAGMA journal_mode=WAL;")
	_, _ = sqlDB.Exec("PRAGMA foreign_keys=ON;")
	_, _ = sqlDB.Exec("PRAGMA busy_timeout=10000;")

	database := &DB{sqlDB}

	if err := database.createTables(); err != nil {
		return nil, err
	}

	database.migrateColumns()

	if err := database.createIndexes(); err != nil {
		return nil, err
	}

	return database, nil
}

func (db *DB) createIndexes() error {
	indexes := []string{
		"CREATE INDEX IF NOT EXISTS idx_audit_action ON audit_logs(action)",
		"CREATE INDEX IF NOT EXISTS idx_join_used ON join_tokens(used)",
	}
	for _, q := range indexes {
		if _, err := db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) createTables() error {
	schema := `
	CREATE TABLE IF NOT EXISTS users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT UNIQUE NOT NULL,
		password_hash TEXT NOT NULL,
		role TEXT NOT NULL DEFAULT 'admin',
		token_version INTEGER NOT NULL DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS nodes (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		ip TEXT DEFAULT '',
		custom_ip_domain TEXT DEFAULT '',
		status TEXT DEFAULT 'offline',
		os_name TEXT DEFAULT '',
		kernel TEXT DEFAULT '',
		uptime TEXT DEFAULT '',
		load_avg TEXT DEFAULT '',
		cpu_cores INTEGER DEFAULT 0,
		cpu_usage_pct REAL DEFAULT 0.0,
		ram_total_mb INTEGER DEFAULT 0,
		ram_used_mb INTEGER DEFAULT 0,
		storage_total_gb REAL DEFAULT 0.0,
		storage_used_gb REAL DEFAULT 0.0,
		storage_usage_pct REAL DEFAULT 0.0,
		secret_token TEXT NOT NULL,
		is_master BOOLEAN DEFAULT 0,
		last_seen DATETIME DEFAULT CURRENT_TIMESTAMP,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS join_tokens (
		token TEXT PRIMARY KEY,
		expires_at DATETIME NOT NULL,
		used BOOLEAN DEFAULT 0,
		node_id TEXT DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS audit_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		action TEXT NOT NULL,
		target TEXT NOT NULL,
		detail TEXT DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS ssh_keys (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT UNIQUE NOT NULL,
		public_key TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);
	`
	_, err := db.Exec(schema)
	return err
}

func (db *DB) migrateColumns() {
	columns := []string{
		"ALTER TABLE nodes ADD COLUMN os_name TEXT DEFAULT ''",
		"ALTER TABLE nodes ADD COLUMN kernel TEXT DEFAULT ''",
		"ALTER TABLE nodes ADD COLUMN uptime TEXT DEFAULT ''",
		"ALTER TABLE nodes ADD COLUMN load_avg TEXT DEFAULT ''",
		"ALTER TABLE nodes ADD COLUMN storage_total_gb REAL DEFAULT 0.0",
		"ALTER TABLE nodes ADD COLUMN storage_used_gb REAL DEFAULT 0.0",
		"ALTER TABLE nodes ADD COLUMN storage_usage_pct REAL DEFAULT 0.0",
	}
	for _, query := range columns {
		_, _ = db.Exec(query)
	}
	// users table evolution
	_, _ = db.Exec("ALTER TABLE users ADD COLUMN token_version INTEGER NOT NULL DEFAULT 0")
}

func (db *DB) HasUsers() bool {
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count)
	return err == nil && count > 0
}

func (db *DB) CreateAdminUser(username, password string) (*User, error) {
	return db.createAdminUser(username, password, false)
}

func (db *DB) CreateInitialAdminUser(username, password string) (*User, error) {
	return db.createAdminUser(username, password, true)
}

func (db *DB) createAdminUser(username, password string, initial bool) (*User, error) {
	if len(password) < MinPasswordLength {
		return nil, fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}
	if len(password) > 72 {
		return nil, fmt.Errorf("password must be at most 72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	query := "INSERT INTO users (username, password_hash, role) VALUES (?, ?, 'admin')"
	if initial {
		query = `INSERT INTO users (username, password_hash, role)
			SELECT ?, ?, 'admin' WHERE NOT EXISTS (SELECT 1 FROM users)`
	}
	res, err := db.Exec(query, username, string(hash))
	if err != nil {
		return nil, err
	}
	if initial {
		count, err := res.RowsAffected()
		if err != nil {
			return nil, err
		}
		if count == 0 {
			return nil, fmt.Errorf("setup already completed")
		}
	}
	id, _ := res.LastInsertId()
	_ = db.LogAuditAction("USER_SETUP", username, "Initial admin user created")
	return &User{
		ID:        id,
		Username:  username,
		Role:      "admin",
		CreatedAt: time.Now(),
	}, nil
}

func (db *DB) UpdateUserPassword(username, oldPassword, newPassword string) error {
	if len(newPassword) < MinPasswordLength {
		return fmt.Errorf("new password must be at least %d characters", MinPasswordLength)
	}
	if len(newPassword) > 72 {
		return fmt.Errorf("new password must be at most 72 bytes")
	}
	var passwordHash string
	err := db.QueryRow("SELECT password_hash FROM users WHERE username = ?", username).Scan(&passwordHash)
	if err != nil {
		return fmt.Errorf("user not found")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(oldPassword)); err != nil {
		return fmt.Errorf("old password is incorrect")
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	// Bump token_version to revoke previously issued JWTs.
	_, err = db.Exec("UPDATE users SET password_hash = ?, token_version = token_version + 1 WHERE username = ?", string(newHash), username)
	if err == nil {
		_ = db.LogAuditAction("PASSWORD_CHANGE", username, "User changed password")
	}
	return err
}

func (db *DB) LogAuditAction(action, target, detail string) error {
	_, err := db.Exec("INSERT INTO audit_logs (action, target, detail) VALUES (?, ?, ?)", action, target, detail)
	return err
}

func (db *DB) GetAuditLogs() ([]AuditLog, error) {
	logs := []AuditLog{}
	rows, err := db.Query("SELECT id, action, target, detail, created_at FROM audit_logs ORDER BY id DESC LIMIT 100")
	if err != nil {
		return logs, nil
	}
	defer rows.Close()

	for rows.Next() {
		var l AuditLog
		if err := rows.Scan(&l.ID, &l.Action, &l.Target, &l.Detail, &l.CreatedAt); err != nil {
			return logs, nil
		}
		logs = append(logs, l)
	}
	return logs, nil
}

func (db *DB) AddSSHKey(name, pubKey string) error {
	_, err := db.Exec("INSERT INTO ssh_keys (name, public_key) VALUES (?, ?)", name, pubKey)
	if err == nil {
		_ = db.LogAuditAction("ADD_SSH_KEY", name, "Added SSH Public Key")
	}
	return err
}

func (db *DB) UpdateSSHKey(id int64, name, pubKey string) error {
	_, err := db.Exec("UPDATE ssh_keys SET name = ?, public_key = ? WHERE id = ?", name, pubKey, id)
	if err == nil {
		_ = db.LogAuditAction("UPDATE_SSH_KEY", name, "Updated SSH Public Key")
	}
	return err
}

func (db *DB) GetSSHKeys() ([]SSHKey, error) {
	keys := []SSHKey{}
	rows, err := db.Query("SELECT id, name, public_key, created_at FROM ssh_keys ORDER BY id DESC")
	if err != nil {
		return keys, nil
	}
	defer rows.Close()

	for rows.Next() {
		var k SSHKey
		if err := rows.Scan(&k.ID, &k.Name, &k.PublicKey, &k.CreatedAt); err != nil {
			return keys, nil
		}
		keys = append(keys, k)
	}
	return keys, nil
}

func (db *DB) DeleteSSHKey(id int64) error {
	_, err := db.Exec("DELETE FROM ssh_keys WHERE id = ?", id)
	return err
}

func (db *DB) DeleteNode(nodeID string) error {
	_, err := db.Exec("DELETE FROM nodes WHERE id = ?", nodeID)
	return err
}

func (db *DB) UpdateNodeName(nodeID string, newName string) error {
	_, err := db.Exec("UPDATE nodes SET name = ? WHERE id = ?", newName, nodeID)
	return err
}

func (db *DB) UpdateNodeIPDomain(nodeID string, customIPDomain string) error {
	_, err := db.Exec("UPDATE nodes SET custom_ip_domain = ? WHERE id = ?", customIPDomain, nodeID)
	return err
}

func (db *DB) UpsertNode(node Node) error {
	query := `
	INSERT INTO nodes (id, name, ip, custom_ip_domain, status, os_name, kernel, uptime, load_avg, cpu_cores, cpu_usage_pct, ram_total_mb, ram_used_mb, storage_total_gb, storage_used_gb, storage_usage_pct, secret_token, is_master, last_seen, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
	ON CONFLICT(id) DO UPDATE SET
		name=CASE
			WHEN nodes.id = 'local-master' AND nodes.name = excluded.name || ' (Master)' THEN excluded.name
			WHEN nodes.name != '' AND nodes.name != nodes.id THEN nodes.name
			ELSE excluded.name
		END,
		ip=excluded.ip,
		custom_ip_domain=CASE WHEN nodes.custom_ip_domain != '' THEN nodes.custom_ip_domain ELSE excluded.custom_ip_domain END,
		status=excluded.status,
		os_name=excluded.os_name,
		kernel=excluded.kernel,
		uptime=excluded.uptime,
		load_avg=excluded.load_avg,
		cpu_cores=excluded.cpu_cores,
		cpu_usage_pct=excluded.cpu_usage_pct,
		ram_total_mb=excluded.ram_total_mb,
		ram_used_mb=excluded.ram_used_mb,
		storage_total_gb=excluded.storage_total_gb,
		storage_used_gb=excluded.storage_used_gb,
		storage_usage_pct=excluded.storage_usage_pct,
		secret_token=excluded.secret_token,
		last_seen=CURRENT_TIMESTAMP;
	`
	_, err := db.Exec(query, node.ID, node.Name, node.IP, node.CustomIPDomain, node.Status, node.OSName, node.Kernel, node.Uptime, node.LoadAvg, node.CPUCores, node.CPUUsagePct, node.RAMTotalMB, node.RAMUsedMB, node.StorageTotalGB, node.StorageUsedGB, node.StorageUsagePct, node.SecretToken, node.IsMaster)
	return err
}

func (db *DB) GetAllNodes() ([]Node, error) {
	rows, err := db.Query("SELECT id, name, ip, custom_ip_domain, status, os_name, kernel, uptime, load_avg, cpu_cores, cpu_usage_pct, ram_total_mb, ram_used_mb, storage_total_gb, storage_used_gb, storage_usage_pct, is_master, last_seen, created_at FROM nodes ORDER BY is_master DESC, name ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var nodes []Node
	for rows.Next() {
		var n Node
		if err := rows.Scan(&n.ID, &n.Name, &n.IP, &n.CustomIPDomain, &n.Status, &n.OSName, &n.Kernel, &n.Uptime, &n.LoadAvg, &n.CPUCores, &n.CPUUsagePct, &n.RAMTotalMB, &n.RAMUsedMB, &n.StorageTotalGB, &n.StorageUsedGB, &n.StorageUsagePct, &n.IsMaster, &n.LastSeen, &n.CreatedAt); err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	return nodes, nil
}

func (db *DB) CreateJoinToken(token string, durationMinutes int) error {
	expiresAt := time.Now().Add(time.Duration(durationMinutes) * time.Minute)
	_, err := db.Exec("INSERT INTO join_tokens (token, expires_at) VALUES (?, ?)", token, expiresAt)
	return err
}

func (db *DB) ValidateAndConsumeJoinToken(token string, nodeID string) bool {
	// Atomically claim the token: single UPDATE with used=0 + not-expired guard.
	// RowsAffected==1 means exactly one caller consumed it.
	res, err := db.Exec("UPDATE join_tokens SET used = 1, node_id = ? WHERE token = ? AND used = 0 AND expires_at > ?", nodeID, token, time.Now())
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return false
	}
	_ = db.LogAuditAction("NODE_JOIN", nodeID, "Worker Node joined cluster")
	return true
}

func (db *DB) AuthenticateUser(username, password string) (*User, error) {
	var u User
	var passwordHash string
	var tokenVersion int64
	err := db.QueryRow("SELECT id, username, password_hash, role, created_at, token_version FROM users WHERE username = ?", username).Scan(&u.ID, &u.Username, &passwordHash, &u.Role, &u.CreatedAt, &tokenVersion)
	if err != nil {
		return nil, fmt.Errorf("invalid credentials")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)); err != nil {
		return nil, fmt.Errorf("invalid credentials")
	}

	u.TokenVersion = tokenVersion
	return &u, nil
}

func (db *DB) GetSetting(key, defaultValue string) string {
	var val string
	err := db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&val)
	if err != nil || val == "" {
		return defaultValue
	}
	return val
}

func (db *DB) SetSetting(key, value string) error {
	_, err := db.Exec("INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = ?", key, value, value)
	return err
}

func (db *DB) GetAllSettings() map[string]string {
	res := make(map[string]string)
	rows, err := db.Query("SELECT key, value FROM settings")
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err == nil {
				res[k] = v
			}
		}
	}
	return res
}

// PruneOldData removes expired/old rows so the database never grows unbounded.
func (db *DB) PruneOldData(auditRetentionDays int, tokenRetentionDays int) error {
	if auditRetentionDays <= 0 {
		auditRetentionDays = 90
	}
	if tokenRetentionDays <= 0 {
		tokenRetentionDays = 7
	}

	_, err := db.Exec("DELETE FROM audit_logs WHERE created_at < datetime('now', ?)", fmt.Sprintf("-%d days", auditRetentionDays))
	if err != nil {
		return err
	}
	// Join tokens are single-use: drop consumed ones and anything past retention.
	_, err = db.Exec("DELETE FROM join_tokens WHERE created_at < datetime('now', ?) OR used = 1", fmt.Sprintf("-%d days", tokenRetentionDays))
	return err
}

// Backup writes a consistent snapshot of the database using VACUUM INTO.
// SQLite does not allow bind parameters for the target path, so it is escaped.
func (db *DB) Backup(path string) error {
	if path == "" {
		return fmt.Errorf("backup path is empty")
	}
	escaped := strings.ReplaceAll(path, "'", "''")
	_, err := db.Exec(fmt.Sprintf("VACUUM INTO '%s'", escaped))
	return err
}

// GetTokenVersion returns the current token_version for revocation checks.
func (db *DB) GetTokenVersion(userID int64) (int64, error) {
	var v int64
	err := db.QueryRow("SELECT token_version FROM users WHERE id = ?", userID).Scan(&v)
	return v, err
}

// GetNode returns a single node by id.
func (db *DB) GetNode(id string) (Node, error) {
	var n Node
	err := db.QueryRow("SELECT id, name, ip, custom_ip_domain, status, os_name, kernel, uptime, load_avg, cpu_cores, cpu_usage_pct, ram_total_mb, ram_used_mb, storage_total_gb, storage_used_gb, storage_usage_pct, is_master, last_seen, created_at FROM nodes WHERE id = ?", id).
		Scan(&n.ID, &n.Name, &n.IP, &n.CustomIPDomain, &n.Status, &n.OSName, &n.Kernel, &n.Uptime, &n.LoadAvg, &n.CPUCores, &n.CPUUsagePct, &n.RAMTotalMB, &n.RAMUsedMB, &n.StorageTotalGB, &n.StorageUsedGB, &n.StorageUsagePct, &n.IsMaster, &n.LastSeen, &n.CreatedAt)
	return n, err
}

// GetNodeSecret returns the per-node secret token.
func (db *DB) GetNodeSecret(id string) (string, error) {
	var s string
	err := db.QueryRow("SELECT secret_token FROM nodes WHERE id = ?", id).Scan(&s)
	return s, err
}

func (db *DB) SetNodeStatus(id, status string) error {
	_, err := db.Exec("UPDATE nodes SET status = ? WHERE id = ?", status, id)
	return err
}

func (db *DB) TouchNode(id string) error {
	_, err := db.Exec("UPDATE nodes SET status = 'online', last_seen = CURRENT_TIMESTAMP WHERE id = ?", id)
	return err
}
