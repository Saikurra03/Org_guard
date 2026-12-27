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
	"github.com/luckyPipewrench/pipelock/internal/orgguard/department"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/identity"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/rbac"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/resource"
)

func tempDBPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, "api.db")
}

func newTestServer(t *testing.T, bearerToken string) (*Server, func()) {
	t.Helper()

	identityPath := tempDBPath(t) + "_identity.db"
	deptPath := tempDBPath(t) + "_dept.db"
	rbacPath := tempDBPath(t) + "_rbac.db"
	resourcePath := tempDBPath(t) + "_resource.db"
	approvalPath := tempDBPath(t) + "_approval.db"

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
	approvalStore, err := approval.NewSQLiteStore(approvalPath)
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
	auditStore, err := audit.NewSQLiteStore(tempDBPath(t) + "_audit.db")
	if err != nil {
		identityStore.Close()
		deptStore.Close()
		rbacStore.Close()
		resourceStore.Close()
		t.Fatalf("failed to create audit store: %v", err)
	}
	auditSvc := audit.NewService(auditStore, audit.NoopLogger{})
	approvalSvc := approval.NewService(approvalStore)
	authzEngine := authz.NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, approvalSvc, nil)

	_ = identitySvc.CreateEmployee(context.Background(), &identity.Employee{
		ID: "test-admin", Name: "Test Admin", Status: identity.StatusActive,
	})

	server := NewServerWithOptions(ServerOptions{
		IdentitySvc: identitySvc, DepartmentSvc: departmentSvc, RBACSvc: rbacSvc,
		ResourceSvc: resourceSvc, AuthzEngine: authzEngine, AuditSvc: auditSvc,
		ApprovalSvc: approvalSvc, BearerToken: bearerToken,
		EmployeeTokens: map[string]string{
			"test-admin": "token-test-admin", "emp-1": "token-emp-1", "emp-2": "token-emp-2",
		},
	})

	cleanup := func() {
		_ = identityStore.Close()
		_ = deptStore.Close()
		_ = rbacStore.Close()
		_ = resourceStore.Close()
		_ = auditStore.Close()
		_ = approvalStore.Close()
	}

	return server, cleanup
}

// setupTestServerWithAdmin creates a test server with an admin employee
// that has all required permissions for create operations.
func setupTestServerWithAdmin(t *testing.T) (*Server, func()) {
	t.Helper()

	server, cleanup := newTestServer(t, "token-test-admin")

	ctx := context.Background()

	// Seed initial permissions
	for _, p := range rbac.InitialPermissions {
		if err := server.rbacSvc.CreatePermission(ctx, &p); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to seed permission %s: %v", p.ID, err)
		}
	}

	// Create admin employee in identity store
	if err := server.identitySvc.CreateEmployee(ctx, &identity.Employee{
		ID:       "test-admin",
		Name:     "Test Admin",
		Email:    "admin@example.com",
		Status:   identity.StatusActive,
	}); err != nil && !identity.IsDuplicate(err) {
		t.Fatalf("failed to create admin employee: %v", err)
	}

	// Create admin role with all management permissions
	adminRole := &rbac.Role{
		ID:          "role-admin",
		Name:        "Admin",
		Permissions: []string{"employee:manage", "department:manage", "role:manage", "resource:write", "approval:manage"},
	}
	if err := server.rbacSvc.CreateRole(ctx, adminRole); err != nil && !rbac.IsDuplicate(err) {
		t.Fatalf("failed to create admin role: %v", err)
	}

	// Assign admin role to test-admin employee
	assignment := &rbac.RoleAssignment{
		ID:            "assign-admin",
		EmployeeID:    "test-admin",
		RoleID:        "role-admin",
		DepartmentID:  "",
		EffectiveFrom: time.Now(),
		CreatedAt:     time.Now(),
	}
	if err := server.rbacSvc.AssignRole(ctx, assignment); err != nil {
		t.Fatalf("failed to assign admin role: %v", err)
	}

	return server, cleanup
}

