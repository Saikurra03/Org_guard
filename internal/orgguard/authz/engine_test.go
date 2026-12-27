// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package authz

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/luckyPipewrench/pipelock/internal/orgguard/approval"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/audit"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/department"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/identity"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/rbac"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/resource"
)

func tempDBPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, "authz.db")
}

func newTestSetup(t *testing.T) (*Engine, *identity.Service, *department.Service, *rbac.Service, *resource.Service, func()) {
	t.Helper()
	identityPath := tempDBPath(t)
	deptPath := tempDBPath(t)
	rbacPath := tempDBPath(t)
	resourcePath := tempDBPath(t)

	identityStore, err := identity.NewSQLiteStore(identityPath)
	if err != nil {
		t.Fatalf("failed to create identity store: %v", err)
	}
	deptStore, err := department.NewSQLiteStore(deptPath)
	if err != nil {
		identityStore.Close()
		t.Fatalf("failed to create department store: %v", err)
	}
	rbacStore, err := rbac.NewSQLiteStore(rbacPath)
	if err != nil {
		identityStore.Close()
		deptStore.Close()
		t.Fatalf("failed to create RBAC store: %v", err)
	}
	resourceStore, err := resource.NewSQLiteStore(resourcePath)
	if err != nil {
		identityStore.Close()
		deptStore.Close()
		rbacStore.Close()
		t.Fatalf("failed to create resource store: %v", err)
	}
	approvalStore, err := approval.NewSQLiteStore(t.TempDir() + "/approval.db")
	if err != nil {
		identityStore.Close()
		deptStore.Close()
		rbacStore.Close()
		resourceStore.Close()
		t.Fatalf("failed to create approval store: %v", err)
	}

	identitySvc := identity.NewService(identityStore)
	departmentSvc := department.NewService(deptStore)
	rbacSvc := rbac.NewService(rbacStore)
	resourceSvc := resource.NewService(resourceStore)
	approvalSvc := approval.NewService(approvalStore)
	authzEngine := NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, approvalSvc)

	cleanup := func() {
		_ = identityStore.Close()
		_ = deptStore.Close()
		_ = rbacStore.Close()
		_ = resourceStore.Close()
		_ = approvalStore.Close()
	}

	return authzEngine, identitySvc, departmentSvc, rbacSvc, resourceSvc, cleanup
}

