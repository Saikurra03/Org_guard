// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"context"
	"fmt"
	"time"
)

// AuditLogger receives policy mutation records.
type AuditLogger interface {
	LogPolicyChange(ctx context.Context, action, policyID string, version int, actor, reason string) error
}

// Service provides policy evaluation and administrative management.
type Service struct {
	store Store
	audit AuditLogger
}

// Store defines persistence operations for policies.
type Store interface {
	Evaluate(ctx context.Context, departmentID, roleName, resourceID, operation string) (*Decision, error)
	CurrentVersion(ctx context.Context) (int, error)
	List(ctx context.Context, currentOnly bool) ([]*Policy, error)
	Save(ctx context.Context, p *Policy, changedBy, reason string) error
	Disable(ctx context.Context, id, changedBy, reason string) error
	Close() error
}

// NewService creates a policy service.
func NewService(store Store, audit AuditLogger) *Service {
	return &Service{store: store, audit: audit}
}

func (s *Service) Evaluate(ctx context.Context, departmentID, roleName, resourceID, operation string) (*Decision, error) {
	if s == nil || s.store == nil {
		return &Decision{Effect: EffectDeny, RowScope: RowScopeNone, Reason: "policy store unavailable (fail-closed)"}, nil
	}
	return s.store.Evaluate(ctx, departmentID, roleName, resourceID, operation)
}

func (s *Service) CurrentVersion(ctx context.Context) (int, error) {
	return s.store.CurrentVersion(ctx)
}

func (s *Service) List(ctx context.Context, currentOnly bool) ([]*Policy, error) {
	return s.store.List(ctx, currentOnly)
}

// Save persists a policy at a new version and audits the change.
func (s *Service) Save(ctx context.Context, p *Policy, actor, reason string) error {
	if actor == "" || reason == "" {
		return fmt.Errorf("authenticated administrator and change reason are required")
	}
	if err := s.store.Save(ctx, p, actor, reason); err != nil {
		return err
	}
	if s.audit != nil {
		_ = s.audit.LogPolicyChange(ctx, "save", p.ID, p.Version, actor, reason)
	}
	return nil
}

// Disable deactivates a policy at a new version and audits the change.
func (s *Service) Disable(ctx context.Context, id, actor, reason string) error {
	if actor == "" || reason == "" {
		return fmt.Errorf("authenticated administrator and change reason are required")
	}
	if err := s.store.Disable(ctx, id, actor, reason); err != nil {
		return err
	}
	v, _ := s.store.CurrentVersion(ctx)
	if s.audit != nil {
		_ = s.audit.LogPolicyChange(ctx, "disable", id, v, actor, reason)
	}
	return nil
}

// Snapshot returns the current policy set with a version timestamp.
func (s *Service) Snapshot(ctx context.Context) (int, time.Time, []*Policy, error) {
	v, err := s.store.CurrentVersion(ctx)
	if err != nil {
		return 0, time.Time{}, nil, err
	}
	list, err := s.store.List(ctx, true)
	return v, time.Now().UTC(), list, err
}

// Close releases the underlying store.
func (s *Service) Close() error { return s.store.Close() }
