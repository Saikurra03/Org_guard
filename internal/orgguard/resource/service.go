// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"fmt"
	"strings"
)

// Service implements resource classification business logic.
// It owns validation, duplicate prevention, and department reference checks.
type Service struct {
	store Store
}

// NewService creates a Service backed by the given Store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// CreateResource validates and persists a new resource.
// Returns ErrDuplicate if a resource with the same ID already exists.
func (s *Service) CreateResource(ctx context.Context, r *Resource) error {
	if r == nil {
		return fmt.Errorf("resource is required")
	}

	if err := r.Validate(); err != nil {
		return fmt.Errorf("validation: %w", err)
	}

	r.ID = strings.TrimSpace(r.ID)
	r.Name = strings.TrimSpace(r.Name)
	r.Description = strings.TrimSpace(r.Description)
	r.Type = strings.TrimSpace(r.Type)
	r.OwnerDeptID = strings.TrimSpace(r.OwnerDeptID)

	if r.ID == "" {
		return fmt.Errorf("resource ID is required")
	}
	if r.Name == "" {
		return fmt.Errorf("resource name is required")
	}
	if r.Type == "" {
		return fmt.Errorf("resource type is required")
	}
	if r.OwnerDeptID == "" {
		return fmt.Errorf("owner department ID is required")
	}

	exists, err := s.store.ResourceExists(ctx, r.ID)
	if err != nil {
		return fmt.Errorf("check resource existence: %w", err)
	}
	if exists {
		return ErrDuplicate
	}

	now := Now()
	r.CreatedAt = now
	r.UpdatedAt = now

	if err := s.store.CreateResource(ctx, r); err != nil {
		return fmt.Errorf("create resource: %w", err)
	}
	return nil
}

// GetResource retrieves a resource by ID.
func (s *Service) GetResource(ctx context.Context, id string) (*Resource, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("resource ID is required")
	}

	r, err := s.store.GetResource(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get resource: %w", err)
	}
	return r, nil
}

// ListResources returns all resources.
func (s *Service) ListResources(ctx context.Context) ([]*Resource, error) {
	resources, err := s.store.ListResources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list resources: %w", err)
	}
	return resources, nil
}

// UpdateResource updates an existing resource's fields.
func (s *Service) UpdateResource(ctx context.Context, id string, updates Resource) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("resource ID is required")
	}

	existing, err := s.store.GetResource(ctx, id)
	if err != nil {
		return fmt.Errorf("get resource: %w", err)
	}

	if updates.Name != "" {
		updates.Name = strings.TrimSpace(updates.Name)
		if updates.Name == "" {
			return fmt.Errorf("resource name is required")
		}
		existing.Name = updates.Name
	}

	existing.Description = updates.Description
	existing.Type = updates.Type
	existing.OwnerDeptID = updates.OwnerDeptID
	existing.Sensitivity = updates.Sensitivity

	existing.UpdatedAt = Now()

	if err := s.store.UpdateResource(ctx, existing); err != nil {
		return fmt.Errorf("update resource: %w", err)
	}
	return nil
}

// Close releases the underlying store.
func (s *Service) Close() error {
	return s.store.Close()
}
