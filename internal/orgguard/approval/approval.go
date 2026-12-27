// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

// Package approval implements temporary access elevation workflows for OrgGuard.
// When the authorization engine returns REQUIRE_APPROVAL, an approval request
// is created. An authorized approver can then approve or reject the elevation,
// optionally with an expiration time. Approved elevations grant the employee
// the requested permission for a limited time.
package approval

import (
	"fmt"
	"time"
)

// Status represents the lifecycle state of an approval request.
type Status string

const (
	// StatusPending means the approval request awaits a decision.
	StatusPending Status = "pending"
	// StatusApproved means an approver has granted the elevation.
	StatusApproved Status = "approved"
	// StatusRejected means an approver has denied the elevation.
	StatusRejected Status = "rejected"
	// StatusExpired means the approval expired before being used or revoked.
	StatusExpired Status = "expired"
	// StatusRevoked means the approval was explicitly revoked.
	StatusRevoked Status = "revoked"
)

// IsTerminal returns true if the status is final (no further transitions).
func (s Status) IsTerminal() bool {
	switch s {
	case StatusApproved, StatusRejected, StatusExpired, StatusRevoked:
		return true
	default:
		return false
	}
}

// Approval represents a temporary access elevation request.
type Approval struct {
	ID             string    `json:"id"`
	EmployeeID     string    `json:"employee_id"`
	ResourceID     string    `json:"resource_id"`
	Operation      string    `json:"operation"`
	DepartmentID   string    `json:"department_id,omitempty"`
	Reason         string    `json:"reason"`
	Status         Status    `json:"status"`
	RequestedBy    string    `json:"requested_by"`
	ApprovedBy     string    `json:"approved_by,omitempty"`
	RejectedBy     string    `json:"rejected_by,omitempty"`
	ApprovedAt     time.Time `json:"approved_at,omitempty"`
	RejectedAt     time.Time `json:"rejected_at,omitempty"`
	ExpiresAt      time.Time `json:"expires_at,omitempty"`
	EffectiveFrom  time.Time `json:"effective_from,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// IsActive returns true if the approval is approved and currently within
// its effective window (not expired, not revoked).
func (a *Approval) IsActive() bool {
	if a.Status != StatusApproved {
		return false
	}
	now := Now()
	if now.Before(a.EffectiveFrom) {
		return false
	}
	if !a.ExpiresAt.IsZero() && now.After(a.ExpiresAt) {
		return false
	}
	return true
}

// Validate checks that the approval has required fields.
func (a *Approval) Validate() error {
	if a.ID == "" {
		return fmt.Errorf("approval ID is required")
	}
	if a.EmployeeID == "" {
		return fmt.Errorf("employee ID is required")
	}
	if a.ResourceID == "" {
		return fmt.Errorf("resource ID is required")
	}
	if a.Operation == "" {
		return fmt.Errorf("operation is required")
	}
	if a.Reason == "" {
		return fmt.Errorf("reason is required")
	}
	if a.RequestedBy == "" {
		return fmt.Errorf("requested by is required")
	}
	return nil
}

// Now returns the current time. Exposed for testing.
var Now = time.Now