func seedFixtures(t *testing.T, ctx context.Context, identitySvc *identity.Service, departmentSvc *department.Service, rbacSvc *rbac.Service, resourceSvc *resource.Service) {
	t.Helper()

	// Seed permissions
	for _, p := range rbac.InitialPermissions {
		if err := rbacSvc.CreatePermission(ctx, &p); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to seed permission %s: %v", p.ID, err)
		}
	}

	// Seed departments
	deptEng := &department.Department{ID: "dept-eng", Name: "Engineering"}
	deptSales := &department.Department{ID: "dept-sales", Name: "Sales"}
	deptHR := &department.Department{ID: "dept-hr", Name: "HR"}
	for _, d := range []*department.Department{deptEng, deptSales, deptHR} {
		if err := departmentSvc.CreateDepartment(ctx, d); err != nil && !department.IsDuplicate(err) {
			t.Fatalf("failed to seed department %s: %v", d.ID, err)
		}
	}

	// Seed employees
	empActive := &identity.Employee{ID: "emp-active", Name: "Active User", DepartmentID: "dept-eng", Status: identity.StatusActive}
	empSuspended := &identity.Employee{ID: "emp-suspended", Name: "Suspended User", DepartmentID: "dept-eng", Status: identity.StatusSuspended}
	for _, e := range []*identity.Employee{empActive, empSuspended} {
		if err := identitySvc.CreateEmployee(ctx, e); err != nil && !identity.IsDuplicate(err) {
			t.Fatalf("failed to seed employee %s: %v", e.ID, err)
		}
	}

	// Seed roles
	roleReader := &rbac.Role{ID: "role-reader", Name: "Reader", Permissions: []string{"resource:read"}}
	roleWriter := &rbac.Role{ID: "role-writer", Name: "Writer", Permissions: []string{"resource:read", "resource:write"}}
	roleAdmin := &rbac.Role{ID: "role-admin", Name: "Admin", Permissions: []string{"resource:read", "resource:write", "resource:export", "resource:delete"}}
	for _, r := range []*rbac.Role{roleReader, roleWriter, roleAdmin} {
		if err := rbacSvc.CreateRole(ctx, r); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to seed role %s: %v", r.ID, err)
		}
	}

	// Assign roles
	rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a1", EmployeeID: "emp-active", RoleID: "role-reader", DepartmentID: "dept-eng", EffectiveFrom: time.Now()})
	rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a2", EmployeeID: "emp-suspended", RoleID: "role-reader", DepartmentID: "dept-eng", EffectiveFrom: time.Now()})

	// Seed resources
	resPublic := &resource.Resource{ID: "res-public", Name: "Public API", Type: "api_endpoint", OwnerDeptID: "dept-eng", Sensitivity: resource.SensitivityPublic}
	resInternal := &resource.Resource{ID: "res-internal", Name: "Internal Wiki", Type: "file_store", OwnerDeptID: "dept-eng", Sensitivity: resource.SensitivityInternal}
	resConfidential := &resource.Resource{ID: "res-confidential", Name: "Confidential DB", Type: "database", OwnerDeptID: "dept-eng", Sensitivity: resource.SensitivityConfidential}
	resRestricted := &resource.Resource{ID: "res-restricted", Name: "Secret DB", Type: "database", OwnerDeptID: "dept-eng", Sensitivity: resource.SensitivityRestricted}
	for _, r := range []*resource.Resource{resPublic, resInternal, resConfidential, resRestricted} {
		if err := resourceSvc.CreateResource(ctx, r); err != nil && !resource.IsDuplicate(err) {
			t.Fatalf("failed to seed resource %s: %v", r.ID, err)
		}
	}
}

func TestEngineAllowPublicResource(t *testing.T) {
	eng, identitySvc, departmentSvc, rbacSvc, resourceSvc, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedFixtures(t, ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)

	// Active employee with reader role can read public resource
	decision, err := eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID: "emp-active",
		ResourceID: "res-public",
		Operation:  OperationRead,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Verdict != DecisionAllow {
		t.Errorf("expected ALLOW, got %s: %s", decision.Verdict, decision.Reason)
	}
}

func TestEngineDenySuspendedEmployee(t *testing.T) {
	eng, identitySvc, departmentSvc, rbacSvc, resourceSvc, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedFixtures(t, ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)

	// Suspended employee should be denied even with a role
	decision, err := eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID: "emp-suspended",
		ResourceID: "res-public",
		Operation:  OperationRead,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Verdict != DecisionDeny {
		t.Errorf("expected DENY, got %s: %s", decision.Verdict, decision.Reason)
	}
	if !stringsContains(decision.Reason, "suspended") {
		t.Errorf("expected reason to mention suspended, got %q", decision.Reason)
	}
}

func TestEngineDenyNonexistentEmployee(t *testing.T) {
	eng, identitySvc, departmentSvc, rbacSvc, resourceSvc, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedFixtures(t, ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)

	decision, err := eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID: "emp-nonexistent",
		ResourceID: "res-public",
		Operation:  OperationRead,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Verdict != DecisionDeny {
		t.Errorf("expected DENY, got %s: %s", decision.Verdict, decision.Reason)
	}
	if !stringsContains(decision.Reason, "not found") {
		t.Errorf("expected reason to mention not found, got %q", decision.Reason)
	}
}

func TestEngineDenyMissingPermission(t *testing.T) {
	eng, identitySvc, departmentSvc, rbacSvc, resourceSvc, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedFixtures(t, ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)

	// Employee with only reader role cannot write
	decision, err := eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID: "emp-active",
		ResourceID: "res-internal",
		Operation:  OperationWrite,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Verdict != DecisionDeny {
		t.Errorf("expected DENY, got %s: %s", decision.Verdict, decision.Reason)
	}
}

