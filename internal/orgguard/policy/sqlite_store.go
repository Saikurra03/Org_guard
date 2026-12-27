// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore persists versioned policies in the shared OrgGuard database.
type SQLiteStore struct {
	db     *sql.DB
	closed bool
}

// NewSQLiteStore opens (or creates) the policy tables at path and seeds
// fail-closed baseline policies when no policies exist.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create policy directory: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open policy store: %w", err)
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL", "PRAGMA synchronous=FULL", "PRAGMA busy_timeout=5000",
	} {
		if _, err := db.ExecContext(context.Background(), pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("set pragma %q: %w", pragma, err)
		}
	}
	s := &SQLiteStore{db: db}
	if err := s.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate policy store: %w", err)
	}
	return s, nil
}

func (s *SQLiteStore) migrate(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS org_policies (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    description   TEXT,
    effect        TEXT NOT NULL,
    subject_dept  TEXT,
    subject_role  TEXT,
    resource_id   TEXT,
    operation     TEXT,
    approvable    INTEGER NOT NULL DEFAULT 0,
    row_scope     TEXT,
    field_scope   TEXT,
    priority      INTEGER NOT NULL DEFAULT 0,
    enabled       INTEGER NOT NULL DEFAULT 1,
    version       INTEGER NOT NULL DEFAULT 1,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS org_policy_versions (
    version       INTEGER PRIMARY KEY,
    snapshot_json TEXT NOT NULL,
    changed_by    TEXT NOT NULL,
    reason        TEXT NOT NULL,
    created_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_org_policies_version ON org_policies(version, enabled);
`
	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return err
	}
	var count int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM org_policies").Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		return s.seedBaseline(ctx)
	}
	return nil
}

func (s *SQLiteStore) seedBaseline(ctx context.Context) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	policies := baselinePolicies(1)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, p := range policies {
		_, err := tx.ExecContext(ctx, insertSQL,
			p.ID, p.Name, p.Description, string(p.Effect), p.SubjectDept, p.SubjectRole,
			p.ResourceID, p.Operation, boolInt(p.Approvable), string(p.RowScope), string(p.FieldScope),
			p.Priority, 1, p.Version, now, now)
		if err != nil {
			return err
		}
	}
	snap, _ := json.Marshal(policies)
	if _, err := tx.ExecContext(ctx,
		"INSERT OR IGNORE INTO org_policy_versions (version, snapshot_json, changed_by, reason, created_at) VALUES (?, ?, ?, ?, ?)",
		1, string(snap), "system", "initial fail-closed baseline", now); err != nil {
		return err
	}
	return tx.Commit()
}

const insertSQL = `INSERT INTO org_policies
 (id, name, description, effect, subject_dept, subject_role, resource_id, operation,
  approvable, row_scope, field_scope, priority, enabled, version, created_at, updated_at)
 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// CurrentVersion returns the highest policy version present.
func (s *SQLiteStore) CurrentVersion(ctx context.Context) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM org_policies WHERE enabled = 1").Scan(&v)
	return v, err
}

// Evaluate returns the highest-priority enabled policy matching the subject and action.
func (s *SQLiteStore) Evaluate(ctx context.Context, departmentID, roleName, resourceID, operation string) (*Decision, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, description, effect, subject_dept, subject_role, resource_id, operation,
		 approvable, row_scope, field_scope, priority, enabled, version, created_at, updated_at
		 FROM org_policies WHERE enabled = 1
		 ORDER BY priority DESC, version DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	op := strings.ToUpper(operation)
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err != nil {
			return nil, err
		}
		if p.SubjectDept != "" && p.SubjectDept != departmentID {
			continue
		}
		if p.SubjectRole != "" && p.SubjectRole != roleName {
			continue
		}
		if p.ResourceID != "" && p.ResourceID != resourceID {
			continue
		}
		if p.Operation != "" && strings.ToUpper(p.Operation) != op {
			continue
		}
		return &Decision{
			Effect: p.Effect, Approvable: p.Approvable,
			RowScope: p.RowScope, FieldScope: p.FieldScope,
			PolicyID: p.ID, Version: p.Version,
			Reason: fmt.Sprintf("policy %s (%s) effect=%s", p.ID, p.Name, p.Effect),
		}, nil
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Fail closed when no enabled policy matches.
	return &Decision{
		Effect: EffectDeny, Approvable: false, RowScope: RowScopeNone,
		Reason: "no enabled policy permits this department/resource/operation (fail-closed)",
	}, nil
}

// List returns all stored policies, optionally filtered to the current version.
func (s *SQLiteStore) List(ctx context.Context, currentOnly bool) ([]*Policy, error) {
	query := `SELECT id, name, description, effect, subject_dept, subject_role, resource_id,
	 operation, approvable, row_scope, field_scope, priority, enabled, version, created_at, updated_at
	 FROM org_policies`
	if currentOnly {
		query += " WHERE enabled = 1 AND version = (SELECT COALESCE(MAX(version), 1) FROM org_policies WHERE enabled = 1)"
	}
	query += " ORDER BY priority DESC, id ASC"
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*Policy, 0)
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Save writes a new policy at a new version with a version snapshot and audit reason.
func (s *SQLiteStore) Save(ctx context.Context, p *Policy, changedBy, reason string) error {
	if err := p.Validate(); err != nil {
		return err
	}
	v, err := s.CurrentVersion(ctx)
	if err != nil {
		return err
	}
	p.Version = v + 1
	p.Enabled = true
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now().UTC()
	}
	p.UpdatedAt = time.Now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, insertSQL,
		p.ID, p.Name, p.Description, string(p.Effect), p.SubjectDept, p.SubjectRole,
		p.ResourceID, p.Operation, boolInt(p.Approvable), string(p.RowScope), string(p.FieldScope),
		p.Priority, 1, p.Version, p.CreatedAt.Format(time.RFC3339Nano), now); err != nil {
		return err
	}
	all, err := s.listTx(ctx, tx)
	if err != nil {
		return err
	}
	snap, _ := json.Marshal(all)
	if _, err := tx.ExecContext(ctx,
		"INSERT OR REPLACE INTO org_policy_versions (version, snapshot_json, changed_by, reason, created_at) VALUES (?, ?, ?, ?, ?)",
		p.Version, string(snap), changedBy, reason, now); err != nil {
		return err
	}
	return tx.Commit()
}

