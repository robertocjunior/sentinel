package store

import (
	"errors"
	"fmt"
	"strings"
)

// Dependency rule types.
const (
	RuleRequiresRunning    = "requires_running"
	RuleRequiresStopped    = "requires_stopped"
	RuleBlockStopIfRunning = "block_stop_if_running"
)

// AllRuleTypes lists every valid dependency rule type in display order.
var AllRuleTypes = []string{
	RuleRequiresRunning,
	RuleRequiresStopped,
	RuleBlockStopIfRunning,
}

// IsValidRuleType reports whether r is a supported dependency rule.
func IsValidRuleType(r string) bool {
	for _, known := range AllRuleTypes {
		if known == r {
			return true
		}
	}
	return false
}

// DependencyRecord represents a persisted dependency rule between two monitored
// services (on the same server or across different servers).
type DependencyRecord struct {
	ID                int64
	SourceMonitoredID int64
	SourceServerID    int64
	SourceServerLabel string
	SourceServiceName string
	TargetMonitoredID int64
	TargetServerID    int64
	TargetServerLabel string
	TargetServiceName string
	RuleType          string
}

func (s *Store) migrateDeps() error {
	schema := `
	CREATE TABLE IF NOT EXISTS service_dependencies (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		source_monitored_id INTEGER NOT NULL,
		target_monitored_id INTEGER NOT NULL,
		rule_type TEXT NOT NULL,
		UNIQUE(source_monitored_id, target_monitored_id, rule_type)
	);
	`
	_, err := s.db.Exec(schema)
	return err
}

func (s *Store) cleanupOrphanDeps() {
	_, _ = s.db.Exec(`
		DELETE FROM service_dependencies
		WHERE source_monitored_id NOT IN (SELECT id FROM monitored_services)
		   OR target_monitored_id NOT IN (SELECT id FROM monitored_services)
	`)
}

// ListDependencies returns all configured dependency rules joined with server/service names.
func (s *Store) ListDependencies() ([]DependencyRecord, error) {
	rows, err := s.db.Query(`
		SELECT
			d.id,
			d.source_monitored_id, ms.server_id, COALESCE(NULLIF(TRIM(ss.name), ''), ss.host), ms.service_name,
			d.target_monitored_id, mt.server_id, COALESCE(NULLIF(TRIM(st.name), ''), st.host), mt.service_name,
			d.rule_type
		FROM service_dependencies d
		JOIN monitored_services ms ON ms.id = d.source_monitored_id
		JOIN servers ss ON ss.id = ms.server_id
		JOIN monitored_services mt ON mt.id = d.target_monitored_id
		JOIN servers st ON st.id = mt.server_id
		ORDER BY d.id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []DependencyRecord
	for rows.Next() {
		var r DependencyRecord
		if err := rows.Scan(
			&r.ID,
			&r.SourceMonitoredID, &r.SourceServerID, &r.SourceServerLabel, &r.SourceServiceName,
			&r.TargetMonitoredID, &r.TargetServerID, &r.TargetServerLabel, &r.TargetServiceName,
			&r.RuleType,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AddDependency persists a new dependency rule between two monitored services.
func (s *Store) AddDependency(sourceMonitoredID, targetMonitoredID int64, ruleType string) (int64, error) {
	if sourceMonitoredID == targetMonitoredID {
		return 0, errors.New("a service cannot depend on itself")
	}
	if !IsValidRuleType(ruleType) {
		return 0, fmt.Errorf("invalid dependency rule: %q", ruleType)
	}
	res, err := s.db.Exec(
		`INSERT INTO service_dependencies (source_monitored_id, target_monitored_id, rule_type) VALUES (?, ?, ?)`,
		sourceMonitoredID, targetMonitoredID, ruleType,
	)
	if err != nil {
		return 0, fmt.Errorf("add dependency: %w", err)
	}
	return res.LastInsertId()
}

// DeleteDependency deletes a dependency rule by ID.
func (s *Store) DeleteDependency(id int64) error {
	_, err := s.db.Exec(`DELETE FROM service_dependencies WHERE id = ?`, id)
	return err
}

// FindMonitoredID returns the monitored_services ID for (serverID, serviceName).
func (s *Store) FindMonitoredID(serverID int64, serviceName string) (int64, error) {
	var id int64
	err := s.db.QueryRow(
		`SELECT id FROM monitored_services WHERE server_id = ? AND LOWER(service_name) = ?`,
		serverID, strings.ToLower(serviceName),
	).Scan(&id)
	return id, err
}

// GetServerByID loads a single server with decrypted credentials.
func (s *Store) GetServerByID(id int64) (Server, error) {
	srvs, err := s.ListServers()
	if err != nil {
		return Server{}, err
	}
	for _, srv := range srvs {
		if srv.ID == id {
			return srv, nil
		}
	}
	return Server{}, fmt.Errorf("server %d not found", id)
}