func TestEngineRequireApprovalRestrictedResource(t *testing.T) {
	eng, identitySvc, departmentSvc, rbacSvc, resourceSvc, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedFixtures(t, ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)

	// Give admin role to active employee (unscoped - applies to all departments)
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a4", EmployeeID: "emp-active", RoleID: "role-admin", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign admin role: %v", err)
	}

	// Admin with delete permission on RESTRICTED resource still requires approval
	decision, err := eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID:   "emp-active",
		ResourceID:   "res-restricted",
		Operation:    OperationDelete,
		DepartmentID: "dept-eng",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Verdict != DecisionRequireApproval {
		t.Errorf("expected REQUIRE_APPROVAL, got %s: %s", decision.Verdict, decision.Reason)
	}
}

func TestEngineRedactCrossDepartmentConfidential(t *testing.T) {
	eng, identitySvc, departmentSvc, rbacSvc, resourceSvc, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedFixtures(t, ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)

	// Give admin role to active employee
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a4", EmployeeID: "emp-active", RoleID: "role-admin", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign admin role: %v", err)
	}

	// Create an employee in dept-sales accessing a confidential resource owned by dept-eng
	empSales := &identity.Employee{ID: "emp-sales", Name: "Sales User", DepartmentID: "dept-sales", Status: identity.StatusActive}
	if err := identitySvc.CreateEmployee(ctx, empSales); err != nil && !identity.IsDuplicate(err) {
		t.Fatalf("failed to create sales employee: %v", err)
	}
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a5", EmployeeID: "emp-sales", RoleID: "role-admin", DepartmentID: "dept-sales", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign admin role to sales employee: %v", err)
	}

	// Employee from dept-sales accessing CONFIDENTIAL resource owned by dept-eng
	decision, err := eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID:   "emp-sales",
		ResourceID:   "res-confidential",
		Operation:    OperationRead,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Verdict != DecisionRedact {
		t.Errorf("expected REDACT, got %s: %s", decision.Verdict, decision.Reason)
	}
}

func TestEngineDenyNonexistentResource(t *testing.T) {
	eng, identitySvc, departmentSvc, rbacSvc, resourceSvc, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedFixtures(t, ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)

	decision, err := eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID: "emp-active",
		ResourceID: "res-nonexistent",
		Operation:  OperationRead,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Verdict != DecisionDeny {
		t.Errorf("expected DENY, got %s: %s", decision.Verdict, decision.Reason)
	}
}

func TestEngineInvalidOperation(t *testing.T) {
	eng, identitySvc, departmentSvc, rbacSvc, resourceSvc, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()
	seedFixtures(t, ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)

	decision, err := eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID: "emp-active",
		ResourceID: "res-public",
		Operation:  "INVALID_OP",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Verdict != DecisionDeny {
		t.Errorf("expected DENY, got %s: %s", decision.Verdict, decision.Reason)
	}
}

func TestEngineEmptyEmployeeID(t *testing.T) {
	eng, _, _, _, _, cleanup := newTestSetup(t)
	defer cleanup()

	ctx := context.Background()

	decision, err := eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID: "",
		ResourceID: "res-public",
		Operation:  OperationRead,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Verdict != DecisionDeny {
		t.Errorf("expected DENY, got %s: %s", decision.Verdict, decision.Reason)
	}
	if !stringsContains(decision.Reason, "required") {
		t.Errorf("expected reason to mention required, got %q", decision.Reason)
	}
}

