// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package rbac

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/luckyPipewrench/pipelock/internal/orgguard/identity"
)

func tempDBPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, "rbac.db")
}

func newTestRBACService(t *testing.T) (*Service, func()) {
	t.Helper()
	path := tempDBPath(t)
	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	svc := NewService(store)
	return svc, func() {
		_ = store.Close()
	}
}

func seedInitialPermissions(t *testing.T, svc *Service) {
	t.Helper()
	ctx := context.Background()
	for _, p := range InitialPermissions {
		if err := svc.CreatePermission(ctx, &p); err != nil && !IsDuplicate(err) {
			t.Fatalf("failed to seed permission %s: %v", p.ID, err)
		}
	}
}

func TestPermissionByID(t *testing.T) {
	p := PermissionByID("resource:read")
	if p == nil {
		t.Fatal("expected permission resource:read to exist")
	}
	if p.ID != "resource:read" {
		t.Errorf("expected ID resource:read, got %q", p.ID)
	}

	if PermissionByID("nonexistent") != nil {
		t.Error("expected nil for nonexistent permission")
	}
}

func TestRoleValidate(t *testing.T) {
	tests := []struct {
		name    string
		role    *Role
		wantErr bool
	}{
		{
			name:    "valid role",
			role:    &Role{ID: "r1", Name: "Admin"},
			wantErr: false,
		},
		{
			name:    "missing ID",
			role:    &Role{Name: "Admin"},
			wantErr: true,
		},
		{
			name:    "missing name",
			role:    &Role{ID: "r1"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.role.Validate()
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestServiceCreateAndGetRole(t *testing.T) {
	svc, cleanup := newTestRBACService(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	role := &Role{
		ID:         "r1",
		Name:       "Admin",
		Permissions: []string{"resource:read", "resource:write"},
	}
	if err := svc.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	got, err := svc.GetRole(ctx, "r1")
	if err != nil {
		t.Fatalf("failed to get role: %v", err)
	}

	if got.ID != "r1" {
		t.Errorf("expected ID r1, got %q", got.ID)
	}
	if got.Name != "Admin" {
		t.Errorf("expected name Admin, got %q", got.Name)
	}

	// Check permissions were loaded
	foundRead := false
	foundWrite := false
	for _, pid := range got.PermissionIDsList {
		if pid == "resource:read" {
			foundRead = true
		}
		if pid == "resource:write" {
			foundWrite = true
		}
	}
	if !foundRead {
		t.Error("expected permission resource:read in role")
	}
	if !foundWrite {
		t.Error("expected permission resource:write in role")
	}
}

func TestServiceCreateRoleDuplicate(t *testing.T) {
	svc, cleanup := newTestRBACService(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	role := &Role{ID: "r1", Name: "Admin", Permissions: []string{"resource:read"}}
	if err := svc.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	dup := &Role{ID: "r1", Name: "Admin2"}
	err := svc.CreateRole(ctx, dup)
	if !IsDuplicate(err) {
		t.Fatalf("expected duplicate error, got %v", err)
	}
}

func TestServiceCreateRoleInvalidPermission(t *testing.T) {
	svc, cleanup := newTestRBACService(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	// Role with a nonexistent permission
	role := &Role{ID: "r1", Name: "Admin", Permissions: []string{"nonexistent:permission"}}
	err := svc.CreateRole(ctx, role)
	if err == nil {
		t.Fatal("expected error for nonexistent permission")
	}
}

func TestServiceListRoles(t *testing.T) {
	svc, cleanup := newTestRBACService(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	for i, name := range []string{"Admin", "Editor", "Viewer"} {
		role := &Role{ID: "r" + string(rune('1'+i)), Name: name, Permissions: []string{"resource:read"}}
		if err := svc.CreateRole(ctx, role); err != nil {
			t.Fatalf("failed to create role %s: %v", name, err)
		}
	}

	roles, err := svc.ListRoles(ctx)
	if err != nil {
		t.Fatalf("failed to list roles: %v", err)
	}

	if len(roles) != 3 {
		t.Fatalf("expected 3 roles, got %d", len(roles))
	}
}

func TestServiceUpdateRole(t *testing.T) {
	svc, cleanup := newTestRBACService(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	role := &Role{ID: "r1", Name: "Admin", Permissions: []string{"resource:read"}}
	if err := svc.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	// Update name and permissions
	err := svc.UpdateRole(ctx, "r1", Role{Name: "Super Admin", Permissions: []string{"resource:read", "resource:write", "resource:delete"}})
	if err != nil {
		t.Fatalf("failed to update role: %v", err)
	}

	got, err := svc.GetRole(ctx, "r1")
	if err != nil {
		t.Fatalf("failed to get role: %v", err)
	}

	if got.Name != "Super Admin" {
		t.Errorf("expected name Super Admin, got %q", got.Name)
	}

	foundDelete := false
	for _, pid := range got.PermissionIDsList {
		if pid == "resource:delete" {
			foundDelete = true
		}
	}
	if !foundDelete {
		t.Error("expected permission resource:delete after update")
	}
}

func TestServiceUpdateRoleNotFound(t *testing.T) {
	svc, cleanup := newTestRBACService(t)
	defer cleanup()

	ctx := context.Background()

	err := svc.UpdateRole(ctx, "nonexistent", Role{Name: "Nobody"})
	if !IsNotFound(err) {
		t.Fatalf("expected not found error, got %v", err)
	}
}

func TestServiceAssignAndGetRole(t *testing.T) {
	svc, cleanup := newTestRBACService(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	// Create an employee using identity service directly through its store
	identityPath := t.TempDir() + "/identity.db"
	identityStore, err := identity.NewSQLiteStore(identityPath)
	if err != nil {
		t.Fatalf("failed to create identity store: %v", err)
	}
	defer identityStore.Close()
	identitySvc := identity.NewService(identityStore)

	emp := &identity.Employee{ID: "e1", Name: "Alice", Status: identity.StatusActive}
	if err := identitySvc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	// Create a role
	role := &Role{ID: "r1", Name: "Admin", Permissions: []string{"resource:read"}}
	if err := svc.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	// Assign the role
	assignment := &RoleAssignment{
		ID:            "a1",
		EmployeeID:    "e1",
		RoleID:        "r1",
		EffectiveFrom: time.Now(),
	}
	if err := svc.AssignRole(ctx, assignment); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	// Get assignments
	assignments, err := svc.GetRoleAssignments(ctx, "e1")
	if err != nil {
		t.Fatalf("failed to get role assignments: %v", err)
	}

	if len(assignments) != 1 {
		t.Fatalf("expected 1 assignment, got %d", len(assignments))
	}
	if assignments[0].EmployeeID != "e1" || assignments[0].RoleID != "r1" {
		t.Errorf("expected assignment e1/r1, got %s/%s", assignments[0].EmployeeID, assignments[0].RoleID)
	}
}

func TestServiceAssignRoleDuplicate(t *testing.T) {
	svc, cleanup := newTestRBACService(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	identityPath := t.TempDir() + "/identity.db"
	identityStore, err := identity.NewSQLiteStore(identityPath)
	if err != nil {
		t.Fatalf("failed to create identity store: %v", err)
	}
	defer identityStore.Close()
	identitySvc := identity.NewService(identityStore)

	emp := &identity.Employee{ID: "e1", Name: "Alice", Status: identity.StatusActive}
	if err := identitySvc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	role := &Role{ID: "r1", Name: "Admin", Permissions: []string{"resource:read"}}
	if err := svc.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	a1 := &RoleAssignment{ID: "a1", EmployeeID: "e1", RoleID: "r1", EffectiveFrom: time.Now()}
	if err := svc.AssignRole(ctx, a1); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	// Try to assign same role again with different ID
	a2 := &RoleAssignment{ID: "a2", EmployeeID: "e1", RoleID: "r1", EffectiveFrom: time.Now()}
	err = svc.AssignRole(ctx, a2)
	if !IsDuplicate(err) {
		t.Fatalf("expected duplicate error, got %v", err)
	}
}

func TestServiceAssignRoleNonexistentRole(t *testing.T) {
	svc, cleanup := newTestRBACService(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	identityPath := t.TempDir() + "/identity.db"
	identityStore, err := identity.NewSQLiteStore(identityPath)
	if err != nil {
		t.Fatalf("failed to create identity store: %v", err)
	}
	defer identityStore.Close()
	identitySvc := identity.NewService(identityStore)

	emp := &identity.Employee{ID: "e1", Name: "Alice", Status: identity.StatusActive}
	if err := identitySvc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	// Assign a role that doesn't exist
	assignment := &RoleAssignment{ID: "a1", EmployeeID: "e1", RoleID: "nonexistent", EffectiveFrom: time.Now()}
	err = svc.AssignRole(ctx, assignment)
	if err == nil {
		t.Fatal("expected error for nonexistent role")
	}
}

func TestServiceRemoveRoleAssignment(t *testing.T) {
	svc, cleanup := newTestRBACService(t)
	defer cleanup()

	ctx := context.Background()
	seedInitialPermissions(t, svc)

	identityPath := t.TempDir() + "/identity.db"
	identityStore, err := identity.NewSQLiteStore(identityPath)
	if err != nil {
		t.Fatalf("failed to create identity store: %v", err)
	}
	defer identityStore.Close()
	identitySvc := identity.NewService(identityStore)

	emp := &identity.Employee{ID: "e1", Name: "Alice", Status: identity.StatusActive}
	if err := identitySvc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	role := &Role{ID: "r1", Name: "Admin", Permissions: []string{"resource:read"}}
	if err := svc.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	assignment := &RoleAssignment{ID: "a1", EmployeeID: "e1", RoleID: "r1", EffectiveFrom: time.Now()}
	if err := svc.AssignRole(ctx, assignment); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	// Remove the assignment
	if err := svc.RemoveRoleAssignment(ctx, "a1"); err != nil {
		t.Fatalf("failed to remove role assignment: %v", err)
	}

	// Verify it's gone
	assignments, err := svc.GetRoleAssignments(ctx, "e1")
	if err != nil {
		t.Fatalf("failed to get role assignments: %v", err)
	}
	if len(assignments) != 0 {
		t.Errorf("expected 0 assignments after removal, got %d", len(assignments))
	}

	// Try to remove again
	err = svc.RemoveRoleAssignment(ctx, "a1")
	if !IsNotFound(err) {
		t.Fatalf("expected not found error, got %v", err)
	}
}

func TestRoleAssignmentIsExpired(t *testing.T) {
	// Assignment without expiration is not expired
	a := &RoleAssignment{ID: "a1", EmployeeID: "e1", RoleID: "r1"}
	if a.IsExpired() {
		t.Error("expected assignment without expiration to not be expired")
	}

	// Assignment with future expiration is not expired
	a2 := &RoleAssignment{
		ID:         "a2",
		EmployeeID: "e1",
		RoleID:     "r1",
		ExpiresAt:  time.Now().Add(24 * time.Hour),
	}
	if a2.IsExpired() {
		t.Error("expected future expiration to not be expired")
	}

	// Assignment with past expiration is expired
	a3 := &RoleAssignment{
		ID:         "a3",
		EmployeeID: "e1",
		RoleID:     "r1",
		ExpiresAt:  time.Now().Add(-24 * time.Hour),
	}
	if !a3.IsExpired() {
		t.Error("expected past expiration to be expired")
	}
}

func TestRoleAssignmentIsEffective(t *testing.T) {
	// Assignment effective now and not expired is effective
	a := &RoleAssignment{
		ID:            "a1",
		EmployeeID:    "e1",
		RoleID:        "r1",
		EffectiveFrom: time.Now().Add(-time.Hour),
	}
	if !a.IsEffective() {
		t.Error("expected assignment to be effective")
	}

	// Assignment with future effective date is not effective yet
	a2 := &RoleAssignment{
		ID:            "a2",
		EmployeeID:    "e1",
		RoleID:        "r1",
		EffectiveFrom: time.Now().Add(24 * time.Hour),
	}
	if a2.IsEffective() {
		t.Error("expected future effective date to not be effective yet")
	}

	// Expired assignment is not effective
	a3 := &RoleAssignment{
		ID:            "a3",
		EmployeeID:    "e1",
		RoleID:        "r1",
		EffectiveFrom: time.Now().Add(-48 * time.Hour),
		ExpiresAt:     time.Now().Add(-24 * time.Hour),
	}
	if a3.IsEffective() {
		t.Error("expected expired assignment to not be effective")
	}
}

func TestPersistenceAfterRestart(t *testing.T) {
	t.Helper()
	rbacPath := tempDBPath(t)
	identityPath := t.TempDir() + "/identity.db"

	rbacStore1, err := NewSQLiteStore(rbacPath)
	if err != nil {
		t.Fatalf("failed to create RBAC store: %v", err)
	}
	identityStore1, err := identity.NewSQLiteStore(identityPath)
	if err != nil {
		rbacStore1.Close()
		t.Fatalf("failed to create identity store: %v", err)
	}
	rbacSvc1 := NewService(rbacStore1)
	identitySvc1 := identity.NewService(identityStore1)

	ctx := context.Background()
	seedInitialPermissions(t, rbacSvc1)

	emp := &identity.Employee{ID: "e1", Name: "Alice", Status: identity.StatusActive}
	if err := identitySvc1.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	role := &Role{ID: "r1", Name: "Reader", Permissions: []string{"resource:read"}}
	if err := rbacSvc1.CreateRole(ctx, role); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	if err := rbacSvc1.AssignRole(ctx, &RoleAssignment{ID: "a1", EmployeeID: "e1", RoleID: "r1", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	// Close both stores
	if err := rbacStore1.Close(); err != nil {
		t.Fatalf("failed to close RBAC store: %v", err)
	}
	if err := identityStore1.Close(); err != nil {
		t.Fatalf("failed to close identity store: %v", err)
	}

	// Reopen and verify persistence
	rbacStore2, err := NewSQLiteStore(rbacPath)
	if err != nil {
		t.Fatalf("failed to reopen RBAC store: %v", err)
	}
	identityStore2, err := identity.NewSQLiteStore(identityPath)
	if err != nil {
		rbacStore2.Close()
		t.Fatalf("failed to reopen identity store: %v", err)
	}
	defer rbacStore2.Close()
	defer identityStore2.Close()

	rbacSvc2 := NewService(rbacStore2)
	identitySvc2 := identity.NewService(identityStore2)

	// Verify employee still exists
	gotEmp, err := identitySvc2.GetEmployee(ctx, "e1")
	if err != nil {
		t.Fatalf("failed to get employee after restart: %v", err)
	}
	if gotEmp.ID != "e1" {
		t.Errorf("expected employee e1 after restart, got %s", gotEmp.ID)
	}

	// Verify role still exists
	gotRole, err := rbacSvc2.GetRole(ctx, "r1")
	if err != nil {
		t.Fatalf("failed to get role after restart: %v", err)
	}
	if gotRole.ID != "r1" {
		t.Errorf("expected role r1 after restart, got %s", gotRole.ID)
	}

	// Verify role assignment still exists
	assignments, err := rbacSvc2.GetRoleAssignments(ctx, "e1")
	if err != nil {
		t.Fatalf("failed to get assignments after restart: %v", err)
	}
	if len(assignments) != 1 {
		t.Errorf("expected 1 assignment after restart, got %d", len(assignments))
	}
}