// Disable deactivates a policy at a new version.
func (s *SQLiteStore) Disable(ctx context.Context, id, changedBy, reason string) error {
	v, err := s.CurrentVersion(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.db.ExecContext(ctx, "UPDATE org_policies SET enabled = 0, version = ?, updated_at = ? WHERE id = ?", v+1, now, id)
	return err
}

func (s *SQLiteStore) listTx(ctx context.Context, tx *sql.Tx) ([]*Policy, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, name, description, effect, subject_dept, subject_role, resource_id,
	 operation, approvable, row_scope, field_scope, priority, enabled, version, created_at, updated_at
	 FROM org_policies WHERE enabled = 1 ORDER BY priority DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*Policy, 0)
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

type rowScanner interface{ Scan(dest ...any) error }

func scanPolicy(row rowScanner) (*Policy, error) {
	var p Policy
	var effect, rowScope, fieldScope, created, updated string
	var approvable, enabled int
	var desc, dept, role, res, op sql.NullString
	err := row.Scan(&p.ID, &p.Name, &desc, &effect, &dept, &role, &res, &op,
		&approvable, &rowScope, &fieldScope, &p.Priority, &enabled, &p.Version, &created, &updated)
	if err != nil {
		return nil, err
	}
	p.Description, p.SubjectDept, p.SubjectRole = desc.String, dept.String, role.String
	p.ResourceID, p.Operation = res.String, op.String
	p.Effect, p.RowScope, p.FieldScope = Effect(effect), RowScope(rowScope), FieldScope(fieldScope)
	p.Approvable, p.Enabled = approvable == 1, enabled == 1
	p.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	p.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return &p, nil
}

// Close releases the database handle.
func (s *SQLiteStore) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return s.db.Close()
}