func TestDecisionHelpers(t *testing.T) {
	allow := &AuthorizationDecision{Verdict: DecisionAllow}
	deny := &AuthorizationDecision{Verdict: DecisionDeny}
	redact := &AuthorizationDecision{Verdict: DecisionRedact}
	approve := &AuthorizationDecision{Verdict: DecisionRequireApproval}

	if !allow.IsAllowed() {
		t.Error("ALLOW should be allowed")
	}
	if deny.IsAllowed() {
		t.Error("DENY should not be allowed")
	}
	if !redact.IsAllowed() {
		t.Error("REDACT should be allowed")
	}
	if approve.IsAllowed() {
		t.Error("REQUIRE_APPROVAL should not be allowed")
	}

	if !deny.IsBlocked() {
		t.Error("DENY should be blocked")
	}
	if allow.IsBlocked() {
		t.Error("ALLOW should not be blocked")
	}

	if !approve.RequiresApproval() {
		t.Error("REQUIRE_APPROVAL should require approval")
	}
	if allow.RequiresApproval() {
		t.Error("ALLOW should not require approval")
	}
}

func TestFailClosedOnIdentityError(t *testing.T) {
	// Create engine without a real identity store (will fail on lookup)
	eng := NewEngine(nil, nil, nil, nil, nil, nil)
	eng.FailClosed = true

	ctx := context.Background()

	_, err := eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID: "emp-any",
		ResourceID: "res-any",
		Operation:  OperationRead,
	})
	if err == nil {
		t.Error("expected error when identity service is nil and fail-closed")
	}
}

var _ = time.Time{}

// testAuditLoggerAdapter adapts *audit.Service to the authz.Engine's
// audit.Logger interface for testing.
type testAuditLoggerAdapter struct {
	svc *audit.Service
	ctx context.Context
}

func (a *testAuditLoggerAdapter) Log(entry audit.Entry) error {
	return a.svc.Log(a.ctx, entry)
}

func (a *testAuditLoggerAdapter) Close() error {
	return a.svc.Close()
}

func stringsContains(s, substr string) bool {
	return len(s) >= len(substr) && containsStr(s, substr)
}

