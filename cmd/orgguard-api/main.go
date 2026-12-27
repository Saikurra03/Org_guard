// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

// OrgGuard API server. Supports the shared single-file ABAC database used by
// the four-department deployment and the per-module verification mode used by
// Phase 1 runtime checks.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/luckyPipewrench/pipelock/internal/orgguard/api"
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

type auditLogAdapter struct{ svc *audit.Service }

func (a auditLogAdapter) Log(entry audit.Entry) error {
	return a.svc.Log(context.Background(), entry)
}

func (a auditLogAdapter) Close() error { return nil }

type policyAuditLogger struct{ svc *audit.Service }

func (a policyAuditLogger) LogPolicyChange(ctx context.Context, action, policyID string, version int, actor, reason string) error {
	if a.svc == nil {
		return nil
	}
	return a.svc.Log(ctx, audit.Entry{
		ID:            fmt.Sprintf("policy-audit-%d", time.Now().UnixNano()),
		EmployeeID:    actor,
		ResourceID:    policyID,
		Operation:     action,
		Decision:      "ALLOW",
		Reason:        fmt.Sprintf("policy %s v%d by %s: %s", action, version, actor, reason),
		Timestamp:     time.Now(),
		Source:        "policy_admin",
		PolicyVersion: fmt.Sprintf("v%d", version),
	})
}

type stores struct {
	identity  *identity.SQLiteStore
	department *department.SQLiteStore
	rbac      *rbac.SQLiteStore
	resource  *resource.SQLiteStore
	approval  *approval.SQLiteStore
	audit     *audit.SQLiteStore
}

func openSharedStores(dbPath string) (*stores, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
		return nil, err
	}
	var s stores
	var err error
	if s.identity, err = identity.NewSQLiteStore(dbPath); err != nil {
		return nil, err
	}
	if s.department, err = department.NewSQLiteStore(dbPath); err != nil {
		return nil, err
	}
	if s.rbac, err = rbac.NewSQLiteStore(dbPath); err != nil {
		return nil, err
	}
	if s.resource, err = resource.NewSQLiteStore(dbPath); err != nil {
		return nil, err
	}
	if s.approval, err = approval.NewSQLiteStore(dbPath); err != nil {
		return nil, err
	}
	if s.audit, err = audit.NewSQLiteStore(dbPath); err != nil {
		return nil, err
	}
	return &s, nil
}

