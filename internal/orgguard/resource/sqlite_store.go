// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore persists resources in a SQLite database.
// It follows the same connection-management pattern as Pipelock's
// enterprise persistent stores.
type SQLiteStore struct {
	db     *sql.DB
	path   string
	closed bool
}

// NewSQLiteStore opens (or creates) the SQLite database at path and runs
// the resource schema migration.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create resource store directory: %w", err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open resource store: %w", err)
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
		return nil, fmt.Errorf("migrate resource store: %w", err)
	}

	return store, nil
}

// migrate creates the resources table if it does not exist.
func (s *SQLiteStore) migrate(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS resources (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    description     TEXT,
    type            TEXT NOT NULL,
    owner_department_id TEXT NOT NULL,
    sensitivity     TEXT NOT NULL,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_resources_owner_department ON resources(owner_department_id);
CREATE INDEX IF NOT EXISTS idx_resources_sensitivity ON resources(sensitivity);
CREATE INDEX IF NOT EXISTS idx_resources_type ON resources(type);
`
	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("create resources table: %w", err)
	}
	return nil
}

// CreateResource inserts a new resource.
func (s *SQLiteStore) CreateResource(ctx context.Context, r *Resource) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	now := Now()
	if r.CreatedAt.IsZero() {
		r.CreatedAt = now
	}
	r.UpdatedAt = now

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO resources (id, name, description, type, owner_department_id, sensitivity, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Name, r.Description, r.Type, r.OwnerDeptID, r.Sensitivity, r.CreatedAt.Format(time.RFC3339), r.UpdatedAt.Format(time.RFC3339),
	)
	if err != nil {
		if isDuplicateError(err) {
			return ErrDuplicate
		}
		return fmt.Errorf("insert resource: %w", err)
	}
	return nil
}

// GetResource retrieves a resource by ID.
func (s *SQLiteStore) GetResource(ctx context.Context, id string) (*Resource, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	row := s.db.QueryRowContext(ctx,
		`SELECT id, name, description, type, owner_department_id, sensitivity, created_at, updated_at
		 FROM resources WHERE id = ?`,
		id,
	)

	return scanResource(row)
}

// ListResources returns all resources.
func (s *SQLiteStore) ListResources(ctx context.Context) ([]*Resource, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, description, type, owner_department_id, sensitivity, created_at, updated_at
		 FROM resources ORDER BY name`,
	)
	if err != nil {
		return nil, fmt.Errorf("query resources: %w", err)
	}
	defer rows.Close()

	var resources []*Resource
	for rows.Next() {
		r, err := scanResource(rows)
		if err != nil {
			return nil, fmt.Errorf("scan resource: %w", err)
		}
		resources = append(resources, r)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate resources: %w", err)
	}

	if resources == nil {
		resources = []*Resource{}
	}

	return resources, nil
}

// UpdateResource updates an existing resource.
func (s *SQLiteStore) UpdateResource(ctx context.Context, r *Resource) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	r.UpdatedAt = Now()

	res, err := s.db.ExecContext(ctx,
		`UPDATE resources
		 SET name = ?, description = ?, type = ?, owner_department_id = ?, sensitivity = ?, updated_at = ?
		 WHERE id = ?`,
		r.Name, r.Description, r.Type, r.OwnerDeptID, r.Sensitivity, r.UpdatedAt.Format(time.RFC3339), r.ID,
	)
	if err != nil {
		return fmt.Errorf("update resource: %w", err)
	}

	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}

	return nil
}

// ResourceExists returns true if a resource with the given ID exists.
func (s *SQLiteStore) ResourceExists(ctx context.Context, id string) (bool, error) {
	if s.closed {
		return false, fmt.Errorf("store is closed")
	}

	var exists bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM resources WHERE id = ?)`,
		id,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check resource existence: %w", err)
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

// scanResource scans a single row into a Resource.
func scanResource(scanner interface {
	Scan(...any) error
}) (*Resource, error) {
	var r Resource
	var createdAt, updatedAt string
	err := scanner.Scan(&r.ID, &r.Name, &r.Description, &r.Type, &r.OwnerDeptID, &r.Sensitivity, &createdAt, &updatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan resource: %w", err)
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
