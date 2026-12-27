// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package rbac

import (
	"context"
	"errors"
)

// Store is the storage interface for roles, permissions, and assignments.
type Store interface {
	// --- Permissions ---

	// CreatePermission inserts a new permission. Returns ErrDuplicate if the ID
	// already exists.
	CreatePermission(ctx context.Context, p *Permission) error
	// GetPermission retrieves a permission by ID. Returns ErrNotFound if missing.
	GetPermission(ctx context.Context, id string) (*Permission, error)
	// ListPermissions returns all permissions.
	ListPermissions(ctx context.Context) ([]*Permission, error)

	// --- Roles ---

	// CreateRole inserts a new role. Returns ErrDuplicate if the ID
	// already exists.
	CreateRole(ctx context.Context, r *Role) error
	// GetRole retrieves a role by ID. Returns ErrNotFound if missing.
	GetRole(ctx context.Context, id string) (*Role, error)
	// ListRoles returns all roles.
	ListRoles(ctx context.Context) ([]*Role, error)
	// UpdateRole updates an existing role. Returns ErrNotFound if missing.
	UpdateRole(ctx context.Context, r *Role) error
	// RoleExists returns true if a role with the given ID exists.
	RoleExists(ctx context.Context, id string) (bool, error)

	// --- Role Assignments ---

	// AssignRole links an employee to a role. Returns ErrDuplicate if the
	// same assignment already exists and is not expired.
	AssignRole(ctx context.Context, a *RoleAssignment) error
	// GetRoleAssignments returns all assignments for an employee.
	GetRoleAssignments(ctx context.Context, employeeID string) ([]*RoleAssignment, error)
	// RemoveRoleAssignment removes a role assignment by ID.
	RemoveRoleAssignment(ctx context.Context, assignmentID string) error
	// RoleAssignmentExists returns true if an assignment exists for the
	// employee/role combination.
	RoleAssignmentExists(ctx context.Context, employeeID, roleID string) (bool, error)
	// Close releases any underlying resources.
	Close() error
}

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = newError("not found")

// ErrDuplicate is returned when a unique constraint is violated.
var ErrDuplicate = newError("duplicate")

func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound)
}

func IsDuplicate(err error) bool {
	return errors.Is(err, ErrDuplicate)
}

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
