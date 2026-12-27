// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package rbac

import (
	"context"
	"fmt"
	"strings"
)

// Service implements RBAC business logic.
// It owns validation, role/assignment lifecycle, and permission evaluation.
type Service struct {
	store Store
}

// NewService creates a Service backed by the given Store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// --- Permissions ---

// CreatePermission validates and persists a new permission.
func (s *Service) CreatePermission(ctx context.Context, p *Permission) error {
	if p == nil {
		return fmt.Errorf("permission is required")
	}

	p.ID = strings.TrimSpace(p.ID)
	p.Name = strings.TrimSpace(p.Name)
	p.Description = strings.TrimSpace(p.Description)

	if p.ID == "" {
		return fmt.Errorf("permission ID is required")
	}
	if p.Name == "" {
		return fmt.Errorf("permission name is required")
	}

	exists, err := s.permissionExists(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("check permission existence: %w", err)
	}
	if exists {
		return ErrDuplicate
	}

	if err := s.store.CreatePermission(ctx, p); err != nil {
		return fmt.Errorf("create permission: %w", err)
	}
	return nil
}

// GetPermission retrieves a permission by ID.
func (s *Service) GetPermission(ctx context.Context, id string) (*Permission, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("permission ID is required")
	}

	p, err := s.store.GetPermission(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get permission: %w", err)
	}
	return p, nil
}

// ListPermissions returns all permissions.
func (s *Service) ListPermissions(ctx context.Context) ([]*Permission, error) {
	perms, err := s.store.ListPermissions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list permissions: %w", err)
	}
	return perms, nil
}

func (s *Service) permissionExists(ctx context.Context, id string) (bool, error) {
	_, err := s.store.GetPermission(ctx, id)
	if err != nil {
		if IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// --- Roles ---

// CreateRole validates and persists a new role with its permissions.
// Returns ErrDuplicate if the role ID already exists.
// Returns an error if any permission ID does not exist.
func (s *Service) CreateRole(ctx context.Context, r *Role) error {
	if r == nil {
		return fmt.Errorf("role is required")
	}

	if err := r.Validate(); err != nil {
		return fmt.Errorf("validation: %w", err)
	}

	r.ID = strings.TrimSpace(r.ID)
	r.Name = strings.TrimSpace(r.Name)
	r.Description = strings.TrimSpace(r.Description)
	r.DepartmentID = strings.TrimSpace(r.DepartmentID)

	if r.ID == "" {
		return fmt.Errorf("role ID is required")
	}
	if r.Name == "" {
		return fmt.Errorf("role name is required")
	}

	exists, err := s.store.RoleExists(ctx, r.ID)
	if err != nil {
		return fmt.Errorf("check role existence: %w", err)
	}
	if exists {
		return ErrDuplicate
	}

	// Validate that all referenced permissions exist.
	for _, pid := range dedupedPermissions(r.Permissions) {
		if _, err := s.store.GetPermission(ctx, pid); err != nil {
			return fmt.Errorf("permission %q does not exist: %w", pid, err)
		}
	}

	now := Now()
	r.CreatedAt = now
	r.UpdatedAt = now

	if err := s.store.CreateRole(ctx, r); err != nil {
		return fmt.Errorf("create role: %w", err)
	}
	return nil
}

// GetRole retrieves a role by ID, including its permissions.
func (s *Service) GetRole(ctx context.Context, id string) (*Role, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("role ID is required")
	}

	r, err := s.store.GetRole(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get role: %w", err)
	}
	return r, nil
}

// ListRoles returns all roles.
func (s *Service) ListRoles(ctx context.Context) ([]*Role, error) {
	roles, err := s.store.ListRoles(ctx)
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	return roles, nil
}

// UpdateRole updates an existing role's metadata and permissions.
func (s *Service) UpdateRole(ctx context.Context, id string, updates Role) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("role ID is required")
	}

	existing, err := s.store.GetRole(ctx, id)
	if err != nil {
		return fmt.Errorf("get role: %w", err)
	}

	if updates.Name != "" {
		updates.Name = strings.TrimSpace(updates.Name)
		if updates.Name == "" {
			return fmt.Errorf("role name is required")
		}
		existing.Name = updates.Name
	}
	existing.Description = updates.Description
	existing.DepartmentID = updates.DepartmentID

	// Replace permissions if provided.
	if len(updates.Permissions) > 0 {
		for _, pid := range dedupedPermissions(updates.Permissions) {
			if _, err := s.store.GetPermission(ctx, pid); err != nil {
				return fmt.Errorf("permission %q does not exist: %w", pid, err)
			}
		}
		existing.Permissions = updates.Permissions
	}

	existing.UpdatedAt = Now()

	if err := s.store.UpdateRole(ctx, existing); err != nil {
		return fmt.Errorf("update role: %w", err)
	}
	return nil
}