func TestAPIAuthenticate(t *testing.T) {
	server, cleanup := newTestServer(t, "test-token-123")
	defer cleanup()

	// Valid token
	req := httptest.NewRequest("GET", "/api/v1/orgguard/employees", nil)
	req.Header.Set("Authorization", "Bearer test-token-123")
	if err := server.authenticate(req); err != nil {
		t.Fatalf("valid token should authenticate: %v", err)
	}

	// Missing token
	req = httptest.NewRequest("GET", "/api/v1/orgguard/employees", nil)
	if err := server.authenticate(req); err == nil {
		t.Fatal("missing token should fail authentication")
	}

	// Invalid token
	req = httptest.NewRequest("GET", "/api/v1/orgguard/employees", nil)
	req.Header.Set("Authorization", "Bearer wrong-token")
	if err := server.authenticate(req); err == nil {
		t.Fatal("invalid token should fail authentication")
	}

	// Invalid format
	req = httptest.NewRequest("GET", "/api/v1/orgguard/employees", nil)
	req.Header.Set("Authorization", "BadFormat token")
	if err := server.authenticate(req); err == nil {
		t.Fatal("bad format should fail authentication")
	}
}

func TestAPIListEmployees(t *testing.T) {
	server, cleanup := setupTestServerWithAdmin(t)
	defer cleanup()

	ctx := context.Background()
	// Create employees directly via service
	server.identitySvc.CreateEmployee(ctx, &identity.Employee{ID: "emp-1", Name: "Alice", Status: identity.StatusActive})
	server.identitySvc.CreateEmployee(ctx, &identity.Employee{ID: "emp-2", Name: "Bob", Status: identity.StatusActive})

	req := httptest.NewRequest("GET", "/api/v1/orgguard/employees", nil)
	req.Header.Set("Authorization", "Bearer token-test-admin")
	w := httptest.NewRecorder()
	server.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp struct {
		Employees []*identity.Employee `json:"employees"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(resp.Employees) != 3 {
		t.Fatalf("expected 3 employees, got %d", len(resp.Employees))
	}
}

func TestAPIListEmployeesUnauthorized(t *testing.T) {
	server, cleanup := newTestServer(t, "token-test-admin")
	defer cleanup()

	req := httptest.NewRequest("GET", "/api/v1/orgguard/employees", nil)
	w := httptest.NewRecorder()
	server.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestAPICreateEmployee(t *testing.T) {
	server, cleanup := setupTestServerWithAdmin(t)
	defer cleanup()

	body := `{"id": "emp-1", "name": "Alice", "email": "alice@example.com", "status": "active", "employee_id": "test-admin"}`
	req := httptest.NewRequest("POST", "/api/v1/orgguard/employees", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token-test-admin")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var resp struct {
		Employee *identity.Employee `json:"employee"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Employee.ID != "emp-1" {
		t.Errorf("expected ID emp-1, got %q", resp.Employee.ID)
	}
}

func TestAPICreateEmployeeDuplicate(t *testing.T) {
	server, cleanup := setupTestServerWithAdmin(t)
	defer cleanup()

	ctx := context.Background()
	server.identitySvc.CreateEmployee(ctx, &identity.Employee{ID: "emp-1", Name: "Alice", Status: identity.StatusActive})

	body := `{"id": "emp-1", "name": "Alice", "status": "active", "employee_id": "test-admin"}`
	req := httptest.NewRequest("POST", "/api/v1/orgguard/employees", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token-test-admin")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPICreateDepartment(t *testing.T) {
	server, cleanup := setupTestServerWithAdmin(t)
	defer cleanup()

	body := `{"id": "dept-1", "name": "Engineering", "description": "Engineering dept", "employee_id": "test-admin"}`
	req := httptest.NewRequest("POST", "/api/v1/orgguard/departments", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token-test-admin")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var resp struct {
		Department *department.Department `json:"department"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Department.ID != "dept-1" {
		t.Errorf("expected ID dept-1, got %q", resp.Department.ID)
	}
}

func TestAPICreateRole(t *testing.T) {
	server, cleanup := setupTestServerWithAdmin(t)
	defer cleanup()

	body := `{"id": "role-1", "name": "Reader", "permissions": ["resource:read"], "employee_id": "test-admin"}`
	req := httptest.NewRequest("POST", "/api/v1/orgguard/roles", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token-test-admin")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPICreateRoleInvalidPermission(t *testing.T) {
	server, cleanup := setupTestServerWithAdmin(t)
	defer cleanup()

	body := `{"id": "role-1", "name": "Reader", "permissions": ["nonexistent:perm"]}`
	req := httptest.NewRequest("POST", "/api/v1/orgguard/roles", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token-test-admin")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPICreateResource(t *testing.T) {
	server, cleanup := setupTestServerWithAdmin(t)
	defer cleanup()

	body := `{"id": "res-1", "name": "Test DB", "type": "database", "owner_department_id": "dept-1", "sensitivity": "CONFIDENTIAL", "employee_id": "test-admin"}`
	req := httptest.NewRequest("POST", "/api/v1/orgguard/resources", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token-test-admin")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var resp struct {
		Resource *resource.Resource `json:"resource"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Resource.ID != "res-1" {
		t.Errorf("expected ID res-1, got %q", resp.Resource.ID)
	}
	if resp.Resource.Sensitivity != resource.SensitivityConfidential {
		t.Errorf("expected sensitivity CONFIDENTIAL, got %q", resp.Resource.Sensitivity)
	}
}

func TestAPICreateResourceInvalidSensitivity(t *testing.T) {
	server, cleanup := setupTestServerWithAdmin(t)
	defer cleanup()

	body := `{"id": "res-1", "name": "Test", "type": "database", "owner_department_id": "dept-1", "sensitivity": "TOP_SECRET"}`
	req := httptest.NewRequest("POST", "/api/v1/orgguard/resources", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token-test-admin")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPIAuthorize(t *testing.T) {
	server, cleanup := newTestServer(t, "token-emp-1")
	defer cleanup()

	ctx := context.Background()

	// Seed permissions
	for _, p := range rbac.InitialPermissions {
		if err := server.rbacSvc.CreatePermission(ctx, &p); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to seed permission: %v", err)
		}
	}

	// Seed departments
	server.departmentSvc.CreateDepartment(ctx, &department.Department{ID: "dept-eng", Name: "Engineering"})

	// Seed employees
	server.identitySvc.CreateEmployee(ctx, &identity.Employee{ID: "emp-1", Name: "Alice", DepartmentID: "dept-eng", Status: identity.StatusActive})

	// Seed roles
	server.rbacSvc.CreateRole(ctx, &rbac.Role{ID: "role-reader", Name: "Reader", Permissions: []string{"resource:read"}})
	server.rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a1", EmployeeID: "emp-1", RoleID: "role-reader", DepartmentID: "dept-eng", EffectiveFrom: time.Now()})

	// Seed resources
	server.resourceSvc.CreateResource(ctx, &resource.Resource{ID: "res-1", Name: "Test DB", Type: "database", OwnerDeptID: "dept-eng", Sensitivity: resource.SensitivityPublic})

	body := `{"employee_id": "emp-1", "resource_id": "res-1", "operation": "READ"}`
	req := httptest.NewRequest("POST", "/api/v1/orgguard/authorize", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token-emp-1")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp struct {
		Decision *authz.AuthorizationDecision `json:"decision"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Decision.Verdict != authz.DecisionAllow {
		t.Errorf("expected ALLOW, got %s: %s", resp.Decision.Verdict, resp.Decision.Reason)
	}
}

func TestAPIAuthorizeUnauthorized(t *testing.T) {
	server, cleanup := newTestServer(t, "token-emp-1")
	defer cleanup()

	body := `{"employee_id": "emp-1", "resource_id": "res-1", "operation": "READ"}`
	req := httptest.NewRequest("POST", "/api/v1/orgguard/authorize", strings.NewReader(body))
	w := httptest.NewRecorder()
	server.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestAPIAuthorizeInvalidOperation(t *testing.T) {
	server, cleanup := newTestServer(t, "token-emp-1")
	defer cleanup()
	_ = server.identitySvc.CreateEmployee(context.Background(), &identity.Employee{
		ID: "emp-1", Name: "Alice", Status: identity.StatusActive,
	})

	body := `{"employee_id": "emp-1", "resource_id": "res-1", "operation": "INVALID"}`
	req := httptest.NewRequest("POST", "/api/v1/orgguard/authorize", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token-emp-1")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPIRoutes(t *testing.T) {
	server, cleanup := newTestServer(t, "token-test-admin")
	defer cleanup()

	mux := server.Routes()
	if mux == nil {
		t.Fatal("Routes() returned nil")
	}
}
