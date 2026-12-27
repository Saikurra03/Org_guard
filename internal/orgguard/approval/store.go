// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package approval

import (
	"context"
)

// Store is the storage interface for approval requests.
type Store interface {
	// CreateApproval inserts a new approval request.
	CreateApproval(ctx context.Context, a *Approval) error
	// GetApproval retrieves an approval by ID. Returns ErrNotFound if missing.
	GetApproval(ctx context.Context, id string) (*Approval, error)
	// ListApprovals returns all approvals, optionally filtered by employee and status.
	ListApprovals(ctx context.Context, employeeID string, status Status) ([]*Approval, error)
	// UpdateApproval updates an existing approval (used for approve/reject).
	UpdateApproval(ctx context.Context, a *Approval) error
	// ApprovalExists returns true if an approval with the given ID exists.
	ApprovalExists(ctx context.Context, id string) (bool, error)
	// NextApprovalID returns the next human-readable approval ID (APR-NNN).
	NextApprovalID(ctx context.Context) (string, error)
	// Close releases any underlying resources.
	Close() error
}

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = newError("not found")

// ErrDuplicate is returned when a unique constraint is violated.
var ErrDuplicate = newError("duplicate")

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

func IsDuplicate(err error) bool {
	return err != nil && err.Error() == ErrDuplicate.Error()
}