func main() {
	listenAddr := flag.String("listen", "127.0.0.1:8889", "listen address")
	bearerToken := flag.String("token", "test-token", "shared bearer token for API auth")
	dataDir := flag.String("data-dir", "", "directory for per-module SQLite databases (Phase 1 verification mode)")
	dbPath := flag.String("db-path", "data/orgguard.db", "shared OrgGuard ABAC SQLite database")
	businessDB := flag.String("business-db", "data/orgguard_business.db", "isolated HR/Finance/Testing business SQLite database")
	workspace := flag.String("workspace", "agent-workspace", "authorized Development workspace directory")
	seedMode := flag.String("seed", "demo", "seed mode: demo (four departments) or verify (Phase 1 fixture)")
	flag.Parse()

	flag.Visit(func(f *flag.Flag) {
		if f.Name == "data-dir" && *seedMode == "demo" {
			*seedMode = "verify"
		}
	})

	ctx := context.Background()
	var st *stores
	var err error
	if *dataDir != "" {
		if err := os.MkdirAll(*dataDir, 0o750); err != nil {
			log.Fatalf("create data dir: %v", err)
		}
		st, err = openSplitStores(*dataDir)
	} else {
		st, err = openSharedStores(*dbPath)
	}
	if err != nil {
		log.Fatalf("open OrgGuard stores: %v", err)
	}

	identitySvc := identity.NewService(st.identity)
	departmentSvc := department.NewService(st.department)
	rbacSvc := rbac.NewService(st.rbac)
	resourceSvc := resource.NewService(st.resource)
	auditSvc := audit.NewService(st.audit, audit.NoopLogger{})
	approvalSvc := approval.NewService(st.approval, auditLogAdapter{auditSvc})
	authzEngine := authz.NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, approvalSvc, auditLogAdapter{auditSvc})
	authzEngine.SetPolicyVersion("orgguard-v1")

	if *seedMode == "verify" {
		seedVerifyData(ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)
	} else {
		seedDemoData(ctx, identitySvc, departmentSvc, rbacSvc, resourceSvc)
	}

	absWorkspace, err := filepath.Abs(*workspace)
	if err != nil {
		log.Fatalf("resolve workspace: %v", err)
	}
	if err := os.MkdirAll(absWorkspace, 0o750); err != nil {
		log.Fatalf("create workspace: %v", err)
	}

	businessStore, err := data.NewSQLiteStore(*businessDB)
	if err != nil {
		log.Fatalf("open business store: %v", err)
	}
	dataSvc := data.NewService(businessStore, authzEngine, identitySvc)
	seeded, err := dataSvc.SeedIfEmpty(ctx)
	if err != nil {
		log.Fatalf("seed business data: %v", err)
	}
	if seeded {
		log.Printf("Seeded synthetic business database at %s", *businessDB)
	}

	taskDBPath := *dbPath
	if *dataDir != "" {
		taskDBPath = filepath.Join(*dataDir, "task.db")
	}
	taskStore, err := task.NewSQLiteStore(taskDBPath)
	if err != nil {
		log.Fatalf("open task store: %v", err)
	}
	taskSvc := task.NewService(taskStore)

	policyStore, err := policy.NewSQLiteStore(taskDBPath)
	if err != nil {
		log.Fatalf("open policy store: %v", err)
	}
	policySvc := policy.NewService(policyStore, policyAuditLogger{svc: auditSvc})
	authzEngine.SetPolicyEvaluator(policySvc)

	if *seedMode == "demo" {
		_ = rbacSvc.CreateRole(ctx, &rbac.Role{
			ID: "role-security-admin", Name: "Security Administrator",
			Permissions: []string{"policy:manage", "audit:read", "employee:manage"},
		})
	}

	employeeTokens := parseEmployeeTokens(os.Getenv("ORGGUARD_EMPLOYEE_TOKENS"))
	if len(employeeTokens) == 0 {
		log.Fatal("ORGGUARD_EMPLOYEE_TOKENS is required (employee_id:token,...); strict token binding is always enabled")
	}
	for empID := range employeeTokens {
		emp, err := identitySvc.GetEmployee(ctx, empID)
		if err != nil || !emp.IsActive() {
			log.Fatalf("ORGGUARD_EMPLOYEE_TOKENS references unknown or inactive employee %q", empID)
		}
	}

	const dashboardEmployeeID = "dash-operator"
	_ = identitySvc.CreateEmployee(ctx, &identity.Employee{
		ID: dashboardEmployeeID, Name: "OrgGuard Dashboard", Status: identity.StatusActive,
	})
	_ = rbacSvc.CreateRole(ctx, &rbac.Role{
		ID: "role-dashboard-operator", Name: "Dashboard Operator",
		Permissions: []string{
			"employee:manage", "employee:read", "department:manage", "department:read",
			"role:manage", "role:read", "resource:read", "resource:write", "resource:export",
			"policy:manage", "audit:read", "approval:manage",
		},
	})
	_ = rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{
		ID: "assign-dashboard-operator", EmployeeID: dashboardEmployeeID,
		RoleID: "role-dashboard-operator", EffectiveFrom: time.Now(), CreatedAt: time.Now(),
	})
	sessionBytes := make([]byte, 32)
	if _, err := rand.Read(sessionBytes); err != nil {
		log.Fatalf("generate dashboard session: %v", err)
	}
	dashboardSessionID := hex.EncodeToString(sessionBytes)
	serviceTokens := map[string]map[string]bool{}
	if svcToken := strings.TrimSpace(os.Getenv("ORGGUARD_SERVICE_TOKEN")); svcToken != "" {
		serviceTokens[svcToken] = map[string]bool{
			"service:approvals_read": true,
			"service:chat_tasks_read": true,
			"service:chat_tasks_write": true,
			"service:audit_append": true,
			"service:health_read": true,
			"service:resume_decision": true,
		}
	}

	server := api.NewServerWithOptions(api.ServerOptions{
		IdentitySvc:    identitySvc,
		DepartmentSvc:  departmentSvc,
		RBACSvc:        rbacSvc,
		ResourceSvc:    resourceSvc,
		AuditSvc:       auditSvc,
		AuthzEngine:    authzEngine,
		ApprovalSvc:    approvalSvc,
		TaskSvc:        taskSvc,
		DataSvc:        dataSvc,
		PolicySvc:      policySvc,
		BearerToken:    *bearerToken,
		EmployeeTokens:      employeeTokens,
		ServiceTokens:       serviceTokens,
		DashboardSessionID:  dashboardSessionID,
		DashboardEmployeeID: dashboardEmployeeID,
	})

	mux := http.NewServeMux()
	mux.Handle("/api/v1/orgguard/agent-config", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := server.AuthenticateRequest(r); err != nil {
			http.Error(w, `{"error":"authentication required"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"workspace":%q,"business_db":%q,"seed":"%s"}`, absWorkspace, *businessDB, *seedMode)
	}))
	mux.Handle("/", server.Routes())

	log.Printf("OrgGuard API listening on %s (seed=%s, bound employees=%d)", *listenAddr, *seedMode, len(employeeTokens))
	log.Fatal(http.ListenAndServe(*listenAddr, mux))
}

