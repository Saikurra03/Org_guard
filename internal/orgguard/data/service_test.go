// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package data

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/luckyPipewrench/pipelock/internal/orgguard/approval"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/audit"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/authz"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/department"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/identity"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/rbac"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/resource"
)

type testAuditLogger struct{ svc *audit.Service }

func (a testAuditLogger) Log(entry audit.Entry) error {
	return a.svc.Log(context.Background(), entry)
}

func (a testAuditLogger) Close() error { return nil }

func setupDataService(t *testing.T) (*Service, string) {
	t.Helper()
	dir := t.TempDir()
	abacPath := filepath.Join(dir, "orgguard.db")
	businessPath := filepath.Join(dir, "business.db")

	ist, err := identity.NewSQLiteStore(abacPath)
	if err != nil {
		t.Fatal(err)
	}
	dst, err := department.NewSQLiteStore(abacPath)
	if err != nil {
		t.Fatal(err)
	}
	rst, err := rbac.NewSQLiteStore(abacPath)
	if err != nil {
		t.Fatal(err)
	}
	rest, err := resource.NewSQLiteStore(abacPath)
	if err != nil {
		t.Fatal(err)
	}
	ast, err := approval.NewSQLiteStore(abacPath)
	if err != nil {
		t.Fatal(err)
	}
	auds, err := audit.NewSQLiteStore(abacPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, c := range []interface{ Close() error }{ist, dst, rst, rest, ast, auds} {
			_ = c.Close()
		}
	})
	ids := identity.NewService(ist)
	depts := department.NewService(dst)
	roles := rbac.NewService(rst)
	res := resource.NewService(rest)
	aud := audit.NewService(auds, audit.NoopLogger{})
	appr := approval.NewService(ast, audit.NoopLogger{})

	ctx := context.Background()
	for _, p := range rbac.InitialPermissions {
		_ = roles.CreatePermission(ctx, &p)
	}
	for _, d := range []string{"dept-hr", "dept-finance", "dept-dev", "dept-testing"} {
		if err := depts.CreateDepartment(ctx, &department.Department{ID: d, Name: d}); err != nil && !department.IsDuplicate(err) {
			t.Fatal(err)
		}
	}
	emps := []identity.Employee{
		{ID: "emp-hr-1", Name: "HR Manager", DepartmentID: "dept-hr", Status: identity.StatusActive},
		{ID: "emp-fin-1", Name: "Finance Manager", DepartmentID: "dept-finance", Status: identity.StatusActive},
		{ID: "emp-dev-1", Name: "Lead Developer", DepartmentID: "dept-dev", Status: identity.StatusActive},
		{ID: "emp-test-1", Name: "QA Lead", DepartmentID: "dept-testing", Status: identity.StatusActive},
	}
	for _, e := range emps {
		if err := ids.CreateEmployee(ctx, &e); err != nil && !identity.IsDuplicate(err) {
			t.Fatal(err)
		}
	}
	if err := roles.CreateRole(ctx, &rbac.Role{
		ID: "role-all", Name: "All", Permissions: []string{"resource:read", "resource:write", "resource:export", "approval:manage"},
	}); err != nil {
		t.Fatal(err)
	}
	for _, e := range emps {
		if err := roles.AssignRole(ctx, &rbac.RoleAssignment{
			ID: "as-" + e.ID, EmployeeID: e.ID, RoleID: "role-all", DepartmentID: e.DepartmentID,
			EffectiveFrom: audit.Now(), CreatedAt: audit.Now(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	resources := []resource.Resource{
		{ID: "res-hr-records", Name: "HR Records", Type: "database", OwnerDeptID: "dept-hr", Sensitivity: resource.SensitivityRestricted},
		{ID: "res-employee-directory", Name: "Directory", Type: "directory", OwnerDeptID: "dept-hr", Sensitivity: resource.SensitivityInternal},
		{ID: "res-financial-reports", Name: "Financial Reports", Type: "document_store", OwnerDeptID: "dept-finance", Sensitivity: resource.SensitivityConfidential},
		{ID: "res-payroll", Name: "Payroll", Type: "database", OwnerDeptID: "dept-finance", Sensitivity: resource.SensitivityRestricted},
		{ID: "res-source-code", Name: "Source", Type: "code_repository", OwnerDeptID: "dept-dev", Sensitivity: resource.SensitivityConfidential},
		{ID: "res-test-plans", Name: "Test Plans", Type: "document_store", OwnerDeptID: "dept-testing", Sensitivity: resource.SensitivityInternal},
		{ID: "res-bug-tracker", Name: "Bugs", Type: "issue_tracker", OwnerDeptID: "dept-dev", Sensitivity: resource.SensitivityInternal},
	}
	for _, r := range resources {
		if err := res.CreateResource(ctx, &r); err != nil && !resource.IsDuplicate(err) {
			t.Fatal(err)
		}
	}
	engine := authz.NewEngine(ids, depts, roles, res, appr, testAuditLogger{svc: aud})

	bstore, err := NewSQLiteStore(businessPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bstore.Close() })
	svc := NewService(bstore, engine)
	seeded, err := svc.SeedIfEmpty(ctx)
	if err != nil || !seeded {
		t.Fatalf("seed: %v %v", seeded, err)
	}
	return svc, businessPath
}

func TestSeedAndHRQueries(t *testing.T) {
	svc, _ := setupDataService(t)
	ctx := context.Background()
	res, err := svc.Query(ctx, &QueryRequest{
		EmployeeID: "emp-hr-1", ResourceID: "res-employee-directory", Operation: "READ",
		Dataset: "hr_employees", Filters: map[string]string{"joining_year": "2025"},
	})
	if err != nil {
		t.Fatalf("HR 2025 query: %v", err)
	}
	if res.Verdict != "ALLOW" || len(res.Rows) == 0 {
		t.Fatalf("unexpected HR result: %+v", res)
	}
	for _, row := range res.Rows {
		if row["joining_date"] == "" || row["joining_date"] == nil {
			t.Fatalf("missing joining date: %+v", row)
		}
		if _, ok := row["salary"]; ok {
			t.Fatal("salary must not be exposed via employee directory")
		}
	}
}

func TestFinanceSalaryCalculationsAndRestrictions(t *testing.T) {
	svc, _ := setupDataService(t)
	ctx := context.Background()
	for _, agg := range []string{"avg_salary", "max_salary", "min_salary", "dept_salary_expenditure", "payroll_summary"} {
		resourceID := "res-financial-reports"
		dataset := "hr_employees"
		if agg == "payroll_summary" {
			resourceID = "res-payroll"
			dataset = "fin_payroll"
		}
		res, err := svc.Query(ctx, &QueryRequest{
			EmployeeID: "emp-fin-1", ResourceID: resourceID, Operation: "READ",
			Dataset: dataset, Aggregation: agg,
		})
		if agg == "payroll_summary" {
			if !errors.Is(err, ErrUnauthorized) {
				t.Fatalf("payroll summary should require approval: %v", err)
			}
			continue
		}
		if err != nil || len(res.Rows) == 0 {
			t.Fatalf("finance %s: %v %+v", agg, err, res)
		}
	}
	res, err := svc.Query(ctx, &QueryRequest{
		EmployeeID: "emp-hr-1", ResourceID: "res-employee-directory", Operation: "READ",
		Dataset: "hr_employees", Aggregation: "avg_salary",
	})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("salary aggregation via directory should be denied: %v %+v", err, res)
	}
}

func TestCrossDepartmentRedactionAndDenial(t *testing.T) {
	svc, _ := setupDataService(t)
	ctx := context.Background()
	res, err := svc.Query(ctx, &QueryRequest{
		EmployeeID: "emp-hr-1", ResourceID: "res-financial-reports", Operation: "READ",
		Dataset: "hr_employees",
	})
	if err != nil {
		t.Fatalf("cross-dept confidential query: %v", err)
	}
	if res.Verdict != "REDACT" || len(res.RedactedColumns) == 0 {
		t.Fatalf("expected redaction: %+v", res)
	}
	for _, row := range res.Rows {
		if row["salary"] != "[REDACTED]" || row["location"] != "[REDACTED]" {
			t.Fatalf("sensitive fields not redacted: %+v", row)
		}
	}
	_, err = svc.Query(ctx, &QueryRequest{
		EmployeeID: "emp-test-1", ResourceID: "res-hr-records", Operation: "READ",
		Dataset: "hr_employees",
	})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("restricted HR resource should require approval: %v", err)
	}
}

