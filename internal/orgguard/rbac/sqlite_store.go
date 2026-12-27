// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package rbac

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore persists roles, permissions, and assignments in SQLite.
// It follows the same connection-management pattern as Pipelock's
// enterprise persistent stores.
type SQLiteStore struct {
	db     *sql.DB
	path   string
	closed bool
}

// NewSQLiteStore opens (or creates) the SQLite database at path and runs
// the RBAC schema migration.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create RBAC store directory: %w", err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open RBAC store: %w", err)
	}

	db.SetMaxOpenConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=FULL",
		"PRAGMA foreign_keys=ON",
		"PRAGMA busy_timeout=5000",
	} {
		if _, err := db.ExecContext(context.Background(), pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("set pragma %q: %w", pragma, err)
		}
	}

	store := &SQLiteStore{db: db, path: path}

	if err := store.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate RBAC store: %w", err)
	}

	return store, nil
}

// migrate creates the permissions, roles, and assignments tables.
func (s *SQLiteStore) migrate(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS permissions (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT,
    created_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS roles (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    description  TEXT,
    department_id TEXT,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_roles_department_id ON roles(department_id);

CREATE TABLE IF NOT EXISTS role_permissions (
    role_id       TEXT NOT NULL,
    permission_id TEXT NOT NULL,
    PRIMARY KEY (role_id, permission_id)
);

CREATE TABLE IF NOT EXISTS role_assignments (
    id            TEXT PRIMARY KEY,
    employee_id   TEXT NOT NULL,
    role_id       TEXT NOT NULL,
    department_id TEXT,
    effective_from TEXT NOT NULL,
    expires_at    TEXT,
    created_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_role_assignments_employee_id ON role_assignments(employee_id);
CREATE INDEX IF NOT EXISTS idx_role_assignments_role_id ON role_assignments(role_id);
CREATE INDEX IF NOT EXISTS idx_role_assignments_department_id ON role_assignments(department_id);
`
	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("create RBAC tables: %w", err)
	}
	return nil
}

// --- Permissions ---

// CreatePermission inserts a new permission.
func (s *SQLiteStore) CreatePermission(ctx context.Context, p *Permission) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	now := Now()
	p.CreatedAt = now

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO permissions (id, name, description, created_at)
		 VALUES (?, ?, ?, ?)`,
		p.ID, p.Name, p.Description, p.CreatedAt.Format(time.RFC3339),
	)
	if err != nil {
		if isDuplicateError(err) {
			return ErrDuplicate
		}
		return fmt.Errorf("insert permission: %w", err)
	}
	return nil
}

// GetPermission retrieves a permission by ID.
func (s *SQLiteStore) GetPermission(ctx context.Context, id string) (*Permission, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	row := s.db.QueryRowContext(ctx,
		`SELECT id, name, description, created_at FROM permissions WHERE id = ?`,
		id,
	)
	return scanPermission(row)
}

// ListPermissions returns all permissions.
func (s *SQLiteStore) ListPermissions(ctx context.Context) ([]*Permission, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	rows, err := s.db.QueryContext(ctx, `SELECT id, name, description, created_at FROM permissions ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("query permissions: %w", err)
	}
	defer rows.Close()

	var perms []*Permission
	for rows.Next() {
		p, err := scanPermission(rows)
		if err != nil {
			return nil, fmt.Errorf("scan permission: %w", err)
		}
		perms = append(perms, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate permissions: %w", err)
	}
	if perms == nil {
		perms = []*Permission{}
	}
	return perms, nil
}

// --- Roles ---

// CreateRole inserts a new role with its permissions.
func (s *SQLiteStore) CreateRole(ctx context.Context, r *Role) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	now := Now()
	r.CreatedAt = now
	r.UpdatedAt = now

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx,
		`INSERT INTO roles (id, name, description, department_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		r.ID, r.Name, r.Description, r.DepartmentID, r.CreatedAt.Format(time.RFC3339), r.UpdatedAt.Format(time.RFC3339),
	)
	if err != nil {
		if isDuplicateError(err) {
			return ErrDuplicate
		}
		return fmt.Errorf("insert role: %w", err)
	}

	if err := s.setRolePermissionsTx(tx, ctx, r.ID, dedupedPermissions(r.Permissions)); err != nil {
		return fmt.Errorf("set role permissions: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit role: %w", err)
	}
	return nil
}

// GetRole retrieves a role by ID, including its permissions.
func (s *SQLiteStore) GetRole(ctx context.Context, id string) (*Role, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	row := s.db.QueryRowContext(ctx,
		`SELECT id, name, description, department_id, created_at, updated_at FROM roles WHERE id = ?`,
		id,
	)
	r, err := scanRole(row)
	if err != nil {
		return nil, err
	}

	perms, err := s.getRolePermissionIDs(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get role permissions: %w", err)
	}
	r.PermissionIDsList = perms

	return r, nil
}

// ListRoles returns all roles.
func (s *SQLiteStore) ListRoles(ctx context.Context) ([]*Role, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, description, department_id, created_at, updated_at FROM roles ORDER BY name`,
	)
	if err != nil {
		return nil, fmt.Errorf("query roles: %w", err)
	}

	// Read all roles into a slice first, then close rows before querying
	// permissions (avoids deadlock with SetMaxOpenConns(1)).
	var roleIDs []string
	var roles []*Role
	for rows.Next() {
		r, err := scanRole(rows)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan role: %w", err)
		}
		roleIDs = append(roleIDs, r.ID)
		roles = append(roles, r)
	}
	rows.Close()

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate roles: %w", err)
	}

	// Fetch permissions for each role now that rows is closed.
	for i, r := range roles {
		perms, err := s.getRolePermissionIDs(ctx, r.ID)
		if err != nil {
			return nil, fmt.Errorf("get role permissions for %q: %w", r.ID, err)
		}
		roles[i].PermissionIDsList = perms
		_ = roleIDs
	}

	if roles == nil {
		roles = []*Role{}
	}
	return roles, nil
}

// UpdateRole updates an existing role's metadata and permissions.
func (s *SQLiteStore) UpdateRole(ctx context.Context, r *Role) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	r.UpdatedAt = Now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`UPDATE roles
		 SET name = ?, description = ?, department_id = ?, updated_at = ?
		 WHERE id = ?`,
		r.Name, r.Description, r.DepartmentID, r.UpdatedAt.Format(time.RFC3339), r.ID,
	)
	if err != nil {
		return fmt.Errorf("update role: %w", err)
	}

	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_id = ?`, r.ID); err != nil {
		return fmt.Errorf("delete role permissions: %w", err)
	}
	if err := s.setRolePermissionsTx(tx, ctx, r.ID, dedupedPermissions(r.Permissions)); err != nil {
		return fmt.Errorf("set role permissions: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit role update: %w", err)
	}
	return nil
}

// RoleExists returns true if a role with the given ID exists.
func (s *SQLiteStore) RoleExists(ctx context.Context, id string) (bool, error) {
	if s.closed {
		return false, fmt.Errorf("store is closed")
	}

	var exists bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM roles WHERE id = ?)`,
		id,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check role existence: %w", err)
	}
	return exists, nil
}

// --- Role Assignments ---

// AssignRole links an employee to a role.
func (s *SQLiteStore) AssignRole(ctx context.Context, a *RoleAssignment) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	now := Now()
	a.CreatedAt = now

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO role_assignments (id, employee_id, role_id, department_id, effective_from, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.EmployeeID, a.RoleID, a.DepartmentID, a.EffectiveFrom.Format(time.RFC3339),
		nullTime(a.ExpiresAt), a.CreatedAt.Format(time.RFC3339),
	)
	if err != nil {
		if isDuplicateError(err) {
			return ErrDuplicate
		}
		return fmt.Errorf("insert role assignment: %w", err)
	}
	return nil
}

// GetRoleAssignments returns all assignments for an employee.
func (s *SQLiteStore) GetRoleAssignments(ctx context.Context, employeeID string) ([]*RoleAssignment, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, employee_id, role_id, department_id, effective_from, expires_at, created_at
		 FROM role_assignments WHERE employee_id = ?`,
		employeeID,
	)
	if err != nil {
		return nil, fmt.Errorf("query role assignments: %w", err)
	}
	defer rows.Close()

	var assignments []*RoleAssignment
	for rows.Next() {
		a, err := scanRoleAssignment(rows)
		if err != nil {
			return nil, fmt.Errorf("scan role assignment: %w", err)
		}
		assignments = append(assignments, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate role assignments: %w", err)
	}
	if assignments == nil {
		assignments = []*RoleAssignment{}
	}
	return assignments, nil
}

// RemoveRoleAssignment removes a role assignment by ID.
func (s *SQLiteStore) RemoveRoleAssignment(ctx context.Context, assignmentID string) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	res, err := s.db.ExecContext(ctx, `DELETE FROM role_assignments WHERE id = ?`, assignmentID)
	if err != nil {
		return fmt.Errorf("delete role assignment: %w", err)
	}

	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RoleAssignmentExists returns true if an assignment exists for the employee/role.
func (s *SQLiteStore) RoleAssignmentExists(ctx context.Context, employeeID, roleID string) (bool, error) {
	if s.closed {
		return false, fmt.Errorf("store is closed")
	}

	var exists bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM role_assignments WHERE employee_id = ? AND role_id = ?)`,
		employeeID, roleID,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check role assignment existence: %w", err)
	}
	return exists, nil
}

// Close releases the database connection.
func (s *SQLiteStore) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return s.db.Close()
}

// --- Internal helpers ---

func (s *SQLiteStore) setRolePermissionsTx(tx *sql.Tx, ctx context.Context, roleID string, permissionIDs []string) error {
	for _, pid := range permissionIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO role_permissions (role_id, permission_id) VALUES (?, ?)`,
			roleID, pid,
		); err != nil {
			return fmt.Errorf("insert role permission %q: %w", pid, err)
		}
	}
	return nil
}

