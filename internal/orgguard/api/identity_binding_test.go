// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package api

import (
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
	"github.com/luckyPipewrench/pipelock/internal/orgguard/policy"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/rbac"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/resource"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/task"
)

func setupIdentityBindingServer(t *testing.T) (http.Handler, map[string]string) {
	t.Helper()
	dir := t.TempDir()
	db := filepath.Join(dir, "orgguard.db")
	ist, _ := identity.NewSQLiteStore(db)
	dst, _ := department.NewSQLiteStore(db)
	rst, _ := rbac.NewSQLiteStore(db)
	rest, _ := resource.NewSQLiteStore(db)
	ast, _ := approval.NewSQLiteStore(db)
	auds, _ := audit.NewSQLiteStore(db)
	tst, _ := task.NewSQLiteStore(db)
	pst, _ := policy.NewSQLiteStore(db)
	t.Cleanup(func() {
		for _, c := range []interface{ Close() error }{ist, dst, rst, rest, ast, auds, tst, pst} {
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
	pol := policy.NewService(pst, nil)
	engine.SetPolicyEvaluator(pol)
	ctx := context.Background()
	for _, p := range rbac.InitialPermissions {
		_ = roles.CreatePermission(ctx, &p)
	}
	_ = depts.CreateDepartment(ctx, &department.Department{ID: "dept-dev", Name: "Development"})
	_ = depts.CreateDepartment(ctx, &department.Department{ID: "dept-hr", Name: "HR"})
	_ = depts.CreateDepartment(ctx, &department.Department{ID: "dept-finance", Name: "Finance"})
	_ = depts.CreateDepartment(ctx, &department.Department{ID: "dept-testing", Name: "Testing"})
	emps := []identity.Employee{
		{ID: "emp-dev-1", Name: "Lead Developer", DepartmentID: "dept-dev", Status: identity.StatusActive},
		{ID: "emp-dev-2", Name: "Junior Developer", DepartmentID: "dept-dev", Status: identity.StatusActive},
		{ID: "emp-hr-1", Name: "HR Manager", DepartmentID: "dept-hr", Status: identity.StatusActive},
		{ID: "emp-hr-2", Name: "HR Analyst", DepartmentID: "dept-hr", Status: identity.StatusActive},
		{ID: "emp-fin-1", Name: "Finance Manager", DepartmentID: "dept-finance", Status: identity.StatusActive},
		{ID: "emp-fin-2", Name: "Accountant", DepartmentID: "dept-finance", Status: identity.StatusActive},
		{ID: "emp-test-1", Name: "QA Lead", DepartmentID: "dept-testing", Status: identity.StatusActive},
		{ID: "emp-test-2", Name: "QA Tester", DepartmentID: "dept-testing", Status: identity.StatusActive},
	}
	tokens := map[string]string{}
	for _, e := range emps {
		if err := ids.CreateEmployee(ctx, &e); err != nil {
			t.Fatal(err)
		}
		tokens[e.ID] = "bound-" + e.ID
	}
	rolesDef := []struct {
		id, name, dept string
		perms          []string
	}{
		{"r-lead", "Lead Developer", "dept-dev", []string{"resource:read", "resource:write", "resource:export", "resource:delete"}},
		{"r-junior", "Junior Developer", "dept-dev", []string{"resource:read", "resource:write"}},
		{"r-hr-mgr", "HR Manager", "dept-hr", []string{"employee:read", "resource:read", "resource:write", "approval:manage"}},
		{"r-hr-analyst", "HR Analyst", "dept-hr", []string{"employee:read", "resource:read"}},
		{"r-fin-mgr", "Finance Manager", "dept-finance", []string{"employee:read", "resource:read", "resource:write", "resource:export", "approval:manage"}},
		{"r-accountant", "Accountant", "dept-finance", []string{"employee:read", "resource:read", "resource:export"}},
		{"r-qa-lead", "QA Lead", "dept-testing", []string{"resource:read", "resource:write", "resource:export"}},
		{"r-qa-tester", "QA Tester", "dept-testing", []string{"resource:read"}},
		{"r-sec-admin", "Security Administrator", "", []string{"policy:manage", "audit:read", "employee:manage"}},
	}
	for _, r := range rolesDef {
		_ = roles.CreateRole(ctx, &rbac.Role{ID: r.id, Name: r.name, DepartmentID: r.dept, Permissions: r.perms})
	}
	assign := map[string]string{
		"emp-dev-1": "r-lead", "emp-dev-2": "r-junior", "emp-hr-1": "r-hr-mgr",
		"emp-hr-2": "r-hr-analyst", "emp-fin-1": "r-fin-mgr", "emp-fin-2": "r-accountant",
		"emp-test-1": "r-qa-lead", "emp-test-2": "r-qa-tester",
	}
	for emp, role := range assign {
		_ = roles.AssignRole(ctx, &rbac.RoleAssignment{
			ID: "a-" + emp, EmployeeID: emp, RoleID: role, DepartmentID: "",
			EffectiveFrom: time.Now().Add(-time.Hour), CreatedAt: time.Now(),
		})
	}
	_ = res.CreateResource(ctx, &resource.Resource{ID: "res-source-code", Name: "Source", Type: "code_repository", OwnerDeptID: "dept-dev", Sensitivity: resource.SensitivityConfidential})
	_ = res.CreateResource(ctx, &resource.Resource{ID: "res-hr-records", Name: "HR", Type: "database", OwnerDeptID: "dept-hr", Sensitivity: resource.SensitivityRestricted})
	_ = appr.CreateRequest(ctx, &approval.Approval{
		ID: "APR-0001", EmployeeID: "emp-hr-2", ResourceID: "res-hr-records", Operation: "READ",
		Reason: "pending", RequestedBy: "emp-hr-2", Status: approval.StatusPending, EffectiveFrom: time.Now(),
	})
	serviceTokens := map[string]map[string]bool{
		"svc-token": {"service:approvals_read": true, "service:chat_tasks_read": true,
			"service:chat_tasks_write": true, "service:audit_append": true, "service:health_read": true},
	}
	bstore, _ := data.NewSQLiteStore(filepath.Join(dir, "business.db"))
	t.Cleanup(func() { _ = bstore.Close() })
	dsvc := data.NewService(bstore, engine, ids)
	_, _ = dsvc.SeedIfEmpty(context.Background())

	srv := NewServerWithOptions(ServerOptions{
		IdentitySvc: ids, DepartmentSvc: depts, RBACSvc: roles, ResourceSvc: res,
		AuditSvc: aud, AuthzEngine: engine, ApprovalSvc: appr,
		TaskSvc: task.NewService(tst), PolicySvc: pol, DataSvc: dsvc,
		BearerToken: "test-token", EmployeeTokens: tokens, ServiceTokens: serviceTokens,
	})
	return srv.Routes(), tokens
}

func TestStrictIdentityBindingAcrossAllEndpoints(t *testing.T) {
	h, tokens := setupIdentityBindingServer(t)
	cases := []struct {
		method, path, token string
		body                any
		want                int
		label               string
	}{
		{"GET", "/api/v1/orgguard/employees/emp-dev-1", tokens["emp-test-2"], nil, http.StatusForbidden, "QA Tester reading Lead Developer"},
		{"GET", "/api/v1/orgguard/employees/emp-hr-1", tokens["emp-dev-2"], nil, http.StatusForbidden, "Junior Developer reading HR Manager"},
		{"GET", "/api/v1/orgguard/employees/emp-fin-1", tokens["emp-fin-2"], nil, http.StatusForbidden, "Accountant reading Finance Manager"},
		{"GET", "/api/v1/orgguard/employees/emp-dev-1", "test-token", nil, http.StatusUnauthorized, "unbound shared token reading employee"},
		{"GET", "/api/v1/orgguard/employees", tokens["emp-test-2"], nil, http.StatusOK, "bound token lists self only"},
		{"POST", "/api/v1/orgguard/authorize", tokens["emp-test-2"], map[string]string{"employee_id": "emp-dev-1", "resource_id": "res-source-code", "operation": "READ"}, http.StatusForbidden, "QA Tester authorizing as Lead Developer"},
		{"POST", "/api/v1/orgguard/authorize", "test-token", map[string]string{"employee_id": "emp-dev-1", "resource_id": "res-source-code", "operation": "READ"}, http.StatusUnauthorized, "unbound token authorizing arbitrary employee"},
		{"POST", "/api/v1/orgguard/permissions/check", tokens["emp-hr-2"], map[string]string{"employee_id": "emp-hr-1", "permission_id": "approval:manage"}, http.StatusForbidden, "HR Analyst checking HR Manager permissions"},
		{"GET", "/api/v1/orgguard/approvals?employee_id=emp-hr-1", tokens["emp-hr-2"], nil, http.StatusForbidden, "HR Analyst listing HR Manager approvals"},
		{"GET", "/api/v1/orgguard/approvals/APR-0001", tokens["emp-dev-1"], nil, http.StatusForbidden, "Developer reading HR approval"},
		{"POST", "/api/v1/orgguard/approvals/APR-0001/approve", tokens["emp-hr-2"], map[string]string{"approver_id": "emp-hr-1"}, http.StatusForbidden, "HR Analyst impersonating approver"},
		{"POST", "/api/v1/orgguard/approvals/APR-0001/approve", "test-token", map[string]string{"approver_id": "emp-hr-1"}, http.StatusUnauthorized, "unbound token approving"},
		{"GET", "/api/v1/orgguard/audit?employee_id=emp-dev-1", tokens["emp-test-2"], nil, http.StatusForbidden, "QA Tester reading Developer audit"},
		{"GET", "/api/v1/orgguard/events", tokens["emp-test-2"], nil, http.StatusOK, "QA Tester events scoped to self"},
		{"GET", "/api/v1/orgguard/receipts", tokens["emp-test-2"], nil, http.StatusOK, "QA Tester receipts scoped to self"},
		{"GET", "/api/v1/dashboard/overview", tokens["emp-test-2"], nil, http.StatusOK, "dashboard overview scoped to self"},
		{"GET", "/api/v1/orgguard/session?token=" + tokens["emp-fin-1"], tokens["emp-fin-1"], nil, http.StatusOK, "session resolves bound employee"},
		{"GET", "/api/v1/orgguard/session", "test-token", nil, http.StatusOK, "session unbound for shared token"},
		{"POST", "/api/v1/orgguard/policies", tokens["emp-dev-1"], map[string]any{"name": "evil", "effect": "ALLOW", "reason": "x"}, http.StatusForbidden, "ordinary employee cannot create policy"},
		{"POST", "/api/v1/orgguard/data/query", tokens["emp-hr-2"], map[string]any{"employee_id": "emp-hr-1", "resource_id": "res-employee-directory", "operation": "READ", "dataset": "hr_employees"}, http.StatusForbidden, "HR Analyst querying as HR Manager"},
		// Service token isolation
		{"POST", "/api/v1/orgguard/authorize", "svc-token", map[string]string{"employee_id": "emp-dev-1", "resource_id": "res-source-code", "operation": "READ"}, http.StatusUnauthorized, "service token cannot authorize"},
		{"POST", "/api/v1/orgguard/approvals/APR-0001/approve", "svc-token", map[string]string{"approver_id": "emp-hr-1"}, http.StatusUnauthorized, "service token cannot approve"},
		{"POST", "/api/v1/orgguard/data/query", "svc-token", map[string]any{"employee_id": "emp-hr-1", "resource_id": "res-employee-directory", "operation": "READ", "dataset": "hr_employees"}, http.StatusUnauthorized, "service token cannot query business data"},
		{"GET", "/api/v1/orgguard/employees", "svc-token", nil, http.StatusUnauthorized, "service token cannot list employees"},
		{"GET", "/api/v1/orgguard/approvals", "svc-token", nil, http.StatusOK, "service token can read approvals for watcher"},
	}
	for _, tc := range cases {
		code, body := phase2Do(t, h, tc.method, tc.path, tc.token, tc.body)
		if code != tc.want {
			msg := strings.TrimSpace(body)
			if len(msg) > 200 {
				msg = msg[:200]
			}
			t.Errorf("%s: got %d want %d (%s)", tc.label, code, tc.want, msg)
		}
	}
}

func TestDashboardHttpOnlyCookieSession(t *testing.T) {
	// Setup a dedicated dashboard session on a fresh server.
	dir := t.TempDir()
	db := filepath.Join(dir, "dash.db")
	ist, _ := identity.NewSQLiteStore(db)
	rst, _ := rbac.NewSQLiteStore(db)
	auds, _ := audit.NewSQLiteStore(db)
	t.Cleanup(func() { _ = ist.Close(); _ = rst.Close(); _ = auds.Close() })
	ctx := context.Background()
	_ = ist.CreateEmployee(ctx, &identity.Employee{ID: "dash-operator", Name: "OrgGuard Dashboard", Status: identity.StatusActive})
	_ = rst.CreatePermission(ctx, &rbac.Permission{ID: "employee:manage", Name: "Manage employees"})
	_ = rst.CreateRole(ctx, &rbac.Role{ID: "role-dashboard-operator", Name: "Dashboard Operator", Permissions: []string{"employee:manage"}})
	_ = rst.AssignRole(ctx, &rbac.RoleAssignment{ID: "a-dash", EmployeeID: "dash-operator", RoleID: "role-dashboard-operator", EffectiveFrom: time.Now(), CreatedAt: time.Now()})
	eng := authz.NewEngine(identity.NewService(ist), nil, rbac.NewService(rst), nil, nil)
	srv := NewServerWithOptions(ServerOptions{
		IdentitySvc: identity.NewService(ist), AuthzEngine: eng,
		AuditSvc: audit.NewService(auds, audit.NoopLogger{}),
		DashboardSessionID: "opaque-session-123", DashboardEmployeeID: "dash-operator",
	})
	routes := srv.Routes()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/orgguard/dashboard/bootstrap", nil)
	req.Header.Set("Origin", "http://127.0.0.1:3000")
	w := httptest.NewRecorder()
	routes.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("bootstrap failed: %d %s", w.Code, w.Body.String())
	}
	var cookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "orgguard_dashboard_session" {
			cc := c
			cookie = cc
			break
		}
	}
	if cookie == nil {
		t.Fatal("dashboard session cookie missing")
	}
	if cookie.Name != "orgguard_dashboard_session" || !cookie.HttpOnly || cookie.Value != "opaque-session-123" {
		t.Fatalf("unexpected cookie: %+v", cookie)
	}
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/orgguard/employees", nil)
	req2.AddCookie(cookie)
	w2 := httptest.NewRecorder()
	routes.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("dashboard cookie not accepted: %d %s", w2.Code, w2.Body.String())
	}
	req3 := httptest.NewRequest(http.MethodGet, "/api/v1/orgguard/employees", nil)
	w3 := httptest.NewRecorder()
	routes.ServeHTTP(w3, req3)
	if w3.Code != http.StatusUnauthorized {
		t.Fatalf("missing cookie must be rejected: %d", w3.Code)
	}
}

func TestTokenRotationAndSelfOnlyListing(t *testing.T) {
	h, tokens := setupIdentityBindingServer(t)
	code, body := phase2Do(t, h, http.MethodGet, "/api/v1/orgguard/employees", tokens["emp-hr-2"], nil)
	if code != http.StatusOK {
		t.Fatalf("list failed: %d %s", code, body)
	}
	var resp struct {
		Employees []map[string]any `json:"employees"`
	}
	_ = json.Unmarshal([]byte(body), &resp)
	if len(resp.Employees) != 1 || resp.Employees[0]["id"] != "emp-hr-2" {
		t.Fatalf("non-admin should see only self, got %+v", resp.Employees)
	}
	// Rotated/unknown token must fail closed.
	code, _ = phase2Do(t, h, http.MethodGet, "/api/v1/orgguard/employees/emp-hr-2", "rotated-old-token", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("rotated token accepted: %d", code)
	}
}