// RoleExists returns true if a role with the given ID exists.
func (s *Service) RoleExists(ctx context.Context, id string) (bool, error) {
	return s.store.RoleExists(ctx, id)
}

// --- Role Assignments ---

// AssignRole links an employee to a role, optionally within a department,
// with an effective date and optional expiration.
// Returns an error if the role does not exist.
// Returns ErrDuplicate if an equivalent non-expired assignment already exists.
func (s *Service) AssignRole(ctx context.Context, a *RoleAssignment) error {
	if a == nil {
		return fmt.Errorf("role assignment is required")
	}

	a.ID = strings.TrimSpace(a.ID)
	a.EmployeeID = strings.TrimSpace(a.EmployeeID)
	a.RoleID = strings.TrimSpace(a.RoleID)
	a.DepartmentID = strings.TrimSpace(a.DepartmentID)

	if a.ID == "" {
		return fmt.Errorf("assignment ID is required")
	}
	if a.EmployeeID == "" {
		return fmt.Errorf("employee ID is required")
	}
	if a.RoleID == "" {
		return fmt.Errorf("role ID is required")
	}

	// Validate that the role exists.
	if _, err := s.store.GetRole(ctx, a.RoleID); err != nil {
		return fmt.Errorf("role %q does not exist: %w", a.RoleID, err)
	}

	// Check for duplicate non-expired assignment.
	exists, err := s.store.RoleAssignmentExists(ctx, a.EmployeeID, a.RoleID)
	if err != nil {
		return fmt.Errorf("check role assignment existence: %w", err)
	}
	if exists {
		existingAssignments, err := s.store.GetRoleAssignments(ctx, a.EmployeeID)
		if err != nil {
			return fmt.Errorf("list existing assignments: %w", err)
		}
		for _, ea := range existingAssignments {
			if ea.RoleID == a.RoleID && !ea.IsExpired() {
				return ErrDuplicate
			}
		}
	}

	now := Now()
	a.CreatedAt = now
	if a.EffectiveFrom.IsZero() {
		a.EffectiveFrom = now
	}

	if err := s.store.AssignRole(ctx, a); err != nil {
		return fmt.Errorf("assign role: %w", err)
	}
	return nil
}

// GetRoleAssignments returns all assignments for an employee.
func (s *Service) GetRoleAssignments(ctx context.Context, employeeID string) ([]*RoleAssignment, error) {
	employeeID = strings.TrimSpace(employeeID)
	if employeeID == "" {
		return nil, fmt.Errorf("employee ID is required")
	}

	assignments, err := s.store.GetRoleAssignments(ctx, employeeID)
	if err != nil {
		return nil, fmt.Errorf("get role assignments: %w", err)
	}
	return assignments, nil
}

// RemoveRoleAssignment removes a role assignment by ID.
func (s *Service) RemoveRoleAssignment(ctx context.Context, assignmentID string) error {
	assignmentID = strings.TrimSpace(assignmentID)
	if assignmentID == "" {
		return fmt.Errorf("assignment ID is required")
	}

	if err := s.store.RemoveRoleAssignment(ctx, assignmentID); err != nil {
		return fmt.Errorf("remove role assignment: %w", err)
	}
	return nil
}

// Close releases the underlying store.
func (s *Service) Close() error {
	return s.store.Close()
}
