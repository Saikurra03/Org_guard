// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package rbac

import (
	"fmt"
	"time"
)

// Permission represents a discrete access right.
type Permission struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// Role defines a set of permissions, optionally scoped to a department.
type Role struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Description      string    `json:"description,omitempty"`
	DepartmentID     string    `json:"department_id,omitempty"`
	Permissions      []string  `json:"permissions,omitempty"`     // input: permission IDs to assign
	PermissionIDsList []string `json:"permission_ids_list,omitempty"` // output: permissions loaded from store
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// RoleAssignment links an employee to a role, optionally within a department,
// with an effective date and optional expiration.
type RoleAssignment struct {
	ID            string    `json:"id"`
	EmployeeID    string    `json:"employee_id"`
	RoleID        string    `json:"role_id"`
	DepartmentID  string    `json:"department_id,omitempty"`
	EffectiveFrom time.Time `json:"effective_from"`
	ExpiresAt     time.Time `json:"expires_at,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// IsExpired returns true if the assignment has an expiration that has passed.
func (a *RoleAssignment) IsExpired() bool {
	if a.ExpiresAt.IsZero() {
		return false
	}
	return Now().After(a.ExpiresAt)
}

// IsEffective returns true if the assignment is currently active
// (effective date has passed and not expired).
func (a *RoleAssignment) IsEffective() bool {
	now := Now()
	if now.Before(a.EffectiveFrom) {
		return false
	}
	return !a.IsExpired()
}

// InitialPermissions defines the default permission set for OrgGuard.
// These IDs are referenced by roles and evaluated by the engine.
var InitialPermissions = []Permission{
	{ID: "employee:manage", Name: "Manage employees", Description: "Create, read, update, suspend, and activate employee records"},
	{ID: "employee:read", Name: "Read employees", Description: "View employee records"},
	{ID: "department:manage", Name: "Manage departments", Description: "Create, read, update, and organize departments"},
	{ID: "department:read", Name: "Read departments", Description: "View department records"},
	{ID: "role:manage", Name: "Manage roles", Description: "Create, read, update, and assign roles"},
	{ID: "role:read", Name: "Read roles", Description: "View role definitions and assignments"},
	{ID: "resource:read", Name: "Read resources", Description: "Read protected resources"},
	{ID: "resource:write", Name: "Write resources", Description: "Create and modify protected resources"},
	{ID: "resource:export", Name: "Export resources", Description: "Export protected resources"},
	{ID: "resource:delete", Name: "Delete resources", Description: "Delete protected resources"},
	{ID: "policy:manage", Name: "Manage policies", Description: "Create, read, update, and delete authorization policies"},
	{ID: "audit:read", Name: "Read audit logs", Description: "View audit and compliance records"},
	{ID: "approval:manage", Name: "Manage approvals", Description: "Approve or reject temporary access elevations"},
}

// PermissionByID returns the permission with the given ID, or nil if not found.
func PermissionByID(id string) *Permission {
	for i := range InitialPermissions {
		if InitialPermissions[i].ID == id {
			return &InitialPermissions[i]
		}
	}
	return nil
}

// Validate checks that the role has required fields.
func (r *Role) Validate() error {
	if r.ID == "" {
		return fmt.Errorf("role ID is required")
	}
	if r.Name == "" {
		return fmt.Errorf("role name is required")
	}
	return nil
}

// Now returns the current time. Exposed for testing.
var Now = time.Now

// dedupedPermissions returns a deduplicated copy of the given permission IDs.
func dedupedPermissions(perms []string) []string {
	seen := make(map[string]bool)
	var result []string
	for _, pid := range perms {
		if !seen[pid] {
			seen[pid] = true
			result = append(result, pid)
		}
	}
	return result
}
