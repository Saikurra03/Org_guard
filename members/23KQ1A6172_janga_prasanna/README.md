# Janga Prasanna

**Roll Number:** 23KQ1A6172  
**Role:** Authorization Engine  
**GitHub Username:** _(to be provided)_

## Work Done

- Implemented RBAC (Role-Based Access Control) engine with department-scoped roles
- Implemented ABAC (Attribute-Based Access Control) for resource-level policies
- Built authorization decision pipeline (ALLOW, DENY, REDACT, REQUIRE_APPROVAL)
- Enforced fail-closed rule for authorization failures
- Created human approval workflow with consume-once approval semantics

## Files and Folders Built

| File/Folder | Description | Relative Link |
|-------------|-------------|---------------|
| internal/orgguard/authz/ | Authorization engine | `internal/orgguard/authz/` |
| internal/orgguard/rbac/ | RBAC engine | `internal/orgguard/rbac/` |
| agent-server/main.go | Agent backend with authorization integration | `agent-server/main.go` |
| agent-server/approval_watcher.go | Approval watcher for task resumption | `agent-server/approval_watcher.go` |

## Tasks

- RBAC engine implementation with department scoping
- ABAC policy evaluation for resource access
- Authorization verdict logic (ALLOW/DENY/REDACT/REQUIRE_APPROVAL)
- Fail-closed authorization enforcement
- Human approval creation, consumption, and audit

---

_"Work to be added" - specific file links to be updated as work progresses._