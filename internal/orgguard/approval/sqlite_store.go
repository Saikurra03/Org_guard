// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package approval

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore persists approval requests in SQLite.
// It follows the same connection-management pattern as Pipelock's
// enterprise persistent stores.
type SQLiteStore struct {
	db     *sql.DB
	path   string
	closed bool
}

// NewSQLiteStore opens (or creates) the SQLite database at path and runs
// the approval schema migration.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create approval store directory: %w", err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open approval store: %w", err)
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
		return nil, fmt.Errorf("migrate approval store: %w", err)
	}

	return store, nil
}

// migrate creates the approvals and counter tables if they do not exist.
func (s *SQLiteStore) migrate(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS approvals (
    id            TEXT PRIMARY KEY,
    employee_id   TEXT NOT NULL,
    resource_id   TEXT NOT NULL,
    operation     TEXT NOT NULL,
    department_id TEXT,
    reason        TEXT NOT NULL,
    status        TEXT NOT NULL,
    requested_by  TEXT NOT NULL,
    approved_by   TEXT,
    rejected_by   TEXT,
    approved_at   TEXT,
    rejected_at   TEXT,
    expires_at    TEXT,
    effective_from TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS approval_counter (
    id      INTEGER PRIMARY KEY CHECK (id = 1),
    counter INTEGER NOT NULL DEFAULT 0
);
INSERT INTO approval_counter (id, counter) SELECT 1, 0 WHERE NOT EXISTS (SELECT 1 FROM approval_counter WHERE id = 1);
CREATE INDEX IF NOT EXISTS idx_approvals_employee_id ON approvals(employee_id);
CREATE INDEX IF NOT EXISTS idx_approvals_status ON approvals(status);
CREATE INDEX IF NOT EXISTS idx_approvals_resource_id ON approvals(resource_id);
`
	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("create approvals table: %w", err)
	}
	return nil
}

// NextApprovalID returns the next human-readable approval ID in the form APR-NNN.
func (s *SQLiteStore) NextApprovalID(ctx context.Context) (string, error) {
	if s.closed {
		return "", fmt.Errorf("store is closed")
	}

	_, err := s.db.ExecContext(ctx, `UPDATE approval_counter SET counter = counter + 1 WHERE id = 1`)
	if err != nil {
		return "", fmt.Errorf("increment approval counter: %w", err)
	}

	var counter int
	err = s.db.QueryRowContext(ctx, `SELECT counter FROM approval_counter WHERE id = 1`).Scan(&counter)
	if err != nil {
		return "", fmt.Errorf("read approval counter: %w", err)
	}

	return fmt.Sprintf("APR-%04d", counter), nil
}

// CreateApproval inserts a new approval request.
func (s *SQLiteStore) CreateApproval(ctx context.Context, a *Approval) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	now := Now()
	a.CreatedAt = now
	a.UpdatedAt = now

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO approvals (id, employee_id, resource_id, operation, department_id, reason, status,
		 requested_by, approved_by, rejected_by, approved_at, rejected_at, expires_at, effective_from, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.EmployeeID, a.ResourceID, a.Operation, a.DepartmentID, a.Reason, a.Status,
		a.RequestedBy, a.ApprovedBy, a.RejectedBy, nullTime(a.ApprovedAt), nullTime(a.RejectedAt),
		nullTime(a.ExpiresAt), a.EffectiveFrom.Format(time.RFC3339), a.CreatedAt.Format(time.RFC3339), a.UpdatedAt.Format(time.RFC3339),
	)
	if err != nil {
		if isDuplicateError(err) {
			return ErrDuplicate
		}
		return fmt.Errorf("insert approval: %w", err)
	}
	return nil
}

// GetApproval retrieves an approval by ID.
func (s *SQLiteStore) GetApproval(ctx context.Context, id string) (*Approval, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	row := s.db.QueryRowContext(ctx,
		`SELECT id, employee_id, resource_id, operation, department_id, reason, status,
		 requested_by, approved_by, rejected_by, approved_at, rejected_at, expires_at, effective_from, created_at, updated_at
		 FROM approvals WHERE id = ?`,
		id,
	)

	return scanApproval(row)
}

// ListApprovals returns all approvals, optionally filtered by employee and status.
func (s *SQLiteStore) ListApprovals(ctx context.Context, employeeID string, status Status) ([]*Approval, error) {
	if s.closed {
		return nil, fmt.Errorf("store is closed")
	}

	query := `SELECT id, employee_id, resource_id, operation, department_id, reason, status,
		 requested_by, approved_by, rejected_by, approved_at, rejected_at, expires_at, effective_from, created_at, updated_at
		 FROM approvals`
	args := []any{}
	conditions := []string{}

	if employeeID != "" {
		conditions = append(conditions, "employee_id = ?")
		args = append(args, employeeID)
	}
	if status != "" {
		conditions = append(conditions, "status = ?")
		args = append(args, status)
	}

	if len(conditions) > 0 {
		query += " WHERE " + joinConditions(conditions)
	}
	query += " ORDER BY created_at DESC"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query approvals: %w", err)
	}
	defer rows.Close()

	var approvals []*Approval
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, fmt.Errorf("scan approval: %w", err)
		}
		approvals = append(approvals, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate approvals: %w", err)
	}
	if approvals == nil {
		approvals = []*Approval{}
	}
	return approvals, nil
}

// UpdateApproval updates an existing approval (used for approve/reject).
func (s *SQLiteStore) UpdateApproval(ctx context.Context, a *Approval) error {
	if s.closed {
		return fmt.Errorf("store is closed")
	}

	a.UpdatedAt = Now()

	_, err := s.db.ExecContext(ctx,
		`UPDATE approvals
		 SET status = ?, approved_by = ?, rejected_by = ?, approved_at = ?, rejected_at = ?, updated_at = ?
		 WHERE id = ?`,
		a.Status, a.ApprovedBy, a.RejectedBy, nullTime(a.ApprovedAt), nullTime(a.RejectedAt), a.UpdatedAt.Format(time.RFC3339), a.ID,
	)
	if err != nil {
		return fmt.Errorf("update approval: %w", err)
	}

	return nil
}

// ApprovalExists returns true if an approval with the given ID exists.
func (s *SQLiteStore) ApprovalExists(ctx context.Context, id string) (bool, error) {
	if s.closed {
		return false, fmt.Errorf("store is closed")
	}

	var exists bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM approvals WHERE id = ?)`,
		id,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check approval existence: %w", err)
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

func scanApproval(scanner interface {
	Scan(...any) error
}) (*Approval, error) {
	var a Approval
	var createdAt, updatedAt string
	var approvedAt, rejectedAt, expiresAt, effectiveFrom string
	var departmentID, approvedBy, rejectedBy sql.NullString
	err := scanner.Scan(&a.ID, &a.EmployeeID, &a.ResourceID, &a.Operation, &departmentID, &a.Reason, &a.Status,
		&a.RequestedBy, &approvedBy, &rejectedBy, &approvedAt, &rejectedAt, &expiresAt, &effectiveFrom, &createdAt, &updatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan approval: %w", err)
	}
	if departmentID.Valid {
		a.DepartmentID = departmentID.String
	}
	if approvedBy.Valid {
		a.ApprovedBy = approvedBy.String
	}
	if rejectedBy.Valid {
		a.RejectedBy = rejectedBy.String
	}

	a.CreatedAt, err = time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	a.UpdatedAt, err = time.Parse(time.RFC3339, updatedAt)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}

	if approvedAt != "" {
		a.ApprovedAt, err = time.Parse(time.RFC3339, approvedAt)
		if err != nil {
			return nil, fmt.Errorf("parse approved_at: %w", err)
		}
	}
	if rejectedAt != "" {
		a.RejectedAt, err = time.Parse(time.RFC3339, rejectedAt)
		if err != nil {
			return nil, fmt.Errorf("parse rejected_at: %w", err)
		}
	}
	if expiresAt != "" {
		a.ExpiresAt, err = time.Parse(time.RFC3339, expiresAt)
		if err != nil {
			return nil, fmt.Errorf("parse expires_at: %w", err)
		}
	}
	a.EffectiveFrom, err = time.Parse(time.RFC3339, effectiveFrom)
	if err != nil {
		return nil, fmt.Errorf("parse effective_from: %w", err)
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

func joinConditions(conds []string) string {
	result := conds[0]
	for i := 1; i < len(conds); i++ {
		result += " AND " + conds[i]
	}
	return result
}
