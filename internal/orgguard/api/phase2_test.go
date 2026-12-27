// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/luckyPipewrench/pipelock/internal/orgguard/approval"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/audit"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/authz"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/data"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/department"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/identity"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/rbac"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/resource"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/task"
)

func setupPhase2Server(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	abac := filepath.Join(dir, "abac.db")
	ist, err := identity.NewSQLiteStore(abac)
	if err != nil {
		t.Fatal(err)
	}
	dst, err := department.NewSQLiteStore(abac)
	if err != nil {
		t.Fatal(err)
	}
	rst, err := rbac.NewSQLiteStore(abac)
	if err != nil {
		t.Fatal(err)
	}
	rest, err := resource.NewSQLiteStore(abac)
	if err != nil {
		t.Fatal(err)
	}
	ast, err := approval.NewSQLiteStore(abac)
	if err != nil {
		t.Fatal(err)
	}
	auds, err := audit.NewSQLiteStore(abac)
	if err != nil {
		t.Fatal(err)
	}
	bst, err := data.NewSQLiteStore(filepath.Join(dir, "business.db"))
	if err != nil {
		t.Fatal(err)
	}
	tst, err := task.NewSQLiteStore(abac)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, c := range []interface{ Close() error }{ist, dst, rst, rest, ast, auds, bst, tst} {
			_ = c.Close()
		}
	})
	ids := identity.NewService(ist)
	depts := department.NewService(dst)
	roles := rbac.NewService(rst)
	res := resource.NewService(rest)
	aud := audit.NewService(auds, audit.NoopLogger{})
	appr := approval.NewService(ast, audit.NoopLogger{})
	engine := authz.NewEngine(ids, depts, roles, res, appr, phase2AuditLogger{aud})
	dsvc := data.NewService(bst, engine)
	tsvc := task.NewService(tst)
	ctx := context.Background()
	for _, p := range rbac.InitialPermissions {
		_ = roles.CreatePermission(ctx, &p)
	}
	_ = depts.CreateDepartment(ctx, &department.Department{ID: "dept-dev", Name: "Development"})
	_ = depts.CreateDepartment(ctx, &department.Department{ID: "dept-hr", Name: "HR"})
	_ = depts.CreateDepartment(ctx, &department.Department{ID: "dept-finance", Name: "Finance"})
	for _, e := range []identity.Employee{
		{ID: "emp-dev-1", Name: "Dev", DepartmentID: "dept-dev", Status: identity.StatusActive},
		{ID: "emp-hr-1", Name: "HR", DepartmentID: "dept-hr", Status: identity.StatusActive},
	} {
		if err := ids.CreateEmployee(ctx, &e); err != nil {
			t.Fatal(err)
		}
	}
	_ = roles.CreateRole(ctx, &rbac.Role{ID: "r-dev", Name: "Dev", DepartmentID: "dept-dev", Permissions: []string{"resource:read", "resource:write"}})
	_ = roles.CreateRole(ctx, &rbac.Role{ID: "r-approver", Name: "Approver", DepartmentID: "dept-hr", Permissions: []string{"resource:read", "approval:manage"}})
	_ = roles.AssignRole(ctx, &rbac.RoleAssignment{ID: "a1", EmployeeID: "emp-dev-1", RoleID: "r-dev", DepartmentID: "dept-dev", EffectiveFrom: time.Now(), CreatedAt: time.Now()})
	_ = roles.AssignRole(ctx, &rbac.RoleAssignment{ID: "a2", EmployeeID: "emp-hr-1", RoleID: "r-approver", DepartmentID: "dept-hr", EffectiveFrom: time.Now(), CreatedAt: time.Now()})
	_ = res.CreateResource(ctx, &resource.Resource{ID: "res-source-code", Name: "Source", Type: "code_repository", OwnerDeptID: "dept-dev", Sensitivity: resource.SensitivityConfidential})
	_ = res.CreateResource(ctx, &resource.Resource{ID: "res-deploy-pipeline", Name: "Deploy", Type: "ci_cd", OwnerDeptID: "dept-dev", Sensitivity: resource.SensitivityRestricted})
	_ = res.CreateResource(ctx, &resource.Resource{ID: "res-employee-directory", Name: "Directory", Type: "directory", OwnerDeptID: "dept-hr", Sensitivity: resource.SensitivityInternal})
	if _, err := dsvc.SeedIfEmpty(ctx); err != nil {
		t.Fatal(err)
	}
	srv := NewServerWithOptions(ServerOptions{
		IdentitySvc: ids, DepartmentSvc: depts, RBACSvc: roles, ResourceSvc: res,
		AuthzEngine: engine, AuditSvc: aud, ApprovalSvc: appr, TaskSvc: tsvc, DataSvc: dsvc,
		BearerToken: "test-token",
		EmployeeTokens: map[string]string{
			"emp-dev-1": "token-dev",
			"emp-hr-1":  "token-hr",
		},
	})
	return srv.Routes()
}