func containsStr(s, substr string) bool {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// TestEngineApprovalElevatesToAllow verifies that an active approval
// elevates a RESTRICTED resource decision from REQUIRE_APPROVAL to ALLOW.
func TestEngineApprovalElevatesToAllow(t *testing.T) {
	eng, identitySvc, departmentSvc, rbacSvc, resourceSvc, cleanup := newTestSetup(t)
	defer cleanup()

	// Add approval store and service
	approvalStore, err := approval.NewSQLiteStore(t.TempDir() + "/approval.db")
	if err != nil {
		t.Fatalf("failed to create approval store: %v", err)
	}
	defer approvalStore.Close()
	approvalSvc := approval.NewService(approvalStore)

	// Recreate engine with approval service
	eng = NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, approvalSvc)

	ctx := context.Background()
	seedFixtures(t, ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)

	// Give admin role to active employee
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a4", EmployeeID: "emp-active", RoleID: "role-admin", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign admin role: %v", err)
	}

	// Step 1: Without approval, RESTRICTED resource returns REQUIRE_APPROVAL
	decision, err := eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID:   "emp-active",
		ResourceID:   "res-restricted",
		Operation:    OperationWrite,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Verdict != DecisionRequireApproval {
		t.Errorf("expected REQUIRE_APPROVAL without approval, got %s: %s", decision.Verdict, decision.Reason)
	}

	// Step 2: Create an active approval for emp-active / res-restricted / WRITE
	now := time.Now()
	err = approvalSvc.CreateRequest(ctx, &approval.Approval{
		ID:            "appr-1",
		EmployeeID:    "emp-active",
		ResourceID:    "res-restricted",
		Operation:     "WRITE",
		Reason:        "Test approval",
		RequestedBy:   "emp-active",
		Status:        approval.StatusApproved,
		EffectiveFrom: now.Add(-time.Hour),
		ExpiresAt:     now.Add(24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("failed to create approval: %v", err)
	}

	// Step 3: With active approval, same request returns ALLOW
	decision, err = eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID:   "emp-active",
		ResourceID:   "res-restricted",
		Operation:    OperationWrite,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Verdict != DecisionAllow {
		t.Errorf("expected ALLOW with active approval, got %s: %s", decision.Verdict, decision.Reason)
	}
}

func TestEngineApprovalElevatesMissingPermissionOnlyForExactScope(t *testing.T) {
	eng, identitySvc, departmentSvc, rbacSvc, resourceSvc, cleanup := newTestSetup(t)
	defer cleanup()
	approvalStore, err := approval.NewSQLiteStore(t.TempDir() + "/approval.db")
	if err != nil {
		t.Fatal(err)
	}
	defer approvalStore.Close()
	approvalSvc := approval.NewService(approvalStore)
	eng = NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, approvalSvc)
	ctx := context.Background()
	seedFixtures(t, ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)

	req := AuthorizationRequest{EmployeeID: "emp-active", ResourceID: "res-public", Operation: OperationExport}
	dec, err := eng.Authorize(ctx, req)
	if err != nil || dec.Verdict != DecisionDeny {
		t.Fatalf("expected DENY without approval, got %+v %v", dec, err)
	}
	now := time.Now()
	if err := approvalSvc.CreateRequest(ctx, &approval.Approval{
		ID: "appr-scoped", EmployeeID: "emp-active", ResourceID: "res-public", Operation: "EXPORT",
		Reason: "Scoped elevation", RequestedBy: "emp-active", Status: approval.StatusApproved,
		EffectiveFrom: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	dec, err = eng.Authorize(ctx, req)
	if err != nil || dec.Verdict != DecisionDeny {
		t.Fatalf("approval must not grant missing RBAC permission, got %+v %v", dec, err)
	}
	for _, other := range []AuthorizationRequest{
		{EmployeeID: "emp-active", ResourceID: "res-public", Operation: OperationDelete},
		{EmployeeID: "emp-active", ResourceID: "res-restricted", Operation: OperationExport},
		{EmployeeID: "emp-suspended", ResourceID: "res-public", Operation: OperationExport},
	} {
		d, err := eng.Authorize(ctx, other)
		if err != nil || d.Verdict == DecisionAllow {
			t.Fatalf("approval leaked outside its exact scope: %+v -> %+v %v", other, d, err)
		}
	}
}

// TestEngineAuditLoggingPersistent verifies that authorization decisions
// are persisted to the audit store via the real audit logger.
func TestEngineAuditLoggingPersistent(t *testing.T) {
	eng, identitySvc, departmentSvc, rbacSvc, resourceSvc, cleanup := newTestSetup(t)
	defer cleanup()

	// Add audit store and service
	auditStore, err := audit.NewSQLiteStore(t.TempDir() + "/audit.db")
	if err != nil {
		t.Fatalf("failed to create audit store: %v", err)
	}
	defer auditStore.Close()
	auditSvc := audit.NewService(auditStore, audit.NoopLogger{})

	// Recreate engine with real audit logger
	eng = NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, nil, &testAuditLoggerAdapter{svc: auditSvc, ctx: context.Background()})
	eng.SetPolicyVersion("test-policy-v1")

	ctx := context.Background()
	seedFixtures(t, ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)

	// Give admin role to active employee
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a4", EmployeeID: "emp-active", RoleID: "role-admin", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign admin role: %v", err)
	}

	// Authorize a public resource
	_, err = eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID:   "emp-active",
		ResourceID:   "res-public",
		Operation:    OperationRead,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify audit entry was persisted
	entries, err := auditSvc.ListEntries(ctx, audit.EntryFilter{})
	if err != nil {
		t.Fatalf("failed to list audit entries: %v", err)
	}
	if len(entries) == 0 {
		t.Error("expected at least one audit entry, got 0")
	}
	found := false
	for _, e := range entries {
		if e.EmployeeID == "emp-active" && e.ResourceID == "res-public" && e.Decision == "ALLOW" {
			found = true
			if e.PolicyVersion != "test-policy-v1" {
				t.Errorf("expected policy version 'test-policy-v1', got %q", e.PolicyVersion)
			}
		}
	}
	if !found {
		t.Error("expected audit entry for emp-active / res-public ALLOW with policy version")
	}
}
