// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"testing"
	"time"

	"github.com/luckyPipewrench/pipelock/internal/orgguard/identity"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/rbac"
)

func newTestSetup(t *testing.T) (*rbac.Service, *identity.Service, *Evaluator, func()) {
	t.Helper()
	rbacPath := t.TempDir() + "/rbac.db"
	identityPath := t.TempDir() + "/identity.db"

	rbacStore, err := rbac.NewSQLiteStore(rbacPath)
	if err != nil {
		t.Fatalf("failed to create RBAC store: %v", err)
	}
	identityStore, err := identity.NewSQLiteStore(identityPath)
	if err != nil {
		rbacStore.Close()
		t.Fatalf("failed to create identity store: %v", err)
	}

	rbacSvc := rbac.NewService(rbacStore)
	identitySvc := identity.NewService(identityStore)
	evaluator := NewEvaluator(identitySvc, rbacSvc)

	cleanup := func() {
		_ = rbacStore.Close()
		_ = identityStore.Close()
	}

	return rbacSvc, identitySvc, evaluator, cleanup
}

func seedInitialPermissions(t *testing.T, svc *rbac.Service) {
	t.Helper()
	ctx := context.Background()
	for _, p := range rbac.InitialPermissions {
		if err := svc.CreatePermission(ctx, &p); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to seed permission %s: %v", p.ID, err)
		}
	}
}

func TestEvaluatorHasPermission(t *testing.T) {
	svc, identitySvc, evaluator, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	// Create active employee
	emp := &identity.Employee{ID: "e1", Name: "Alice", Status: identity.StatusActive}
	if err := identitySvc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	// Create suspended employee
	suspended := &identity.Employee{ID: "e2", Name: "Bob", Status: identity.StatusSuspended}
	if err := identitySvc.CreateEmployee(ctx, suspended); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	// Create a role with resource:read permission
	role := &rbac.Role{ID: "r1", Name: "Reader", Permissions: []string{"resource:read"}}
	if err := svc.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	// Assign the role to the active employee
	if err := svc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a1", EmployeeID: "e1", RoleID: "r1", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	// Active employee with the role should have permission
	has, err := evaluator.HasPermission(ctx, "e1", "resource:read", "", true)
	if err != nil {
		t.Fatalf("failed to evaluate permission: %v", err)
	}
	if !has {
		t.Error("expected active employee with role to have permission")
	}

	// Active employee without the role should not have permission
	has, err = evaluator.HasPermission(ctx, "e1", "resource:write", "", true)
	if err != nil {
		t.Fatalf("failed to evaluate permission: %v", err)
	}
	if has {
		t.Error("expected employee without write role to not have permission")
	}

	// Suspended employee should not have permission even with role
	if err := svc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a2", EmployeeID: "e2", RoleID: "r1", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}
	has, err = evaluator.HasPermission(ctx, "e2", "resource:read", "", true)
	if err != nil {
		t.Fatalf("failed to evaluate permission: %v", err)
	}
	if has {
		t.Error("expected suspended employee to not have permission")
	}

	// Unknown permission should not be granted
	has, err = evaluator.HasPermission(ctx, "e1", "nonexistent:permission", "", true)
	if err != nil {
		t.Fatalf("failed to evaluate permission: %v", err)
	}
	if has {
		t.Error("expected unknown permission to not be granted")
	}

	// Nonexistent employee should not have permission
	has, err = evaluator.HasPermission(ctx, "nonexistent", "resource:read", "", true)
	if err != nil {
		t.Fatalf("failed to evaluate permission: %v", err)
	}
	if has {
		t.Error("expected nonexistent employee to not have permission")
	}
}

