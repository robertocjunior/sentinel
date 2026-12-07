package store

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robertocjunior/sentinel/internal/auth"
	"golang.org/x/crypto/bcrypt"
)

// UserRecord represents a stored sentinel user and its group memberships.
type UserRecord struct {
	ID         int64
	Username   string
	IsAdmin    bool
	Active     bool
	GroupIDs   []int64
	GroupNames []string
	CreatedAt  time.Time
}

// GroupRecord represents a permission group.
type GroupRecord struct {
	ID          int64
	Name        string
	Description string
	Permissions []string
}

func (s *Store) migrateAuth() error {
	schema := `
	CREATE TABLE IF NOT EXISTS users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT NOT NULL UNIQUE,
		password_hash TEXT NOT NULL,
		is_admin INTEGER NOT NULL DEFAULT 0,
		active INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS groups (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL UNIQUE,
		description TEXT NOT NULL DEFAULT ''
	);

	CREATE TABLE IF NOT EXISTS user_groups (
		user_id INTEGER NOT NULL,
		group_id INTEGER NOT NULL,
		PRIMARY KEY (user_id, group_id)
	);

	CREATE TABLE IF NOT EXISTS group_permissions (
		group_id INTEGER NOT NULL,
		permission TEXT NOT NULL,
		PRIMARY KEY (group_id, permission)
	);
	`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}

	// Seed default starter groups if none exist yet.
	var grpCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM groups`).Scan(&grpCount); err != nil {
		return err
	}
	if grpCount == 0 {
		_, _ = s.SaveGroup(0, "Operadores", "Controle basico de servicos (ligar/desligar/reiniciar)", []string{
			auth.PermServiceView,
			auth.PermServiceStart,
			auth.PermServiceStop,
			auth.PermServiceRestart,
		})
		_, _ = s.SaveGroup(0, "Leitura", "Somente visualizacao dos servicos monitorados", []string{
			auth.PermServiceView,
		})
	}
	return nil
}

// CountUsers returns the total number of registered users.
func (s *Store) CountUsers() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) countActiveAdminsExcept(excludeID int64) (int, error) {
	var n int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM users WHERE is_admin = 1 AND active = 1 AND id != ?`,
		excludeID,
	).Scan(&n)
	return n, err
}

