// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package task

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore persists chat tasks in the shared OrgGuard SQLite database.
type SQLiteStore struct {
	db     *sql.DB
	path   string
	closed bool
}

// NewSQLiteStore opens or creates the task table in the SQLite database at path.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create task store directory: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open task store: %w", err)
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=FULL",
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
		return nil, fmt.Errorf("migrate task store: %w", err)
	}
	return store, nil
}

func (s *SQLiteStore) migrate(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS chat_tasks (
    id            TEXT PRIMARY KEY,
    approval_id   TEXT UNIQUE,
    employee_id   TEXT NOT NULL,
    department_id TEXT,
    prompt        TEXT NOT NULL,
    plan_json     TEXT NOT NULL,
    status        TEXT NOT NULL,
    result_json   TEXT,
    error         TEXT,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS chat_messages (
    id          TEXT PRIMARY KEY,
    employee_id TEXT NOT NULL,
    role        TEXT NOT NULL,
    content     TEXT NOT NULL,
    timestamp   TEXT NOT NULL,
    task_id     TEXT,
    approval_id TEXT,
    verdict     TEXT,
    reason      TEXT
);
CREATE INDEX IF NOT EXISTS idx_chat_tasks_employee ON chat_tasks(employee_id);
CREATE INDEX IF NOT EXISTS idx_chat_tasks_approval ON chat_tasks(approval_id);
CREATE INDEX IF NOT EXISTS idx_chat_tasks_status ON chat_tasks(status);
CREATE INDEX IF NOT EXISTS idx_chat_messages_employee ON chat_messages(employee_id);
CREATE INDEX IF NOT EXISTS idx_chat_messages_timestamp ON chat_messages(timestamp);
`
	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return err
	}
	return nil
}

const timeLayout = time.RFC3339Nano

func (s *SQLiteStore) Create(ctx context.Context, t *Task) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO chat_tasks (id, approval_id, employee_id, department_id, prompt, plan_json, status, result_json, error, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, nullStr(t.ApprovalID), t.EmployeeID, nullStr(t.DepartmentID), t.Prompt, t.PlanJSON,
		string(t.Status), nullStr(t.ResultJSON), nullStr(t.Error),
		t.CreatedAt.Format(timeLayout), t.UpdatedAt.Format(timeLayout))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return fmt.Errorf("%w: %v", ErrDuplicate, err)
		}
		return err
	}
	return nil
}

func (s *SQLiteStore) Get(ctx context.Context, id string) (*Task, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, approval_id, employee_id, department_id, prompt, plan_json, status, result_json, error, created_at, updated_at
		 FROM chat_tasks WHERE id = ?`, id)
	return scanTask(row)
}

func (s *SQLiteStore) GetByApproval(ctx context.Context, approvalID string) (*Task, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, approval_id, employee_id, department_id, prompt, plan_json, status, result_json, error, created_at, updated_at
		 FROM chat_tasks WHERE approval_id = ?`, approvalID)
	return scanTask(row)
}

func (s *SQLiteStore) List(ctx context.Context, employeeID string, status Status) ([]*Task, error) {
	var sb strings.Builder
	sb.WriteString(`SELECT id, approval_id, employee_id, department_id, prompt, plan_json, status, result_json, error, created_at, updated_at FROM chat_tasks WHERE 1=1`)
	args := make([]any, 0, 2)
	if employeeID != "" {
		sb.WriteString(" AND employee_id = ?")
		args = append(args, employeeID)
	}
	if status != "" {
		sb.WriteString(" AND status = ?")
		args = append(args, string(status))
	}
	sb.WriteString(" ORDER BY created_at DESC")
	rows, err := s.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*Task, 0)
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, task)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) Update(ctx context.Context, t *Task) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE chat_tasks SET approval_id=?, status=?, result_json=?, error=?, updated_at=? WHERE id=?`,
		nullStr(t.ApprovalID), string(t.Status), nullStr(t.ResultJSON), nullStr(t.Error),
		t.UpdatedAt.Format(timeLayout), t.ID)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return fmt.Errorf("%w: %v", ErrDuplicate, err)
		}
		return err
	}
	return nil
}

func (s *SQLiteStore) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return s.db.Close()
}

// SaveMessage persists a chat turn for an employee.
func (s *SQLiteStore) SaveMessage(ctx context.Context, m *ChatMessage) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO chat_messages (id, employee_id, role, content, timestamp, task_id, approval_id, verdict, reason)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.EmployeeID, m.Role, m.Content, m.Timestamp.Format(timeLayout),
		nullStr(m.TaskID), nullStr(m.ApprovalID), nullStr(m.Verdict), nullStr(m.Reason),
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return fmt.Errorf("%w: %v", ErrDuplicate, err)
		}
		return err
	}
	return nil
}

// LoadMessages returns all chat turns for an employee, oldest first.
func (s *SQLiteStore) LoadMessages(ctx context.Context, employeeID string) ([]*ChatMessage, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, employee_id, role, content, timestamp, task_id, approval_id, verdict, reason
		 FROM chat_messages WHERE employee_id = ? ORDER BY timestamp ASC, id ASC`,
		employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*ChatMessage, 0)
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ChatMessage represents a single chat turn stored for an employee.
type ChatMessage struct {
	ID        string    `json:"id"`
	EmployeeID string   `json:"employee_id"`
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	Timestamp time.Time `json:"timestamp"`
	TaskID    string    `json:"task_id,omitempty"`
	ApprovalID string   `json:"approval_id,omitempty"`
	Verdict   string    `json:"verdict,omitempty"`
	Reason    string    `json:"reason,omitempty"`
}

type scanner interface {
	Scan(dest ...any) error
}

func scanTask(row scanner) (*Task, error) {
	var t Task
	var approvalID, deptID, resultJSON, errText, createdAt, updatedAt sql.NullString
	var status string
	err := row.Scan(&t.ID, &approvalID, &t.EmployeeID, &deptID, &t.Prompt, &t.PlanJSON,
		&status, &resultJSON, &errText, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.ApprovalID = approvalID.String
	t.DepartmentID = deptID.String
	t.Status = Status(status)
	t.ResultJSON = resultJSON.String
	t.Error = errText.String
	t.CreatedAt = parseTime(createdAt.String)
	t.UpdatedAt = parseTime(updatedAt.String)
	return &t, nil
}

func scanMessage(row scanner) (*ChatMessage, error) {
	var m ChatMessage
	var taskID, approvalID, verdict, reason, timestamp sql.NullString
	err := row.Scan(&m.ID, &m.EmployeeID, &m.Role, &m.Content, &timestamp, &taskID, &approvalID, &verdict, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if timestamp.Valid {
		m.Timestamp = parseTime(timestamp.String)
	}
	m.TaskID = taskID.String
	m.ApprovalID = approvalID.String
	m.Verdict = verdict.String
	m.Reason = reason.String
	return &m, nil
}

func parseTime(s string) time.Time {
	t, err := time.Parse(timeLayout, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}
