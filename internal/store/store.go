// Package store persists managed Windows servers (with AES-256-GCM encrypted
// passwords), selected monitored services per server, and audit logs in SQLite.
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/robertocjunior/sentinel/internal/crypto"
	_ "modernc.org/sqlite"
)

// Server represents a configured Windows Server reachable over WinRM.
type Server struct {
	ID          int64
	Name        string
	Host        string
	Port        int
	UseHTTPS    bool
	InsecureTLS bool
	Username    string // e.g. DOMAIN\svc_sentinel
	Password    string // decrypted in memory only; stored encrypted at rest
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// DisplayLabel returns the user-friendly label for the server.
func (s Server) DisplayLabel() string {
	if strings.TrimSpace(s.Name) != "" {
		return s.Name
	}
	return s.Host
}

// MonitoredService represents a specific Windows service chosen to appear
// on the main control dashboard for a given server.
type MonitoredService struct {
	ID          int64
	ServerID    int64
	ServiceName string
	DisplayName string
}

// Store wraps SQLite persistence with transparent credential encryption.
type Store struct {
	db  *sql.DB
	box *crypto.Box
}

// Open opens (or creates) the SQLite database with strict file permissions.
func Open(dbPath string, box *crypto.Box) (*Store, error) {
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	s := &Store{db: db, box: box}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	_ = os.Chmod(dbPath, 0o600)
	return s, nil
}

// Close closes the underlying database.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS servers (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL DEFAULT '',
		host TEXT NOT NULL,
		port INTEGER NOT NULL DEFAULT 5985,
		use_https INTEGER NOT NULL DEFAULT 0,
		insecure_tls INTEGER NOT NULL DEFAULT 1,
		username TEXT NOT NULL,
		password_enc TEXT NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS monitored_services (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		server_id INTEGER NOT NULL,
		service_name TEXT NOT NULL,
		display_name TEXT NOT NULL DEFAULT '',
		UNIQUE(server_id, service_name)
	);

	CREATE TABLE IF NOT EXISTS audit_log (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		server_id INTEGER NOT NULL,
		ssh_user TEXT NOT NULL DEFAULT '',
		service_name TEXT NOT NULL,
		action TEXT NOT NULL,
		ok INTEGER NOT NULL DEFAULT 1,
		detail TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	);
	`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}
	if err := s.migrateAuth(); err != nil {
		return err
	}
	if err := s.migrateDeps(); err != nil {
		return err
	}
	return s.migrateRuleSets()
}

// ListServers returns all configured servers with decrypted credentials in memory.
func (s *Store) ListServers() ([]Server, error) {
	rows, err := s.db.Query(`
		SELECT id, name, host, port, use_https, insecure_tls, username, password_enc, created_at, updated_at
		FROM servers ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Server
	for rows.Next() {
		var srv Server
		var useHTTPS, insecure int
		var passEnc, createdRaw, updatedRaw string
		if err := rows.Scan(
			&srv.ID, &srv.Name, &srv.Host, &srv.Port,
			&useHTTPS, &insecure, &srv.Username, &passEnc,
			&createdRaw, &updatedRaw,
		); err != nil {
			return nil, err
		}
		pass, err := s.box.Decrypt(passEnc)
		if err != nil {
			return nil, fmt.Errorf("failed to decrypt credentials for server %q: %w", srv.Host, err)
		}
		srv.UseHTTPS = useHTTPS != 0
		srv.InsecureTLS = insecure != 0
		srv.Password = pass
		srv.CreatedAt, _ = time.Parse(time.RFC3339, createdRaw)
		srv.UpdatedAt, _ = time.Parse(time.RFC3339, updatedRaw)
		out = append(out, srv)
	}
	return out, rows.Err()
}

// SaveServer inserts a new server (ID == 0) or updates an existing one (ID > 0).
// When updating with an empty Password, the existing encrypted password is kept.
func (s *Store) SaveServer(srv Server) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	useHTTPS := 0
	if srv.UseHTTPS {
		useHTTPS = 1
	}
	insecure := 0
	if srv.InsecureTLS {
		insecure = 1
	}

	if srv.ID == 0 {
		passEnc, err := s.box.Encrypt(srv.Password)
		if err != nil {
			return 0, err
		}
		res, err := s.db.Exec(`
			INSERT INTO servers (name, host, port, use_https, insecure_tls, username, password_enc, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, srv.Name, srv.Host, srv.Port, useHTTPS, insecure, srv.Username, passEnc, now, now)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}

	if srv.Password != "" {
		passEnc, err := s.box.Encrypt(srv.Password)
		if err != nil {
			return 0, err
		}
		_, err = s.db.Exec(`
			UPDATE servers
			SET name = ?, host = ?, port = ?, use_https = ?, insecure_tls = ?, username = ?, password_enc = ?, updated_at = ?
			WHERE id = ?
		`, srv.Name, srv.Host, srv.Port, useHTTPS, insecure, srv.Username, passEnc, now, srv.ID)
		return srv.ID, err
	}

	_, err := s.db.Exec(`
		UPDATE servers
		SET name = ?, host = ?, port = ?, use_https = ?, insecure_tls = ?, username = ?, updated_at = ?
		WHERE id = ?
	`, srv.Name, srv.Host, srv.Port, useHTTPS, insecure, srv.Username, now, srv.ID)
	return srv.ID, err
}

// DeleteServer removes a server configuration and its monitored services by ID.
func (s *Store) DeleteServer(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM monitored_services WHERE server_id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.Exec(`DELETE FROM servers WHERE id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.cleanupOrphanDeps()
	s.cleanupOrphanRuleSets()
	return nil
}

// ListMonitored returns the selected services for a specific server.
func (s *Store) ListMonitored(serverID int64) ([]MonitoredService, error) {
	rows, err := s.db.Query(`
		SELECT id, server_id, service_name, display_name
		FROM monitored_services
		WHERE server_id = ?
		ORDER BY LOWER(service_name) ASC
	`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []MonitoredService
	for rows.Next() {
		var m MonitoredService
		if err := rows.Scan(&m.ID, &m.ServerID, &m.ServiceName, &m.DisplayName); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ListAllMonitored returns all selected services across all configured servers.
func (s *Store) ListAllMonitored() ([]MonitoredService, error) {
	rows, err := s.db.Query(`
		SELECT id, server_id, service_name, display_name
		FROM monitored_services
		ORDER BY server_id ASC, LOWER(service_name) ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []MonitoredService
	for rows.Next() {
		var m MonitoredService
		if err := rows.Scan(&m.ID, &m.ServerID, &m.ServiceName, &m.DisplayName); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SetMonitored atomically replaces the monitored services list for a server.
func (s *Store) SetMonitored(serverID int64, services []MonitoredService) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM monitored_services WHERE server_id = ?`, serverID); err != nil {
		_ = tx.Rollback()
		return err
	}
	stmt, err := tx.Prepare(`INSERT OR REPLACE INTO monitored_services (server_id, service_name, display_name) VALUES (?, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	for _, svc := range services {
		if _, err := stmt.Exec(serverID, svc.ServiceName, svc.DisplayName); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.cleanupOrphanDeps()
	s.cleanupOrphanRuleSets()
	return nil
}

// LogAction records a service control action in the audit log.
func (s *Store) LogAction(serverID int64, sshUser, serviceName, action string, ok bool, detail string) {
	okInt := 0
	if ok {
		okInt = 1
	}
	_, _ = s.db.Exec(`
		INSERT INTO audit_log (server_id, ssh_user, service_name, action, ok, detail, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, serverID, sshUser, serviceName, action, okInt, detail, time.Now().UTC().Format(time.RFC3339))
}
