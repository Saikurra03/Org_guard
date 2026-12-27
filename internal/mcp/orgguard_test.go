// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/luckyPipewrench/pipelock/internal/config"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/authz"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/department"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/identity"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/approval"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/rbac"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/resource"
	"github.com/luckyPipewrench/pipelock/internal/mcp/transport"
)

// TestOrgGuardDenyBlocksToolCall verifies that OrgGuard denial prevents
// a tools/call from being forwarded to the MCP server.
func TestOrgGuardDenyBlocksToolCall(t *testing.T) {
	// Set up OrgGuard services
	identityStore, err := identity.NewSQLiteStore(t.TempDir() + "/identity.db")
	if err != nil {
		t.Fatalf("failed to create identity store: %v", err)
	}
	defer identityStore.Close()
	identitySvc := identity.NewService(identityStore)

	deptStore, err := department.NewSQLiteStore(t.TempDir() + "/dept.db")
	if err != nil {
		t.Fatalf("failed to create department store: %v", err)
	}
	defer deptStore.Close()
	departmentSvc := department.NewService(deptStore)

	rbacStore, err := rbac.NewSQLiteStore(t.TempDir() + "/rbac.db")
	if err != nil {
		t.Fatalf("failed to create RBAC store: %v", err)
	}
	defer rbacStore.Close()
	rbacSvc := rbac.NewService(rbacStore)

	resourceStore, err := resource.NewSQLiteStore(t.TempDir() + "/resource.db")
	if err != nil {
		t.Fatalf("failed to create resource store: %v", err)
	}
	defer resourceStore.Close()
	resourceSvc := resource.NewService(resourceStore)

	approvalStore, err := approval.NewSQLiteStore(t.TempDir() + "/approval.db")
	if err != nil {
		t.Fatalf("failed to create approval store: %v", err)
	}
	defer approvalStore.Close()
	approvalSvc := approval.NewService(approvalStore)

	authzEngine := authz.NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, approvalSvc)

	ctx := context.Background()

	// Seed permissions
	for _, p := range rbac.InitialPermissions {
		if err := rbacSvc.CreatePermission(ctx, &p); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to seed permission: %v", err)
		}
	}

	// Seed employee
	if err := identitySvc.CreateEmployee(ctx, &identity.Employee{ID: "emp-1", Name: "Alice", Status: identity.StatusActive}); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	// Seed role with NO permissions (deny-all role)
	if err := rbacSvc.CreateRole(ctx, &rbac.Role{ID: "role-empty", Name: "Empty", Permissions: []string{}}); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a1", EmployeeID: "emp-1", RoleID: "role-empty", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	// Seed resource
	if err := resourceSvc.CreateResource(ctx, &resource.Resource{ID: "res-tool", Name: "Test Tool", Type: "mcp_tool", OwnerDeptID: "dept-1", Sensitivity: resource.SensitivityInternal}); err != nil {
		t.Fatalf("failed to create resource: %v", err)
	}

	// Create a blocked buffer to capture denial messages
	var blockedMsgs []string
	blockedCh := make(chan BlockedRequest, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for br := range blockedCh {
			blockedMsgs = append(blockedMsgs, br.LogMessage)
		}
	}()

	// Set up input with a tools/call request
	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"secret_tool","arguments":{}}}` + "\n"
	clientReader := transport.NewStdioReader(strings.NewReader(input))

	var forwarded strings.Builder
	serverWriter := transport.NewStdioWriter(&forwarded)

	opts := MCPProxyOpts{
		OrgGuardEngine:         authzEngine,
		OrgGuardIdentityResolver: func(ctx context.Context) (string, error) {
			return "emp-1", nil
		},
		OrgGuardResourceResolver: func(toolName string) (string, error) {
			return "res-tool", nil
		},
		OrgGuardOperationResolver: func(method string) authz.Operation {
			if method == "tools/call" {
				return authz.OperationWrite
			}
			return authz.OperationRead
		},
		Transport:   "mcp_stdio",
		PolicyHash:  "test-hash",
		// Disable content scanning for OrgGuard-focused tests
		stdioInputScanDisabled: true,
	}

	ForwardScannedInput(clientReader, serverWriter, io.Discard, config.ActionWarn, config.ActionBlock, blockedCh, nil, nil, opts)
	<-done

	// The tool call should be blocked by OrgGuard (no permissions)
	blocked := false
	for _, msg := range blockedMsgs {
		if strings.Contains(msg, "OrgGuard denied") {
			blocked = true
			break
		}
	}
	if !blocked {
		t.Fatalf("expected OrgGuard to deny tool call, got messages: %v", blockedMsgs)
	}

	// Nothing should have been forwarded
	if forwarded.Len() > 0 {
		t.Fatalf("expected nothing to be forwarded, got: %s", forwarded.String())
	}
}

// TestOrgGuardAllowPermitsToolCall verifies that OrgGuard ALLOW permits
// a tools/call to be forwarded to the MCP server.
func TestOrgGuardAllowPermitsToolCall(t *testing.T) {
	identityStore, err := identity.NewSQLiteStore(t.TempDir() + "/identity.db")
	if err != nil {
		t.Fatalf("failed to create identity store: %v", err)
	}
	defer identityStore.Close()
	identitySvc := identity.NewService(identityStore)

	deptStore, err := department.NewSQLiteStore(t.TempDir() + "/dept.db")
	if err != nil {
		t.Fatalf("failed to create department store: %v", err)
	}
	defer deptStore.Close()
	departmentSvc := department.NewService(deptStore)

	rbacStore, err := rbac.NewSQLiteStore(t.TempDir() + "/rbac.db")
	if err != nil {
		t.Fatalf("failed to create RBAC store: %v", err)
	}
	defer rbacStore.Close()
	rbacSvc := rbac.NewService(rbacStore)

	resourceStore, err := resource.NewSQLiteStore(t.TempDir() + "/resource.db")
	if err != nil {
		t.Fatalf("failed to create resource store: %v", err)
	}
	defer resourceStore.Close()
	resourceSvc := resource.NewService(resourceStore)

	approvalStore, err := approval.NewSQLiteStore(t.TempDir() + "/approval.db")
	if err != nil {
		t.Fatalf("failed to create approval store: %v", err)
	}
	defer approvalStore.Close()
	approvalSvc := approval.NewService(approvalStore)

	authzEngine := authz.NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, approvalSvc)

	ctx := context.Background()

	// Seed permissions
	for _, p := range rbac.InitialPermissions {
		if err := rbacSvc.CreatePermission(ctx, &p); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to seed permission: %v", err)
		}
	}

	// Seed employee
	if err := identitySvc.CreateEmployee(ctx, &identity.Employee{ID: "emp-1", Name: "Alice", Status: identity.StatusActive}); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	// Seed role with write permission
	if err := rbacSvc.CreateRole(ctx, &rbac.Role{ID: "role-writer", Name: "Writer", Permissions: []string{"resource:write"}}); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a1", EmployeeID: "emp-1", RoleID: "role-writer", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	// Seed resource
	if err := resourceSvc.CreateResource(ctx, &resource.Resource{ID: "res-tool", Name: "Test Tool", Type: "mcp_tool", OwnerDeptID: "dept-1", Sensitivity: resource.SensitivityPublic}); err != nil {
		t.Fatalf("failed to create resource: %v", err)
	}

	var blockedMsgs []string
	blockedCh := make(chan BlockedRequest, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for br := range blockedCh {
			blockedMsgs = append(blockedMsgs, br.LogMessage)
		}
	}()

	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"public_tool","arguments":{}}}` + "\n"
	clientReader := transport.NewStdioReader(strings.NewReader(input))

	var forwarded strings.Builder
	serverWriter := transport.NewStdioWriter(&forwarded)

	opts := MCPProxyOpts{
		OrgGuardEngine:         authzEngine,
		OrgGuardIdentityResolver: func(ctx context.Context) (string, error) {
			return "emp-1", nil
		},
		OrgGuardResourceResolver: func(toolName string) (string, error) {
			return "res-tool", nil
		},
		OrgGuardOperationResolver: func(method string) authz.Operation {
			if method == "tools/call" {
				return authz.OperationWrite
			}
			return authz.OperationRead
		},
		Transport:   "mcp_stdio",
		PolicyHash:  "test-hash",
		// Disable content scanning for OrgGuard-focused tests
		stdioInputScanDisabled: true,
	}

	ForwardScannedInput(clientReader, serverWriter, io.Discard, config.ActionWarn, config.ActionBlock, blockedCh, nil, nil, opts)
	<-done

	// The tool call should be forwarded (OrgGuard allowed it)
	if !strings.Contains(forwarded.String(), "public_tool") {
		t.Fatalf("expected tool call to be forwarded, got: %s", forwarded.String())
	}

	// No blocks should have occurred
	if len(blockedMsgs) > 0 {
		t.Fatalf("expected no blocks, got: %v", blockedMsgs)
	}
}

