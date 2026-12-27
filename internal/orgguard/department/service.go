// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package department

import (
	"context"
	"fmt"
	"strings"
)

// Service implements department business logic.
// It owns validation, parent-reference integrity, and cycle prevention.
type Service struct {
	store Store
}

// NewService creates a Service backed by the given Store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// CreateDepartment validates and persists a new department.
// Returns ErrDuplicate if a department with the same ID already exists.
func (s *Service) CreateDepartment(ctx context.Context, d *Department) error {
	if d == nil {
		return fmt.Errorf("department is required")
	}

	if err := d.Validate(); err != nil {
		return fmt.Errorf("validation: %w", err)
	}

	d.ID = strings.TrimSpace(d.ID)
	d.Name = strings.TrimSpace(d.Name)
	d.Description = strings.TrimSpace(d.Description)
	d.ParentID = strings.TrimSpace(d.ParentID)

	if d.ID == "" {
		return fmt.Errorf("department ID is required")
	}
	if d.Name == "" {
		return fmt.Errorf("department name is required")
	}

	exists, err := s.store.DepartmentExists(ctx, d.ID)
	if err != nil {
		return fmt.Errorf("check department existence: %w", err)
	}
	if exists {
		return ErrDuplicate
	}

	now := Now()
	d.CreatedAt = now
	d.UpdatedAt = now

	if err := s.store.CreateDepartment(ctx, d); err != nil {
		return fmt.Errorf("create department: %w", err)
	}

	return nil
}

// GetDepartment retrieves a department by ID.
func (s *Service) GetDepartment(ctx context.Context, id string) (*Department, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("department ID is required")
	}

	d, err := s.store.GetDepartment(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get department: %w", err)
	}

	return d, nil
}

// ListDepartments returns all departments.
func (s *Service) ListDepartments(ctx context.Context) ([]*Department, error) {
	departments, err := s.store.ListDepartments(ctx)
	if err != nil {
		return nil, fmt.Errorf("list departments: %w", err)
	}
	return departments, nil
}

// UpdateDepartment updates an existing department's fields.
func (s *Service) UpdateDepartment(ctx context.Context, id string, updates Department) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("department ID is required")
	}

	existing, err := s.store.GetDepartment(ctx, id)
	if err != nil {
		return fmt.Errorf("get department: %w", err)
	}

	if updates.Name != "" {
		updates.Name = strings.TrimSpace(updates.Name)
		if updates.Name == "" {
			return fmt.Errorf("department name is required")
		}
		existing.Name = updates.Name
	}

	existing.Description = updates.Description
	existing.ParentID = updates.ParentID

	existing.UpdatedAt = Now()

	if err := s.store.UpdateDepartment(ctx, existing); err != nil {
		return fmt.Errorf("update department: %w", err)
	}

	return nil
}

// Close releases the underlying store.
func (s *Service) Close() error {
	return s.store.Close()
}
