// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package department

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore persists departments in a SQLite database.
// It follows the same connection-management pattern as Pipelock's
// enterprise persistent stores.
type SQLiteStore struct {
	db     *sql.DB
	path   string
	closed bool
}

// NewSQLiteStore opens (or creates) the SQLite database at path and runs
// the department schema migration.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create department store directory: %w", err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open department store: %w", err)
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
		return nil, fmt.Errorf("migrate department store: %w", err)
	}

	return store, nil
}

// migrate creates the departments table if it does not exist.
func (s *SQLiteStore) migrate(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS departments (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT,
    parent_id   TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_departments_parent_id ON departments(parent_id);
`
	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("create departments table: %w", err)
	}
	return nil
}

// CreateDepartment inserts a new department.
// Returns an error if the parent department does not exist.
func (s *SQLiteStore) CreateDepartment(ctx context.Context, d *Department) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	now := Now()
	if d.CreatedAt.IsZero() {
		d.CreatedAt = now
	}
	d.UpdatedAt = now

	// Validate parent department exists if specified.
	if d.ParentID != "" {
		var exists bool
		err := s.db.QueryRowContext(ctx,
			`SELECT EXISTS(SELECT 1 FROM departments WHERE id = ?)`,
			d.ParentID,
		).Scan(&exists)
		if err != nil {
			return fmt.Errorf("validate parent department: %w", err)
		}
		if !exists {
			return fmt.Errorf("parent department %q does not exist", d.ParentID)
		}
	}

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO departments (id, name, description, parent_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		d.ID, d.Name, d.Description, d.ParentID, d.CreatedAt.Format(time.RFC3339), d.UpdatedAt.Format(time.RFC3339),
	)
	if err != nil {
		if isDuplicateError(err) {
			return ErrDuplicate
		}
		return fmt.Errorf("insert department: %w", err)
	}

	return nil
}

// GetDepartment retrieves a department by ID.
func (s *SQLiteStore) GetDepartment(ctx context.Context, id string) (*Department, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	row := s.db.QueryRowContext(ctx,
		`SELECT id, name, description, parent_id, created_at, updated_at
		 FROM departments WHERE id = ?`,
		id,
	)

	return scanDepartment(row)
}

// ListDepartments returns all departments.
func (s *SQLiteStore) ListDepartments(ctx context.Context) ([]*Department, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, description, parent_id, created_at, updated_at
		 FROM departments ORDER BY name`,
	)
	if err != nil {
		return nil, fmt.Errorf("query departments: %w", err)
	}
	defer rows.Close()

	var departments []*Department
	for rows.Next() {
		d, err := scanDepartment(rows)
		if err != nil {
			return nil, fmt.Errorf("scan department: %w", err)
		}
		departments = append(departments, d)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate departments: %w", err)
	}

	if departments == nil {
		departments = []*Department{}
	}

	return departments, nil
}

// UpdateDepartment updates an existing department.
// Prevents creating a cycle where a department becomes its own ancestor.
func (s *SQLiteStore) UpdateDepartment(ctx context.Context, d *Department) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	d.UpdatedAt = Now()

	// If parent_id is changing, validate the new parent exists and
	// that the change does not create a cycle.
	if d.ParentID != "" {
		if d.ParentID == d.ID {
			return fmt.Errorf("department cannot be its own parent")
		}

		var exists bool
		err := s.db.QueryRowContext(ctx,
			`SELECT EXISTS(SELECT 1 FROM departments WHERE id = ?)`,
			d.ParentID,
		).Scan(&exists)
		if err != nil {
			return fmt.Errorf("validate parent department: %w", err)
		}
		if !exists {
			return fmt.Errorf("parent department %q does not exist", d.ParentID)
		}

		// Check for cycle: the new parent must not be a descendant of this department.
		isDescendant, err := s.isDescendant(ctx, d.ID, d.ParentID)
		if err != nil {
			return fmt.Errorf("check department cycle: %w", err)
		}
		if isDescendant {
			return fmt.Errorf("setting parent %q would create a cycle", d.ParentID)
		}
	}

	res, err := s.db.ExecContext(ctx,
		`UPDATE departments
		 SET name = ?, description = ?, parent_id = ?, updated_at = ?
		 WHERE id = ?`,
		d.Name, d.Description, d.ParentID, d.UpdatedAt.Format(time.RFC3339), d.ID,
	)
	if err != nil {
		return fmt.Errorf("update department: %w", err)
	}

	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}

	return nil
}

// DepartmentExists returns true if a department with the given ID exists.
func (s *SQLiteStore) DepartmentExists(ctx context.Context, id string) (bool, error) {
	if s.closed {
		return false, fmt.Errorf("store is closed")
	}

	var exists bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM departments WHERE id = ?)`,
		id,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check department existence: %w", err)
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

// isDescendant returns true if descendantID is a descendant (direct or indirect)
// of ancestorID in the department hierarchy.
func (s *SQLiteStore) isDescendant(ctx context.Context, ancestorID, descendantID string) (bool, error) {
	// Walk up from descendantID to see if we reach ancestorID.
	current := descendantID
	visited := make(map[string]bool)
	for current != "" {
		if visited[current] {
			// Cycle already in data; stop.
			return false, nil
		}
		visited[current] = true

		if current == ancestorID {
			return true, nil
		}

		var parentID string
		err := s.db.QueryRowContext(ctx,
			`SELECT parent_id FROM departments WHERE id = ?`,
			current,
		).Scan(&parentID)
		if err == sql.ErrNoRows {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("query parent: %w", err)
		}
		current = parentID
	}

	return false, nil
}

// scanDepartment scans a single row into a Department.
func scanDepartment(scanner interface {
	Scan(...any) error
}) (*Department, error) {
	var d Department
	var createdAt, updatedAt string
	var parentID sql.NullString
	err := scanner.Scan(&d.ID, &d.Name, &d.Description, &parentID, &createdAt, &updatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan department: %w", err)
	}

	if parentID.Valid {
		d.ParentID = parentID.String
	}

	d.CreatedAt, err = time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	d.UpdatedAt, err = time.Parse(time.RFC3339, updatedAt)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}

	return &d, nil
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
