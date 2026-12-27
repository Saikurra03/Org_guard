// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package audit

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore persists OrgGuard audit entries in SQLite.
// It follows the same connection-management pattern as Pipelock's
// enterprise persistent stores.
type SQLiteStore struct {
	db     *sql.DB
	path   string
	closed bool
}

// NewSQLiteStore opens (or creates) the SQLite database at path and runs
// the audit schema migration.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create audit store directory: %w", err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open audit store: %w", err)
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
		return nil, fmt.Errorf("migrate audit store: %w", err)
	}

	return store, nil
}

// migrate creates the org_audit_entries table if it does not exist.
func (s *SQLiteStore) migrate(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS org_audit_entries (
    id             TEXT PRIMARY KEY,
    employee_id    TEXT NOT NULL,
    employee_name  TEXT,
    department_id  TEXT,
    department_name TEXT,
    resource_id    TEXT NOT NULL,
    resource_name  TEXT,
    operation      TEXT NOT NULL,
    decision       TEXT NOT NULL,
    reason         TEXT NOT NULL,
    timestamp      TEXT NOT NULL,
    source         TEXT NOT NULL,
    details        TEXT,
    policy_version TEXT
);
CREATE INDEX IF NOT EXISTS idx_org_audit_employee_id ON org_audit_entries(employee_id);
CREATE INDEX IF NOT EXISTS idx_org_audit_decision ON org_audit_entries(decision);
CREATE INDEX IF NOT EXISTS idx_org_audit_timestamp ON org_audit_entries(timestamp);
CREATE INDEX IF NOT EXISTS idx_org_audit_resource_id ON org_audit_entries(resource_id);
`
	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("create org_audit_entries table: %w", err)
	}
	return nil
}

// CreateEntry inserts a new audit entry.
func (s *SQLiteStore) CreateEntry(ctx context.Context, e *Entry) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	now := Now()
	e.Timestamp = now

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO org_audit_entries (id, employee_id, employee_name, department_id, department_name,
		 resource_id, resource_name, operation, decision, reason, timestamp, source, details, policy_version)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.EmployeeID, e.EmployeeName, e.DepartmentID, e.DepartmentName,
		e.ResourceID, e.ResourceName, e.Operation, e.Decision, e.Reason,
		e.Timestamp.Format(time.RFC3339), e.Source, e.Details, e.PolicyVersion,
	)
	if err != nil {
		return fmt.Errorf("insert audit entry: %w", err)
	}
	return nil
}

// ListEntries returns audit entries matching the filter.
func (s *SQLiteStore) ListEntries(ctx context.Context, filter EntryFilter) ([]*Entry, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	query := `SELECT id, employee_id, employee_name, department_id, department_name,
		 resource_id, resource_name, operation, decision, reason, timestamp, source, details, policy_version
		 FROM org_audit_entries`
	args := []any{}
	conditions := []string{}

	if filter.EmployeeID != "" {
		conditions = append(conditions, "employee_id = ?")
		args = append(args, filter.EmployeeID)
	}
	if filter.DepartmentID != "" {
		conditions = append(conditions, "department_id = ?")
		args = append(args, filter.DepartmentID)
	}
	if filter.ResourceID != "" {
		conditions = append(conditions, "resource_id = ?")
		args = append(args, filter.ResourceID)
	}
	if filter.Decision != "" {
		conditions = append(conditions, "decision = ?")
		args = append(args, filter.Decision)
	}
	if !filter.StartTime.IsZero() {
		conditions = append(conditions, "timestamp >= ?")
		args = append(args, filter.StartTime.Format(time.RFC3339))
	}
	if !filter.EndTime.IsZero() {
		conditions = append(conditions, "timestamp <= ?")
		args = append(args, filter.EndTime.Format(time.RFC3339))
	}

	if len(conditions) > 0 {
		query += " WHERE " + joinConditions(conditions)
	}
	query += " ORDER BY timestamp DESC"

	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
	}
	if filter.Offset > 0 {
		query += " OFFSET ?"
		args = append(args, filter.Offset)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query audit entries: %w", err)
	}
	defer rows.Close()

	var entries []*Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, fmt.Errorf("scan audit entry: %w", err)
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate audit entries: %w", err)
	}
	if entries == nil {
		entries = []*Entry{}
	}
	return entries, nil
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

func scanEntry(scanner interface {
	Scan(...any) error
}) (*Entry, error) {
	var e Entry
	var timestamp string
	err := scanner.Scan(&e.ID, &e.EmployeeID, &e.EmployeeName, &e.DepartmentID, &e.DepartmentName,
		&e.ResourceID, &e.ResourceName, &e.Operation, &e.Decision, &e.Reason,
		&timestamp, &e.Source, &e.Details, &e.PolicyVersion,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan audit entry: %w", err)
	}

	e.Timestamp, err = time.Parse(time.RFC3339, timestamp)
	if err != nil {
		return nil, fmt.Errorf("parse timestamp: %w", err)
	}

	return &e, nil
}

func joinConditions(conds []string) string {
	result := conds[0]
	for i := 1; i < len(conds); i++ {
		result += " AND " + conds[i]
	}
	return result
}
