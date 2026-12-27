// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

// Package engine implements the OrgGuard permission evaluation engine.
// It evaluates whether an employee has a given permission based on their
// active role assignments, department scope, and effective dates.
package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/luckyPipewrench/pipelock/internal/orgguard/identity"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/rbac"
)

// Evaluator checks whether an employee has a given permission.
type Evaluator struct {
	identitySvc *identity.Service
	rbacSvc     *rbac.Service
}

// NewEvaluator creates an Evaluator backed by the identity and RBAC services.
func NewEvaluator(identitySvc *identity.Service, rbacSvc *rbac.Service) *Evaluator {
	return &Evaluator{
		identitySvc: identitySvc,
		rbacSvc:     rbacSvc,
	}
}

// HasPermission returns true if the employee has the given permission
// through an effective role assignment.
// If checkEmployeeActive is true, suspended employees are denied.
// If departmentID is provided, only department-scoped roles matching that
// department (or unscoped roles) are considered.
func (e *Evaluator) HasPermission(ctx context.Context, employeeID, permissionID, departmentID string, checkEmployeeActive bool) (bool, error) {
	employeeID = strings.TrimSpace(employeeID)
	permissionID = strings.TrimSpace(permissionID)
	departmentID = strings.TrimSpace(departmentID)

	if employeeID == "" {
		return false, fmt.Errorf("employee ID is required")
	}
	if permissionID == "" {
		return false, fmt.Errorf("permission ID is required")
	}

	// Verify the permission ID is a known permission.
	if rbac.PermissionByID(permissionID) == nil {
		// Unknown permissions are never granted.
		return false, nil
	}

	// Check employee status if requested.
	if checkEmployeeActive {
		active, err := e.identitySvc.IsEmployeeActive(ctx, employeeID)
		if err != nil {
			return false, fmt.Errorf("check employee status: %w", err)
		}
		if !active {
			return false, nil
		}
	}

	// Get all role assignments for the employee.
	assignments, err := e.rbacSvc.GetRoleAssignments(ctx, employeeID)
	if err != nil {
		return false, fmt.Errorf("get role assignments: %w", err)
	}

	for _, a := range assignments {
		if !a.IsEffective() {
			continue
		}

		// Department scope check: if the assignment is department-scoped,
		// it only applies within that department. If a department scope is
		// provided by the caller, the assignment must match it. If no
		// scope is provided, department-scoped assignments still apply.
		if a.DepartmentID != "" && departmentID != "" && a.DepartmentID != departmentID {
			continue
		}

		// Get the role and check its permissions.
		role, err := e.rbacSvc.GetRole(ctx, a.RoleID)
		if err != nil {
			// Role may have been deleted; skip this assignment.
			continue
		}

		// Department-scoped roles: if the role itself is scoped to a
		// department, it only applies within that department. If a
		// department scope is provided by the caller, it must match.
		if role.DepartmentID != "" && departmentID != "" && role.DepartmentID != departmentID {
			continue
		}

		for _, pid := range role.PermissionIDsList {
			if pid == permissionID {
				return true, nil
			}
		}
	}

	return false, nil
}

// EmployeePermissions returns all permissions the employee currently has,
// optionally filtered by department.
func (e *Evaluator) EmployeePermissions(ctx context.Context, employeeID string, departmentID string, checkEmployeeActive bool) (map[string]bool, error) {
	employeeID = strings.TrimSpace(employeeID)
	departmentID = strings.TrimSpace(departmentID)

	if employeeID == "" {
		return nil, fmt.Errorf("employee ID is required")
	}

	if checkEmployeeActive {
		active, err := e.identitySvc.IsEmployeeActive(ctx, employeeID)
		if err != nil {
			return nil, fmt.Errorf("check employee status: %w", err)
		}
		if !active {
			return map[string]bool{}, nil
		}
	}

	assignments, err := e.rbacSvc.GetRoleAssignments(ctx, employeeID)
	if err != nil {
		return nil, fmt.Errorf("get role assignments: %w", err)
	}

	perms := make(map[string]bool)
	for _, a := range assignments {
		if !a.IsEffective() {
			continue
		}

		// Department scope check: if the assignment is department-scoped,
		// it only applies within that department. If a department scope is
		// provided by the caller, the assignment must match it.
		if a.DepartmentID != "" && departmentID != "" && a.DepartmentID != departmentID {
			continue
		}

		role, err := e.rbacSvc.GetRole(ctx, a.RoleID)
		if err != nil {
			continue
		}

		if role.DepartmentID != "" && departmentID != "" && role.DepartmentID != departmentID {
			continue
		}

		for _, pid := range role.PermissionIDsList {
			perms[pid] = true
		}
	}

	return perms, nil
}

// PreventSelfEscalation checks whether an employee can grant themselves
// a permission they do not currently have. Returns true if the employee
// already has the permission (escalation prevented), false if they would
// gain a new privilege.
func (e *Evaluator) PreventSelfEscalation(ctx context.Context, employeeID, permissionID, departmentID string) (bool, error) {
	has, err := e.HasPermission(ctx, employeeID, permissionID, departmentID, true)
	if err != nil {
		return false, err
	}
	return has, nil
}