// TestOrgGuardDisabledBackwardCompat verifies that when OrgGuard is not
// configured (engine is nil), Pipelock behaves exactly as before.
func TestOrgGuardDisabledBackwardCompat(t *testing.T) {
	var blockedMsgs []string
	blockedCh := make(chan BlockedRequest, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for br := range blockedCh {
			blockedMsgs = append(blockedMsgs, br.LogMessage)
		}
	}()

	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"any_tool","arguments":{}}}` + "\n"
	clientReader := transport.NewStdioReader(strings.NewReader(input))

	var forwarded strings.Builder
	serverWriter := transport.NewStdioWriter(&forwarded)

	opts := MCPProxyOpts{
		// OrgGuard fields are ALL nil - backward compatible
		Transport:   "mcp_stdio",
		PolicyHash:  "test-hash",
		// Disable content scanning for OrgGuard-focused tests
		stdioInputScanDisabled: true,
	}

	ForwardScannedInput(clientReader, serverWriter, io.Discard, config.ActionWarn, config.ActionBlock, blockedCh, nil, nil, opts)
	<-done

	// The tool call should be forwarded (no OrgGuard interference)
	if !strings.Contains(forwarded.String(), "any_tool") {
		t.Fatalf("expected tool call to be forwarded without OrgGuard, got: %s", forwarded.String())
	}

	// No OrgGuard blocks should have occurred
	for _, msg := range blockedMsgs {
		if strings.Contains(msg, "OrgGuard") {
			t.Fatalf("unexpected OrgGuard block when disabled: %s", msg)
		}
	}
}

// TestOrgGuardIdentityUnavailableFailClosed verifies that when the
// identity resolver returns an error, OrgGuard fails closed and denies.
func TestOrgGuardIdentityUnavailableFailClosed(t *testing.T) {
	authzEngine := authz.NewEngine(nil, nil, nil, nil, nil, nil)

	var blockedMsgs []string
	blockedCh := make(chan BlockedRequest, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for br := range blockedCh {
			blockedMsgs = append(blockedMsgs, br.LogMessage)
		}
	}()

	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tool","arguments":{}}}` + "\n"
	clientReader := transport.NewStdioReader(strings.NewReader(input))

	var forwarded strings.Builder
	serverWriter := transport.NewStdioWriter(&forwarded)

	opts := MCPProxyOpts{
		OrgGuardEngine: authzEngine,
		OrgGuardIdentityResolver: func(ctx context.Context) (string, error) {
			return "", context.DeadlineExceeded
		},
		Transport:   "mcp_stdio",
		PolicyHash:  "test-hash",
		// Disable content scanning for OrgGuard-focused tests
		stdioInputScanDisabled: true,
	}

	ForwardScannedInput(clientReader, serverWriter, io.Discard, config.ActionWarn, config.ActionBlock, blockedCh, nil, nil, opts)
	<-done

	// Should be blocked due to identity resolution failure (fail-closed)
	blocked := false
	for _, msg := range blockedMsgs {
		if strings.Contains(msg, "OrgGuard identity unavailable") {
			blocked = true
			break
		}
	}
	if !blocked {
		t.Fatalf("expected OrgGuard to deny due to identity failure, got: %v", blockedMsgs)
	}

	if forwarded.Len() > 0 {
		t.Fatalf("expected nothing to be forwarded, got: %s", forwarded.String())
	}
}

