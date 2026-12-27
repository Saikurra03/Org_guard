// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

// Package authz implements the OrgGuard authorization engine.
// It integrates identity, department, RBAC, and resource modules to make
// department-aware authorization decisions for protected operations.
// All decisions are fail-closed: if authorization cannot be established,
// the request is denied.
package authz

import (
	"context"
	"fmt"
	"time"

	"github.com/luckyPipewrench/pipelock/internal/orgguard/audit"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/approval"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/department"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/identity"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/policy"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/rbac"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/rbac/engine"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/resource"
)

// Decision represents an authorization verdict.
type Decision string

const (
	// DecisionAllow permits the operation.
	DecisionAllow Decision = "ALLOW"
	// DecisionDeny rejects the operation.
	DecisionDeny Decision = "DENY"
	// DecisionRedact permits the operation with sensitive content redacted.
	DecisionRedact Decision = "REDACT"
	// DecisionRequireApproval permits the operation only after explicit approval.
	DecisionRequireApproval Decision = "REQUIRE_APPROVAL"
)

// Operation represents a requested operation on a resource.
type Operation string

const (
	// OperationRead permits reading a resource.
	OperationRead Operation = "READ"
	// OperationWrite permits creating or modifying a resource.
	OperationWrite Operation = "WRITE"
	// OperationExport permits exporting a resource's data.
	OperationExport Operation = "EXPORT"
	// OperationDelete permits deleting a resource.
	OperationDelete Operation = "DELETE"
)

// IsValid returns true if op is a defined operation.
func (o Operation) IsValid() bool {
	switch o {
	case OperationRead, OperationWrite, OperationExport, OperationDelete:
		return true
	default:
		return false
	}
}

// AuthorizationRequest describes an authorization check.
type AuthorizationRequest struct {
	EmployeeID   string    `json:"employee_id"`
	ResourceID   string    `json:"resource_id"`
	Operation    Operation `json:"operation"`
	DepartmentID string    `json:"department_id,omitempty"` // optional context, not authoritative
	Timestamp    time.Time `json:"timestamp"`
}

// AuthorizationDecision is the result of an authorization check.
type AuthorizationDecision struct {
	Verdict  Decision `json:"verdict"`
	Reason   string   `json:"reason"`
	EmployeeID   string    `json:"employee_id"`
	ResourceID   string    `json:"resource_id"`
	Operation    Operation `json:"operation"`
	DepartmentID string    `json:"department_id,omitempty"`
	EvaluatedAt  time.Time `json:"evaluated_at"`
	RowScope     string    `json:"row_scope,omitempty"`
	FieldScope   string    `json:"field_scope,omitempty"`
	Approvable   bool      `json:"approvable,omitempty"`
	PolicyID     string    `json:"policy_id,omitempty"`
	PolicyNumber int       `json:"policy_version_number,omitempty"`
}

// Engine evaluates authorization requests using identity, department,
// RBAC, and resource modules.
type Engine struct {
	identitySvc     *identity.Service
	departmentSvc   *department.Service
	rbacSvc         *rbac.Service
	resourceSvc     *resource.Service
	approvalSvc     *approval.Service
	authzEvaluator  *engine.Evaluator
	auditLogger     audit.Logger
	policyEvaluator policy.Evaluator
	policyVersion   string
	// FailClosed denies all requests when any required module returns an error.
	FailClosed bool
}

// NewEngine creates an authorization engine backed by the given services.
// auditLogger is optional; if nil, audit logging is skipped.
func NewEngine(
	identitySvc *identity.Service,
	departmentSvc *department.Service,
	rbacSvc *rbac.Service,
	resourceSvc *resource.Service,
	approvalSvc *approval.Service,
	auditLogger ...audit.Logger,
) *Engine {
	var al audit.Logger
	if len(auditLogger) > 0 {
		al = auditLogger[0]
	}
	return &Engine{
		identitySvc:     identitySvc,
		departmentSvc:   departmentSvc,
		rbacSvc:         rbacSvc,
		resourceSvc:     resourceSvc,
		approvalSvc:     approvalSvc,
		authzEvaluator:  engine.NewEvaluator(identitySvc, rbacSvc),
		auditLogger:     al,
		FailClosed:      true,
	}
}

