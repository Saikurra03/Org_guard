// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package identity

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore persists employees in a SQLite database.
// It follows the same connection-management pattern as Pipelock's
// enterprise persistent stores (db.SetMaxOpenConns(1), WAL, foreign_keys).
type SQLiteStore struct {
	db     *sql.DB
	path   string
	closed bool
}

// NewSQLiteStore opens (or creates) the SQLite database at path and runs
// the identity schema migration.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create identity store directory: %w", err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open identity store: %w", err)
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
		return nil, fmt.Errorf("migrate identity store: %w", err)
	}

	return store, nil
}

// migrate creates the employees table if it does not exist.
func (s *SQLiteStore) migrate(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS employees (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    email        TEXT,
    department_id TEXT,
    status       TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_employees_department_id ON employees(department_id);
CREATE INDEX IF NOT EXISTS idx_employees_status ON employees(status);
`
	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("create employees table: %w", err)
	}
	return nil
}

// CreateEmployee inserts a new employee.
func (s *SQLiteStore) CreateEmployee(ctx context.Context, e *Employee) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	now := Now()
	if e.CreatedAt.IsZero() {
		e.CreatedAt = now
	}
	e.UpdatedAt = now

	res, err := s.db.ExecContext(ctx,
		`INSERT INTO employees (id, name, email, department_id, status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.Name, e.Email, e.DepartmentID, e.Status, e.CreatedAt.Format(time.RFC3339), e.UpdatedAt.Format(time.RFC3339),
	)
	if err != nil {
		if isDuplicateError(err) {
			return ErrDuplicate
		}
		return fmt.Errorf("insert employee: %w", err)
	}

	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrDuplicate
	}

	return nil
}

// GetEmployee retrieves an employee by ID.
func (s *SQLiteStore) GetEmployee(ctx context.Context, id string) (*Employee, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	row := s.db.QueryRowContext(ctx,
		`SELECT id, name, email, department_id, status, created_at, updated_at
		 FROM employees WHERE id = ?`,
		id,
	)

	return scanEmployee(row)
}

// ListEmployees returns all employees.
func (s *SQLiteStore) ListEmployees(ctx context.Context) ([]*Employee, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, email, department_id, status, created_at, updated_at
		 FROM employees ORDER BY name`,
	)
	if err != nil {
		return nil, fmt.Errorf("query employees: %w", err)
	}
	defer rows.Close()

	var employees []*Employee
	for rows.Next() {
		e, err := scanEmployee(rows)
		if err != nil {
			return nil, fmt.Errorf("scan employee: %w", err)
		}
		employees = append(employees, e)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate employees: %w", err)
	}

	if employees == nil {
		employees = []*Employee{}
	}

	return employees, nil
}

// UpdateEmployee updates an existing employee.
func (s *SQLiteStore) UpdateEmployee(ctx context.Context, e *Employee) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	e.UpdatedAt = Now()

	res, err := s.db.ExecContext(ctx,
		`UPDATE employees
		 SET name = ?, email = ?, department_id = ?, status = ?, updated_at = ?
		 WHERE id = ?`,
		e.Name, e.Email, e.DepartmentID, e.Status, e.UpdatedAt.Format(time.RFC3339), e.ID,
	)
	if err != nil {
		return fmt.Errorf("update employee: %w", err)
	}

	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}

	return nil
}

// EmployeeExists returns true if an employee with the given ID exists.
func (s *SQLiteStore) EmployeeExists(ctx context.Context, id string) (bool, error) {
	if s.closed {
		return false, fmt.Errorf("store is closed")
	}

	var exists bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM employees WHERE id = ?)`,
		id,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check employee existence: %w", err)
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

// scanEmployee scans a single row into an Employee.
func scanEmployee(scanner interface {
	Scan(...any) error
}) (*Employee, error) {
	var e Employee
	var createdAt, updatedAt string
	err := scanner.Scan(&e.ID, &e.Name, &e.Email, &e.DepartmentID, &e.Status, &createdAt, &updatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan employee: %w", err)
	}

	e.CreatedAt, err = time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	e.UpdatedAt, err = time.Parse(time.RFC3339, updatedAt)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}

	return &e, nil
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