// CreateUser registers a new user with a bcrypt-hashed password and group assignments.
func (s *Store) CreateUser(username, password string, isAdmin bool, groupIDs []int64) (int64, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return 0, errors.New("username is required")
	}
	if len(password) < 6 {
		return 0, errors.New("password must have at least 6 characters")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return 0, err
	}

	adminInt := 0
	if isAdmin {
		adminInt = 1
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	res, err := tx.Exec(
		`INSERT INTO users (username, password_hash, is_admin, active, created_at) VALUES (?, ?, ?, 1, ?)`,
		username, string(hash), adminInt, time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, fmt.Errorf("create user: %w", err)
	}
	userID, err := res.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	for _, gid := range groupIDs {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO user_groups (user_id, group_id) VALUES (?, ?)`, userID, gid); err != nil {
			_ = tx.Rollback()
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return userID, nil
}

// UpdateUser updates username, optional password, admin/active flags, and groups.
// Prevents removing or disabling the last active administrator.
func (s *Store) UpdateUser(id int64, username, newPassword string, isAdmin, active bool, groupIDs []int64) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return errors.New("username is required")
	}
	if !isAdmin || !active {
		otherAdmins, err := s.countActiveAdminsExcept(id)
		if err != nil {
			return err
		}
		if otherAdmins == 0 {
			return errors.New("cannot remove or deactivate the last active administrator")
		}
	}

	adminInt, activeInt := 0, 0
	if isAdmin {
		adminInt = 1
	}
	if active {
		activeInt = 1
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if newPassword != "" {
		if len(newPassword) < 6 {
			_ = tx.Rollback()
			return errors.New("password must have at least 6 characters")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		if _, err := tx.Exec(
			`UPDATE users SET username = ?, password_hash = ?, is_admin = ?, active = ? WHERE id = ?`,
			username, string(hash), adminInt, activeInt, id,
		); err != nil {
			_ = tx.Rollback()
			return err
		}
	} else {
		if _, err := tx.Exec(
			`UPDATE users SET username = ?, is_admin = ?, active = ? WHERE id = ?`,
			username, adminInt, activeInt, id,
		); err != nil {
			_ = tx.Rollback()
			return err
		}
	}

	if _, err := tx.Exec(`DELETE FROM user_groups WHERE user_id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	for _, gid := range groupIDs {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO user_groups (user_id, group_id) VALUES (?, ?)`, id, gid); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// DeleteUser removes a user, refusing to delete the last active administrator.
func (s *Store) DeleteUser(id int64) error {
	otherAdmins, err := s.countActiveAdminsExcept(id)
	if err != nil {
		return err
	}
	var isAdmin int
	if err := s.db.QueryRow(`SELECT is_admin FROM users WHERE id = ?`, id).Scan(&isAdmin); err != nil {
		return err
	}
	if isAdmin != 0 && otherAdmins == 0 {
		return errors.New("cannot delete the last active administrator")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM user_groups WHERE user_id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.Exec(`DELETE FROM users WHERE id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Authenticate validates username and password and resolves effective group permissions.
func (s *Store) Authenticate(username, password string) (*auth.Principal, error) {
	username = strings.TrimSpace(username)
	var (
		id      int64
		hash    string
		isAdmin int
		active  int
	)
	err := s.db.QueryRow(
		`SELECT id, password_hash, is_admin, active FROM users WHERE username = ?`,
		username,
	).Scan(&id, &hash, &isAdmin, &active)
	if err != nil {
		return nil, errors.New("invalid credentials")
	}
	if active == 0 {
		return nil, errors.New("user account is disabled")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return nil, errors.New("invalid credentials")
	}

	return s.LoadPrincipal(id)
}

// LoadPrincipal loads an active user and its effective group permissions by user ID.
func (s *Store) LoadPrincipal(userID int64) (*auth.Principal, error) {
	var (
		username string
		isAdmin  int
		active   int
	)
	if err := s.db.QueryRow(
		`SELECT username, is_admin, active FROM users WHERE id = ?`,
		userID,
	).Scan(&username, &isAdmin, &active); err != nil {
		return nil, err
	}
	if active == 0 {
		return nil, errors.New("user account is disabled")
	}

	p := &auth.Principal{
		UserID:   userID,
		Username: username,
		IsAdmin:  isAdmin != 0,
		Perms:    map[string]bool{},
	}

	gRows, err := s.db.Query(`
		SELECT g.name
		FROM groups g
		JOIN user_groups ug ON ug.group_id = g.id
		WHERE ug.user_id = ?
		ORDER BY LOWER(g.name) ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	for gRows.Next() {
		var name string
		if err := gRows.Scan(&name); err == nil {
			p.GroupNames = append(p.GroupNames, name)
		}
	}
	_ = gRows.Close()

	pRows, err := s.db.Query(`
		SELECT DISTINCT gp.permission
		FROM group_permissions gp
		JOIN user_groups ug ON ug.group_id = gp.group_id
		WHERE ug.user_id = ?
	`, userID)
	if err != nil {
		return nil, err
	}
	for pRows.Next() {
		var perm string
		if err := pRows.Scan(&perm); err == nil {
			p.Perms[perm] = true
		}
	}
	_ = pRows.Close()

	return p, nil
}

// ListUsers returns all users with their assigned groups.
func (s *Store) ListUsers() ([]UserRecord, error) {
	rows, err := s.db.Query(`
		SELECT id, username, is_admin, active, created_at
		FROM users
		ORDER BY is_admin DESC, LOWER(username) ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []UserRecord
	for rows.Next() {
		var u UserRecord
		var isAdmin, active int
		var createdRaw string
		if err := rows.Scan(&u.ID, &u.Username, &isAdmin, &active, &createdRaw); err != nil {
			return nil, err
		}
		u.IsAdmin = isAdmin != 0
		u.Active = active != 0
		u.CreatedAt, _ = time.Parse(time.RFC3339, createdRaw)
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range users {
		gRows, err := s.db.Query(`
			SELECT g.id, g.name
			FROM groups g
			JOIN user_groups ug ON ug.group_id = g.id
			WHERE ug.user_id = ?
			ORDER BY LOWER(g.name) ASC
		`, users[i].ID)
		if err != nil {
			return nil, err
		}
		for gRows.Next() {
			var gid int64
			var gname string
			if err := gRows.Scan(&gid, &gname); err == nil {
				users[i].GroupIDs = append(users[i].GroupIDs, gid)
				users[i].GroupNames = append(users[i].GroupNames, gname)
			}
		}
		_ = gRows.Close()
	}
	return users, nil
}

// ListGroups returns all permission groups with their assigned permissions.
func (s *Store) ListGroups() ([]GroupRecord, error) {
	rows, err := s.db.Query(`SELECT id, name, description FROM groups ORDER BY LOWER(name) ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var groups []GroupRecord
	for rows.Next() {
		var g GroupRecord
		if err := rows.Scan(&g.ID, &g.Name, &g.Description); err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range groups {
		pRows, err := s.db.Query(`SELECT permission FROM group_permissions WHERE group_id = ? ORDER BY permission ASC`, groups[i].ID)
		if err != nil {
			return nil, err
		}
		for pRows.Next() {
			var perm string
			if err := pRows.Scan(&perm); err == nil {
				groups[i].Permissions = append(groups[i].Permissions, perm)
			}
		}
		_ = pRows.Close()
	}
	return groups, nil
}

// SaveGroup creates (id == 0) or updates (id > 0) a group and its permissions.
func (s *Store) SaveGroup(id int64, name, description string, perms []string) (int64, error) {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if name == "" {
		return 0, errors.New("group name is required")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	if id == 0 {
		res, err := tx.Exec(`INSERT INTO groups (name, description) VALUES (?, ?)`, name, description)
		if err != nil {
			_ = tx.Rollback()
			return 0, err
		}
		id, err = res.LastInsertId()
		if err != nil {
			_ = tx.Rollback()
			return 0, err
		}
	} else {
		if _, err := tx.Exec(`UPDATE groups SET name = ?, description = ? WHERE id = ?`, name, description, id); err != nil {
			_ = tx.Rollback()
			return 0, err
		}
		if _, err := tx.Exec(`DELETE FROM group_permissions WHERE group_id = ?`, id); err != nil {
			_ = tx.Rollback()
			return 0, err
		}
	}

	for _, perm := range perms {
		if !auth.IsValidPermission(perm) {
			continue
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO group_permissions (group_id, permission) VALUES (?, ?)`, id, perm); err != nil {
			_ = tx.Rollback()
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

// DeleteGroup deletes a group and its memberships/permissions.
func (s *Store) DeleteGroup(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM user_groups WHERE group_id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.Exec(`DELETE FROM group_permissions WHERE group_id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.Exec(`DELETE FROM groups WHERE id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}
