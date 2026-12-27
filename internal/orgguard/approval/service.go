// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package approval

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/luckyPipewrench/pipelock/internal/orgguard/audit"
)

// Service implements approval workflow business logic.
// It owns request creation, approval/reject transitions, expiration,
// and integration with the authorization engine.
type Service struct {
	store        Store
	auditLogger  audit.Logger
}

// NewService creates a Service backed by the given Store.
// auditLogger is optional; if nil, audit logging for approval lifecycle
// events is skipped.
func NewService(store Store, auditLogger ...audit.Logger) *Service {
	var al audit.Logger
	if len(auditLogger) > 0 {
		al = auditLogger[0]
	}
	return &Service{store: store, auditLogger: al}
}

func (s *Service) audit(entry audit.Entry) {
	if s.auditLogger != nil {
		_ = s.auditLogger.Log(entry)
	}
}

// CreateRequest creates a new pending approval request.
// Returns ErrDuplicate if an equivalent non-terminal request already exists.
func (s *Service) CreateRequest(ctx context.Context, a *Approval) error {
	if a == nil {
		return fmt.Errorf("approval is required")
	}

	a.ID = strings.TrimSpace(a.ID)
	a.EmployeeID = strings.TrimSpace(a.EmployeeID)
	a.ResourceID = strings.TrimSpace(a.ResourceID)
	a.Operation = strings.TrimSpace(a.Operation)
	a.DepartmentID = strings.TrimSpace(a.DepartmentID)
	a.Reason = strings.TrimSpace(a.Reason)
	a.RequestedBy = strings.TrimSpace(a.RequestedBy)

	// Auto-generate a human-readable approval ID (APR-NNN) if not provided.
	if a.ID == "" {
		generatedID, err := s.store.NextApprovalID(ctx)
		if err != nil {
			return fmt.Errorf("generate approval ID: %w", err)
		}
		a.ID = generatedID
	}

	if err := a.Validate(); err != nil {
		return fmt.Errorf("validation: %w", err)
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

	now := Now()
	a.CreatedAt = now
	a.UpdatedAt = now
	if a.Status == "" {
		a.Status = StatusPending
	}
	if a.EffectiveFrom.IsZero() {
		a.EffectiveFrom = now
	}

	exists, err := s.store.ApprovalExists(ctx, a.ID)
	if err != nil {
		return fmt.Errorf("check approval existence: %w", err)
	}
	if exists {
		return ErrDuplicate
	}

	if err := s.store.CreateApproval(ctx, a); err != nil {
		return fmt.Errorf("create approval: %w", err)
	}

	s.audit(audit.Entry{
		ID:             a.ID,
		EmployeeID:     a.EmployeeID,
		DepartmentID:   a.DepartmentID,
		ResourceID:     a.ResourceID,
		Operation:      a.Operation,
		Decision:       "REQUIRE_APPROVAL",
		Reason:         a.Reason,
		Timestamp:      a.CreatedAt,
		Source:         "approval_service",
		Details:        "approval request created by " + a.RequestedBy,
		PolicyVersion:  "",
	})

	return nil
}

// GetRequest retrieves an approval request by ID.
func (s *Service) GetRequest(ctx context.Context, id string) (*Approval, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("approval ID is required")
	}

	a, err := s.store.GetApproval(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get approval: %w", err)
	}
	return a, nil
}

// ListRequests returns all approval requests, optionally filtered.
func (s *Service) ListRequests(ctx context.Context, employeeID string, status Status) ([]*Approval, error) {
	approvals, err := s.store.ListApprovals(ctx, employeeID, status)
	if err != nil {
		return nil, fmt.Errorf("list approvals: %w", err)
	}
	return approvals, nil
}

// ApproveRequest approves a pending approval request.
// The approver must be different from the requester (no self-approval).
func (s *Service) ApproveRequest(ctx context.Context, id, approverID string, expiresAt time.Time) error {
	id = strings.TrimSpace(id)
	approverID = strings.TrimSpace(approverID)
	if id == "" {
		return fmt.Errorf("approval ID is required")
	}
	if approverID == "" {
		return fmt.Errorf("approver ID is required")
	}

	a, err := s.store.GetApproval(ctx, id)
	if err != nil {
		return fmt.Errorf("get approval: %w", err)
	}

	if a.Status != StatusPending {
		return fmt.Errorf("approval %q is not pending (status: %s)", id, a.Status)
	}
	if a.RequestedBy == approverID {
		return fmt.Errorf("requester cannot approve their own request")
	}

	a.Status = StatusApproved
	a.ApprovedBy = approverID
	a.ApprovedAt = Now()
	if !expiresAt.IsZero() {
		a.ExpiresAt = expiresAt
	}
	a.UpdatedAt = Now()

	if err := s.store.UpdateApproval(ctx, a); err != nil {
		return fmt.Errorf("approve request: %w", err)
	}

	s.audit(audit.Entry{
		ID:             a.ID,
		EmployeeID:     a.EmployeeID,
		DepartmentID:   a.DepartmentID,
		ResourceID:     a.ResourceID,
		Operation:      a.Operation,
		Decision:       "ALLOW",
		Reason:         "approval granted by " + approverID,
		Timestamp:      a.ApprovedAt,
		Source:         "approval_service",
		Details:        "approved by " + approverID,
		PolicyVersion:  "",
	})

	return nil
}