func TestEvaluatorExpiredAssignment(t *testing.T) {
	svc, identitySvc, evaluator, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	emp := &identity.Employee{ID: "e1", Name: "Alice", Status: identity.StatusActive}
	if err := identitySvc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	role := &rbac.Role{ID: "r1", Name: "Reader", Permissions: []string{"resource:read"}}
	if err := svc.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	// Assign with past expiration
	if err := svc.AssignRole(ctx, &rbac.RoleAssignment{
		ID:            "a1",
		EmployeeID:    "e1",
		RoleID:        "r1",
		ExpiresAt:     time.Now().Add(-24 * time.Hour),
		EffectiveFrom: time.Now().Add(-48 * time.Hour),
	}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	has, err := evaluator.HasPermission(ctx, "e1", "resource:read", "", true)
	if err != nil {
		t.Fatalf("failed to evaluate permission: %v", err)
	}
	if has {
		t.Error("expected expired assignment to not grant permission")
	}
}

func TestEvaluatorFutureEffectiveAssignment(t *testing.T) {
	svc, identitySvc, evaluator, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	emp := &identity.Employee{ID: "e1", Name: "Alice", Status: identity.StatusActive}
	if err := identitySvc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	role := &rbac.Role{ID: "r1", Name: "Reader", Permissions: []string{"resource:read"}}
	if err := svc.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	// Assign with future effective date
	if err := svc.AssignRole(ctx, &rbac.RoleAssignment{
		ID:            "a1",
		EmployeeID:    "e1",
		RoleID:        "r1",
		EffectiveFrom: time.Now().Add(24 * time.Hour),
	}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	has, err := evaluator.HasPermission(ctx, "e1", "resource:read", "", true)
	if err != nil {
		t.Fatalf("failed to evaluate permission: %v", err)
	}
	if has {
		t.Error("expected future-effective assignment to not grant permission yet")
	}
}

func TestEvaluatorDepartmentScoped(t *testing.T) {
	svc, identitySvc, evaluator, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	emp := &identity.Employee{ID: "e1", Name: "Alice", Status: identity.StatusActive}
	if err := identitySvc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	// Create a department-scoped role
	role := &rbac.Role{
		ID:           "r1",
		Name:         "Dept Admin",
		DepartmentID: "dept-engineering",
		Permissions:  []string{"resource:read", "resource:write"},
	}
	if err := svc.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	// Assign with department scope
	if err := svc.AssignRole(ctx, &rbac.RoleAssignment{
		ID:            "a1",
		EmployeeID:    "e1",
		RoleID:        "r1",
		DepartmentID:  "dept-engineering",
		EffectiveFrom: time.Now(),
	}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	// Employee should have permission in the matching department
	has, err := evaluator.HasPermission(ctx, "e1", "resource:read", "dept-engineering", true)
	if err != nil {
		t.Fatalf("failed to evaluate permission: %v", err)
	}
	if !has {
		t.Error("expected employee to have permission in matching department")
	}

	// Employee should NOT have permission in a different department
	has, err = evaluator.HasPermission(ctx, "e1", "resource:read", "dept-sales", true)
	if err != nil {
		t.Fatalf("failed to evaluate permission: %v", err)
	}
	if has {
		t.Error("expected employee to NOT have permission in different department")
	}

	// Unscoped role applies to all departments
	unscopedRole := &rbac.Role{
		ID:           "r2",
		Name:         "Global Reader",
		Permissions:  []string{"resource:read"},
	}
	if err := svc.CreateRole(ctx, unscopedRole); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	if err := svc.AssignRole(ctx, &rbac.RoleAssignment{
		ID:            "a2",
		EmployeeID:    "e1",
		RoleID:        "r2",
		EffectiveFrom: time.Now(),
	}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	has, err = evaluator.HasPermission(ctx, "e1", "resource:read", "dept-sales", true)
	if err != nil {
		t.Fatalf("failed to evaluate permission: %v", err)
	}
	if !has {
		t.Error("expected employee to have unscoped permission in any department")
	}
}

func TestEvaluatorEmployeePermissions(t *testing.T) {
	svc, identitySvc, evaluator, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	emp := &identity.Employee{ID: "e1", Name: "Alice", Status: identity.StatusActive}
	if err := identitySvc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	role := &rbac.Role{ID: "r1", Name: "Reader", Permissions: []string{"resource:read", "resource:export"}}
	if err := svc.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	if err := svc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a1", EmployeeID: "e1", RoleID: "r1", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	perms, err := evaluator.EmployeePermissions(ctx, "e1", "", true)
	if err != nil {
		t.Fatalf("failed to get employee permissions: %v", err)
	}

	if !perms["resource:read"] {
		t.Error("expected employee to have resource:read permission")
	}
	if !perms["resource:export"] {
		t.Error("expected employee to have resource:export permission")
	}
	if perms["resource:write"] {
		t.Error("expected employee to NOT have resource:write permission")
	}
}

func TestEvaluatorPreventSelfEscalation(t *testing.T) {
	svc, identitySvc, evaluator, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	emp := &identity.Employee{ID: "e1", Name: "Alice", Status: identity.StatusActive}
	if err := identitySvc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	// Employee has no permissions yet
	escalated, err := evaluator.PreventSelfEscalation(ctx, "e1", "resource:write", "")
	if err != nil {
		t.Fatalf("failed to check escalation: %v", err)
	}
	if escalated {
		t.Error("expected employee without permission to not be escalated")
	}

	// Grant the permission
	role := &rbac.Role{ID: "r1", Name: "Writer", Permissions: []string{"resource:write"}}
	if err := svc.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	if err := svc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a1", EmployeeID: "e1", RoleID: "r1", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	// Now the employee has the permission, so escalation is prevented
	escalated, err = evaluator.PreventSelfEscalation(ctx, "e1", "resource:write", "")
	if err != nil {
		t.Fatalf("failed to check escalation: %v", err)
	}
	if !escalated {
		t.Error("expected employee with permission to be flagged as escalated (already has it)")
	}
}
