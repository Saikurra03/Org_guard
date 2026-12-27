// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package identity

import (
	"context"
	"fmt"
	"strings"
)

// Service implements employee identity business logic.
// It owns validation, duplicate prevention, and status transitions.
// Authentication is intentionally separate from this service.
type Service struct {
	store Store
}

// NewService creates a Service backed by the given Store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// CreateEmployee validates and persists a new employee.
// Returns ErrDuplicate if an employee with the same ID already exists.
func (s *Service) CreateEmployee(ctx context.Context, e *Employee) error {
	if e == nil {
		return fmt.Errorf("employee is required")
	}

	if err := e.Validate(); err != nil {
		return fmt.Errorf("validation: %w", err)
	}

	e.ID = strings.TrimSpace(e.ID)
	e.Name = strings.TrimSpace(e.Name)
	e.Email = strings.TrimSpace(e.Email)

	if e.ID == "" {
		return fmt.Errorf("employee ID is required")
	}
	if e.Name == "" {
		return fmt.Errorf("employee name is required")
	}

	exists, err := s.store.EmployeeExists(ctx, e.ID)
	if err != nil {
		return fmt.Errorf("check employee existence: %w", err)
	}
	if exists {
		return ErrDuplicate
	}

	now := Now()
	e.CreatedAt = now
	e.UpdatedAt = now
	if e.Status == "" {
		e.Status = StatusActive
	}

	if err := s.store.CreateEmployee(ctx, e); err != nil {
		return fmt.Errorf("create employee: %w", err)
	}

	return nil
}

// GetEmployee retrieves an employee by ID.
func (s *Service) GetEmployee(ctx context.Context, id string) (*Employee, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("employee ID is required")
	}

	e, err := s.store.GetEmployee(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get employee: %w", err)
	}

	return e, nil
}

// ListEmployees returns all employees.
func (s *Service) ListEmployees(ctx context.Context) ([]*Employee, error) {
	employees, err := s.store.ListEmployees(ctx)
	if err != nil {
		return nil, fmt.Errorf("list employees: %w", err)
	}
	return employees, nil
}

// UpdateEmployee updates an existing employee's fields.
// Only name, email, department_id, and status can be changed.
// ID and timestamps are managed by the store.
func (s *Service) UpdateEmployee(ctx context.Context, id string, updates Employee) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("employee ID is required")
	}

	existing, err := s.store.GetEmployee(ctx, id)
	if err != nil {
		return fmt.Errorf("get employee: %w", err)
	}

	if updates.Name != "" {
		updates.Name = strings.TrimSpace(updates.Name)
		if updates.Name == "" {
			return fmt.Errorf("employee name is required")
		}
		existing.Name = updates.Name
	}

	if updates.Email != "" {
		updates.Email = strings.TrimSpace(updates.Email)
		existing.Email = updates.Email
	}

	if updates.DepartmentID != "" {
		existing.DepartmentID = updates.DepartmentID
	}

	if updates.Status != "" {
		if err := updates.Status.ValidateStatus(); err != nil {
			return fmt.Errorf("invalid status: %w", err)
		}
		existing.Status = updates.Status
	}

	existing.UpdatedAt = Now()

	if err := s.store.UpdateEmployee(ctx, existing); err != nil {
		return fmt.Errorf("update employee: %w", err)
	}

	return nil
}

// SuspendEmployee sets an employee's status to suspended.
func (s *Service) SuspendEmployee(ctx context.Context, id string) error {
	return s.UpdateEmployee(ctx, id, Employee{Status: StatusSuspended})
}

// ActivateEmployee sets an employee's status to active.
func (s *Service) ActivateEmployee(ctx context.Context, id string) error {
	return s.UpdateEmployee(ctx, id, Employee{Status: StatusActive})
}

// IsEmployeeActive returns true if the employee exists and is active.
func (s *Service) IsEmployeeActive(ctx context.Context, id string) (bool, error) {
	e, err := s.store.GetEmployee(ctx, id)
	if err != nil {
		if IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("get employee: %w", err)
	}
	return e.IsActive(), nil
}

// Close releases the underlying store.
func (s *Service) Close() error {
	return s.store.Close()
}

// ValidateStatus returns an error if the status is not active or suspended.
func (s Status) ValidateStatus() error {
	switch s {
	case StatusActive, StatusSuspended:
		return nil
	default:
		return fmt.Errorf("invalid status: %q", s)
	}
}
