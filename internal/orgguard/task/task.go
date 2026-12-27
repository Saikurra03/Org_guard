// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

// Package task persists pending chat execution context correlated with
// OrgGuard approval requests so an approved request can resume its original
// workflow after approval, rejection, expiration, or service restart.
package task

import (
	"fmt"
	"time"
)

// Status represents the lifecycle state of a pending chat task.
type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusRunning  Status = "running"
	StatusCompleted Status = "completed"
	StatusFailed   Status = "failed"
	StatusRejected Status = "rejected"
	StatusExpired  Status = "expired"
	StatusRevoked  Status = "revoked"
)

// Task stores the original request and execution context for an approval-gated
// chat operation.
type Task struct {
	ID           string          `json:"id"`
	ApprovalID   string          `json:"approval_id,omitempty"`
	EmployeeID   string          `json:"employee_id"`
	DepartmentID string          `json:"department_id"`
	Prompt       string          `json:"prompt"`
	PlanJSON     string          `json:"plan_json"`
	Status       Status          `json:"status"`
	ResultJSON   string          `json:"result_json,omitempty"`
	Error        string          `json:"error,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// Validate checks required fields and status.
func (t *Task) Validate() error {
	if t.EmployeeID == "" {
		return fmt.Errorf("employee_id is required")
	}
	if t.Prompt == "" {
		return fmt.Errorf("prompt is required")
	}
	if t.Status == "" {
		t.Status = StatusPending
	}
	switch t.Status {
	case StatusPending, StatusApproved, StatusRunning, StatusCompleted,
		StatusFailed, StatusRejected, StatusExpired, StatusRevoked:
	default:
		return fmt.Errorf("invalid task status: %q", t.Status)
	}
	return nil
}

// IsTerminal reports whether the task can no longer be executed.
func (t *Task) IsTerminal() bool {
	switch t.Status {
	case StatusCompleted, StatusFailed, StatusRejected, StatusExpired, StatusRevoked:
		return true
	default:
		return false
	}
}

// Now is exposed for tests.
var Now = time.Now