// RejectRequest rejects a pending approval request.
// The approver must be different from the requester.
func (s *Service) RejectRequest(ctx context.Context, id, approverID, reason string) error {
	id = strings.TrimSpace(id)
	approverID = strings.TrimSpace(approverID)
	reason = strings.TrimSpace(reason)
	if id == "" {
		return fmt.Errorf("approval ID is required")
	}
	if approverID == "" {
		return fmt.Errorf("approver ID is required")
	}

	a, err := s.store.GetApproval(ctx, id)
	if err != nil {
		return fmt.Errorf("get approval: %w", err)
	}

	if a.Status != StatusPending {
		return fmt.Errorf("approval %q is not pending (status: %s)", id, a.Status)
	}
	if a.RequestedBy == approverID {
		return fmt.Errorf("requester cannot reject their own request")
	}

	a.Status = StatusRejected
	a.RejectedBy = approverID
	a.RejectedAt = Now()
	a.UpdatedAt = Now()

	if err := s.store.UpdateApproval(ctx, a); err != nil {
		return fmt.Errorf("reject request: %w", err)
	}

	s.audit(audit.Entry{
		ID:             a.ID,
		EmployeeID:     a.EmployeeID,
		DepartmentID:   a.DepartmentID,
		ResourceID:     a.ResourceID,
		Operation:      a.Operation,
		Decision:       "DENY",
		Reason:         "approval rejected by " + approverID + ": " + reason,
		Timestamp:      a.RejectedAt,
		Source:         "approval_service",
		Details:        "rejected by " + approverID,
		PolicyVersion:  "",
	})

	return nil
}

// RevokeRequest revokes an approved or pending approval request.
func (s *Service) RevokeRequest(ctx context.Context, id, revokedBy string) error {
	id = strings.TrimSpace(id)
	revokedBy = strings.TrimSpace(revokedBy)
	if id == "" {
		return fmt.Errorf("approval ID is required")
	}
	if revokedBy == "" {
		return fmt.Errorf("revoked by is required")
	}

	a, err := s.store.GetApproval(ctx, id)
	if err != nil {
		return fmt.Errorf("get approval: %w", err)
	}

	if a.Status.IsTerminal() {
		return fmt.Errorf("approval %q is already terminal (status: %s)", id, a.Status)
	}

	a.Status = StatusRevoked
	a.RejectedBy = revokedBy
	a.RejectedAt = Now()
	a.UpdatedAt = Now()

	if err := s.store.UpdateApproval(ctx, a); err != nil {
		return fmt.Errorf("revoke request: %w", err)
	}

	s.audit(audit.Entry{
		ID:             a.ID,
		EmployeeID:     a.EmployeeID,
		DepartmentID:   a.DepartmentID,
		ResourceID:     a.ResourceID,
		Operation:      a.Operation,
		Decision:       "DENY",
		Reason:         "approval revoked by " + revokedBy,
		Timestamp:      a.RejectedAt,
		Source:         "approval_service",
		Details:        "revoked by " + revokedBy,
		PolicyVersion:  "",
	})

	return nil
}

// ExpireExpired transitions expired approved requests to expired status.
func (s *Service) ExpireExpired(ctx context.Context) error {
	approvals, err := s.store.ListApprovals(ctx, "", StatusApproved)
	if err != nil {
		return fmt.Errorf("list approvals: %w", err)
	}

	now := Now()
	for _, a := range approvals {
		if !a.ExpiresAt.IsZero() && now.After(a.ExpiresAt) {
			a.Status = StatusExpired
			a.UpdatedAt = now
			if err := s.store.UpdateApproval(ctx, a); err != nil {
				return fmt.Errorf("expire approval %q: %w", a.ID, err)
			}
		}
	}
	return nil
}

// IsApprovalActive returns true if there is an active (approved, non-expired)
// approval for the given employee/resource/operation.
func (s *Service) IsApprovalActive(ctx context.Context, employeeID, resourceID, operation string) (bool, error) {
	employeeID = strings.TrimSpace(employeeID)
	resourceID = strings.TrimSpace(resourceID)
	operation = strings.TrimSpace(operation)

	approvals, err := s.store.ListApprovals(ctx, employeeID, StatusApproved)
	if err != nil {
		return false, fmt.Errorf("list approvals: %w", err)
	}

	now := Now()
	for _, a := range approvals {
		if a.ResourceID != resourceID || a.Operation != operation {
			continue
		}
		if now.Before(a.EffectiveFrom) {
			continue
		}
		if !a.ExpiresAt.IsZero() && now.After(a.ExpiresAt) {
			continue
		}
		return true, nil
	}
	return false, nil
}

// Close releases the underlying store.
func (s *Service) Close() error {
	return s.store.Close()
}
