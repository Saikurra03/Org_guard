// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package authz

import (
	"context"
	"testing"
	"time"

	"github.com/luckyPipewrench/pipelock/internal/orgguard/approval"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/audit"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/department"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/identity"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/policy"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/rbac"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/resource"
)

type testPolicyEvaluator struct{ store *policy.SQLiteStore }

func (e testPolicyEvaluator) Evaluate(ctx context.Context, dept, role, res, op string) (*policy.Decision, error) {
	return e.store.Evaluate(ctx, dept, role, res, op)
}
func (e testPolicyEvaluator) CurrentVersion(ctx context.Context) (int, error) {
	return e.store.CurrentVersion(ctx)
}

// TestRoleResourceOperationMatrix verifies all 8 roles x 8 resources x 4
// operations = 256 combinations against an independent policy oracle.
func TestRoleResourceOperationMatrix(t *testing.T) {
	eng, ids, depts, roles, resSvc, cleanup := newTestSetup(t)
	defer cleanup()
	ctx := context.Background()
	seedFixtures(t, ctx, ids, depts, roles, resSvc)

	approvalStore, err := approval.NewSQLiteStore(t.TempDir() + "/approval.db")
	if err != nil {
		t.Fatal(err)
	}
	defer approvalStore.Close()
	approvalSvc := approval.NewService(approvalStore)
	policyStore, err := policy.NewSQLiteStore(t.TempDir() + "/policy.db")
	if err != nil {
		t.Fatal(err)
	}
	defer policyStore.Close()
	eng = NewEngine(ids, depts, roles, resSvc, approvalSvc)
	eng.SetPolicyEvaluator(testPolicyEvaluator{store: policyStore})

	roleDefs := []struct {
		id, name, dept string
		perms          []string
	}{
		{"role-lead-dev", "Lead Developer", "dept-dev", []string{"resource:read", "resource:write", "resource:export", "resource:delete"}},
		{"role-junior-dev", "Junior Developer", "dept-dev", []string{"resource:read", "resource:write"}},
		{"role-hr-manager", "HR Manager", "dept-hr", []string{"employee:manage", "employee:read", "resource:read", "resource:write", "approval:manage"}},
		{"role-hr-analyst", "HR Analyst", "dept-hr", []string{"employee:read", "resource:read"}},
		{"role-finance-manager", "Finance Manager", "dept-finance", []string{"employee:read", "resource:read", "resource:write", "resource:export", "approval:manage"}},
		{"role-accountant", "Accountant", "dept-finance", []string{"employee:read", "resource:read", "resource:export"}},
		{"role-qa-lead", "QA Lead", "dept-testing", []string{"resource:read", "resource:write", "resource:export"}},
		{"role-qa-tester", "QA Tester", "dept-testing", []string{"resource:read"}},
	}
	resourceDefs := []struct{ id, owner string }{
		{"res-source-code", "dept-dev"}, {"res-deploy-pipeline", "dept-dev"},
		{"res-bug-tracker", "dept-dev"}, {"res-employee-directory", "dept-hr"},
		{"res-hr-records", "dept-hr"}, {"res-financial-reports", "dept-finance"},
		{"res-payroll", "dept-finance"}, {"res-test-plans", "dept-testing"},
	}
	for _, res := range resourceDefs {
		_ = resSvc.CreateResource(ctx, &resource.Resource{
			ID: res.id, Name: res.id, Type: "database", OwnerDeptID: res.owner,
			Sensitivity: resource.SensitivityInternal,
		})
	}
	ops := []Operation{OperationRead, OperationWrite, OperationExport, OperationDelete}
	opPerm := map[Operation]string{
		OperationRead: "resource:read", OperationWrite: "resource:write",
		OperationExport: "resource:export", OperationDelete: "resource:delete",
	}
	restricted := map[string]bool{"res-deploy-pipeline": true, "res-hr-records": true, "res-payroll": true}
	approvableCross := map[string]map[string]bool{
		"dept-dev":     {"res-employee-directory": true, "res-hr-records": true},
		"dept-finance": {"res-hr-records": true},
	}
	ownResource := func(empDept, resID, owner string) bool {
		return owner == empDept || (empDept == "dept-testing" && resID == "res-bug-tracker")
	}

	total, mismatches := 0, 0
	for _, rd := range roleDefs {
		empID := "matrix-" + rd.id
		if err := ids.CreateEmployee(ctx, &identity.Employee{
			ID: empID, Name: rd.name, DepartmentID: rd.dept, Status: identity.StatusActive,
		}); err != nil && !identity.IsDuplicate(err) {
			t.Fatal(err)
		}
		if err := roles.CreateRole(ctx, &rbac.Role{ID: rd.id, Name: rd.name, DepartmentID: rd.dept, Permissions: rd.perms}); err != nil && !rbac.IsDuplicate(err) {
			t.Fatal(err)
		}
		if err := roles.AssignRole(ctx, &rbac.RoleAssignment{
			ID: "assign-" + empID, EmployeeID: empID, RoleID: rd.id,
			DepartmentID: rd.dept, EffectiveFrom: time.Now().Add(-time.Hour), CreatedAt: time.Now(),
		}); err != nil && !rbac.IsDuplicate(err) {
			t.Fatal(err)
		}
		for _, res := range resourceDefs {
			for _, op := range ops {
				total++
				hasRolePerm := false
				for _, p := range rd.perms {
					if p == opPerm[op] {
						hasRolePerm = true
					}
				}
				want := DecisionDeny
				if hasRolePerm {
					switch {
					case ownResource(rd.dept, res.id, res.owner):
						if restricted[res.id] {
							want = DecisionRequireApproval
						} else {
							want = DecisionAllow
						}
					case approvableCross[rd.dept][res.id] && (op == OperationRead || op == OperationExport):
						want = DecisionRequireApproval
					default:
						want = DecisionDeny
					}
				}
				got, err := eng.Authorize(ctx, AuthorizationRequest{
					EmployeeID: empID, ResourceID: res.id, Operation: op,
				})
				if err != nil || got.Verdict != want {
					mismatches++
					t.Errorf("%s/%s/%s: got %v (%v), want %s", rd.name, res.id, op, got, err, want)
				}
			}
		}
	}
	if total != 256 {
		t.Fatalf("expected 256 combinations, ran %d", total)
	}
	if mismatches > 0 {
		t.Fatalf("%d/%d matrix mismatches", mismatches, total)
	}
	t.Logf("verified %d role x resource x operation combinations", total)
}

