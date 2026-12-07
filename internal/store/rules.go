package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
)

// Block condition operators.
const (
	CondRunning    = "running"
	CondStopped    = "stopped"
	CondNotRunning = "not_running"
)

// AllConditions lists all supported condition states in toggle order.
var AllConditions = []string{
	CondRunning,
	CondStopped,
	CondNotRunning,
}

// NextCondition cycles through supported condition states when clicked.
func NextCondition(cur string) string {
	for i, c := range AllConditions {
		if c == cur {
			return AllConditions[(i+1)%len(AllConditions)]
		}
	}
	return CondRunning
}

// RuleCondition is a single leaf check inside an AND block.
type RuleCondition struct {
	TargetMonitoredID int64  `json:"target_monitored_id"`
	Condition         string `json:"condition"` // "running", "stopped", "not_running"
}

// RuleBlock is an AND-group of conditions (all conditions must pass).
// Multiple RuleBlocks for the same (monitored_id, trigger_action) are combined with OR.
type RuleBlock struct {
	Conditions []RuleCondition `json:"conditions"`
}

func (s *Store) migrateRuleSets() error {
	schema := `
	CREATE TABLE IF NOT EXISTS service_rule_sets (
		monitored_id INTEGER NOT NULL,
		trigger_action TEXT NOT NULL,
		blocks_json TEXT NOT NULL,
		PRIMARY KEY (monitored_id, trigger_action)
	);
	`
	_, err := s.db.Exec(schema)
	return err
}

func (s *Store) cleanupOrphanRuleSets() {
	_, _ = s.db.Exec(`
		DELETE FROM service_rule_sets
		WHERE monitored_id NOT IN (SELECT id FROM monitored_services)
	`)
}

// GetRuleBlocks loads the OR-list of AND-blocks for a monitored service and trigger action.
func (s *Store) GetRuleBlocks(monitoredID int64, triggerAction string) ([]RuleBlock, error) {
	var raw string
	err := s.db.QueryRow(
		`SELECT blocks_json FROM service_rule_sets WHERE monitored_id = ? AND trigger_action = ?`,
		monitoredID, triggerAction,
	).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var blocks []RuleBlock
	if err := json.Unmarshal([]byte(raw), &blocks); err != nil {
		return nil, fmt.Errorf("parse rule blocks: %w", err)
	}
	return blocks, nil
}

// SaveRuleBlocks saves (or deletes if empty) the OR-list of AND-blocks for a monitored service.
func (s *Store) SaveRuleBlocks(monitoredID int64, triggerAction string, blocks []RuleBlock) error {
	// Strip empty blocks.
	clean := make([]RuleBlock, 0, len(blocks))
	for _, b := range blocks {
		if len(b.Conditions) > 0 {
			clean = append(clean, b)
		}
	}
	if len(clean) == 0 {
		_, err := s.db.Exec(
			`DELETE FROM service_rule_sets WHERE monitored_id = ? AND trigger_action = ?`,
			monitoredID, triggerAction,
		)
		return err
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
		INSERT INTO service_rule_sets (monitored_id, trigger_action, blocks_json)
		VALUES (?, ?, ?)
		ON CONFLICT(monitored_id, trigger_action) DO UPDATE SET blocks_json = excluded.blocks_json
	`, monitoredID, triggerAction, string(raw))
	return err
}

// MonitoredTargetInfo resolves server and service info for a monitored_services ID.
type MonitoredTargetInfo struct {
	MonitoredID int64
	ServerID    int64
	ServerLabel string
	ServiceName string
}

// GetMonitoredInfoMap returns a map of monitored_id -> MonitoredTargetInfo.
func (s *Store) GetMonitoredInfoMap() (map[int64]MonitoredTargetInfo, error) {
	rows, err := s.db.Query(`
		SELECT m.id, m.server_id, COALESCE(NULLIF(TRIM(srv.name), ''), srv.host), m.service_name
		FROM monitored_services m
		JOIN servers srv ON srv.id = m.server_id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[int64]MonitoredTargetInfo{}
	for rows.Next() {
		var info MonitoredTargetInfo
		if err := rows.Scan(&info.MonitoredID, &info.ServerID, &info.ServerLabel, &info.ServiceName); err != nil {
			return nil, err
		}
		out[info.MonitoredID] = info
	}
	return out, rows.Err()
}