type phase2AuditLogger struct{ svc *audit.Service }

func (a phase2AuditLogger) Log(e audit.Entry) error { return a.svc.Log(context.Background(), e) }
func (a phase2AuditLogger) Close() error            { return nil }

func phase2Do(t *testing.T, h http.Handler, method, path, token string, body any) (int, string) {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestBoundTokenPreventsEmployeeImpersonation(t *testing.T) {
	h := setupPhase2Server(t)
	code, body := phase2Do(t, h, http.MethodPost, "/api/v1/orgguard/permissions/check", "token-dev",
		map[string]string{"employee_id": "emp-hr-1", "permission_id": "approval:manage"})
	if code != http.StatusForbidden || !strings.Contains(body, "does not match") {
		t.Fatalf("expected impersonation denial, got %d %s", code, body)
	}
	code, body = phase2Do(t, h, http.MethodPost, "/api/v1/orgguard/permissions/check", "token-dev",
		map[string]string{"employee_id": "emp-dev-1", "permission_id": "resource:write"})
	if code != http.StatusOK || !strings.Contains(body, `"has_permission":true`) {
		t.Fatalf("expected bound employee permission, got %d %s", code, body)
	}
	code, _ = phase2Do(t, h, http.MethodPost, "/api/v1/orgguard/roles", "token-dev",
		map[string]any{"employee_id": "emp-hr-1", "id": "r-evil", "name": "Evil"})
	if code != http.StatusForbidden {
		t.Fatalf("expected requirePermission impersonation denial, got %d", code)
	}
}

func TestApprovalRequestWithoutManagePermission(t *testing.T) {
	h := setupPhase2Server(t)
	code, body := phase2Do(t, h, http.MethodPost, "/api/v1/orgguard/approval-requests", "token-dev",
		map[string]string{
			"employee_id": "emp-dev-1", "resource_id": "res-deploy-pipeline", "operation": "READ",
			"reason": "Deploy requested via chat [chat_task_id=task-1]", "requested_by": "emp-dev-1",
		})
	if code != http.StatusCreated || !strings.Contains(body, `"id":"APR-`) {
		t.Fatalf("expected APR-XXXX approval request, got %d %s", code, body)
	}
	if !strings.Contains(body, `"department_id":"dept-dev"`) {
		t.Fatalf("expected verified department, got %s", body)
	}
}

func TestApproverIdentityBindingAndClearErrors(t *testing.T) {
	// Strict mode: unbound shared token cannot approve or select an employee.
	h := setupPhase2Server(t)
	code, body := phase2Do(t, h, http.MethodPost, "/api/v1/orgguard/approvals/APR-0001/approve", "test-token",
		map[string]string{"approver_id": "arp-1223"})
	if code != http.StatusUnauthorized {
		t.Fatalf("expected unbound token rejection, got %d %s", code, body)
	}

	// Strict bound-approver mode: token must map to an employee; body cannot impersonate.
	dir := t.TempDir()
	abac := filepath.Join(dir, "abac.db")
	ist, _ := identity.NewSQLiteStore(abac)
	dst, _ := department.NewSQLiteStore(abac)
	rst, _ := rbac.NewSQLiteStore(abac)
	rest, _ := resource.NewSQLiteStore(abac)
	ast, _ := approval.NewSQLiteStore(abac)
	auds, _ := audit.NewSQLiteStore(abac)
	tst, _ := task.NewSQLiteStore(abac)
	t.Cleanup(func() {
		for _, c := range []interface{ Close() error }{ist, dst, rst, rest, ast, auds, tst} {
			_ = c.Close()
		}
	})
	ids := identity.NewService(ist)
	depts := department.NewService(dst)
	roles := rbac.NewService(rst)
	res := resource.NewService(rest)
	aud := audit.NewService(auds, audit.NoopLogger{})
	appr := approval.NewService(ast, phase2AuditLogger{aud})
	engine := authz.NewEngine(ids, depts, roles, res, appr, phase2AuditLogger{aud})
	ctx := context.Background()
	for _, p := range rbac.InitialPermissions {
		_ = roles.CreatePermission(ctx, &p)
	}
	_ = depts.CreateDepartment(ctx, &department.Department{ID: "dept-hr", Name: "HR"})
	_ = depts.CreateDepartment(ctx, &department.Department{ID: "dept-dev", Name: "Development"})
	_ = ids.CreateEmployee(ctx, &identity.Employee{ID: "emp-hr-1", Name: "HR Manager", DepartmentID: "dept-hr", Status: identity.StatusActive})
	_ = ids.CreateEmployee(ctx, &identity.Employee{ID: "emp-fin-1", Name: "Finance Manager", DepartmentID: "dept-finance", Status: identity.StatusActive})
	_ = ids.CreateEmployee(ctx, &identity.Employee{ID: "emp-dev-1", Name: "Lead Developer", DepartmentID: "dept-dev", Status: identity.StatusActive})
	_ = roles.CreateRole(ctx, &rbac.Role{ID: "r-approver", Name: "Finance Manager", Permissions: []string{"approval:manage", "resource:read"}})
	_ = roles.AssignRole(ctx, &rbac.RoleAssignment{ID: "a-fin", EmployeeID: "emp-fin-1", RoleID: "r-approver", EffectiveFrom: time.Now(), CreatedAt: time.Now()})
	if err := appr.CreateRequest(ctx, &approval.Approval{
		ID: "APR-0001", EmployeeID: "emp-dev-1", ResourceID: "res-source-code", Operation: "WRITE",
		Reason: "request", RequestedBy: "emp-dev-1", Status: approval.StatusPending,
		EffectiveFrom: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	strict := NewServerWithOptions(ServerOptions{
		IdentitySvc: ids, DepartmentSvc: depts, RBACSvc: roles, ResourceSvc: res,
		AuthzEngine: engine, AuditSvc: aud, ApprovalSvc: appr, TaskSvc: task.NewService(tst),
		BearerToken: "test-token", EmployeeTokens: map[string]string{"emp-fin-1": "token-fin"},

	}).Routes()

	for _, tc := range []struct{ token, approver string; code int }{
		{"test-token", "emp-fin-1", http.StatusUnauthorized},
		{"token-fin", "emp-hr-1", http.StatusForbidden},
		{"token-fin", "arp-1223", http.StatusForbidden},
		{"token-fin", "emp-dev-1", http.StatusForbidden},
	} {
		code, body := phase2Do(t, strict, http.MethodPost, "/api/v1/orgguard/approvals/APR-0001/approve", tc.token,
			map[string]string{"approver_id": tc.approver})
		if code != tc.code {
			t.Fatalf("token=%s approver=%s: got %d %s, want %d", tc.token, tc.approver, code, body, tc.code)
		}
	}
	code, body = phase2Do(t, strict, http.MethodPost, "/api/v1/orgguard/approvals/APR-0001/approve", "token-fin",
		map[string]string{"approver_id": "emp-fin-1"})
	if code != http.StatusOK || !strings.Contains(body, `"approved_by_name":"Finance Manager"`) {
		t.Fatalf("expected approved_by_name, got %d %s", code, body)
	}
	code, _ = phase2Do(t, strict, http.MethodGet, "/api/v1/orgguard/session", "token-fin", nil)
	if code != http.StatusOK {
		t.Fatalf("session endpoint failed: %d", code)
	}
}

func TestChatTaskAndDataEndpoints(t *testing.T) {
	h := setupPhase2Server(t)
	code, body := phase2Do(t, h, http.MethodPost, "/api/v1/orgguard/chat-tasks", "token-dev",
		map[string]string{"employee_id": "emp-dev-1", "department_id": "dept-dev", "prompt": "Deploy", "plan_json": `{"resource_id":"res-deploy-pipeline"}`})
	if code != http.StatusCreated || !strings.Contains(body, `"status":"pending"`) {
		t.Fatalf("create task: %d %s", code, body)
	}
	var created struct{ Task struct{ ID string `json:"id"` } `json:"task"` }
	_ = json.Unmarshal([]byte(body), &created)
	code, body = phase2Do(t, h, http.MethodPatch, "/api/v1/orgguard/chat-tasks/"+created.Task.ID, "token-dev",
		map[string]string{"approval_id": "APR-0100"})
	if code != http.StatusOK || !strings.Contains(body, `"approval_id":"APR-0100"`) {
		t.Fatalf("bind approval: %d %s", code, body)
	}
	code, body = phase2Do(t, h, http.MethodGet, "/api/v1/orgguard/approvals", "token-hr", nil)
	if code != http.StatusOK {
		t.Fatalf("list approvals: %d %s", code, body)
	}
	code, body = phase2Do(t, h, http.MethodPost, "/api/v1/orgguard/data/query", "token-hr",
		map[string]any{"employee_id": "emp-hr-1", "resource_id": "res-employee-directory", "operation": "READ", "dataset": "hr_employees"})
	if code != http.StatusOK || !strings.Contains(body, `"ALLOW"`) {
		t.Fatalf("HR data query: %d %s", code, body)
	}
	code, body = phase2Do(t, h, http.MethodPost, "/api/v1/orgguard/data/query", "token-dev",
		map[string]any{"employee_id": "emp-dev-1", "resource_id": "res-source-code", "operation": "READ", "dataset": "hr_employees"})
	if code != http.StatusForbidden {
		t.Fatalf("Development HR data access should be denied: %d %s", code, body)
	}
}