// TestAbsoluteDenyCannotBeApproved verifies that an active approval never
// bypasses an absolute policy DENY.
func TestAbsoluteDenyCannotBeApproved(t *testing.T) {
	eng, ids, depts, roles, resSvc, cleanup := newTestSetup(t)
	defer cleanup()
	ctx := context.Background()
	approvalStore, _ := approval.NewSQLiteStore(t.TempDir() + "/appr.db")
	defer approvalStore.Close()
	approvalSvc := approval.NewService(approvalStore)
	policyStore, _ := policy.NewSQLiteStore(t.TempDir() + "/pol.db")
	defer policyStore.Close()
	eng = NewEngine(ids, depts, roles, resSvc, approvalSvc)
	eng.SetPolicyEvaluator(testPolicyEvaluator{store: policyStore})
	_ = depts.CreateDepartment(ctx, &department.Department{ID: "dept-dev", Name: "Development"})
	_ = depts.CreateDepartment(ctx, &department.Department{ID: "dept-finance", Name: "Finance"})
	_ = ids.CreateEmployee(ctx, &identity.Employee{ID: "emp-d", Name: "Dev", DepartmentID: "dept-dev", Status: identity.StatusActive})
	_ = roles.CreateRole(ctx, &rbac.Role{ID: "r-d", Name: "Lead Developer", DepartmentID: "dept-dev", Permissions: []string{"resource:read"}})
	_ = roles.AssignRole(ctx, &rbac.RoleAssignment{ID: "a-d", EmployeeID: "emp-d", RoleID: "r-d", EffectiveFrom: time.Now().Add(-time.Hour), CreatedAt: time.Now()})
	_ = resSvc.CreateResource(ctx, &resource.Resource{ID: "res-financial-reports", Name: "Financial Reports", Type: "document_store", OwnerDeptID: "dept-finance", Sensitivity: resource.SensitivityConfidential})
	_ = approvalSvc.CreateRequest(ctx, &approval.Approval{
		ID: "APR-ABS", EmployeeID: "emp-d", ResourceID: "res-financial-reports", Operation: "READ",
		Reason: "unauthorized attempt", RequestedBy: "emp-d", Status: approval.StatusApproved,
		EffectiveFrom: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour),
	})
	d, err := eng.Authorize(ctx, AuthorizationRequest{
		EmployeeID: "emp-d", ResourceID: "res-financial-reports", Operation: OperationRead,
	})
	if err != nil || d.Verdict != DecisionDeny || d.Approvable {
		t.Fatalf("absolute DENY bypassed: %+v %v", d, err)
	}
	_ = audit.NoopLogger{}
}

