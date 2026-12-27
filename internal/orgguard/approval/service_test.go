// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package approval

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func tempDBPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, "approval.db")
}

func newTestService(t *testing.T) (*Service, func()) {
	t.Helper()
	path := tempDBPath(t)
	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	svc := NewService(store)
	return svc, func() {
		_ = store.Close()
	}
}

func TestApprovalValidate(t *testing.T) {
	tests := []struct {
		name    string
		approval *Approval
		wantErr bool
	}{
		{
			name: "valid approval",
			approval: &Approval{
				ID:          "a1",
				EmployeeID:  "e1",
				ResourceID:  "r1",
				Operation:   "READ",
				Reason:      "Need access for incident response",
				RequestedBy: "admin",
				Status:      StatusPending,
			},
			wantErr: false,
		},
		{
			name: "missing ID",
			approval: &Approval{
				EmployeeID:  "e1",
				ResourceID:  "r1",
				Operation:   "READ",
				Reason:      "test",
				RequestedBy: "admin",
			},
			wantErr: true,
		},
		{
			name: "missing employee ID",
			approval: &Approval{
				ID:         "a1",
				ResourceID:  "r1",
				Operation:   "READ",
				Reason:      "test",
				RequestedBy: "admin",
			},
			wantErr: true,
		},
		{
			name: "missing reason",
			approval: &Approval{
				ID:          "a1",
				EmployeeID:  "e1",
				ResourceID:  "r1",
				Operation:   "READ",
				RequestedBy: "admin",
			},
			wantErr: true,
		},
		{
			name: "missing requested by",
			approval: &Approval{
				ID:         "a1",
				EmployeeID:  "e1",
				ResourceID:  "r1",
				Operation:   "READ",
				Reason:      "test",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.approval.Validate()
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestApprovalIsActive(t *testing.T) {
	// Approved, not expired
	a := &Approval{
		ID:            "a1",
		EmployeeID:    "e1",
		ResourceID:    "r1",
		Operation:     "READ",
		Status:        StatusApproved,
		EffectiveFrom: time.Now().Add(-time.Hour),
	}
	if !a.IsActive() {
		t.Error("expected active approval to be active")
	}

	// Approved but expired
	a2 := &Approval{
		ID:            "a2",
		EmployeeID:    "e1",
		ResourceID:    "r1",
		Operation:     "READ",
		Status:        StatusApproved,
		EffectiveFrom: time.Now().Add(-2 * time.Hour),
		ExpiresAt:     time.Now().Add(-time.Hour),
	}
	if a2.IsActive() {
		t.Error("expected expired approval to not be active")
	}

	// Approved but future effective date
	a3 := &Approval{
		ID:            "a3",
		EmployeeID:    "e1",
		ResourceID:    "r1",
		Operation:     "READ",
		Status:        StatusApproved,
		EffectiveFrom: time.Now().Add(time.Hour),
	}
	if a3.IsActive() {
		t.Error("expected future-effective approval to not be active")
	}

	// Not approved
	a4 := &Approval{
		ID:            "a4",
		EmployeeID:    "e1",
		ResourceID:    "r1",
		Operation:     "READ",
		Status:        StatusPending,
		EffectiveFrom: time.Now().Add(-time.Hour),
	}
	if a4.IsActive() {
		t.Error("expected pending approval to not be active")
	}

	// Revoked
	a5 := &Approval{
		ID:            "a5",
		EmployeeID:    "e1",
		ResourceID:    "r1",
		Operation:     "READ",
		Status:        StatusRevoked,
		EffectiveFrom: time.Now().Add(-time.Hour),
	}
	if a5.IsActive() {
		t.Error("expected revoked approval to not be active")
	}
}

func TestServiceCreateAndGetApproval(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	approval := &Approval{
		ID:            "a1",
		EmployeeID:    "e1",
		ResourceID:    "r1",
		Operation:     "READ",
		DepartmentID:  "dept-1",
		Reason:        "Need access for incident response",
		RequestedBy:   "admin",
		Status:        StatusPending,
		EffectiveFrom: time.Now(),
	}
	if err := svc.CreateRequest(ctx, approval); err != nil {
		t.Fatalf("failed to create approval: %v", err)
	}

	got, err := svc.GetRequest(ctx, "a1")
	if err != nil {
		t.Fatalf("failed to get approval: %v", err)
	}

	if got.ID != "a1" {
		t.Errorf("expected ID a1, got %q", got.ID)
	}
	if got.EmployeeID != "e1" {
		t.Errorf("expected employee e1, got %q", got.EmployeeID)
	}
	if got.Status != StatusPending {
		t.Errorf("expected status pending, got %q", got.Status)
	}
}

func TestServiceCreateApprovalDuplicate(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	approval := &Approval{
		ID:          "a1",
		EmployeeID:  "e1",
		ResourceID:  "r1",
		Operation:   "READ",
		Reason:      "test",
		RequestedBy: "admin",
	}
	if err := svc.CreateRequest(ctx, approval); err != nil {
		t.Fatalf("failed to create approval: %v", err)
	}

	dup := &Approval{
		ID:          "a1",
		EmployeeID:  "e1",
		ResourceID:  "r1",
		Operation:   "READ",
		Reason:      "test2",
		RequestedBy: "admin",
	}
	err := svc.CreateRequest(ctx, dup)
	if !IsDuplicate(err) {
		t.Fatalf("expected duplicate error, got %v", err)
	}
}

func TestServiceListApprovals(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	for i := 0; i < 3; i++ {
		approval := &Approval{
			ID:          fmt.Sprintf("a%d", i),
			EmployeeID:  "e1",
			ResourceID:  fmt.Sprintf("r%d", i),
			Operation:   "READ",
			Reason:      "test",
			RequestedBy: "admin",
		}
		if err := svc.CreateRequest(ctx, approval); err != nil {
			t.Fatalf("failed to create approval: %v", err)
		}
	}

	approvals, err := svc.ListRequests(ctx, "e1", StatusPending)
	if err != nil {
		t.Fatalf("failed to list approvals: %v", err)
	}
	if len(approvals) != 3 {
		t.Fatalf("expected 3 approvals, got %d", len(approvals))
	}

	// Filter by status (approved - none exist yet)
	approved, err := svc.ListRequests(ctx, "e1", StatusApproved)
	if err != nil {
		t.Fatalf("failed to list approved approvals: %v", err)
	}
	if len(approved) != 0 {
		t.Fatalf("expected 0 approved approvals, got %d", len(approved))
	}
}

func TestServiceApproveRequest(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	approval := &Approval{
		ID:            "a1",
		EmployeeID:    "e1",
		ResourceID:    "r1",
		Operation:     "READ",
		Reason:        "test",
		RequestedBy:   "requester",
		Status:        StatusPending,
		EffectiveFrom: time.Now(),
	}
	if err := svc.CreateRequest(ctx, approval); err != nil {
		t.Fatalf("failed to create approval: %v", err)
	}

	// Approve with a different user
	if err := svc.ApproveRequest(ctx, "a1", "approver", time.Now().Add(24*time.Hour)); err != nil {
		t.Fatalf("failed to approve request: %v", err)
	}

	got, err := svc.GetRequest(ctx, "a1")
	if err != nil {
		t.Fatalf("failed to get approval: %v", err)
	}
	if got.Status != StatusApproved {
		t.Errorf("expected status approved, got %q", got.Status)
	}
	if got.ApprovedBy != "approver" {
		t.Errorf("expected approved_by approver, got %q", got.ApprovedBy)
	}
	if got.ApprovedAt.IsZero() {
		t.Error("expected ApprovedAt to be set")
	}
}

func TestServiceApproveRequestSelfApproval(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	approval := &Approval{
		ID:          "a1",
		EmployeeID:  "e1",
		ResourceID:  "r1",
		Operation:   "READ",
		Reason:      "test",
		RequestedBy: "requester",
	}
	if err := svc.CreateRequest(ctx, approval); err != nil {
		t.Fatalf("failed to create approval: %v", err)
	}

	// Requester trying to approve their own request
	err := svc.ApproveRequest(ctx, "a1", "requester", time.Now())
	if err == nil {
		t.Fatal("expected error for self-approval")
	}
}

func TestServiceRejectRequest(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	approval := &Approval{
		ID:          "a1",
		EmployeeID:  "e1",
		ResourceID:  "r1",
		Operation:   "READ",
		Reason:      "test",
		RequestedBy: "requester",
	}
	if err := svc.CreateRequest(ctx, approval); err != nil {
		t.Fatalf("failed to create approval: %v", err)
	}

	if err := svc.RejectRequest(ctx, "a1", "approver", "not justified"); err != nil {
		t.Fatalf("failed to reject request: %v", err)
	}

	got, err := svc.GetRequest(ctx, "a1")
	if err != nil {
		t.Fatalf("failed to get approval: %v", err)
	}
	if got.Status != StatusRejected {
		t.Errorf("expected status rejected, got %q", got.Status)
	}
	if got.RejectedBy != "approver" {
		t.Errorf("expected rejected_by approver, got %q", got.RejectedBy)
	}
}

func TestServiceRevokeRequest(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	approval := &Approval{
		ID:            "a1",
		EmployeeID:    "e1",
		ResourceID:    "r1",
		Operation:     "READ",
		Reason:        "test",
		RequestedBy:   "requester",
		Status:        StatusPending,
		EffectiveFrom: time.Now(),
	}
	if err := svc.CreateRequest(ctx, approval); err != nil {
		t.Fatalf("failed to create approval: %v", err)
	}

	// Revoke a pending request
	if err := svc.RevokeRequest(ctx, "a1", "admin"); err != nil {
		t.Fatalf("failed to revoke request: %v", err)
	}

	got, err := svc.GetRequest(ctx, "a1")
	if err != nil {
		t.Fatalf("failed to get approval: %v", err)
	}
	if got.Status != StatusRevoked {
		t.Errorf("expected status revoked, got %q", got.Status)
	}

	// Revoking an already-revoked request should fail
	err = svc.RevokeRequest(ctx, "a1", "admin")
	if err == nil {
		t.Fatal("expected error for revoking already-terminal request")
	}
}

func TestServiceExpireExpired(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	// Expired approval
	expired := &Approval{
		ID:            "a1",
		EmployeeID:    "e1",
		ResourceID:    "r1",
		Operation:     "READ",
		Reason:        "test",
		RequestedBy:   "admin",
		Status:        StatusApproved,
		EffectiveFrom: time.Now().Add(-2 * time.Hour),
		ExpiresAt:     time.Now().Add(-time.Hour),
	}
	if err := svc.CreateRequest(ctx, expired); err != nil {
		t.Fatalf("failed to create approval: %v", err)
	}

	// Active approval
	active := &Approval{
		ID:            "a2",
		EmployeeID:    "e1",
		ResourceID:    "r1",
		Operation:     "READ",
		Reason:        "test",
		RequestedBy:   "admin",
		Status:        StatusApproved,
		EffectiveFrom: time.Now().Add(-time.Hour),
		ExpiresAt:     time.Now().Add(24 * time.Hour),
	}
	if err := svc.CreateRequest(ctx, active); err != nil {
		t.Fatalf("failed to create approval: %v", err)
	}

	if err := svc.ExpireExpired(ctx); err != nil {
		t.Fatalf("failed to expire expired approvals: %v", err)
	}

	e1, err := svc.GetRequest(ctx, "a1")
	if err != nil {
		t.Fatalf("failed to get approval a1: %v", err)
	}
	if e1.Status != StatusExpired {
		t.Errorf("expected status expired, got %q", e1.Status)
	}

	e2, err := svc.GetRequest(ctx, "a2")
	if err != nil {
		t.Fatalf("failed to get approval a2: %v", err)
	}
	if e2.Status != StatusApproved {
		t.Errorf("expected status approved, got %q", e2.Status)
	}
}

func TestServiceIsApprovalActive(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	// No approval exists
	active, err := svc.IsApprovalActive(ctx, "e1", "r1", "READ")
	if err != nil {
		t.Fatalf("failed to check approval active: %v", err)
	}
	if active {
		t.Error("expected no active approval")
	}

	// Create and approve an approval
	approval := &Approval{
		ID:            "a1",
		EmployeeID:    "e1",
		ResourceID:    "r1",
		Operation:     "READ",
		Reason:        "test",
		RequestedBy:   "admin",
		Status:        StatusApproved,
		EffectiveFrom: time.Now(),
		ExpiresAt:     time.Now().Add(24 * time.Hour),
	}
	if err := svc.CreateRequest(ctx, approval); err != nil {
		t.Fatalf("failed to create approval: %v", err)
	}

	active, err = svc.IsApprovalActive(ctx, "e1", "r1", "READ")
	if err != nil {
		t.Fatalf("failed to check approval active: %v", err)
	}
	if !active {
		t.Error("expected active approval")
	}

	// Different resource should not be active
	active, err = svc.IsApprovalActive(ctx, "e1", "r2", "READ")
	if err != nil {
		t.Fatalf("failed to check approval active: %v", err)
	}
	if active {
		t.Error("expected no active approval for different resource")
	}
}

func TestApprovalStatusIsTerminal(t *testing.T) {
	if !StatusApproved.IsTerminal() {
		t.Error("expected approved to be terminal")
	}
	if !StatusRejected.IsTerminal() {
		t.Error("expected rejected to be terminal")
	}
	if !StatusExpired.IsTerminal() {
		t.Error("expected expired to be terminal")
	}
	if !StatusRevoked.IsTerminal() {
		t.Error("expected revoked to be terminal")
	}
	if StatusPending.IsTerminal() {
		t.Error("expected pending to not be terminal")
	}
}

func TestStoreErrors(t *testing.T) {
	if !IsNotFound(ErrNotFound) {
		t.Error("IsNotFound should return true for ErrNotFound")
	}
	if IsNotFound(ErrDuplicate) {
		t.Error("IsNotFound should return false for ErrDuplicate")
	}
	if !IsDuplicate(ErrDuplicate) {
		t.Error("IsDuplicate should return true for ErrDuplicate")
	}
	if IsDuplicate(ErrNotFound) {
		t.Error("IsDuplicate should return false for ErrNotFound")
	}
}
