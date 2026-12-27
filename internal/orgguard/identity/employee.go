// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

// Package identity implements employee identity management for OrgGuard.
package identity

import (
	"fmt"
	"time"
)

// Status represents an employee's account status.
type Status string

const (
	// StatusActive means the employee can authenticate and be authorized.
	StatusActive Status = "active"
	// StatusSuspended means the employee cannot authenticate or be authorized.
	StatusSuspended Status = "suspended"
)

// Employee represents an organizational identity.
type Employee struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Email        string    `json:"email,omitempty"`
	DepartmentID string    `json:"department_id,omitempty"`
	Designation  string    `json:"designation,omitempty"`
	Status       Status    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Validate checks that the employee has required fields and a valid status.
func (e *Employee) Validate() error {
	if e.ID == "" {
		return fmt.Errorf("employee ID is required")
	}
	if e.Name == "" {
		return fmt.Errorf("employee name is required")
	}
	switch e.Status {
	case StatusActive, StatusSuspended:
	default:
		return fmt.Errorf("invalid status: %q (must be %q or %q)", e.Status, StatusActive, StatusSuspended)
	}
	return nil
}

// IsActive returns true if the employee status is active.
func (e *Employee) IsActive() bool {
	return e.Status == StatusActive
}

// Now returns the current time. Exposed for testing.
var Now = time.Now