// Authorize evaluates an authorization request and returns a decision.
// The engine checks:
// 1. Employee exists and is active
// 2. Department exists (if specified)
// 3. Employee has the required permission for the operation
// 4. Resource exists and is accessible to the employee's department
// 5. Resource sensitivity vs. employee role/permissions
func (e *Engine) Authorize(ctx context.Context, req AuthorizationRequest) (*AuthorizationDecision, error) {
	decision := &AuthorizationDecision{
		EmployeeID:   req.EmployeeID,
		ResourceID:   req.ResourceID,
		Operation:    req.Operation,
		DepartmentID: req.DepartmentID,
		EvaluatedAt:  time.Now(),
	}

	// Defer audit logging so every decision (including DENY from early-return
	// validation paths) is persisted. Fail-closed error returns (nil, error)
	// are intentionally not audited because no decision was made.
	if e.auditLogger != nil {
		defer func() {
			auditEntry := audit.Entry{
				ID:             fmt.Sprintf("authz-%d", decision.EvaluatedAt.UnixNano()),
				EmployeeID:     req.EmployeeID,
				DepartmentID:   req.DepartmentID,
				ResourceID:     req.ResourceID,
				Operation:      string(req.Operation),
				Decision:       string(decision.Verdict),
				Reason:         decision.Reason,
				Timestamp:      decision.EvaluatedAt,
				Source:         "authz_engine",
				PolicyVersion:  policyVersionString(e.policyVersion, decision.PolicyNumber),
			}
			_ = e.auditLogger.Log(auditEntry)
		}()
	}

	if req.EmployeeID == "" {
		decision.Verdict = DecisionDeny
		decision.Reason = "employee ID is required"
		return decision, nil
	}

	if req.ResourceID == "" {
		decision.Verdict = DecisionDeny
		decision.Reason = "resource ID is required"
		return decision, nil
	}

	if !req.Operation.IsValid() {
		decision.Verdict = DecisionDeny
		decision.Reason = fmt.Sprintf("invalid operation: %q", req.Operation)
		return decision, nil
	}

	// Step 1: Verify employee exists and is active.
	if e.identitySvc == nil {
		if e.FailClosed {
			return nil, fmt.Errorf("identity service not configured")
		}
		decision.Verdict = DecisionDeny
		decision.Reason = "identity service not configured"
		return decision, nil
	}
	employee, err := e.identitySvc.GetEmployee(ctx, req.EmployeeID)
	if err != nil {
		if identity.IsNotFound(err) {
			decision.Verdict = DecisionDeny
			decision.Reason = fmt.Sprintf("employee %q not found", req.EmployeeID)
			return decision, nil
		}
		if e.FailClosed {
			return nil, fmt.Errorf("identity lookup failed: %w", err)
		}
		decision.Verdict = DecisionDeny
		decision.Reason = "identity lookup failed"
		return decision, nil
	}
	if !employee.IsActive() {
		decision.Verdict = DecisionDeny
		decision.Reason = fmt.Sprintf("employee %q is %s", req.EmployeeID, employee.Status)
		return decision, nil
	}

	// Step 2: Verify department exists if specified.
	if req.DepartmentID != "" {
		if e.departmentSvc == nil {
			if e.FailClosed {
				return nil, fmt.Errorf("department service not configured")
			}
			decision.Verdict = DecisionDeny
			decision.Reason = "department service not configured"
			return decision, nil
		}
		_, err := e.departmentSvc.GetDepartment(ctx, req.DepartmentID)
		if err != nil {
			if department.IsNotFound(err) {
				decision.Verdict = DecisionDeny
				decision.Reason = fmt.Sprintf("department %q not found", req.DepartmentID)
				return decision, nil
			}
			if e.FailClosed {
				return nil, fmt.Errorf("department lookup failed: %w", err)
			}
			decision.Verdict = DecisionDeny
			decision.Reason = "department lookup failed"
			return decision, nil
		}
	}

	// Step 3: Get the resource.
	if e.resourceSvc == nil {
		if e.FailClosed {
			return nil, fmt.Errorf("resource service not configured")
		}
		decision.Verdict = DecisionDeny
		decision.Reason = "resource service not configured"
		return decision, nil
	}
	res, err := e.resourceSvc.GetResource(ctx, req.ResourceID)
	if err != nil {
		if resource.IsNotFound(err) {
			decision.Verdict = DecisionDeny
			decision.Reason = fmt.Sprintf("resource %q not found", req.ResourceID)
			return decision, nil
		}
		if e.FailClosed {
			return nil, fmt.Errorf("resource lookup failed: %w", err)
		}
		decision.Verdict = DecisionDeny
		decision.Reason = "resource lookup failed"
		return decision, nil
	}

	deptScope := employee.DepartmentID

	// Step 4: Mandatory RBAC layer. Evaluated for every request, including
	// approval-elevated ones, so an approval can never grant a permission the
	// employee's effective role does not already hold.
	permissionID := operationToPermission(req.Operation)
	if e.authzEvaluator == nil {
		if e.FailClosed {
			return nil, fmt.Errorf("authorization evaluator not configured")
		}
		decision.Verdict = DecisionDeny
		decision.Reason = "authorization evaluator not configured"
		return decision, nil
	}
	hasPermission, err := e.authzEvaluator.HasPermission(ctx, req.EmployeeID, permissionID, deptScope, true)
	if err != nil {
		if e.FailClosed {
			return nil, fmt.Errorf("permission evaluation failed: %w", err)
		}
		decision.Verdict = DecisionDeny
		decision.Reason = "permission evaluation failed"
		return decision, nil
	}
	if !hasPermission {
		decision.Verdict = DecisionDeny
		decision.Reason = fmt.Sprintf("employee %q lacks permission %q for operation %s", req.EmployeeID, permissionID, req.Operation)
		return decision, nil
	}

	// Step 5: Evaluate the authoritative policy BEFORE any approval elevation.
	// An absolute DENY can never be overridden by an approval.
	var pol *policy.Decision
	if e.policyEvaluator != nil {
		pol, err = e.policyEvaluator.Evaluate(ctx, deptScope, e.employeeRoleName(ctx, employee.ID), req.ResourceID, string(req.Operation))
		if err != nil {
			if e.FailClosed {
				return nil, fmt.Errorf("policy evaluation failed: %w", err)
			}
			decision.Verdict = DecisionDeny
			decision.Reason = "policy evaluation failed"
			return decision, nil
		}
		decision.RowScope = string(pol.RowScope)
		decision.FieldScope = string(pol.FieldScope)
		decision.Approvable = pol.Approvable
		decision.PolicyID = pol.PolicyID
		decision.PolicyNumber = pol.Version
		if pol.Effect == policy.EffectDeny {
			decision.Verdict = DecisionDeny
			decision.Reason = pol.Reason
			return decision, nil
		}
	}

	// An active, scoped approval only applies when policy explicitly marks the
	// operation approvable, and never overrides RBAC or an absolute DENY.
	elevated := false
	approvalAllowed := pol == nil || pol.Approvable
	if approvalAllowed && e.approvalSvc != nil {
		active, err := e.approvalSvc.IsApprovalActive(ctx, req.EmployeeID, req.ResourceID, string(req.Operation))
		if err == nil && active {
			elevated = true
			decision.Verdict = DecisionAllow
			decision.Reason = fmt.Sprintf("employee %q authorized for %s on resource %q via active approval", req.EmployeeID, req.Operation, req.ResourceID)
		}
	}

	if !elevated {
		// Step 6: Apply policy effect or fail-closed sensitivity baseline.
		if pol != nil {
			switch pol.Effect {
			case policy.EffectRequireApproval:
				decision.Verdict = DecisionRequireApproval
			case policy.EffectRedact:
				decision.Verdict = DecisionRedact
			case policy.EffectAllow:
				decision.Verdict = DecisionAllow
			default:
				decision.Verdict = DecisionDeny
			}
			decision.Reason = pol.Reason
		} else {
			switch res.Sensitivity {
			case resource.SensitivityRestricted:
				decision.Verdict = DecisionRequireApproval
				decision.Reason = fmt.Sprintf("resource %q is RESTRICTED; explicit approval required", req.ResourceID)
			case resource.SensitivityConfidential:
				if deptScope != "" && deptScope != res.OwnerDeptID {
					decision.Verdict = DecisionRedact
					decision.Reason = fmt.Sprintf("resource %q is CONFIDENTIAL; cross-department access requires redaction", req.ResourceID)
				} else {
					decision.Verdict = DecisionAllow
					decision.Reason = fmt.Sprintf("employee %q authorized for %s on resource %q", req.EmployeeID, req.Operation, req.ResourceID)
				}
			case resource.SensitivityInternal, resource.SensitivityPublic:
				decision.Verdict = DecisionAllow
				decision.Reason = fmt.Sprintf("employee %q authorized for %s on resource %q", req.EmployeeID, req.Operation, req.ResourceID)
			}
		}
	}

	return decision, nil
}