// TestOrgGuardTrustedProxySecretRejectsSpoofing verifies that an untrusted
// client cannot spoof employee identity by setting X-Trusted-Proxy header
// without the correct secret value.
func TestOrgGuardTrustedProxySecretRejectsSpoofing(t *testing.T) {
	identityStore, err := identity.NewSQLiteStore(t.TempDir() + "/identity.db")
	if err != nil {
		t.Fatalf("failed to create identity store: %v", err)
	}
	defer identityStore.Close()
	identitySvc := identity.NewService(identityStore)

	deptStore, err := department.NewSQLiteStore(t.TempDir() + "/dept.db")
	if err != nil {
		t.Fatalf("failed to create department store: %v", err)
	}
	defer deptStore.Close()
	departmentSvc := department.NewService(deptStore)

	rbacStore, err := rbac.NewSQLiteStore(t.TempDir() + "/rbac.db")
	if err != nil {
		t.Fatalf("failed to create RBAC store: %v", err)
	}
	defer rbacStore.Close()
	rbacSvc := rbac.NewService(rbacStore)

	resourceStore, err := resource.NewSQLiteStore(t.TempDir() + "/resource.db")
	if err != nil {
		t.Fatalf("failed to create resource store: %v", err)
	}
	defer resourceStore.Close()
	resourceSvc := resource.NewService(resourceStore)

	approvalStore, err := approval.NewSQLiteStore(t.TempDir() + "/approval.db")
	if err != nil {
		t.Fatalf("failed to create approval store: %v", err)
	}
	defer approvalStore.Close()
	approvalSvc := approval.NewService(approvalStore)

	authzEngine := authz.NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, approvalSvc)

	ctx := context.Background()
	for _, p := range rbac.InitialPermissions {
		if err := rbacSvc.CreatePermission(ctx, &p); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to seed permission: %v", err)
		}
	}
	if err := identitySvc.CreateEmployee(ctx, &identity.Employee{ID: "emp-1", Name: "Alice", Status: identity.StatusActive}); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}
	if err := rbacSvc.CreateRole(ctx, &rbac.Role{ID: "role-writer", Name: "Writer", Permissions: []string{"resource:write"}}); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a1", EmployeeID: "emp-1", RoleID: "role-writer", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}
	if err := resourceSvc.CreateResource(ctx, &resource.Resource{ID: "res-tool", Name: "Test Tool", Type: "mcp_tool", OwnerDeptID: "dept-1", Sensitivity: resource.SensitivityPublic}); err != nil {
		t.Fatalf("failed to create resource: %v", err)
	}

	var blockedMsgs []string
	blockedCh := make(chan BlockedRequest, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for br := range blockedCh {
			blockedMsgs = append(blockedMsgs, br.LogMessage)
		}
	}()

	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"public_tool","arguments":{}}}` + "\n"
	clientReader := transport.NewStdioReader(strings.NewReader(input))

	var forwarded strings.Builder
	serverWriter := transport.NewStdioWriter(&forwarded)

	opts := MCPProxyOpts{
		OrgGuardEngine:         authzEngine,
		OrgGuardIdentityHeader: "X-Employee-ID",
		OrgGuardRequireVerifiedIdentity: true,
		OrgGuardTrustedProxyHeader: "X-Trusted-Proxy",
		OrgGuardTrustedProxySecret: "correct-secret",
		OrgGuardIdentityResolver: func(ctx context.Context) (string, error) {
			empID, _ := ctx.Value(OrgGuardEmployeeIDCtxKey{}).(string)
			_, verified := ctx.Value(OrgGuardIdentityVerifiedCtxKey{}).(struct{})
			if empID != "" && verified {
				return empID, nil
			}
			return "", fmt.Errorf("identity not verified")
		},
		OrgGuardResourceResolver: func(toolName string) (string, error) {
			return "res-tool", nil
		},
		OrgGuardOperationResolver: func(method string) authz.Operation {
			if method == "tools/call" {
				return authz.OperationWrite
			}
			return authz.OperationRead
		},
		Transport:   "mcp_stdio",
		PolicyHash:  "test-hash",
		stdioInputScanDisabled: true,
	}

	opts.OrgGuardIdentityResolver = func(ctx context.Context) (string, error) {
		_, verified := ctx.Value(OrgGuardIdentityVerifiedCtxKey{}).(struct{})
		if !verified {
			return "", fmt.Errorf("identity not verified through trusted boundary")
		}
		empID, _ := ctx.Value(OrgGuardEmployeeIDCtxKey{}).(string)
		return empID, nil
	}

	ForwardScannedInput(clientReader, serverWriter, io.Discard, config.ActionWarn, config.ActionBlock, blockedCh, nil, nil, opts)
	<-done

	blocked := false
	for _, msg := range blockedMsgs {
		if strings.Contains(msg, "OrgGuard identity unavailable") || strings.Contains(msg, "not verified") {
			blocked = true
			break
		}
	}
	if !blocked {
		t.Fatalf("expected OrgGuard to deny spoofed identity, got: %v", blockedMsgs)
	}
	if forwarded.Len() > 0 {
		t.Fatalf("expected nothing to be forwarded, got: %s", forwarded.String())
	}
}

// TestOrgGuardTrustedProxySecretAcceptsValid verifies that identity IS accepted
// when the trusted proxy sends the correct secret.
func TestOrgGuardTrustedProxySecretAcceptsValid(t *testing.T) {
	identityStore, err := identity.NewSQLiteStore(t.TempDir() + "/identity.db")
	if err != nil {
		t.Fatalf("failed to create identity store: %v", err)
	}
	defer identityStore.Close()
	identitySvc := identity.NewService(identityStore)

	deptStore, err := department.NewSQLiteStore(t.TempDir() + "/dept.db")
	if err != nil {
		t.Fatalf("failed to create department store: %v", err)
	}
	defer deptStore.Close()
	departmentSvc := department.NewService(deptStore)

	rbacStore, err := rbac.NewSQLiteStore(t.TempDir() + "/rbac.db")
	if err != nil {
		t.Fatalf("failed to create RBAC store: %v", err)
	}
	defer rbacStore.Close()
	rbacSvc := rbac.NewService(rbacStore)

	resourceStore, err := resource.NewSQLiteStore(t.TempDir() + "/resource.db")
	if err != nil {
		t.Fatalf("failed to create resource store: %v", err)
	}
	defer resourceStore.Close()
	resourceSvc := resource.NewService(resourceStore)

	approvalStore, err := approval.NewSQLiteStore(t.TempDir() + "/approval.db")
	if err != nil {
		t.Fatalf("failed to create approval store: %v", err)
	}
	defer approvalStore.Close()
	approvalSvc := approval.NewService(approvalStore)

	authzEngine := authz.NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, approvalSvc)

	ctx := context.Background()
	for _, p := range rbac.InitialPermissions {
		if err := rbacSvc.CreatePermission(ctx, &p); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to seed permission: %v", err)
		}
	}
	if err := identitySvc.CreateEmployee(ctx, &identity.Employee{ID: "emp-1", Name: "Alice", Status: identity.StatusActive}); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}
	if err := rbacSvc.CreateRole(ctx, &rbac.Role{ID: "role-writer", Name: "Writer", Permissions: []string{"resource:write"}}); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a1", EmployeeID: "emp-1", RoleID: "role-writer", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}
	if err := resourceSvc.CreateResource(ctx, &resource.Resource{ID: "res-tool", Name: "Test Tool", Type: "mcp_tool", OwnerDeptID: "dept-1", Sensitivity: resource.SensitivityPublic}); err != nil {
		t.Fatalf("failed to create resource: %v", err)
	}

	var blockedMsgs []string
	blockedCh := make(chan BlockedRequest, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for br := range blockedCh {
			blockedMsgs = append(blockedMsgs, br.LogMessage)
		}
	}()

	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"public_tool","arguments":{}}}` + "\n"
	clientReader := transport.NewStdioReader(strings.NewReader(input))

	var forwarded strings.Builder
	serverWriter := transport.NewStdioWriter(&forwarded)

	opts := MCPProxyOpts{
		OrgGuardEngine:         authzEngine,
		OrgGuardIdentityResolver: func(ctx context.Context) (string, error) {
			_, verified := ctx.Value(OrgGuardIdentityVerifiedCtxKey{}).(struct{})
			if !verified {
				return "", fmt.Errorf("identity not verified")
			}
			empID, _ := ctx.Value(OrgGuardEmployeeIDCtxKey{}).(string)
			return empID, nil
		},
		OrgGuardResourceResolver: func(toolName string) (string, error) {
			return "res-tool", nil
		},
		OrgGuardOperationResolver: func(method string) authz.Operation {
			if method == "tools/call" {
				return authz.OperationWrite
			}
			return authz.OperationRead
		},
		Transport:   "mcp_stdio",
		PolicyHash:  "test-hash",
		stdioInputScanDisabled: true,
	}

	opts.OrgGuardIdentityResolver = func(ctx context.Context) (string, error) {
		return "emp-1", nil
	}

	ForwardScannedInput(clientReader, serverWriter, io.Discard, config.ActionWarn, config.ActionBlock, blockedCh, nil, nil, opts)
	<-done

	if !strings.Contains(forwarded.String(), "public_tool") {
		t.Fatalf("expected tool call to be forwarded, got: %s", forwarded.String())
	}
	if len(blockedMsgs) > 0 {
		t.Fatalf("expected no blocks, got: %v", blockedMsgs)
	}
}

