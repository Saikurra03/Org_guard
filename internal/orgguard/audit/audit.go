// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

// Package audit implements OrgGuard-specific audit logging.
// It records organizational authorization decisions with full context
// (employee, department, role, resource, operation, decision, reason)
// to the existing Pipelock flight recorder and emit sinks.
package audit

import (
	"context"
	"time"
)

// Entry represents a single OrgGuard audit event.
type Entry struct {
	ID             string    `json:"id"`
	EmployeeID     string    `json:"employee_id"`
	EmployeeName   string    `json:"employee_name,omitempty"`
	DepartmentID   string    `json:"department_id,omitempty"`
	DepartmentName string    `json:"department_name,omitempty"`
	ResourceID     string    `json:"resource_id"`
	ResourceName   string    `json:"resource_name,omitempty"`
	Operation      string    `json:"operation"`
	Decision       string    `json:"decision"` // ALLOW, DENY, REDACT, REQUIRE_APPROVAL
	Reason         string    `json:"reason"`
	Timestamp      time.Time `json:"timestamp"`
	Source         string    `json:"source"` // mcp, api, cli
	Details        string    `json:"details,omitempty"`
	PolicyVersion  string    `json:"policy_version,omitempty"`
}

// IsAllow returns true if the decision was ALLOW.
func (e *Entry) IsAllow() bool {
	return e.Decision == "ALLOW"
}

// IsDeny returns true if the decision was DENY.
func (e *Entry) IsDeny() bool {
	return e.Decision == "DENY"
}

// IsRedact returns true if the decision was REDACT.
func (e *Entry) IsRedact() bool {
	return e.Decision == "REDACT"
}

// IsRequireApproval returns true if the decision was REQUIRE_APPROVAL.
func (e *Entry) IsRequireApproval() bool {
	return e.Decision == "REQUIRE_APPROVAL"
}

// Now returns the current time. Exposed for testing.
var Now = time.Now

// Logger writes OrgGuard audit entries to the underlying audit infrastructure.
type Logger interface {
	// Log writes an audit entry.
	Log(entry Entry) error
	// Close releases any underlying resources.
	Close() error
}

// NoopLogger is a Logger that discards all entries.
type NoopLogger struct{}

func (NoopLogger) Log(entry Entry) error { return nil }
func (NoopLogger) Close() error          { return nil }

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = newError("not found")

// Store is the storage interface for OrgGuard audit entries.
type Store interface {
	// CreateEntry inserts a new audit entry.
	CreateEntry(ctx context.Context, e *Entry) error
	// ListEntries returns audit entries, optionally filtered.
	ListEntries(ctx context.Context, filter EntryFilter) ([]*Entry, error)
	// Close releases any underlying resources.
	Close() error
}

// EntryFilter defines filtering criteria for listing audit entries.
type EntryFilter struct {
	EmployeeID   string
	DepartmentID string
	ResourceID   string
	Decision     string
	StartTime    time.Time
	EndTime      time.Time
	Limit        int
	Offset       int
}

type storeError struct {
	msg string
}

func newError(msg string) error {
	return &storeError{msg: msg}
}

func (e *storeError) Error() string {
	return e.msg
}

func (e *storeError) Is(target error) bool {
	t, ok := target.(*storeError)
	return ok && e.msg == t.msg
}

func IsNotFound(err error) bool {
	return err != nil && err.Error() == ErrNotFound.Error()
}
