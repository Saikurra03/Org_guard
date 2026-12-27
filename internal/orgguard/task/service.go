// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package task

import (
	"context"
	"errors"
	"fmt"

	"github.com/luckyPipewrench/pipelock/internal/orgguard/approval"
)

// ErrNotFound is returned when a task does not exist.
var ErrNotFound = errors.New("task not found")

// ErrDuplicate is returned when a task for the same approval already exists.
var ErrDuplicate = errors.New("duplicate task")

// ErrConflict is returned when an invalid state transition is attempted.
var ErrConflict = errors.New("task state conflict")

// Store defines task persistence operations.
type Store interface {
	Create(ctx context.Context, t *Task) error
	Get(ctx context.Context, id string) (*Task, error)
	GetByApproval(ctx context.Context, approvalID string) (*Task, error)
	List(ctx context.Context, employeeID string, status Status) ([]*Task, error)
	Update(ctx context.Context, t *Task) error
	Close() error
}

// Service manages pending chat tasks.
type Service struct {
	store Store
}

// NewService creates a task service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Create validates and persists a new pending task.
func (s *Service) Create(ctx context.Context, t *Task) error {
	if err := t.Validate(); err != nil {
		return err
	}
	if t.ID == "" {
		t.ID = fmt.Sprintf("task-%d", Now().UnixNano())
	}
	now := Now()
	if t.CreatedAt.IsZero() {
		t.CreatedAt = now
	}
	t.UpdatedAt = now
	if err := s.store.Create(ctx, t); err != nil {
		if IsDuplicate(err) {
			return ErrDuplicate
		}
		return err
	}
	return nil
}

// Get returns a task by ID.
func (s *Service) Get(ctx context.Context, id string) (*Task, error) {
	return s.store.Get(ctx, id)
}

// GetByApproval returns the task correlated with an APR-XXXX approval.
func (s *Service) GetByApproval(ctx context.Context, approvalID string) (*Task, error) {
	return s.store.GetByApproval(ctx, approvalID)
}

// List returns tasks filtered by employee and status.
func (s *Service) List(ctx context.Context, employeeID string, status Status) ([]*Task, error) {
	return s.store.List(ctx, employeeID, status)
}

// Transition atomically updates a task's status when the transition is valid.
// It prevents duplicate execution of completed/running tasks.
func (s *Service) Transition(ctx context.Context, id string, to Status, resultJSON, errText string) (*Task, error) {
	t, err := s.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if t.IsTerminal() {
		return nil, fmt.Errorf("%w: task %s is %s", ErrConflict, id, t.Status)
	}
	if to == StatusRunning && t.Status == StatusRunning {
		return nil, fmt.Errorf("%w: task %s already running", ErrConflict, id)
	}
	if to == StatusCompleted || to == StatusFailed || to == StatusRejected || to == StatusExpired || to == StatusRevoked {
		if t.Status == StatusApproved && to == StatusCompleted {
			return nil, fmt.Errorf("%w: task %s not running", ErrConflict, id)
		}
	}
	t.Status = to
	t.ResultJSON = resultJSON
	t.Error = errText
	t.UpdatedAt = Now()
	if err := s.store.Update(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// MarkApproved transitions a pending task to approved.
func (s *Service) MarkApproved(ctx context.Context, approvalID string) (*Task, error) {
	t, err := s.store.GetByApproval(ctx, approvalID)
	if err != nil {
		return nil, err
	}
	if t.IsTerminal() {
		return nil, fmt.Errorf("%w: task %s is %s", ErrConflict, t.ID, t.Status)
	}
	t.Status = StatusApproved
	t.UpdatedAt = Now()
	if err := s.store.Update(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// MarkRejected transitions a pending/approved task to rejected.
func (s *Service) MarkRejected(ctx context.Context, approvalID, reason string) (*Task, error) {
	t, err := s.store.GetByApproval(ctx, approvalID)
	if err != nil {
		if IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if t.IsTerminal() {
		return t, nil
	}
	t.Status = StatusRejected
	t.Error = reason
	t.UpdatedAt = Now()
	if err := s.store.Update(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// MarkInactive transitions tasks correlated with an expired or revoked approval.
func (s *Service) MarkInactive(ctx context.Context, approvalID string, to Status) (*Task, error) {
	t, err := s.store.GetByApproval(ctx, approvalID)
	if err != nil {
		if IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if t.IsTerminal() {
		return t, nil
	}
	t.Status = to
	t.UpdatedAt = Now()
	if err := s.store.Update(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// BindApproval associates an APR-XXXX approval ID with a pending task.
func (s *Service) BindApproval(ctx context.Context, taskID, approvalID string) (*Task, error) {
	t, err := s.store.Get(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if t.ApprovalID != "" && t.ApprovalID != approvalID {
		return nil, fmt.Errorf("%w: task already bound to %s", ErrConflict, t.ApprovalID)
	}
	t.ApprovalID = approvalID
	t.UpdatedAt = Now()
	if err := s.store.Update(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// Close releases the underlying store.
func (s *Service) Close() error {
	return s.store.Close()
}

// IsNotFound reports whether err is ErrNotFound.
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }

// IsDuplicate reports whether err is ErrDuplicate.
func IsDuplicate(err error) bool { return errors.Is(err, ErrDuplicate) }

// IsConflict reports whether err is ErrConflict.
func IsConflict(err error) bool { return errors.Is(err, ErrConflict) }

// IsDuplicateApprovalError delegates to the approval package for reuse.
func IsDuplicateApprovalError(err error) bool { return approval.IsDuplicate(err) }