// operationToPermission maps an OrgGuard operation to an RBAC permission ID.
func operationToPermission(op Operation) string {
	switch op {
	case OperationRead:
		return "resource:read"
	case OperationWrite:
		return "resource:write"
	case OperationExport:
		return "resource:export"
	case OperationDelete:
		return "resource:delete"
	default:
		return ""
	}
}

// String returns the decision as a string.
func (d Decision) String() string {
	return string(d)
}

// IsAllowed returns true if the decision permits the operation (ALLOW or REDACT).
func (d *AuthorizationDecision) IsAllowed() bool {
	return d.Verdict == DecisionAllow || d.Verdict == DecisionRedact
}

// IsBlocked returns true if the decision denies the operation.
func (d *AuthorizationDecision) IsBlocked() bool {
	return d.Verdict == DecisionDeny
}

// RequiresApproval returns true if the decision requires explicit approval.
func (d *AuthorizationDecision) RequiresApproval() bool {
	return d.Verdict == DecisionRequireApproval
}

// SetPolicyVersion sets the policy version stamp included in audit records.
func (e *Engine) SetPolicyVersion(version string) {
	e.policyVersion = version
}

// HasPermission checks whether an employee has a given permission.
// It delegates to the RBAC evaluator with no department scope restriction.
func (e *Engine) HasPermission(ctx context.Context, employeeID, permissionID string) (bool, error) {
	if e.authzEvaluator == nil {
		if e.FailClosed {
			return false, fmt.Errorf("authorization evaluator not configured")
		}
		return false, nil
	}
	return e.authzEvaluator.HasPermission(ctx, employeeID, permissionID, "", true)
}

func (e *Engine) employeeRoleName(ctx context.Context, employeeID string) string {
	if e.rbacSvc == nil {
		return ""
	}
	assignments, err := e.rbacSvc.GetRoleAssignments(ctx, employeeID)
	if err != nil {
		return ""
	}
	for _, a := range assignments {
		if !a.IsEffective() {
			continue
		}
		if role, err := e.rbacSvc.GetRole(ctx, a.RoleID); err == nil && role.Name != "" {
			return role.Name
		}
	}
	return ""
}

func policyVersionString(base string, number int) string {
	if number <= 0 {
		return base
	}
	if base == "" {
		return fmt.Sprintf("v%d", number)
	}
	return fmt.Sprintf("%s-v%d", base, number)
}

// SetPolicyEvaluator installs the authoritative policy engine.
func (e *Engine) SetPolicyEvaluator(ev policy.Evaluator) {
	e.policyEvaluator = ev
}

// PolicyEvaluator returns the installed policy evaluator, if any.
func (e *Engine) PolicyEvaluator() policy.Evaluator {
	return e.policyEvaluator
}

// Now returns the current time. Exposed for testing.
var Now = time.Now