func (s *SQLiteStore) getRolePermissionIDs(ctx context.Context, roleID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT permission_id FROM role_permissions WHERE role_id = ?`,
		roleID,
	)
	if err != nil {
		return nil, fmt.Errorf("query role permissions: %w", err)
	}
	defer rows.Close()

	var pids []string
	for rows.Next() {
		var pid string
		if err := rows.Scan(&pid); err != nil {
			return nil, fmt.Errorf("scan permission ID: %w", err)
		}
		pids = append(pids, pid)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate role permissions: %w", err)
	}
	if pids == nil {
		pids = []string{}
	}
	return pids, nil
}

func scanPermission(scanner interface {
	Scan(...any) error
}) (*Permission, error) {
	var p Permission
	var createdAt string
	err := scanner.Scan(&p.ID, &p.Name, &p.Description, &createdAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan permission: %w", err)
	}
	p.CreatedAt, err = time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	return &p, nil
}

func scanRole(scanner interface {
	Scan(...any) error
}) (*Role, error) {
	var r Role
	var createdAt, updatedAt string
	var deptID sql.NullString
	err := scanner.Scan(&r.ID, &r.Name, &r.Description, &deptID, &createdAt, &updatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan role: %w", err)
	}
	if deptID.Valid {
		r.DepartmentID = deptID.String
	}
	r.CreatedAt, err = time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	r.UpdatedAt, err = time.Parse(time.RFC3339, updatedAt)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}
	return &r, nil
}

func scanRoleAssignment(scanner interface {
	Scan(...any) error
}) (*RoleAssignment, error) {
	var a RoleAssignment
	var effectiveFrom, expiresAt, createdAt string
	var deptID sql.NullString
	err := scanner.Scan(&a.ID, &a.EmployeeID, &a.RoleID, &deptID, &effectiveFrom, &expiresAt, &createdAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan role assignment: %w", err)
	}
	if deptID.Valid {
		a.DepartmentID = deptID.String
	}
	a.EffectiveFrom, err = time.Parse(time.RFC3339, effectiveFrom)
	if err != nil {
		return nil, fmt.Errorf("parse effective_from: %w", err)
	}
	if expiresAt != "" {
		a.ExpiresAt, err = time.Parse(time.RFC3339, expiresAt)
		if err != nil {
			return nil, fmt.Errorf("parse expires_at: %w", err)
		}
	}
	a.CreatedAt, err = time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	return &a, nil
}

func nullTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func isDuplicateError(err error) bool {
	return err != nil && (contains(err.Error(), "UNIQUE constraint failed") || contains(err.Error(), "SQLITE_CONSTRAINT_UNIQUE"))
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 || containsStr(s, substr))
}

func containsStr(s, substr string) bool {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