// TestApprovalCannotGrantMissingRBACPermission verifies that approval elevation
// never grants an operation the employee's role does not permit.
func TestApprovalCannotGrantMissingRBACPermission(t *testing.T) {
	eng, ids, depts, roles, resSvc, cleanup := newTestSetup(t)
	defer cleanup()
	ctx := context.Background()
	approvalStore, _ := approval.NewSQLiteStore(t.TempDir() + "/appr.db")
	defer approvalStore.Close()
	approvalSvc := approval.NewService(approvalStore)
	policyStore, _ := policy.NewSQLiteStore(t.TempDir() + "/pol.db")
	defer policyStore.Close()
	eng = NewEngine(ids, depts, roles, resSvc, approvalSvc)
	eng.SetPolicyEvaluator(testPolicyEvaluator{store: policyStore})
	_ = depts.CreateDepartment(ctx, &department.Department{ID: "dept-hr", Name: "HR"})
	_ = ids.CreateEmployee(ctx, &identity.Employee{ID: "emp-analyst", Name: "HR Analyst", DepartmentID: "dept-hr", Status: identity.StatusActive})
	_ = roles.CreateRole(ctx, &rbac.Role{ID: "r-analyst", Name: "HR Analyst", DepartmentID: "dept-hr", Permissions: []string{"resource:read"}})
	_ = roles.AssignRole(ctx, &rbac.RoleAssignment{ID: "a-analyst", EmployeeID: "emp-analyst", RoleID: "r-analyst", EffectiveFrom: time.Now().Add(-time.Hour), CreatedAt: time.Now()})
	_ = resSvc.CreateResource(ctx, &resource.Resource{ID: "res-hr-records", Name: "HR Records", Type: "database", OwnerDeptID: "dept-hr", Sensitivity: resource.SensitivityRestricted})
	_ = approvalSvc.CreateRequest(ctx, &approval.Approval{
		ID: "APR-RBAC", EmployeeID: "emp-analyst", ResourceID: "res-hr-records", Operation: "EXPORT",
		Reason: "elevation attempt", RequestedBy: "emp-analyst", Status: approval.StatusApproved,
		EffectiveFrom: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour),
	})
	d, err := eng.Authorize(ctx, AuthorizationRequest{EmployeeID: "emp-analyst", ResourceID: "res-hr-records", Operation: OperationExport})
	if err != nil || d.Verdict != DecisionDeny {
		t.Fatalf("approval bypassed RBAC: %+v %v", d, err)
	}
}