func TestTopNSortingAndSortAuthorization(t *testing.T) {
	svc, _ := setupDataService(t)
	ctx := context.Background()
	res, err := svc.Query(ctx, &QueryRequest{
		EmployeeID: "emp-fin-1", ResourceID: "res-financial-reports", Operation: "READ",
		Dataset: "hr_employees", SortBy: "salary", SortDir: "DESC", Limit: 5,
	})
	if err != nil || len(res.Rows) != 5 {
		t.Fatalf("top 5 highest paid failed: %v %+v", err, res)
	}
	for i := 1; i < len(res.Rows); i++ {
		prev, _ := res.Rows[i-1]["salary"].(float64)
		cur, _ := res.Rows[i]["salary"].(float64)
		if prev < cur {
			t.Fatalf("rows not sorted descending by salary: %v then %v", prev, cur)
		}
	}
	_, err = svc.Query(ctx, &QueryRequest{
		EmployeeID: "emp-hr-1", ResourceID: "res-employee-directory", Operation: "READ",
		Dataset: "hr_employees", SortBy: "salary", SortDir: "DESC", Limit: 5,
	})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("salary sort via non-salary resource should be denied: %v", err)
	}
}

func TestParameterizedFiltersAndValidation(t *testing.T) {
	svc, _ := setupDataService(t)
	ctx := context.Background()
	_, err := svc.Query(ctx, &QueryRequest{
		EmployeeID: "emp-hr-1", ResourceID: "res-employee-directory", Operation: "READ",
		Dataset: "hr_employees", Filters: map[string]string{"department": "Development' OR 1=1 --"},
	})
	if err != nil {
		t.Fatalf("parameterized filter should be safely bound: %v", err)
	}
	_, err = svc.Query(ctx, &QueryRequest{
		EmployeeID: "emp-hr-1", ResourceID: "res-employee-directory", Operation: "READ",
		Dataset: "hr_employees; DROP TABLE hr_employees",
	})
	if err == nil {
		t.Fatal("expected unsupported dataset error")
	}
	_, err = svc.Query(ctx, &QueryRequest{
		EmployeeID: "emp-hr-1", ResourceID: "res-employee-directory", Operation: "READ",
		Dataset: "qa_bugs",
	})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("qa_bugs via directory should be denied: %v", err)
	}
}