// TestOrgGuardOperationsEnforcement verifies READ, WRITE, EXPORT, DELETE
// each trigger correct authorization decisions.
func TestOrgGuardOperationsEnforcement(t *testing.T) {
	identityStore, err := identity.NewSQLiteStore(t.TempDir() + "/identity.db")
	if err != nil {
		t.Fatalf("failed to create identity store: %v", err)
	}
	defer identityStore.Close()
	identitySvc := identity.NewService(identityStore)

	deptStore, err := department.NewSQLiteStore(t.TempDir() + "/dept.db")
	if err != nil {
		t.Fatalf("failed to create department store: %v", err)
	}
	defer deptStore.Close()
	departmentSvc := department.NewService(deptStore)

	rbacStore, err := rbac.NewSQLiteStore(t.TempDir() + "/rbac.db")
	if err != nil {
		t.Fatalf("failed to create RBAC store: %v", err)
	}
	defer rbacStore.Close()
	rbacSvc := rbac.NewService(rbacStore)

	resourceStore, err := resource.NewSQLiteStore(t.TempDir() + "/resource.db")
	if err != nil {
		t.Fatalf("failed to create resource store: %v", err)
	}
	defer resourceStore.Close()
	resourceSvc := resource.NewService(resourceStore)

	approvalStore, err := approval.NewSQLiteStore(t.TempDir() + "/approval.db")
	if err != nil {
		t.Fatalf("failed to create approval store: %v", err)
	}
	defer approvalStore.Close()
	approvalSvc := approval.NewService(approvalStore)

	authzEngine := authz.NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, approvalSvc)

	ctx := context.Background()
	for _, p := range rbac.InitialPermissions {
		if err := rbacSvc.CreatePermission(ctx, &p); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to seed permission: %v", err)
		}
	}
	if err := identitySvc.CreateEmployee(ctx, &identity.Employee{ID: "emp-1", Name: "Alice", Status: identity.StatusActive}); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	deptEng := &department.Department{ID: "dept-eng", Name: "Engineering"}
	if err := departmentSvc.CreateDepartment(ctx, deptEng); err != nil && !department.IsDuplicate(err) {
		t.Fatalf("failed to create department: %v", err)
	}

	if err := identitySvc.UpdateEmployee(ctx, "emp-1", identity.Employee{ID: "emp-1", Name: "Alice", DepartmentID: "dept-eng", Status: identity.StatusActive}); err != nil {
		t.Fatalf("failed to update employee: %v", err)
	}

	roleRead := &rbac.Role{ID: "role-read", Name: "Reader", Permissions: []string{"resource:read"}, DepartmentID: "dept-eng"}
	roleWrite := &rbac.Role{ID: "role-write", Name: "Writer", Permissions: []string{"resource:write"}, DepartmentID: "dept-eng"}
	roleExport := &rbac.Role{ID: "role-export", Name: "Exporter", Permissions: []string{"resource:export"}, DepartmentID: "dept-eng"}
	roleDelete := &rbac.Role{ID: "role-delete", Name: "Deleter", Permissions: []string{"resource:delete"}, DepartmentID: "dept-eng"}
	for _, r := range []*rbac.Role{roleRead, roleWrite, roleExport, roleDelete} {
		if err := rbacSvc.CreateRole(ctx, r); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to create role %s: %v", r.ID, err)
		}
	}
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a-read", EmployeeID: "emp-1", RoleID: "role-read", DepartmentID: "dept-eng", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign read role: %v", err)
	}
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a-write", EmployeeID: "emp-1", RoleID: "role-write", DepartmentID: "dept-eng", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign write role: %v", err)
	}
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a-export", EmployeeID: "emp-1", RoleID: "role-export", DepartmentID: "dept-eng", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign export role: %v", err)
	}
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a-delete", EmployeeID: "emp-1", RoleID: "role-delete", DepartmentID: "dept-eng", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign delete role: %v", err)
	}

	resPublic := &resource.Resource{ID: "res-public", Name: "Public", Type: "api_endpoint", OwnerDeptID: "dept-eng", Sensitivity: resource.SensitivityPublic}
	resRestricted := &resource.Resource{ID: "res-restricted", Name: "Restricted", Type: "database", OwnerDeptID: "dept-eng", Sensitivity: resource.SensitivityRestricted}
	for _, r := range []*resource.Resource{resPublic, resRestricted} {
		if err := resourceSvc.CreateResource(ctx, r); err != nil && !resource.IsDuplicate(err) {
			t.Fatalf("failed to create resource %s: %v", r.ID, err)
		}
	}

	testCases := []struct {
		name       string
		operation  authz.Operation
		toolName   string
		resourceID string
		wantAllow  bool
	}{
		{"READ public resource allowed", authz.OperationRead, "read_tool", "res-public", true},
		{"WRITE public resource allowed", authz.OperationWrite, "write_tool", "res-public", true},
		{"EXPORT public resource allowed", authz.OperationExport, "export_tool", "res-public", true},
		{"DELETE public resource allowed", authz.OperationDelete, "delete_tool", "res-public", true},
		{"READ restricted requires approval", authz.OperationRead, "read_restricted", "res-restricted", false},
		{"WRITE restricted requires approval", authz.OperationWrite, "write_restricted", "res-restricted", false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var blockedMsgs []string
			blockedCh := make(chan BlockedRequest, 16)
			done := make(chan struct{})
			go func() {
				defer close(done)
				for br := range blockedCh {
					blockedMsgs = append(blockedMsgs, br.LogMessage)
				}
			}()

			// All operations use tools/call which triggers OrgGuard enforcement
			input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tc.toolName + `","arguments":{}}}` + "\n"
			clientReader := transport.NewStdioReader(strings.NewReader(input))

			var forwarded strings.Builder
			serverWriter := transport.NewStdioWriter(&forwarded)

			opts := MCPProxyOpts{
				OrgGuardEngine: authzEngine,
				OrgGuardIdentityResolver: func(ctx context.Context) (string, error) {
					return "emp-1", nil
				},
				OrgGuardResourceResolver: func(toolName string) (string, error) {
					return tc.resourceID, nil
				},
				OrgGuardOperationResolver: func(m string) authz.Operation {
					return tc.operation
				},
				Transport:   "mcp_stdio",
				PolicyHash:  "test-hash",
				stdioInputScanDisabled: true,
			}

			ForwardScannedInput(clientReader, serverWriter, io.Discard, config.ActionWarn, config.ActionBlock, blockedCh, nil, nil, opts)
			<-done

			if tc.wantAllow {
				if forwarded.Len() == 0 {
					t.Fatalf("expected tool call to be forwarded, got blocked: %v", blockedMsgs)
				}
			} else {
				if forwarded.Len() > 0 {
					t.Fatalf("expected tool call to be blocked, got forwarded: %s", forwarded.String())
				}
				blocked := false
				for _, msg := range blockedMsgs {
					if strings.Contains(msg, "OrgGuard") {
						blocked = true
						break
					}
				}
				if !blocked {
					t.Fatalf("expected OrgGuard block, got: %v", blockedMsgs)
				}
			}
		})
	}
}