func openSplitStores(dir string) (*stores, error) {
	var s stores
	var err error
	if s.identity, err = identity.NewSQLiteStore(filepath.Join(dir, "identity.db")); err != nil {
		return nil, err
	}
	if s.department, err = department.NewSQLiteStore(filepath.Join(dir, "department.db")); err != nil {
		return nil, err
	}
	if s.rbac, err = rbac.NewSQLiteStore(filepath.Join(dir, "rbac.db")); err != nil {
		return nil, err
	}
	if s.resource, err = resource.NewSQLiteStore(filepath.Join(dir, "resource.db")); err != nil {
		return nil, err
	}
	if s.approval, err = approval.NewSQLiteStore(filepath.Join(dir, "approval.db")); err != nil {
		return nil, err
	}
	if s.audit, err = audit.NewSQLiteStore(filepath.Join(dir, "audit.db")); err != nil {
		return nil, err
	}
	return &s, nil
}

func parseEmployeeTokens(raw string) map[string]string {
	out := make(map[string]string)
	for _, pair := range strings.Split(raw, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		parts := strings.SplitN(pair, ":", 2)
		if len(parts) == 2 && strings.TrimSpace(parts[0]) != "" && strings.TrimSpace(parts[1]) != "" {
			out[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
		}
	}
	return out
}

func ensurePermission(ctx context.Context, svc *rbac.Service, p rbac.Permission) {
	_ = svc.CreatePermission(ctx, &p)
}

func ensureDepartment(ctx context.Context, svc *department.Service, id, name, desc string) {
	err := svc.CreateDepartment(ctx, &department.Department{ID: id, Name: name, Description: desc})
	if err != nil && !department.IsDuplicate(err) {
		log.Fatalf("seed department %s: %v", id, err)
	}
}

func ensureEmployee(ctx context.Context, svc *identity.Service, emp identity.Employee) {
	err := svc.CreateEmployee(ctx, &emp)
	if err != nil && !identity.IsDuplicate(err) {
		log.Fatalf("seed employee %s: %v", emp.ID, err)
	}
}

func ensureRole(ctx context.Context, svc *rbac.Service, id, name, deptID string, perms []string) {
	err := svc.CreateRole(ctx, &rbac.Role{ID: id, Name: name, DepartmentID: deptID, Permissions: perms})
	if err != nil && !rbac.IsDuplicate(err) {
		log.Fatalf("seed role %s: %v", id, err)
	}
}

func ensureAssignment(ctx context.Context, svc *rbac.Service, empID, roleID, deptID string) {
	err := svc.AssignRole(ctx, &rbac.RoleAssignment{
		ID: "assign-" + empID + "-" + roleID, EmployeeID: empID, RoleID: roleID,
		DepartmentID: deptID, EffectiveFrom: time.Now(), CreatedAt: time.Now(),
	})
	if err != nil && !rbac.IsDuplicate(err) {
		log.Fatalf("seed assignment %s/%s: %v", empID, roleID, err)
	}
}

func ensureResource(ctx context.Context, svc *resource.Service, res resource.Resource) {
	err := svc.CreateResource(ctx, &res)
	if err != nil && !resource.IsDuplicate(err) {
		log.Fatalf("seed resource %s: %v", res.ID, err)
	}
}

func seedDemoData(ctx context.Context, identitySvc *identity.Service, departmentSvc *department.Service, rbacSvc *rbac.Service, resourceSvc *resource.Service) {
	for _, p := range rbac.InitialPermissions {
		ensurePermission(ctx, rbacSvc, p)
	}
	ensureDepartment(ctx, departmentSvc, "dept-hr", "HR", "Human Resources department")
	ensureDepartment(ctx, departmentSvc, "dept-finance", "Finance", "Finance and accounting department")
	ensureDepartment(ctx, departmentSvc, "dept-dev", "Development", "Software development department")
	ensureDepartment(ctx, departmentSvc, "dept-testing", "Testing", "QA and testing department")

	employees := []identity.Employee{
		{ID: "emp-hr-1", Name: "HR Manager", Email: "hr.manager@example.com", DepartmentID: "dept-hr", Status: identity.StatusActive},
		{ID: "emp-hr-2", Name: "HR Analyst", Email: "hr.analyst@example.com", DepartmentID: "dept-hr", Status: identity.StatusActive},
		{ID: "emp-fin-1", Name: "Finance Manager", Email: "finance.manager@example.com", DepartmentID: "dept-finance", Status: identity.StatusActive},
		{ID: "emp-fin-2", Name: "Accountant", Email: "accountant@example.com", DepartmentID: "dept-finance", Status: identity.StatusActive},
		{ID: "emp-dev-1", Name: "Lead Developer", Email: "lead.dev@example.com", DepartmentID: "dept-dev", Status: identity.StatusActive},
		{ID: "emp-dev-2", Name: "Junior Developer", Email: "junior.dev@example.com", DepartmentID: "dept-dev", Status: identity.StatusActive},
		{ID: "emp-test-1", Name: "QA Lead", Email: "qa.lead@example.com", DepartmentID: "dept-testing", Status: identity.StatusActive},
		{ID: "emp-test-2", Name: "QA Tester", Email: "qa.tester@example.com", DepartmentID: "dept-testing", Status: identity.StatusActive},
	}
	for _, emp := range employees {
		ensureEmployee(ctx, identitySvc, emp)
	}

	ensureRole(ctx, rbacSvc, "role-hr-manager", "HR Manager", "dept-hr", []string{"employee:manage", "employee:read", "resource:read", "resource:write", "approval:manage"})
	ensureRole(ctx, rbacSvc, "role-hr-analyst", "HR Analyst", "dept-hr", []string{"employee:read", "resource:read"})
	ensureRole(ctx, rbacSvc, "role-finance-manager", "Finance Manager", "dept-finance", []string{"employee:read", "resource:read", "resource:write", "resource:export", "approval:manage"})
	ensureRole(ctx, rbacSvc, "role-accountant", "Accountant", "dept-finance", []string{"employee:read", "resource:read", "resource:export"})
	ensureRole(ctx, rbacSvc, "role-lead-dev", "Lead Developer", "dept-dev", []string{"resource:read", "resource:write", "resource:export", "resource:delete"})
	ensureRole(ctx, rbacSvc, "role-junior-dev", "Junior Developer", "dept-dev", []string{"resource:read", "resource:write"})
	ensureRole(ctx, rbacSvc, "role-qa-lead", "QA Lead", "dept-testing", []string{"resource:read", "resource:write", "resource:export"})
	ensureRole(ctx, rbacSvc, "role-qa-tester", "QA Tester", "dept-testing", []string{"resource:read"})

	ensureAssignment(ctx, rbacSvc, "emp-hr-1", "role-hr-manager", "dept-hr")
	ensureAssignment(ctx, rbacSvc, "emp-hr-2", "role-hr-analyst", "dept-hr")
	ensureAssignment(ctx, rbacSvc, "emp-fin-1", "role-finance-manager", "dept-finance")
	ensureAssignment(ctx, rbacSvc, "emp-fin-2", "role-accountant", "dept-finance")
	ensureAssignment(ctx, rbacSvc, "emp-dev-1", "role-lead-dev", "dept-dev")
	ensureAssignment(ctx, rbacSvc, "emp-dev-2", "role-junior-dev", "dept-dev")
	ensureAssignment(ctx, rbacSvc, "emp-test-1", "role-qa-lead", "dept-testing")
	ensureAssignment(ctx, rbacSvc, "emp-test-2", "role-qa-tester", "dept-testing")

	ensureResource(ctx, resourceSvc, resource.Resource{ID: "res-hr-records", Name: "Employee Records", Description: "HR employee database with personal and salary information", Type: "database", OwnerDeptID: "dept-hr", Sensitivity: resource.SensitivityRestricted})
	ensureResource(ctx, resourceSvc, resource.Resource{ID: "res-payroll", Name: "Payroll System", Description: "Payroll processing and salary management", Type: "database", OwnerDeptID: "dept-finance", Sensitivity: resource.SensitivityRestricted})
	ensureResource(ctx, resourceSvc, resource.Resource{ID: "res-financial-reports", Name: "Financial Reports", Description: "Quarterly and annual financial statements", Type: "document_store", OwnerDeptID: "dept-finance", Sensitivity: resource.SensitivityConfidential})
	ensureResource(ctx, resourceSvc, resource.Resource{ID: "res-source-code", Name: "Source Code Repository", Description: "Application source code and version control", Type: "code_repository", OwnerDeptID: "dept-dev", Sensitivity: resource.SensitivityConfidential})
	ensureResource(ctx, resourceSvc, resource.Resource{ID: "res-deploy-pipeline", Name: "Deployment Pipeline", Description: "CI/CD pipeline for production deployments", Type: "ci_cd_system", OwnerDeptID: "dept-dev", Sensitivity: resource.SensitivityRestricted})
	ensureResource(ctx, resourceSvc, resource.Resource{ID: "res-test-plans", Name: "Test Plans", Description: "QA test plans and test cases", Type: "document_store", OwnerDeptID: "dept-testing", Sensitivity: resource.SensitivityInternal})
	ensureResource(ctx, resourceSvc, resource.Resource{ID: "res-bug-tracker", Name: "Bug Tracking System", Description: "Issue and bug tracking for all departments", Type: "issue_tracker", OwnerDeptID: "dept-dev", Sensitivity: resource.SensitivityInternal})
	ensureResource(ctx, resourceSvc, resource.Resource{ID: "res-employee-directory", Name: "Employee Directory", Description: "Organization-wide employee contact directory", Type: "directory", OwnerDeptID: "dept-hr", Sensitivity: resource.SensitivityInternal})
}

func seedVerifyData(ctx context.Context, identitySvc *identity.Service, departmentSvc *department.Service, rbacSvc *rbac.Service, resourceSvc *resource.Service) {
	for _, p := range rbac.InitialPermissions {
		ensurePermission(ctx, rbacSvc, p)
	}
	ensureEmployee(ctx, identitySvc, identity.Employee{ID: "test-admin", Name: "Test Admin", Email: "admin@example.com", Status: identity.StatusActive})
	ensureRole(ctx, rbacSvc, "role-admin", "Admin", "", []string{"employee:manage", "department:manage", "role:manage", "resource:write", "approval:manage"})
	ensureAssignment(ctx, rbacSvc, "test-admin", "role-admin", "")
	ensureDepartment(ctx, departmentSvc, "dept-eng", "Engineering", "Engineering department")
	ensureDepartment(ctx, departmentSvc, "dept-hr", "Human Resources", "HR department")
	ensureDepartment(ctx, departmentSvc, "dept-finance", "Finance", "Finance department")
	ensureEmployee(ctx, identitySvc, identity.Employee{ID: "emp-1", Name: "Alice Smith", Email: "alice@example.com", DepartmentID: "dept-eng", Status: identity.StatusActive})
	ensureRole(ctx, rbacSvc, "role-reader", "Reader", "", []string{"resource:read"})
	ensureAssignment(ctx, rbacSvc, "emp-1", "role-reader", "dept-eng")
	ensureResource(ctx, resourceSvc, resource.Resource{ID: "res-public", Name: "Public Website", Type: "website", OwnerDeptID: "dept-eng", Sensitivity: resource.SensitivityPublic})
	ensureResource(ctx, resourceSvc, resource.Resource{ID: "res-invoices", Name: "Finance Invoices", Type: "database", OwnerDeptID: "dept-finance", Sensitivity: resource.SensitivityInternal})
	ensureResource(ctx, resourceSvc, resource.Resource{ID: "res-hr-salaries", Name: "HR Salaries", Type: "database", OwnerDeptID: "dept-hr", Sensitivity: resource.SensitivityConfidential})
	ensureResource(ctx, resourceSvc, resource.Resource{ID: "res-hr-restricted", Name: "HR Restricted Records", Type: "database", OwnerDeptID: "dept-hr", Sensitivity: resource.SensitivityRestricted})
}