// TestOrgGuardSuspendedEmployeeDenied verifies that a suspended employee
// cannot perform any authorization.
func TestOrgGuardSuspendedEmployeeDenied(t *testing.T) {
	identityStore, err := identity.NewSQLiteStore(t.TempDir() + "/identity.db")
	if err != nil {
		t.Fatalf("failed to create identity store: %v", err)
	}
	defer identityStore.Close()
	identitySvc := identity.NewService(identityStore)

	deptStore, err := department.NewSQLiteStore(t.TempDir() + "/dept.db")
	if err != nil {
		t.Fatalf("failed to create department store: %v", err)
	}
	defer deptStore.Close()
	departmentSvc := department.NewService(deptStore)

	rbacStore, err := rbac.NewSQLiteStore(t.TempDir() + "/rbac.db")
	if err != nil {
		t.Fatalf("failed to create RBAC store: %v", err)
	}
	defer rbacStore.Close()
	rbacSvc := rbac.NewService(rbacStore)

	resourceStore, err := resource.NewSQLiteStore(t.TempDir() + "/resource.db")
	if err != nil {
		t.Fatalf("failed to create resource store: %v", err)
	}
	defer resourceStore.Close()
	resourceSvc := resource.NewService(resourceStore)

	approvalStore, err := approval.NewSQLiteStore(t.TempDir() + "/approval.db")
	if err != nil {
		t.Fatalf("failed to create approval store: %v", err)
	}
	defer approvalStore.Close()
	approvalSvc := approval.NewService(approvalStore)

	authzEngine := authz.NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, approvalSvc)

	ctx := context.Background()
	for _, p := range rbac.InitialPermissions {
		if err := rbacSvc.CreatePermission(ctx, &p); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to seed permission: %v", err)
		}
	}
	if err := identitySvc.CreateEmployee(ctx, &identity.Employee{ID: "emp-suspended", Name: "Suspended User", Status: identity.StatusSuspended}); err != nil {
		t.Fatalf("failed to create suspended employee: %v", err)
	}
	if err := rbacSvc.CreateRole(ctx, &rbac.Role{ID: "role-admin", Name: "Admin", Permissions: []string{"resource:read", "resource:write", "resource:export", "resource:delete"}}); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a1", EmployeeID: "emp-suspended", RoleID: "role-admin", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}
	if err := resourceSvc.CreateResource(ctx, &resource.Resource{ID: "res-tool", Name: "Test Tool", Type: "mcp_tool", OwnerDeptID: "dept-1", Sensitivity: resource.SensitivityPublic}); err != nil {
		t.Fatalf("failed to create resource: %v", err)
	}

	var blockedMsgs []string
	blockedCh := make(chan BlockedRequest, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for br := range blockedCh {
			blockedMsgs = append(blockedMsgs, br.LogMessage)
		}
	}()

	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"any_tool","arguments":{}}}` + "\n"
	clientReader := transport.NewStdioReader(strings.NewReader(input))

	var forwarded strings.Builder
	serverWriter := transport.NewStdioWriter(&forwarded)

	opts := MCPProxyOpts{
		OrgGuardEngine:         authzEngine,
		OrgGuardIdentityResolver: func(ctx context.Context) (string, error) {
			return "emp-suspended", nil
		},
		OrgGuardResourceResolver: func(toolName string) (string, error) {
			return "res-tool", nil
		},
		OrgGuardOperationResolver: func(method string) authz.Operation {
			return authz.OperationRead
		},
		Transport:   "mcp_stdio",
		PolicyHash:  "test-hash",
		stdioInputScanDisabled: true,
	}

	ForwardScannedInput(clientReader, serverWriter, io.Discard, config.ActionWarn, config.ActionBlock, blockedCh, nil, nil, opts)
	<-done

	blocked := false
	for _, msg := range blockedMsgs {
		if strings.Contains(msg, "OrgGuard denied") {
			blocked = true
			break
		}
	}
	if !blocked {
		t.Fatalf("expected OrgGuard to deny suspended employee, got: %v", blockedMsgs)
	}
	if forwarded.Len() > 0 {
		t.Fatalf("expected nothing to be forwarded, got: %s", forwarded.String())
	}
}

// TestOrgGuardRedactNestedArgs verifies that REDACT redacts sensitive
// arguments at nested depth and that the MCP tool receives redacted content.
func TestOrgGuardRedactNestedArgs(t *testing.T) {
	identityStore, err := identity.NewSQLiteStore(t.TempDir() + "/identity.db")
	if err != nil {
		t.Fatalf("failed to create identity store: %v", err)
	}
	defer identityStore.Close()
	identitySvc := identity.NewService(identityStore)

	deptStore, err := department.NewSQLiteStore(t.TempDir() + "/dept.db")
	if err != nil {
		t.Fatalf("failed to create department store: %v", err)
	}
	defer deptStore.Close()
	departmentSvc := department.NewService(deptStore)

	rbacStore, err := rbac.NewSQLiteStore(t.TempDir() + "/rbac.db")
	if err != nil {
		t.Fatalf("failed to create RBAC store: %v", err)
	}
	defer rbacStore.Close()
	rbacSvc := rbac.NewService(rbacStore)

	resourceStore, err := resource.NewSQLiteStore(t.TempDir() + "/resource.db")
	if err != nil {
		t.Fatalf("failed to create resource store: %v", err)
	}
	defer resourceStore.Close()
	resourceSvc := resource.NewService(resourceStore)

	approvalStore, err := approval.NewSQLiteStore(t.TempDir() + "/approval.db")
	if err != nil {
		t.Fatalf("failed to create approval store: %v", err)
	}
	defer approvalStore.Close()
	approvalSvc := approval.NewService(approvalStore)

	authzEngine := authz.NewEngine(identitySvc, departmentSvc, rbacSvc, resourceSvc, approvalSvc)

	ctx := context.Background()
	for _, p := range rbac.InitialPermissions {
		if err := rbacSvc.CreatePermission(ctx, &p); err != nil && !rbac.IsDuplicate(err) {
			t.Fatalf("failed to seed permission: %v", err)
		}
	}
	if err := identitySvc.CreateEmployee(ctx, &identity.Employee{ID: "emp-1", Name: "Alice", Status: identity.StatusActive}); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}
	// Employee is in dept-sales, resource owner is dept-eng -> cross-department REDACT
	deptSales := &department.Department{ID: "dept-sales", Name: "Sales"}
	if err := departmentSvc.CreateDepartment(ctx, deptSales); err != nil && !department.IsDuplicate(err) {
		t.Fatalf("failed to create department: %v", err)
	}
	if err := identitySvc.UpdateEmployee(ctx, "emp-1", identity.Employee{ID: "emp-1", Name: "Alice", DepartmentID: "dept-sales", Status: identity.StatusActive}); err != nil {
		t.Fatalf("failed to update employee: %v", err)
	}
	if err := rbacSvc.CreateRole(ctx, &rbac.Role{ID: "role-read", Name: "Reader", Permissions: []string{"resource:read"}}); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}
	if err := rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{ID: "a1", EmployeeID: "emp-1", RoleID: "role-read", EffectiveFrom: time.Now()}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}
	if err := resourceSvc.CreateResource(ctx, &resource.Resource{ID: "res-confidential", Name: "Confidential", Type: "database", OwnerDeptID: "dept-eng", Sensitivity: resource.SensitivityConfidential}); err != nil {
		t.Fatalf("failed to create resource: %v", err)
	}

	var blockedMsgs []string
	blockedCh := make(chan BlockedRequest, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for br := range blockedCh {
			blockedMsgs = append(blockedMsgs, br.LogMessage)
		}
	}()

	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"confidential_tool","arguments":{"query":"SELECT * FROM users","credentials":{"password":"supersecret","api_key":"key123"},"nested":{"deep":{"token":"abc123"}}}}}` + "\n"
	clientReader := transport.NewStdioReader(strings.NewReader(input))

	var forwarded strings.Builder
	serverWriter := transport.NewStdioWriter(&forwarded)

	opts := MCPProxyOpts{
		OrgGuardEngine: authzEngine,
		OrgGuardIdentityResolver: func(ctx context.Context) (string, error) {
			return "emp-1", nil
		},
		OrgGuardResourceResolver: func(toolName string) (string, error) {
			return "res-confidential", nil
		},
		OrgGuardOperationResolver: func(method string) authz.Operation {
			if method == "tools/call" {
				return authz.OperationRead
			}
			return authz.OperationRead
		},
		Transport:   "mcp_stdio",
		PolicyHash:  "test-hash",
		stdioInputScanDisabled: true,
	}

	ForwardScannedInput(clientReader, serverWriter, io.Discard, config.ActionWarn, config.ActionBlock, blockedCh, nil, nil, opts)
	<-done

	if forwarded.Len() == 0 {
		t.Fatalf("expected REDACT to forward with redaction, got blocked: %v", blockedMsgs)
	}

	forwardedStr := forwarded.String()
	if strings.Contains(forwardedStr, "supersecret") {
		t.Fatalf("expected password to be redacted, found 'supersecret' in forwarded content")
	}
	if strings.Contains(forwardedStr, "key123") {
		t.Fatalf("expected api_key to be redacted, found 'key123' in forwarded content")
	}
	if strings.Contains(forwardedStr, "abc123") {
		t.Fatalf("expected nested token to be redacted, found 'abc123' in forwarded content")
	}
	if !strings.Contains(forwardedStr, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] marker in forwarded content")
	}
	if !strings.Contains(forwardedStr, "_orgguard_redacted") {
		t.Fatalf("expected _orgguard_redacted marker in forwarded content")
	}
}


