// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

// Package api implements the OrgGuard HTTP API for managing organizational
// identity, departments, roles, resources, and authorization checks.
// All endpoints require bearer token authentication with appropriate
// management permissions.
package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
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

// Server is the OrgGuard HTTP API server.
type Server struct {
	identitySvc   *identity.Service
	departmentSvc *department.Service
	rbacSvc       *rbac.Service
	resourceSvc   *resource.Service
	auditSvc      *audit.Service
	authzEngine   *authz.Engine
	approvalSvc   *approval.Service
	taskSvc       *task.Service
	dataSvc       *data.Service
	policySvc     *policy.Service
	employeeTokens       map[string]string
	serviceTokens        map[string]map[string]bool
	dashboardSessionID   string
	dashboardEmployeeID  string
	bearerToken   string
	rateLimiter   *rateLimiter
	rateLimiterRate float64
	rateLimiterBurst int
}

// ServerOptions configures optional services on the OrgGuard API server.
type ServerOptions struct {
	IdentitySvc    *identity.Service
	DepartmentSvc  *department.Service
	RBACSvc        *rbac.Service
	ResourceSvc    *resource.Service
	AuthzEngine    *authz.Engine
	AuditSvc       *audit.Service
	ApprovalSvc    *approval.Service
	TaskSvc        *task.Service
	DataSvc        *data.Service
	PolicySvc      *policy.Service
	BearerToken    string
	RatePerSec     float64
	Burst          int
	EmployeeTokens       map[string]string
	ServiceTokens        map[string]map[string]bool
	DashboardSessionID   string
	DashboardEmployeeID  string
}

// NewServerWithOptions constructs an OrgGuard API server with optional
// task, business-data and per-employee token binding services.
func NewServerWithOptions(opts ServerOptions) *Server {
	var rl *rateLimiter
	if opts.RatePerSec > 0 {
		rl = newRateLimiter(opts.RatePerSec, opts.Burst)
	}
	tokens := make(map[string]string, len(opts.EmployeeTokens))
	for k, v := range opts.EmployeeTokens {
		if k != "" && v != "" {
			tokens[v] = k
		}
	}
	if opts.PolicySvc != nil && opts.AuthzEngine != nil {
		opts.AuthzEngine.SetPolicyEvaluator(opts.PolicySvc)
	}
	return &Server{
		identitySvc:    opts.IdentitySvc,
		departmentSvc:  opts.DepartmentSvc,
		rbacSvc:        opts.RBACSvc,
		resourceSvc:    opts.ResourceSvc,
		auditSvc:       opts.AuditSvc,
		authzEngine:    opts.AuthzEngine,
		approvalSvc:    opts.ApprovalSvc,
		taskSvc:        opts.TaskSvc,
		dataSvc:        opts.DataSvc,
		policySvc:      opts.PolicySvc,
		employeeTokens:       tokens,
		serviceTokens:        opts.ServiceTokens,
		dashboardSessionID:   opts.DashboardSessionID,
		dashboardEmployeeID:  opts.DashboardEmployeeID,
		bearerToken:    opts.BearerToken,
		rateLimiter:    rl,
		rateLimiterRate: opts.RatePerSec,
		rateLimiterBurst: opts.Burst,
	}
}

// rateLimiter is a simple per-IP token bucket rate limiter.
type rateLimiter struct {
	tokens map[string]*tokenBucket
	mu     sync.RWMutex
	rate   float64 // tokens per second
	burst  int     // max burst size
}

type tokenBucket struct {
	tokens   float64
	last     time.Time
	mu       sync.Mutex
	rate     float64
	burst    int
	lastRefill time.Time
}

func newRateLimiter(rate float64, burst int) *rateLimiter {
	return &rateLimiter{
		tokens: make(map[string]*tokenBucket),
		rate:   rate,
		burst:  burst,
	}
}

func (rl *rateLimiter) allow(key string) (int, time.Time) {
	rl.mu.Lock()
	tb, ok := rl.tokens[key]
	if !ok {
		tb = newTokenBucket(rl.rate, rl.burst)
		rl.tokens[key] = tb
	}
	rl.mu.Unlock()
	return tb.allow()
}

func newTokenBucket(rate float64, burst int) *tokenBucket {
	return &tokenBucket{
		tokens:      float64(burst),
		rate:        rate,
		burst:       burst,
		lastRefill:  time.Now(),
	}
}

func (tb *tokenBucket) allow() (remaining int, reset time.Time) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	now := time.Now()
	elapsed := now.Sub(tb.lastRefill).Seconds()
	tb.lastRefill = now
	tb.tokens += elapsed * tb.rate
	if tb.tokens > float64(tb.burst) {
		tb.tokens = float64(tb.burst)
	}
	reset = now.Add(time.Duration(1.0/tb.rate) * time.Second)
	if tb.tokens < 1.0 {
		remaining = 0
		return
	}
	tb.tokens--
	remaining = int(tb.tokens)
	return
}

// rateLimitMiddleware wraps a handler with per-IP rate limiting and CORS headers.
func (s *Server) rateLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Credentialed CORS for the local dashboard only.
		origin := r.Header.Get("Origin")
		switch origin {
		case "http://127.0.0.1:3000", "http://localhost:3000", "http://127.0.0.1:3001", "http://localhost:3001":
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		default:
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-CSRF-Token")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if s.rateLimiter == nil {
			next.ServeHTTP(w, r)
			return
		}
		ip := r.RemoteAddr
		if forwardedFor := r.Header.Get("X-Forwarded-For"); forwardedFor != "" {
			ip = strings.Split(forwardedFor, ",")[0]
		}
		remaining, reset := s.rateLimiter.allow(ip)
		w.Header().Set("RateLimit-Limit", fmt.Sprintf("%d", s.rateLimiter.burst))
		w.Header().Set("RateLimit-Remaining", fmt.Sprintf("%d", remaining))
		w.Header().Set("RateLimit-Reset", fmt.Sprintf("%d", reset.Unix()))
		if remaining == 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "rate limit exceeded"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// csrfMiddleware validates CSRF token on state-changing methods.
// The token is sent as X-CSRF-Token header and must match the csrf_token cookie.
// On GET requests, it sets the CSRF cookie if not present so the frontend can
// read it and include it on subsequent state-changing requests.
// On state-changing requests without a cookie, the cookie is set and the request
// is allowed through (first-contact enforcement). Once a cookie exists, the
// header must match.
func (s *Server) csrfMiddleware(next http.Handler) http.Handler {
	stateChanging := map[string]bool{
		http.MethodPost:    true,
		http.MethodPut:     true,
		http.MethodPatch:   true,
		http.MethodDelete:  true,
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Set CSRF token cookie on read requests if not present
		if !stateChanging[r.Method] {
			if _, err := r.Cookie("csrf_token"); err != nil {
				token := generateCSRFToken()
			http.SetCookie(w, &http.Cookie{
				Name:     "csrf_token",
				Value:    token,
				Path:     "/",
				HttpOnly: false, // allow JS to read it
				SameSite: http.SameSiteNoneMode,
				Secure:   false, // allow localhost development
			})
			}
			next.ServeHTTP(w, r)
			return
		}

		// Validate CSRF token on state-changing methods
		cookieToken, err := r.Cookie("csrf_token")
		if err != nil {
			// No cookie yet - set one and allow first request through.
			// Subsequent requests must include the matching header.
			token := generateCSRFToken()
			http.SetCookie(w, &http.Cookie{
				Name:     "csrf_token",
				Value:    token,
				Path:     "/",
				HttpOnly: false,
				SameSite: http.SameSiteNoneMode,
				Secure:   false,
			})
			next.ServeHTTP(w, r)
			return
		}

		headerToken := r.Header.Get("X-CSRF-Token")
		if headerToken == "" || headerToken != cookieToken.Value {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "CSRF token mismatch"})
			return
		}

		next.ServeHTTP(w, r)
	})
}

func generateCSRFToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// NewServer creates an OrgGuard API server.
// ratePerSec is requests per second per IP; burst is max burst size.
// Set ratePerSec <= 0 to disable rate limiting.
func NewServer(
	identitySvc *identity.Service,
	departmentSvc *department.Service,
	rbacSvc *rbac.Service,
	resourceSvc *resource.Service,
	authzEngine *authz.Engine,
	auditSvc *audit.Service,
	approvalSvc *approval.Service,
	bearerToken string,
	ratePerSec float64,
	burst int,
) *Server {
	return NewServerWithOptions(ServerOptions{
		IdentitySvc:   identitySvc,
		DepartmentSvc: departmentSvc,
		RBACSvc:       rbacSvc,
		ResourceSvc:   resourceSvc,
		AuditSvc:      auditSvc,
		AuthzEngine:   authzEngine,
		ApprovalSvc:   approvalSvc,
		BearerToken:   bearerToken,
		RatePerSec:    ratePerSec,
		Burst:         burst,
	})
}

// Routes returns an http.Handler with all OrgGuard API routes registered,
// wrapped with rate limiting middleware.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	// Employee management
	mux.HandleFunc("GET /api/v1/orgguard/employees", s.requireAuth(s.handleListEmployees))
	mux.HandleFunc("GET /api/v1/orgguard/employees/{id}", s.requireAuth(s.handleGetEmployee))
	mux.HandleFunc("POST /api/v1/orgguard/employees", s.requireAuth(s.requirePermission("employee:manage", s.handleCreateEmployee)))
	mux.HandleFunc("PATCH /api/v1/orgguard/employees/{id}", s.requireAuth(s.requirePermission("employee:manage", s.handleUpdateEmployee)))

	// Department management
	mux.HandleFunc("GET /api/v1/orgguard/departments", s.requireAuth(s.handleListDepartments))
	mux.HandleFunc("GET /api/v1/orgguard/departments/{id}", s.requireAuth(s.handleGetDepartment))
	mux.HandleFunc("POST /api/v1/orgguard/departments", s.requireAuth(s.requirePermission("department:manage", s.handleCreateDepartment)))
	mux.HandleFunc("PATCH /api/v1/orgguard/departments/{id}", s.requireAuth(s.requirePermission("department:manage", s.handleUpdateDepartment)))

	// Role management
	mux.HandleFunc("GET /api/v1/orgguard/roles", s.requireAuth(s.handleListRoles))
	mux.HandleFunc("GET /api/v1/orgguard/roles/{id}", s.requireAuth(s.handleGetRole))
	mux.HandleFunc("POST /api/v1/orgguard/roles", s.requireAuth(s.requirePermission("role:manage", s.handleCreateRole)))
	mux.HandleFunc("PATCH /api/v1/orgguard/roles/{id}", s.requireAuth(s.requirePermission("role:manage", s.handleUpdateRole)))
	mux.HandleFunc("POST /api/v1/orgguard/roles/{id}/assign", s.requireAuth(s.requirePermission("role:manage", s.handleAssignRole)))
	mux.HandleFunc("DELETE /api/v1/orgguard/roles/assignments/{id}", s.requireAuth(s.requirePermission("role:manage", s.handleRemoveRoleAssignment)))

	// Resource management
	mux.HandleFunc("GET /api/v1/orgguard/resources", s.requireAuth(s.handleListResources))
	mux.HandleFunc("GET /api/v1/orgguard/resources/{id}", s.requireAuth(s.handleGetResource))
	mux.HandleFunc("POST /api/v1/orgguard/resources", s.requireAuth(s.requirePermission("resource:write", s.handleCreateResource)))
	mux.HandleFunc("PATCH /api/v1/orgguard/resources/{id}", s.requireAuth(s.requirePermission("resource:write", s.handleUpdateResource)))

	// Authorization
	mux.HandleFunc("POST /api/v1/orgguard/authorize", s.requireAuth(s.handleAuthorize))

	// Approval workflow
	mux.HandleFunc("POST /api/v1/orgguard/approvals", s.requireAuth(s.requirePermission("approval:manage", s.handleCreateApproval)))
	mux.HandleFunc("POST /api/v1/orgguard/approval-requests", s.requireAuth(s.handleCreateApprovalRequest))
	mux.HandleFunc("GET /api/v1/orgguard/approvals", s.requireAuth(s.handleListApprovals))
	mux.HandleFunc("GET /api/v1/orgguard/approvals/{id}", s.requireAuth(s.handleGetApproval))
	mux.HandleFunc("POST /api/v1/orgguard/approvals/{id}/approve", s.requireAuth(s.requirePermission("approval:manage", s.handleApproveApproval)))
	mux.HandleFunc("POST /api/v1/orgguard/approvals/{id}/reject", s.requireAuth(s.requirePermission("approval:manage", s.handleRejectApproval)))
	mux.HandleFunc("POST /api/v1/orgguard/approvals/{id}/revoke", s.requireAuth(s.requirePermission("approval:manage", s.handleRevokeApproval)))

	// Persisted chat execution tasks correlated with APR-XXXX approvals
	mux.HandleFunc("GET /api/v1/orgguard/chat-tasks", s.requireAuth(s.handleListChatTasks))
	mux.HandleFunc("POST /api/v1/orgguard/chat-tasks", s.requireAuth(s.handleCreateChatTask))
	mux.HandleFunc("GET /api/v1/orgguard/chat-tasks/{id}", s.requireAuth(s.handleGetChatTask))
	mux.HandleFunc("PATCH /api/v1/orgguard/chat-tasks/{id}", s.requireAuth(s.handleUpdateChatTask))

	// Authorized business data queries
	mux.HandleFunc("GET /api/v1/orgguard/data/schema", s.requireAuth(s.handleDataSchema))
	mux.HandleFunc("POST /api/v1/orgguard/data/query", s.requireAuth(s.handleDataQuery))

	// Audit
	mux.HandleFunc("GET /api/v1/orgguard/audit", s.requireAuth(s.handleListAudit))
	mux.HandleFunc("POST /api/v1/orgguard/audit/entries", s.requireAuth(s.handleAppendAudit))

	// Receipts / Evidence
	mux.HandleFunc("GET /api/v1/orgguard/receipts", s.requireAuth(s.handleListReceipts))

	// Policy management (ABAC authorization policies)
	mux.HandleFunc("GET /api/v1/orgguard/policies", s.requireAuth(s.handleListPolicies))
	mux.HandleFunc("GET /api/v1/orgguard/policies/{id}", s.requireAuth(s.handleGetPolicy))
	mux.HandleFunc("POST /api/v1/orgguard/policies", s.requireAuth(s.requirePermission("policy:manage", s.handleCreatePolicy)))
	mux.HandleFunc("PATCH /api/v1/orgguard/policies/{id}", s.requireAuth(s.requirePermission("policy:manage", s.handleUpdatePolicy)))
	mux.HandleFunc("DELETE /api/v1/orgguard/policies/{id}", s.requireAuth(s.requirePermission("policy:manage", s.handleDeletePolicy)))

	// Security events / DLP findings
	mux.HandleFunc("GET /api/v1/orgguard/events", s.requireAuth(s.handleListEvents))

	// Permission check
	mux.HandleFunc("POST /api/v1/orgguard/permissions/check", s.requireAuth(s.handleCheckPermission))

	// Scanner statistics
	mux.HandleFunc("GET /api/v1/orgguard/scanner/stats", s.requireAuth(s.handleScannerStats))

	// Configuration (non-sensitive)
	mux.HandleFunc("GET /api/v1/orgguard/config", s.requireAuth(s.handleConfig))

	// Employee suspend/reactivate
	mux.HandleFunc("POST /api/v1/orgguard/employees/{id}/suspend", s.requireAuth(s.requirePermission("employee:manage", s.handleSuspendEmployee)))
	mux.HandleFunc("POST /api/v1/orgguard/employees/{id}/reactivate", s.requireAuth(s.requirePermission("employee:manage", s.handleReactivateEmployee)))

	// Live monitoring - SSE stream of audit events
	mux.HandleFunc("GET /api/v1/orgguard/stream", s.requireAuth(s.handleAuditStream))

	// Health
	mux.HandleFunc("GET /api/v1/orgguard/health", s.requireAuth(s.handleHealth))
	mux.HandleFunc("GET /api/v1/orgguard/session", s.requireAuth(s.handleSession))
	mux.HandleFunc("GET /api/v1/orgguard/dashboard/bootstrap", s.handleDashboardBootstrap)
	mux.HandleFunc("GET /api/v1/orgguard/dashboard/session", s.requireAuth(s.handleSession))

	// Dashboard overview
	mux.HandleFunc("GET /api/v1/dashboard/overview", s.requireAuth(s.handleDashboardOverview))

	// Wrap all routes with CSRF middleware then rate limiting middleware
	return s.rateLimitMiddleware(s.csrfMiddleware(mux))
}

// handleAuditStream provides a server-sent events stream of live audit events.
func (s *Server) handleAuditStream(w http.ResponseWriter, r *http.Request) {
	sub, ok := s.requireUser(w, r, "")
	if !ok {
		return
	}
	streamAll := sub.IsAdmin && s.hasExplicitPermission(r.Context(), sub.EmployeeID, "audit:read")
	// Set SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	// Create a channel for this subscriber
	ch := make(chan audit.Entry, 100)
	s.auditSvc.Subscribe(ch)
	defer s.auditSvc.Unsubscribe(ch)

	// Send initial connection event
	_, _ = fmt.Fprintf(w, "event: connected\ndata: {\"type\":\"connected\"}\n\n")
	flusher.Flush()

	// Stream events until client disconnects
	// Send a periodic heartbeat to keep the connection alive and allow
	// clients to detect disconnects.
	ctx := r.Context()
	heartbeat := time.NewTicker(30 * time.Second)
	defer heartbeat.Stop()
	eventID := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprintf(w, "event: heartbeat\ndata: {\"type\":\"heartbeat\"}\n\n")
			flusher.Flush()
		case entry := <-ch:
			if !streamAll && entry.EmployeeID != sub.EmployeeID {
				continue
			}
			eventID++
			data, _ := json.Marshal(entry)
			_, _ = fmt.Fprintf(w, "id: %d\nevent: audit\ndata: %s\n\n", eventID, string(data))
			flusher.Flush()
		}
	}
}

// handleHealth returns structured health status for dashboard monitoring.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	healthy := true
	subsystems := make(map[string]bool)

	// Check identity service
	if s.identitySvc != nil {
		subsystems["identity"] = true
	} else {
		subsystems["identity"] = false
		healthy = false
	}

	// Check department service
	if s.departmentSvc != nil {
		subsystems["department"] = true
	} else {
		subsystems["department"] = false
		healthy = false
	}

	// Check RBAC service
	if s.rbacSvc != nil {
		subsystems["rbac"] = true
	} else {
		subsystems["rbac"] = false
		healthy = false
	}

	// Check resource service
	if s.resourceSvc != nil {
		subsystems["resource"] = true
	} else {
		subsystems["resource"] = false
		healthy = false
	}

	// Check authz engine
	if s.authzEngine != nil {
		subsystems["authz"] = true
	} else {
		subsystems["authz"] = false
		healthy = false
	}

	// Check audit service
	if s.auditSvc != nil {
		subsystems["audit"] = true
	} else {
		subsystems["audit"] = false
		healthy = false
	}

	// Check approval service
	if s.approvalSvc != nil {
		subsystems["approval"] = true
	} else {
		subsystems["approval"] = false
		healthy = false
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"healthy":    healthy,
		"subsystems": subsystems,
	})
}

// handleDashboardOverview returns aggregated stats for the dashboard home page.
func (s *Server) handleDashboardOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sub, ok := s.requireUser(w, r, "")
	if !ok {
		return
	}
	scope := sub.EmployeeID
	if sub.IsAdmin && s.hasExplicitPermission(ctx, sub.EmployeeID, "audit:read") {
		scope = ""
	}
	entries, err := s.auditSvc.ListEntries(ctx, audit.EntryFilter{EmployeeID: scope, Limit: 10000})
	if err != nil {
		http.Error(w, "failed to read audit entries", http.StatusInternalServerError)
		return
	}

	// Count decisions
	decisionCounts := make(map[string]int)
	for _, e := range entries {
		decisionCounts[e.Decision]++
	}

	// Count unique employees
	employeeSet := make(map[string]bool)
	for _, e := range entries {
		employeeSet[e.EmployeeID] = true
	}

	overview := map[string]any{
		"total_decisions": len(entries),
		"decisions_by_decision": decisionCounts,
		"active_employees":  len(employeeSet),
		"timestamp":         time.Now().UTC().Format(time.RFC3339),
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(overview)
}

// handleSuspendEmployee suspends an employee, preventing further authorization.
func (s *Server) handleSuspendEmployee(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		http.Error(w, "employee ID is required", http.StatusBadRequest)
		return
	}
	if err := s.identitySvc.SuspendEmployee(r.Context(), id); err != nil {
		if errors.Is(err, identity.ErrNotFound) {
			http.Error(w, "employee not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":     id,
		"status": "suspended",
	})
}

// handleReactivateEmployee reactivates a suspended employee.
func (s *Server) handleReactivateEmployee(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		http.Error(w, "employee ID is required", http.StatusBadRequest)
		return
	}
	if err := s.identitySvc.ActivateEmployee(r.Context(), id); err != nil {
		if errors.Is(err, identity.ErrNotFound) {
			http.Error(w, "employee not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":     id,
		"status": "active",
	})
}

// ---------- Policy Management handlers (database-backed, versioned) ----------

type listPoliciesResponse struct {
	Policies []*Policy `json:"policies"`
}

type Policy struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Rule        string   `json:"rule,omitempty"`
	Effect      string   `json:"effect"`
	Scope       []string `json:"scope,omitempty"`
	EffectDetail string  `json:"effect_detail,omitempty"`
	SubjectDept string   `json:"subject_department,omitempty"`
	SubjectRole string   `json:"subject_role,omitempty"`
	ResourceID  string   `json:"resource_id,omitempty"`
	Operation   string   `json:"operation,omitempty"`
	Approvable  bool     `json:"approvable"`
	RowScope    string   `json:"row_scope,omitempty"`
	FieldScope  string   `json:"field_scope,omitempty"`
	Enabled     bool     `json:"enabled"`
	Priority    int      `json:"priority"`
	Version     int      `json:"version"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
}

func toAPIPolicy(p *policy.Policy) *Policy {
	scope := make([]string, 0, 2)
	if p.SubjectDept != "" {
		scope = append(scope, p.SubjectDept)
	}
	if p.SubjectRole != "" {
		scope = append(scope, p.SubjectRole)
	}
	return &Policy{
		ID: p.ID, Name: p.Name, Description: p.Description,
		Rule: fmt.Sprintf("%s on %s (%s) => %s", p.SubjectDept, p.ResourceID, p.Operation, p.Effect),
		Effect: string(p.Effect), Scope: scope, EffectDetail: string(p.Effect),
		SubjectDept: p.SubjectDept, SubjectRole: p.SubjectRole,
		ResourceID: p.ResourceID, Operation: p.Operation, Approvable: p.Approvable,
		RowScope: string(p.RowScope), FieldScope: string(p.FieldScope),
		Enabled: p.Enabled, Priority: p.Priority, Version: p.Version,
		CreatedAt: p.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: p.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

type policyAuditLogger struct{ svc *audit.Service }

func (a policyAuditLogger) LogPolicyChange(ctx context.Context, action, policyID string, version int, actor, reason string) error {
	if a.svc == nil {
		return nil
	}
	return a.svc.Log(ctx, audit.Entry{
		ID:           fmt.Sprintf("policy-audit-%d", time.Now().UnixNano()),
		EmployeeID:   actor,
		ResourceID:   policyID,
		Operation:    action,
		Decision:     "ALLOW",
		Reason:       fmt.Sprintf("policy %s v%d by %s: %s", action, version, actor, reason),
		Timestamp:    time.Now(),
		Source:       "policy_admin",
		PolicyVersion: fmt.Sprintf("v%d", version),
	})
}

func (s *Server) handleListPolicies(w http.ResponseWriter, r *http.Request) {
	if s.policySvc == nil {
		writeError(w, http.StatusServiceUnavailable, "policy service unavailable")
		return
	}
	version, _, list, err := s.policySvc.Snapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list policies")
		return
	}
	filtered := make([]*Policy, 0, len(list))
	effect := r.URL.Query().Get("effect")
	scope := r.URL.Query().Get("scope")
	for _, p := range list {
		apiPol := toAPIPolicy(p)
		if effect != "" && apiPol.Effect != effect {
			continue
		}
		if scope != "" && apiPol.SubjectDept != scope && apiPol.SubjectRole != scope {
			continue
		}
		filtered = append(filtered, apiPol)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"policies": filtered, "version": version, "total": len(filtered),
	})
}

func (s *Server) handleGetPolicy(w http.ResponseWriter, r *http.Request) {
	if s.policySvc == nil {
		writeError(w, http.StatusServiceUnavailable, "policy service unavailable")
		return
	}
	_, _, list, err := s.policySvc.Snapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to get policy")
		return
	}
	for _, p := range list {
		if p.ID == r.PathValue("id") {
			writeJSON(w, http.StatusOK, toAPIPolicy(p))
			return
		}
	}
	writeError(w, http.StatusNotFound, "policy not found")
}

type createPolicyResponse struct {
	Policy *Policy `json:"policy"`
}

type updatePolicyResponse struct {
	Policy *Policy `json:"policy"`
}

type createPolicyRequest struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Effect      string `json:"effect"`
	SubjectDept string `json:"subject_department,omitempty"`
	SubjectRole string `json:"subject_role,omitempty"`
	ResourceID  string `json:"resource_id,omitempty"`
	Operation   string `json:"operation,omitempty"`
	Approvable  bool   `json:"approvable"`
	RowScope    string `json:"row_scope,omitempty"`
	FieldScope  string `json:"field_scope,omitempty"`
	Priority    int    `json:"priority,omitempty"`
	Reason      string `json:"reason"`
}

func (s *Server) handleCreatePolicy(w http.ResponseWriter, r *http.Request) {
	if s.policySvc == nil {
		writeError(w, http.StatusServiceUnavailable, "policy service unavailable")
		return
	}
	var req createPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	actor := s.boundEmployee(r)
	if actor == "" {
		writeError(w, http.StatusForbidden, "authenticated administrator token is required")
		return
	}
	id := req.ID
	if id == "" {
		id = fmt.Sprintf("pol-%d", time.Now().UnixNano())
	}
	p := &policy.Policy{
		ID: id, Name: req.Name, Description: req.Description,
		Effect: policy.Effect(req.Effect), SubjectDept: req.SubjectDept,
		SubjectRole: req.SubjectRole, ResourceID: req.ResourceID,
		Operation: req.Operation, Approvable: req.Approvable,
		RowScope: policy.RowScope(req.RowScope), FieldScope: policy.FieldScope(req.FieldScope),
		Priority: req.Priority, Enabled: true,
	}
	if err := s.policySvc.Save(r.Context(), p, actor, req.Reason); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, createPolicyResponse{Policy: toAPIPolicy(p)})
}

type updatePolicyRequest struct {
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Effect      string `json:"effect,omitempty"`
	SubjectDept string `json:"subject_department,omitempty"`
	SubjectRole string `json:"subject_role,omitempty"`
	ResourceID  string `json:"resource_id,omitempty"`
	Operation   string `json:"operation,omitempty"`
	Approvable  *bool  `json:"approvable,omitempty"`
	RowScope    string `json:"row_scope,omitempty"`
	FieldScope  string `json:"field_scope,omitempty"`
	Priority    *int   `json:"priority,omitempty"`
	Reason      string `json:"reason"`
}

func (s *Server) handleUpdatePolicy(w http.ResponseWriter, r *http.Request) {
	if s.policySvc == nil {
		writeError(w, http.StatusServiceUnavailable, "policy service unavailable")
		return
	}
	actor := s.boundEmployee(r)
	if actor == "" {
		writeError(w, http.StatusForbidden, "authenticated administrator token is required")
		return
	}
	var req updatePolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	_, _, list, err := s.policySvc.Snapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to get policy")
		return
	}
	id := r.PathValue("id")
	var existing *policy.Policy
	for _, p := range list {
		if p.ID == id {
			existing = p
			break
		}
	}
	if existing == nil {
		writeError(w, http.StatusNotFound, "policy not found")
		return
	}
	if req.Name != "" {
		existing.Name = req.Name
	}
	if req.Description != "" {
		existing.Description = req.Description
	}
	if req.Effect != "" {
		existing.Effect = policy.Effect(req.Effect)
	}
	if req.SubjectDept != "" {
		existing.SubjectDept = req.SubjectDept
	}
	if req.SubjectRole != "" {
		existing.SubjectRole = req.SubjectRole
	}
	if req.ResourceID != "" {
		existing.ResourceID = req.ResourceID
	}
	if req.Operation != "" {
		existing.Operation = req.Operation
	}
	if req.Approvable != nil {
		existing.Approvable = *req.Approvable
	}
	if req.RowScope != "" {
		existing.RowScope = policy.RowScope(req.RowScope)
	}
	if req.FieldScope != "" {
		existing.FieldScope = policy.FieldScope(req.FieldScope)
	}
	if req.Priority != nil {
		existing.Priority = *req.Priority
	}
	if err := s.policySvc.Save(r.Context(), existing, actor, req.Reason); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updatePolicyResponse{Policy: toAPIPolicy(existing)})
}

func (s *Server) handleDeletePolicy(w http.ResponseWriter, r *http.Request) {
	if s.policySvc == nil {
		writeError(w, http.StatusServiceUnavailable, "policy service unavailable")
		return
	}
	actor := s.boundEmployee(r)
	if actor == "" {
		writeError(w, http.StatusForbidden, "authenticated administrator token is required")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := s.policySvc.Disable(r.Context(), r.PathValue("id"), actor, req.Reason); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Security Events / DLP Findings handlers ----------

type Event struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Severity    string   `json:"severity"`
	EmployeeID  string   `json:"employee_id,omitempty"`
	ResourceID  string   `json:"resource_id,omitempty"`
	Operation   string   `json:"operation,omitempty"`
	Description string   `json:"description"`
	Timestamp   string   `json:"timestamp"`
	Source      string   `json:"source"`
	Details     string   `json:"details,omitempty"`
}

type listEventsResponse struct {
	Events []*Event `json:"events"`
	Total  int      `json:"total"`
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sub, ok := s.requireUser(w, r, r.URL.Query().Get("employee"))
	if !ok {
		return
	}
	scope := sub.EmployeeID
	if sub.IsAdmin && s.hasExplicitPermission(ctx, sub.EmployeeID, "audit:read") {
		scope = ""
	}
	entries, err := s.auditSvc.ListEntries(ctx, audit.EntryFilter{EmployeeID: scope, Limit: 10000})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read events")
		return
	}

	eventType := r.URL.Query().Get("type")
	severity := r.URL.Query().Get("severity")
	employee := r.URL.Query().Get("employee")

	events := make([]*Event, 0, len(entries))
	for _, e := range entries {
		if employee != "" && e.EmployeeID != employee {
			continue
		}
		if eventType != "" && e.Decision != eventType {
			continue
		}
		if severity != "" {
			s := decisionToSeverity(e.Decision)
			if s != severity {
				continue
			}
		}
		if employee != "" && e.EmployeeID != employee {
			continue
		}
		events = append(events, &Event{
			ID:          e.ID,
			Type:        e.Decision,
			Severity:    decisionToSeverity(e.Decision),
			EmployeeID:  e.EmployeeID,
			ResourceID:  e.ResourceID,
			Operation:   e.Operation,
			Description: e.Reason,
			Timestamp:   e.Timestamp.Format(time.RFC3339),
			Source:      e.Source,
			Details:     e.Details,
		})
	}

	limit := 100
	offset := 0
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := fmt.Sscanf(l, "%d", &limit); err != nil || n != 1 {
			limit = 100
		}
	}
	if o := r.URL.Query().Get("offset"); o != "" {
		if n, err := fmt.Sscanf(o, "%d", &offset); err != nil || n != 1 {
			offset = 0
		}
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(events) {
		offset = len(events)
	}
	end := offset + limit
	if end > len(events) {
		end = len(events)
	}
	result := events[offset:end]

	writeJSON(w, http.StatusOK, listEventsResponse{Events: result, Total: len(events)})
}

func decisionToSeverity(decision string) string {
	switch decision {
	case "DENY":
		return "high"
	case "REDACT":
		return "medium"
	case "REQUIRE_APPROVAL":
		return "low"
	default:
		return "info"
	}
}

// ---------- Scanner Statistics handlers ----------

type ScannerStats struct {
	ScansPerSecond  float64            `json:"scans_per_second"`
	TotalScans      int64              `json:"total_scans"`
	DetectionsByType map[string]int    `json:"detections_by_type"`
	AvgLatencyMS    float64            `json:"avg_latency_ms"`
	LastUpdated     string             `json:"last_updated"`
}

func (s *Server) handleScannerStats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get audit entries to compute real scanner statistics
	entries, err := s.auditSvc.ListEntries(ctx, audit.EntryFilter{Limit: 10000})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read audit entries")
		return
	}

	scansPerSecond := 0.0
	totalScans := int64(len(entries))
	detectionsByType := make(map[string]int)
	avgLatencyMS := 0.0

	for _, e := range entries {
		detectionsByType[e.Decision]++
	}

	writeJSON(w, http.StatusOK, ScannerStats{
		ScansPerSecond:  scansPerSecond,
		TotalScans:      totalScans,
		DetectionsByType: detectionsByType,
		AvgLatencyMS:    avgLatencyMS,
		LastUpdated:     time.Now().UTC().Format(time.RFC3339),
	})
}

// ---------- Configuration handler ----------

type ConfigResponse struct {
	OrgGuardEnabled   bool    `json:"orgguard_enabled"`
	AuditEnabled      bool    `json:"audit_enabled"`
	RateLimitPerSec   float64 `json:"rate_limit_per_sec,omitempty"`
	RateLimitBurst    int     `json:"rate_limit_burst,omitempty"`
	AuthRequired      bool    `json:"auth_required"`
	ApprovalsEnabled  bool    `json:"approvals_enabled"`
	RedactEnabled     bool    `json:"redact_enabled"`
	RequireApprovals  bool    `json:"require_approvals"`
	Version           string  `json:"version"`
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	cfg := ConfigResponse{
		OrgGuardEnabled:   true,
		AuditEnabled:      s.auditSvc != nil,
		RateLimitPerSec:   s.rateLimiterRate,
		RateLimitBurst:    s.rateLimiterBurst,
		AuthRequired:      s.bearerToken != "",
		ApprovalsEnabled:  s.approvalSvc != nil,
		RedactEnabled:     true,
		RequireApprovals:  true,
		Version:           "0.0.0-dev",
	}

	writeJSON(w, http.StatusOK, cfg)
}

// ---------- Permission Check ----------

type checkPermissionRequest struct {
	EmployeeID   string `json:"employee_id"`
	PermissionID string `json:"permission_id"`
}

type checkPermissionResponse struct {
	HasPermission bool   `json:"has_permission"`
	PermissionID  string `json:"permission_id"`
	EmployeeID    string `json:"employee_id"`
}

func (s *Server) handleCheckPermission(w http.ResponseWriter, r *http.Request) {
	var req checkPermissionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sub, ok := s.requireUser(w, r, req.EmployeeID)
	if !ok {
		return
	}
	req.EmployeeID = sub.EmployeeID
	if req.PermissionID == "" {
		writeError(w, http.StatusBadRequest, "permission_id is required")
		return
	}

	ctx := r.Context()
	hasPermission, err := s.authzEngine.HasPermission(ctx, req.EmployeeID, req.PermissionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "permission check failed")
		return
	}

	writeJSON(w, http.StatusOK, checkPermissionResponse{
		HasPermission: hasPermission,
		PermissionID:  req.PermissionID,
		EmployeeID:    req.EmployeeID,
	})
}

// ---------- Receipt/Evidence handlers ----------

type Receipt struct {
	ID          string   `json:"id"`
	Action      string   `json:"action"`
	EmployeeID  string   `json:"employee_id,omitempty"`
	ResourceID  string   `json:"resource_id,omitempty"`
	Operation   string   `json:"operation,omitempty"`
	Decision    string   `json:"decision"`
	SignedAt    string   `json:"signed_at"`
	Signature   string   `json:"signature,omitempty"`
	PolicyHash  string   `json:"policy_hash,omitempty"`
	EvidenceRef string   `json:"evidence_ref,omitempty"`
}

type listReceiptsResponse struct {
	Receipts []*Receipt `json:"receipts"`
	Total    int        `json:"total"`
}

func (s *Server) handleListReceipts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sub, ok := s.requireUser(w, r, r.URL.Query().Get("employee_id"))
	if !ok {
		return
	}
	scope := sub.EmployeeID
	if sub.IsAdmin && s.hasExplicitPermission(ctx, sub.EmployeeID, "audit:read") {
		scope = r.URL.Query().Get("employee_id")
	}
	entries, err := s.auditSvc.ListEntries(ctx, audit.EntryFilter{EmployeeID: scope, Limit: 10000})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read receipts")
		return
	}

	receipts := make([]*Receipt, 0, len(entries))
	for _, e := range entries {
		receipts = append(receipts, &Receipt{
			ID:          e.ID,
			Action:      e.Operation,
			EmployeeID:  e.EmployeeID,
			ResourceID:  e.ResourceID,
			Operation:   e.Operation,
			Decision:    e.Decision,
			SignedAt:    e.Timestamp.Format(time.RFC3339),
			Signature:   "",
			PolicyHash:  s.orgGuardEnginePolicyHash(),
			EvidenceRef: "",
		})
	}

	limit := 100
	offset := 0
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := fmt.Sscanf(l, "%d", &limit); err != nil || n != 1 {
			limit = 100
		}
	}
	if o := r.URL.Query().Get("offset"); o != "" {
		if n, err := fmt.Sscanf(o, "%d", &offset); err != nil || n != 1 {
			offset = 0
		}
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(receipts) {
		offset = len(receipts)
	}
	end := offset + limit
	if end > len(receipts) {
		end = len(receipts)
	}
	result := receipts[offset:end]

	writeJSON(w, http.StatusOK, listReceiptsResponse{Receipts: result, Total: len(receipts)})
}

func (s *Server) orgGuardEnginePolicyHash() string {
	return "orgguard-v1"
}

// authenticate validates the bearer token from the Authorization header
// or the "token" query parameter (for SSE/EventSource connections which
// cannot set custom headers).
const dashboardSessionCookie = "orgguard_dashboard_session"

func (s *Server) dashboardSessionValid(r *http.Request) bool {
	if s.dashboardSessionID == "" || s.dashboardEmployeeID == "" {
		return false
	}
	c, err := r.Cookie(dashboardSessionCookie)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.dashboardSessionID)) == 1
}

func (s *Server) handleDashboardBootstrap(w http.ResponseWriter, r *http.Request) {
	if s.dashboardSessionID == "" || s.dashboardEmployeeID == "" {
		writeError(w, http.StatusServiceUnavailable, "dashboard session not configured")
		return
	}
	origin := r.Header.Get("Origin")
	switch origin {
	case "http://127.0.0.1:3000", "http://localhost:3000", "http://127.0.0.1:3001", "http://localhost:3001", "":
	default:
		writeError(w, http.StatusForbidden, "unsupported dashboard origin")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: dashboardSessionCookie, Value: s.dashboardSessionID,
		Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: false,
	})
	writeJSON(w, http.StatusOK, map[string]any{"dashboard": true})
}

func (s *Server) authenticate(r *http.Request) error {
	if s.dashboardSessionValid(r) {
		return nil
	}
	auth := r.Header.Get("Authorization")
	if auth == "" {
		// Fall back to query parameter for SSE connections
		token := r.URL.Query().Get("token")
		if token != "" {
			if token == s.bearerToken || s.isServiceToken(token) {
				return nil
			}
			if _, ok := s.employeeTokens[token]; ok {
				return nil
			}
			return errors.New("invalid bearer token")
		}
		return errors.New("missing authorization header")
	}

	parts := strings.SplitN(auth, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return errors.New("invalid authorization header format")
	}

	if parts[1] == s.bearerToken || s.isServiceToken(parts[1]) {
		return nil
	}
	if _, ok := s.employeeTokens[parts[1]]; ok {
		return nil
	}
	return errors.New("invalid bearer token")
}

func (s *Server) isServiceToken(token string) bool {
	if token == "" || len(s.serviceTokens) == 0 {
		return false
	}
	_, ok := s.serviceTokens[token]
	return ok
}

// writeJSON sends a JSON response.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError sends a JSON error response without leaking internal details.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// requirePermission wraps a handler with an OrgGuard permission check.
// It extracts the employee_id from the request body (POST/PUT/PATCH) or
// query parameter (GET) and verifies the employee has the required permission
// via the authz engine. Returns 403 if the employee lacks the permission.
// For approve/reject endpoints, the "approver_id" field is also accepted
// as the employee identifier.
func (s *Server) requirePermission(requiredPermission string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Read and save the request body for downstream handlers
		bodyBytes, err := io.ReadAll(r.Body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		// Extract employee_id from request body or query parameter
		employeeID := ""

		if r.Method == http.MethodGet {
			employeeID = r.URL.Query().Get("employee_id")
		} else if len(bodyBytes) > 0 {
			var body struct {
				EmployeeID  string `json:"employee_id"`
				ApproverID  string `json:"approver_id"`
				RevokedBy   string `json:"revoked_by"`
				RequestedBy string `json:"requested_by"`
			}
			if err := json.Unmarshal(bodyBytes, &body); err != nil {
				employeeID = r.URL.Query().Get("employee_id")
			} else {
				employeeID = body.EmployeeID
				if employeeID == "" {
					employeeID = body.ApproverID
				}
				if employeeID == "" {
					employeeID = body.RevokedBy
				}
				if employeeID == "" {
					employeeID = body.RequestedBy
				}
			}
		}

		sub, ok := s.requireUser(w, r, employeeID)
		if !ok {
			return
		}
		employeeID = sub.EmployeeID
		ctx := r.Context()
		hasPermission, err := s.authzEngine.HasPermission(ctx, employeeID, requiredPermission)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "permission check failed")
			return
		}
		if !hasPermission {
			writeError(w, http.StatusForbidden, "employee "+employeeID+" lacks "+requiredPermission)
			return
		}

		// Restore the request body for downstream handlers
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		r.ContentLength = int64(len(bodyBytes))

		next(w, r)
	}
}

// requireAuth wraps a handler with bearer token authentication.
// AuthenticateRequest validates bearer authentication for custom handlers.
func (s *Server) AuthenticateRequest(r *http.Request) error {
	return s.authenticate(r)
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := s.authenticate(r); err != nil {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r)
	}
}

// ---------- Employee handlers ----------

type listEmployeesResponse struct {
	Employees []*identity.Employee `json:"employees"`
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	employeeID := s.boundEmployee(r)
	resp := map[string]any{
		"authenticated": true,
		"bound":         employeeID != "",
		"employee_id":   employeeID,
	}
	if employeeID != "" && s.identitySvc != nil {
		if emp, err := s.identitySvc.GetEmployee(r.Context(), employeeID); err == nil {
			resp["employee_name"] = emp.Name
			resp["department_id"] = emp.DepartmentID
			resp["designation"] = s.resolveDesignation(r.Context(), employeeID)
			has, err := s.authzEngine.HasPermission(r.Context(), employeeID, "approval:manage")
			resp["can_approve"] = err == nil && has
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) resolveDesignation(ctx context.Context, employeeID string) string {
	if s.rbacSvc == nil || employeeID == "" {
		return ""
	}
	assignments, err := s.rbacSvc.GetRoleAssignments(ctx, employeeID)
	if err != nil {
		return ""
	}
	for _, a := range assignments {
		if !a.IsEffective() {
			continue
		}
		role, err := s.rbacSvc.GetRole(ctx, a.RoleID)
		if err == nil && role.Name != "" {
			return role.Name
		}
	}
	return ""
}

func (s *Server) handleListEmployees(w http.ResponseWriter, r *http.Request) {
	sub, ok := s.requireUser(w, r, r.URL.Query().Get("employee_id"))
	if !ok {
		return
	}
	ctx := r.Context()
	employees, err := s.identitySvc.ListEmployees(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list employees")
		return
	}
	filtered := make([]*identity.Employee, 0, len(employees))
	for _, emp := range employees {
		if !sub.IsAdmin && emp.ID != sub.EmployeeID {
			continue
		}
		emp.Designation = s.resolveDesignation(ctx, emp.ID)
		filtered = append(filtered, emp)
	}
	views := make([]map[string]any, 0, len(filtered))
	for _, emp := range filtered {
		views = append(views, adminIdentityView(emp))
	}
	writeJSON(w, http.StatusOK, map[string]any{"employees": views})
}

type getEmployeeResponse struct {
	Employee *identity.Employee `json:"employee"`
}

func adminIdentityView(e *identity.Employee) map[string]any {
	return map[string]any{
		"id": e.ID, "name": e.Name, "email": e.Email,
		"department_id": e.DepartmentID, "designation": e.Designation,
		"status": e.Status, "created_at": e.CreatedAt, "updated_at": e.UpdatedAt,
	}
}

func (s *Server) handleGetEmployee(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "employee ID is required")
		return
	}

	sub, ok := s.requireUser(w, r, id)
	if !ok {
		return
	}
	ctx := r.Context()
	emp, err := s.identitySvc.GetEmployee(ctx, sub.EmployeeID)
	if err != nil {
		if identity.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "employee not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to get employee")
		return
	}
	emp.Designation = s.resolveDesignation(ctx, emp.ID)
	if emp.ID == sub.EmployeeID {
		writeJSON(w, http.StatusOK, getEmployeeResponse{Employee: emp})
		return
	}
	writeJSON(w, http.StatusOK, adminIdentityView(emp))
}

type createEmployeeRequest struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Email         string `json:"email,omitempty"`
	DepartmentID  string `json:"department_id,omitempty"`
	Status        string `json:"status,omitempty"`
}

type createEmployeeResponse struct {
	Employee *identity.Employee `json:"employee"`
}

func (s *Server) handleCreateEmployee(w http.ResponseWriter, r *http.Request) {
	var req createEmployeeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	emp := &identity.Employee{
		ID:           req.ID,
		Name:         req.Name,
		Email:        req.Email,
		DepartmentID: req.DepartmentID,
		Status:       identity.Status(req.Status),
	}

	ctx := r.Context()
	if err := s.identitySvc.CreateEmployee(ctx, emp); err != nil {
		if identity.IsDuplicate(err) {
			writeError(w, http.StatusConflict, "employee already exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, createEmployeeResponse{Employee: emp})
}

type updateEmployeeRequest struct {
	Name         string `json:"name,omitempty"`
	Email        string `json:"email,omitempty"`
	DepartmentID string `json:"department_id,omitempty"`
	Status       string `json:"status,omitempty"`
}

func (s *Server) handleUpdateEmployee(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "employee ID is required")
		return
	}

	var req updateEmployeeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	updates := identity.Employee{
		Name:         req.Name,
		Email:        req.Email,
		DepartmentID: req.DepartmentID,
		Status:       identity.Status(req.Status),
	}

	ctx := r.Context()
	if err := s.identitySvc.UpdateEmployee(ctx, id, updates); err != nil {
		if identity.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "employee not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	emp, err := s.identitySvc.GetEmployee(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to get updated employee")
		return
	}
	writeJSON(w, http.StatusOK, getEmployeeResponse{Employee: emp})
}

// ---------- Department handlers ----------

type listDepartmentsResponse struct {
	Departments []*department.Department `json:"departments"`
}

func (s *Server) handleListDepartments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	depts, err := s.departmentSvc.ListDepartments(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list departments")
		return
	}
	writeJSON(w, http.StatusOK, listDepartmentsResponse{Departments: depts})
}

type getDepartmentResponse struct {
	Department *department.Department `json:"department"`
}

func (s *Server) handleGetDepartment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "department ID is required")
		return
	}

	ctx := r.Context()
	dept, err := s.departmentSvc.GetDepartment(ctx, id)
	if err != nil {
		if department.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "department not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to get department")
		return
	}
	writeJSON(w, http.StatusOK, getDepartmentResponse{Department: dept})
}

type createDepartmentRequest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	ParentID    string `json:"parent_id,omitempty"`
}

type createDepartmentResponse struct {
	Department *department.Department `json:"department"`
}

func (s *Server) handleCreateDepartment(w http.ResponseWriter, r *http.Request) {
	var req createDepartmentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	dept := &department.Department{
		ID:          req.ID,
		Name:        req.Name,
		Description: req.Description,
		ParentID:    req.ParentID,
	}

	ctx := r.Context()
	if err := s.departmentSvc.CreateDepartment(ctx, dept); err != nil {
		if department.IsDuplicate(err) {
			writeError(w, http.StatusConflict, "department already exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, createDepartmentResponse{Department: dept})
}

type updateDepartmentRequest struct {
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	ParentID    string `json:"parent_id,omitempty"`
}

func (s *Server) handleUpdateDepartment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "department ID is required")
		return
	}

	var req updateDepartmentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	updates := department.Department{
		Name:        req.Name,
		Description: req.Description,
		ParentID:    req.ParentID,
	}

	ctx := r.Context()
	if err := s.departmentSvc.UpdateDepartment(ctx, id, updates); err != nil {
		if department.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "department not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	dept, err := s.departmentSvc.GetDepartment(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to get updated department")
		return
	}
	writeJSON(w, http.StatusOK, getDepartmentResponse{Department: dept})
}

// ---------- Role handlers ----------

type listRolesResponse struct {
	Roles []*rbac.Role `json:"roles"`
}

func (s *Server) handleListRoles(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	roles, err := s.rbacSvc.ListRoles(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list roles")
		return
	}
	writeJSON(w, http.StatusOK, listRolesResponse{Roles: roles})
}

type getRoleResponse struct {
	Role *rbac.Role `json:"role"`
}

func (s *Server) handleGetRole(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "role ID is required")
		return
	}

	ctx := r.Context()
	role, err := s.rbacSvc.GetRole(ctx, id)
	if err != nil {
		if rbac.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "role not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to get role")
		return
	}
	writeJSON(w, http.StatusOK, getRoleResponse{Role: role})
}

type createRoleRequest struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Description   string   `json:"description,omitempty"`
	DepartmentID  string   `json:"department_id,omitempty"`
	Permissions   []string `json:"permissions"`
}

type createRoleResponse struct {
	Role *rbac.Role `json:"role"`
}

func (s *Server) handleCreateRole(w http.ResponseWriter, r *http.Request) {
	var req createRoleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	role := &rbac.Role{
		ID:           req.ID,
		Name:         req.Name,
		Description:  req.Description,
		DepartmentID: req.DepartmentID,
		Permissions:  req.Permissions,
	}

	ctx := r.Context()
	if err := s.rbacSvc.CreateRole(ctx, role); err != nil {
		if rbac.IsDuplicate(err) {
			writeError(w, http.StatusConflict, "role already exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, createRoleResponse{Role: role})
}

type updateRoleRequest struct {
	Name         string   `json:"name,omitempty"`
	Description  string   `json:"description,omitempty"`
	DepartmentID string   `json:"department_id,omitempty"`
	Permissions  []string `json:"permissions,omitempty"`
}

func (s *Server) handleUpdateRole(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "role ID is required")
		return
	}

	var req updateRoleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	updates := rbac.Role{
		Name:         req.Name,
		Description:  req.Description,
		DepartmentID: req.DepartmentID,
		Permissions:  req.Permissions,
	}

	ctx := r.Context()
	if err := s.rbacSvc.UpdateRole(ctx, id, updates); err != nil {
		if rbac.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "role not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	role, err := s.rbacSvc.GetRole(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to get updated role")
		return
	}
	writeJSON(w, http.StatusOK, getRoleResponse{Role: role})
}

type assignRoleRequest struct {
	EmployeeID    string    `json:"employee_id"`
	RoleID        string    `json:"role_id"`
	DepartmentID  string    `json:"department_id,omitempty"`
	EffectiveFrom time.Time `json:"effective_from,omitempty"`
	ExpiresAt     time.Time `json:"expires_at,omitempty"`
}

type assignRoleResponse struct {
	Assignment *rbac.RoleAssignment `json:"assignment"`
}

func (s *Server) handleAssignRole(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "role ID is required")
		return
	}

	var req assignRoleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req.RoleID = id

	ctx := r.Context()
	if err := s.rbacSvc.AssignRole(ctx, &rbac.RoleAssignment{
		ID:            fmt.Sprintf("assign-%s-%s", req.EmployeeID, req.RoleID),
		EmployeeID:    req.EmployeeID,
		RoleID:        req.RoleID,
		DepartmentID:  req.DepartmentID,
		EffectiveFrom: req.EffectiveFrom,
		ExpiresAt:     req.ExpiresAt,
	}); err != nil {
		if rbac.IsDuplicate(err) {
			writeError(w, http.StatusConflict, "role assignment already exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	assignments, err := s.rbacSvc.GetRoleAssignments(ctx, req.EmployeeID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to get role assignments")
		return
	}

	// Return the most recently created assignment
	var latest *rbac.RoleAssignment
	for _, a := range assignments {
		if a.ID == fmt.Sprintf("assign-%s-%s", req.EmployeeID, req.RoleID) {
			latest = a
			break
		}
	}
	writeJSON(w, http.StatusCreated, assignRoleResponse{Assignment: latest})
}

type removeRoleAssignmentResponse struct {
	Message string `json:"message"`
}

func (s *Server) handleRemoveRoleAssignment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "assignment ID is required")
		return
	}

	ctx := r.Context()
	if err := s.rbacSvc.RemoveRoleAssignment(ctx, id); err != nil {
		if rbac.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "role assignment not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to remove role assignment")
		return
	}
	writeJSON(w, http.StatusOK, removeRoleAssignmentResponse{Message: "role assignment removed"})
}

// ---------- Resource handlers ----------

type listResourcesResponse struct {
	Resources []*resource.Resource `json:"resources"`
}

func (s *Server) handleListResources(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	resources, err := s.resourceSvc.ListResources(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list resources")
		return
	}
	writeJSON(w, http.StatusOK, listResourcesResponse{Resources: resources})
}

type getResourceResponse struct {
	Resource *resource.Resource `json:"resource"`
}

func (s *Server) handleGetResource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "resource ID is required")
		return
	}

	ctx := r.Context()
	res, err := s.resourceSvc.GetResource(ctx, id)
	if err != nil {
		if resource.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "resource not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to get resource")
		return
	}
	writeJSON(w, http.StatusOK, getResourceResponse{Resource: res})
}

type createResourceRequest struct {
	ID             string             `json:"id"`
	Name           string             `json:"name"`
	Description    string             `json:"description,omitempty"`
	Type           string             `json:"type"`
	OwnerDeptID    string             `json:"owner_department_id"`
	Sensitivity    resource.Sensitivity `json:"sensitivity"`
}

type createResourceResponse struct {
	Resource *resource.Resource `json:"resource"`
}

func (s *Server) handleCreateResource(w http.ResponseWriter, r *http.Request) {
	var req createResourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	res := &resource.Resource{
		ID:           req.ID,
		Name:         req.Name,
		Description:  req.Description,
		Type:         req.Type,
		OwnerDeptID:  req.OwnerDeptID,
		Sensitivity:  req.Sensitivity,
	}

	ctx := r.Context()
	if err := s.resourceSvc.CreateResource(ctx, res); err != nil {
		if resource.IsDuplicate(err) {
			writeError(w, http.StatusConflict, "resource already exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, createResourceResponse{Resource: res})
}

type updateResourceRequest struct {
	Name         string             `json:"name,omitempty"`
	Description  string             `json:"description,omitempty"`
	Type         string             `json:"type,omitempty"`
	OwnerDeptID  string             `json:"owner_department_id,omitempty"`
	Sensitivity  resource.Sensitivity `json:"sensitivity,omitempty"`
}

func (s *Server) handleUpdateResource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "resource ID is required")
		return
	}

	var req updateResourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	updates := resource.Resource{
		Name:        req.Name,
		Description: req.Description,
		Type:        req.Type,
		OwnerDeptID: req.OwnerDeptID,
		Sensitivity: req.Sensitivity,
	}

	ctx := r.Context()
	if err := s.resourceSvc.UpdateResource(ctx, id, updates); err != nil {
		if resource.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "resource not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	res, err := s.resourceSvc.GetResource(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to get updated resource")
		return
	}
	writeJSON(w, http.StatusOK, getResourceResponse{Resource: res})
}

// ---------- Authorization handler ----------

type authorizeRequest struct {
	EmployeeID   string   `json:"employee_id"`
	ResourceID   string   `json:"resource_id"`
	Operation    string   `json:"operation"`
	DepartmentID string   `json:"department_id,omitempty"`
	ApprovalID   string   `json:"approval_id,omitempty"`
}

type authorizeResponse struct {
	Decision *authz.AuthorizationDecision `json:"decision"`
}

func (s *Server) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	var req authorizeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// Service-scoped resume: identity is derived strictly from an approved
	// APR-XXXX matching the exact resource and operation, never from the body.
	serviceResume := s.isServiceScope(r, "service:resume_decision") && req.ApprovalID != ""
	var sub *identitySubject
	if serviceResume {
		a, err := s.approvalSvc.GetRequest(r.Context(), req.ApprovalID)
		if err != nil || a == nil || a.Status != approval.StatusApproved ||
			a.ResourceID != req.ResourceID || a.Operation != req.Operation {
			writeError(w, http.StatusForbidden, "approval does not match the requested operation")
			return
		}
		active, err := s.approvalSvc.IsApprovalActive(r.Context(), a.EmployeeID, a.ResourceID, a.Operation)
		if err != nil || !active {
			writeError(w, http.StatusForbidden, "approval is not active")
			return
		}
		req.EmployeeID = a.EmployeeID
	} else {
		var ok bool
		sub, ok = s.requireUser(w, r, req.EmployeeID)
		if !ok {
			return
		}
		req.EmployeeID = sub.EmployeeID
	}
	if req.ResourceID == "" {
		writeError(w, http.StatusBadRequest, "resource_id is required")
		return
	}
	if req.Operation == "" {
		writeError(w, http.StatusBadRequest, "operation is required")
		return
	}

	op := authz.Operation(req.Operation)
	if !op.IsValid() {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid operation: %q", req.Operation))
		return
	}

	ctx := r.Context()
	authzReq := authz.AuthorizationRequest{
		EmployeeID:   req.EmployeeID,
		ResourceID:   req.ResourceID,
		Operation:    op,
		DepartmentID: req.DepartmentID,
		Timestamp:    time.Now(),
	}

	decision, err := s.authzEngine.Authorize(ctx, authzReq)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "authorization evaluation failed")
		return
	}
	writeJSON(w, http.StatusOK, authorizeResponse{Decision: decision})
}

// ---------- Audit handlers ----------

type listAuditResponse struct {
	Entries []*audit.Entry `json:"entries"`
	Total   int            `json:"total"`
}

func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) {
	if s.auditSvc == nil {
		writeError(w, http.StatusInternalServerError, "audit service not configured")
		return
	}

	ctx := r.Context()

	requestedEmp := r.URL.Query().Get("employee_id")
	sub, ok := s.requireUser(w, r, requestedEmp)
	if !ok {
		return
	}
	auditScope := sub.EmployeeID
	if sub.IsAdmin && s.hasExplicitPermission(r.Context(), sub.EmployeeID, "audit:read") {
		auditScope = requestedEmp
	}
	filter := audit.EntryFilter{
		EmployeeID:   auditScope,
		DepartmentID: r.URL.Query().Get("department_id"),
		ResourceID:   r.URL.Query().Get("resource_id"),
		Decision:     r.URL.Query().Get("decision"),
	}

	if v := r.URL.Query().Get("limit"); v != "" {
		fmt.Sscanf(v, "%d", &filter.Limit)
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		fmt.Sscanf(v, "%d", &filter.Offset)
	}

	entries, err := s.auditSvc.ListEntries(ctx, filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list audit entries")
		return
	}

	writeJSON(w, http.StatusOK, listAuditResponse{
		Entries: entries,
		Total:   len(entries),
	})
}

// ---------- Approval handlers ----------

type createApprovalRequest struct {
	EmployeeID   string    `json:"employee_id"`
	ResourceID   string    `json:"resource_id"`
	Operation    string    `json:"operation"`
	DepartmentID string    `json:"department_id,omitempty"`
	Reason       string    `json:"reason"`
	RequestedBy  string    `json:"requested_by"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	EffectiveFrom time.Time `json:"effective_from,omitempty"`
}

type createApprovalResponse struct {
	Approval *approval.Approval `json:"approval"`
}

func (s *Server) handleCreateApproval(w http.ResponseWriter, r *http.Request) {
	var req createApprovalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	sub, ok := s.requireUser(w, r, req.EmployeeID)
	if !ok {
		return
	}
	req.EmployeeID = sub.EmployeeID
	req.RequestedBy = sub.EmployeeID
	if req.ResourceID == "" {
		writeError(w, http.StatusBadRequest, "resource_id is required")
		return
	}
	if req.Operation == "" {
		writeError(w, http.StatusBadRequest, "operation is required")
		return
	}
	if req.Reason == "" {
		writeError(w, http.StatusBadRequest, "reason is required")
		return
	}

	op := authz.Operation(req.Operation)
	if !op.IsValid() {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid operation: %q", req.Operation))
		return
	}

	a := &approval.Approval{
		EmployeeID:    req.EmployeeID,
		ResourceID:    req.ResourceID,
		Operation:     req.Operation,
		DepartmentID:  req.DepartmentID,
		Reason:        req.Reason,
		RequestedBy:   req.RequestedBy,
		EffectiveFrom: req.EffectiveFrom,
		ExpiresAt:     req.ExpiresAt,
	}

	ctx := r.Context()
	if err := s.approvalSvc.CreateRequest(ctx, a); err != nil {
		if approval.IsDuplicate(err) {
			writeError(w, http.StatusConflict, "approval request already exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, createApprovalResponse{Approval: a})
}

type listApprovalsResponse struct {
	Approvals []*approval.Approval `json:"approvals"`
	Total     int                  `json:"total"`
}

func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	requestedEmp := r.URL.Query().Get("employee_id")
	status := approval.Status(r.URL.Query().Get("status"))

	serviceRead := s.isServiceScope(r, "service:approvals_read")
	var sub *identitySubject
	if !serviceRead {
		var ok bool
		sub, ok = s.requireUser(w, r, requestedEmp)
		if !ok {
			return
		}
	}
	filterEmp := requestedEmp
	if !serviceRead && !s.hasExplicitPermission(ctx, sub.EmployeeID, "approval:manage") {
		filterEmp = sub.EmployeeID
	}

	approvals, err := s.approvalSvc.ListRequests(ctx, filterEmp, status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list approvals")
		return
	}
	if !serviceRead && !s.hasExplicitPermission(ctx, sub.EmployeeID, "approval:manage") {
		scoped := make([]*approval.Approval, 0, len(approvals))
		for _, a := range approvals {
			if a.EmployeeID == sub.EmployeeID || a.RequestedBy == sub.EmployeeID {
				scoped = append(scoped, a)
			}
		}
		approvals = scoped
	}
	writeJSON(w, http.StatusOK, listApprovalsResponse{
		Approvals: approvals,
		Total:     len(approvals),
	})
}

type getApprovalResponse struct {
	Approval *approval.Approval `json:"approval"`
}

func (s *Server) handleGetApproval(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "approval ID is required")
		return
	}

	ctx := r.Context()
	serviceRead := s.isServiceScope(r, "service:approvals_read")
	var sub *identitySubject
	if !serviceRead {
		var ok bool
		sub, ok = s.requireUser(w, r, "")
		if !ok {
			return
		}
	}
	a, err := s.approvalSvc.GetRequest(ctx, id)
	if err != nil {
		if approval.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "approval not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to get approval")
		return
	}
	if !serviceRead && a.EmployeeID != sub.EmployeeID && a.RequestedBy != sub.EmployeeID &&
		!s.hasExplicitPermission(ctx, sub.EmployeeID, "approval:manage") {
		writeError(w, http.StatusForbidden, "not authorized to view this approval")
		return
	}
	writeJSON(w, http.StatusOK, getApprovalResponse{Approval: a})
}

type approveApprovalRequest struct {
	ApproverID string    `json:"approver_id"`
	ExpiresAt  time.Time `json:"expires_at,omitempty"`
}

type approveApprovalResponse struct {
	Approval       *approval.Approval `json:"approval"`
	ApprovedByName string             `json:"approved_by_name,omitempty"`
}

func (s *Server) actorName(ctx context.Context, employeeID string) string {
	if s.identitySvc == nil || employeeID == "" {
		return employeeID
	}
	if emp, err := s.identitySvc.GetEmployee(ctx, employeeID); err == nil && emp.Name != "" {
		return emp.Name
	}
	return employeeID
}

func (s *Server) recordDecisionAudit(ctx context.Context, a *approval.Approval, decision, actor, actorName, reason, details string) {
	if s.auditSvc == nil {
		return
	}
	_ = s.auditSvc.Log(ctx, audit.Entry{
		ID:             "audit-" + a.ID + "-" + decision,
		EmployeeID:     a.EmployeeID,
		DepartmentID:   a.DepartmentID,
		ResourceID:     a.ResourceID,
		Operation:      a.Operation,
		Decision:       decision,
		Reason:         reason,
		Timestamp:      time.Now(),
		Source:         "approval_api",
		Details:        fmt.Sprintf("%s by %s (%s)", details, actorName, actor),
	})
}

func (s *Server) handleApproveApproval(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "approval ID is required")
		return
	}

	var req approveApprovalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sub, ok := s.requireUser(w, r, req.ApproverID)
	if !ok {
		return
	}
	req.ApproverID = sub.EmployeeID

	ctx := r.Context()
	if err := s.approvalSvc.ApproveRequest(ctx, id, req.ApproverID, req.ExpiresAt); err != nil {
		if approval.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "approval not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	a, err := s.approvalSvc.GetRequest(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to get updated approval")
		return
	}
	name := s.actorName(ctx, req.ApproverID)
	s.recordDecisionAudit(ctx, a, "ALLOW", req.ApproverID, name, "approval granted", "approved")
	writeJSON(w, http.StatusOK, approveApprovalResponse{Approval: a, ApprovedByName: name})
}

type rejectApprovalRequest struct {
	ApproverID string `json:"approver_id"`
	Reason     string `json:"reason,omitempty"`
}

type rejectApprovalResponse struct {
	Approval       *approval.Approval `json:"approval"`
	RejectedByName string             `json:"rejected_by_name,omitempty"`
}

func (s *Server) handleRejectApproval(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "approval ID is required")
		return
	}

	var req rejectApprovalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sub, ok := s.requireUser(w, r, req.ApproverID)
	if !ok {
		return
	}
	req.ApproverID = sub.EmployeeID

	ctx := r.Context()
	if err := s.approvalSvc.RejectRequest(ctx, id, req.ApproverID, req.Reason); err != nil {
		if approval.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "approval not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	a, err := s.approvalSvc.GetRequest(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to get updated approval")
		return
	}
	name := s.actorName(ctx, req.ApproverID)
	s.recordDecisionAudit(ctx, a, "DENY", req.ApproverID, name, req.Reason, "rejected")
	writeJSON(w, http.StatusOK, rejectApprovalResponse{Approval: a, RejectedByName: name})
}

type revokeApprovalRequest struct {
	RevokedBy string `json:"revoked_by"`
}

type revokeApprovalResponse struct {
	Approval *approval.Approval `json:"approval"`
}

func (s *Server) handleRevokeApproval(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "approval ID is required")
		return
	}

	var req revokeApprovalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sub, ok := s.requireUser(w, r, req.RevokedBy)
	if !ok {
		return
	}
	req.RevokedBy = sub.EmployeeID

	ctx := r.Context()
	if err := s.approvalSvc.RevokeRequest(ctx, id, req.RevokedBy); err != nil {
		if approval.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "approval not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	a, err := s.approvalSvc.GetRequest(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to get updated approval")
		return
	}
	writeJSON(w, http.StatusOK, revokeApprovalResponse{Approval: a})
}

// boundEmployee returns the employee ID cryptographically bound to the
// presented bearer token, if per-employee tokens are configured.
type identitySubject struct {
	EmployeeID string
	DeptID     string
	IsAdmin    bool
}

var (
	errUnboundIdentity = errors.New("employee-bound access token is required")
	errIdentityMismatch = errors.New("employee identity does not match authenticated token")
)

func (s *Server) tokenFromRequest(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if auth == "" {
		return r.URL.Query().Get("token")
	}
	parts := strings.SplitN(auth, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

// hasExplicitPermission reports whether the bound employee holds an explicit
// administrative permission, never inferred from department or role name.
func (s *Server) hasExplicitPermission(ctx context.Context, employeeID, permission string) bool {
	if s.authzEngine == nil || employeeID == "" {
		return false
	}
	has, err := s.authzEngine.HasPermission(ctx, employeeID, permission)
	return err == nil && has
}

// resolveUser resolves the single authenticated employee identity from the
// bound token. Any supplied employee_id that differs returns 403; unbound
// credentials are rejected (401). It fails closed on identity lookup errors.
func (s *Server) resolveUser(r *http.Request, requestedID string) (*identitySubject, error) {
	bound := s.boundEmployee(r)
	if bound == "" {
		return nil, errUnboundIdentity
	}
	if requestedID != "" && requestedID != bound {
		return nil, errIdentityMismatch
	}
	if s.identitySvc == nil {
		return nil, errors.New("identity service unavailable")
	}
	ctx := r.Context()
	emp, err := s.identitySvc.GetEmployee(ctx, bound)
	if err != nil || !emp.IsActive() {
		return nil, errors.New("employee not found or inactive")
	}
	admin := s.hasExplicitPermission(ctx, bound, "employee:manage") ||
		s.hasExplicitPermission(ctx, bound, "audit:read") ||
		s.hasExplicitPermission(ctx, bound, "approval:manage") ||
		s.hasExplicitPermission(ctx, bound, "policy:manage")
	return &identitySubject{EmployeeID: bound, DeptID: emp.DepartmentID, IsAdmin: admin}, nil
}

func (s *Server) requireUser(w http.ResponseWriter, r *http.Request, requestedID string) (*identitySubject, bool) {
	sub, err := s.resolveUser(r, requestedID)
	if err != nil {
		writeIdentityError(w, err)
		return nil, false
	}
	return sub, true
}

func writeIdentityError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errUnboundIdentity):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, errIdentityMismatch):
		writeError(w, http.StatusForbidden, err.Error())
	default:
		writeError(w, http.StatusForbidden, err.Error())
	}
}

// isServiceScope reports whether the presented credential is a service token
// explicitly authorized for the given narrow service operation.
func (s *Server) isServiceScope(r *http.Request, scope string) bool {
	if len(s.serviceTokens) == 0 {
		return false
	}
	scopes, ok := s.serviceTokens[s.tokenFromRequest(r)]
	return ok && scopes[scope]
}

func (s *Server) boundEmployee(r *http.Request) string {
	if s.dashboardSessionValid(r) {
		return s.dashboardEmployeeID
	}
	if len(s.employeeTokens) == 0 {
		return ""
	}
	auth := r.Header.Get("Authorization")
	if auth == "" {
		auth = "Bearer " + r.URL.Query().Get("token")
	}
	parts := strings.SplitN(auth, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return s.employeeTokens[parts[1]]
}

// handleCreateApprovalRequest lets any active employee request an approval
// elevation without holding approval:manage. Approvers still require it.
func (s *Server) handleCreateApprovalRequest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EmployeeID   string `json:"employee_id"`
		ResourceID   string `json:"resource_id"`
		Operation    string `json:"operation"`
		DepartmentID string `json:"department_id,omitempty"`
		Reason       string `json:"reason"`
		RequestedBy  string `json:"requested_by,omitempty"`
		TaskID       string `json:"task_id,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sub, ok := s.requireUser(w, r, req.EmployeeID)
	if !ok {
		return
	}
	req.EmployeeID = sub.EmployeeID
	if req.ResourceID == "" || req.Operation == "" || req.Reason == "" {
		writeError(w, http.StatusBadRequest, "employee_id, resource_id, operation and reason are required")
		return
	}
	if !authz.Operation(req.Operation).IsValid() {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid operation: %q", req.Operation))
		return
	}
	ctx := r.Context()
	emp, err := s.identitySvc.GetEmployee(ctx, req.EmployeeID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "employee not found")
		return
	}
	if !emp.IsActive() {
		writeError(w, http.StatusForbidden, "employee is not active")
		return
	}
	requestedBy := sub.EmployeeID
	reason := req.Reason
	if req.TaskID != "" {
		reason = fmt.Sprintf("%s [chat_task_id=%s]", reason, req.TaskID)
	}
	a := &approval.Approval{
		EmployeeID:   req.EmployeeID,
		ResourceID:   req.ResourceID,
		Operation:    req.Operation,
		DepartmentID: emp.DepartmentID,
		Reason:       reason,
		RequestedBy:  requestedBy,
	}
	if err := s.approvalSvc.CreateRequest(ctx, a); err != nil {
		if approval.IsDuplicate(err) {
			writeError(w, http.StatusConflict, "approval request already exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, createApprovalResponse{Approval: a})
}

func (s *Server) handleCreateChatTask(w http.ResponseWriter, r *http.Request) {
	if s.taskSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "chat task service unavailable")
		return
	}
	var t task.Task
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sub, ok := s.requireUser(w, r, t.EmployeeID)
	if !ok {
		return
	}
	t.EmployeeID = sub.EmployeeID
	if err := s.taskSvc.Create(r.Context(), &t); err != nil {
		if task.IsDuplicate(err) {
			writeError(w, http.StatusConflict, "chat task already exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"task": &t})
}

func (s *Server) handleGetChatTask(w http.ResponseWriter, r *http.Request) {
	if s.taskSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "chat task service unavailable")
		return
	}
	id := r.PathValue("id")
	serviceRead := s.isServiceScope(r, "service:chat_tasks_read")
	var sub *identitySubject
	if !serviceRead {
		var ok bool
		sub, ok = s.requireUser(w, r, "")
		if !ok {
			return
		}
	}
	t, err := s.taskSvc.Get(r.Context(), id)
	if err != nil {
		if task.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "chat task not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to get chat task")
		return
	}
	if !serviceRead && t.EmployeeID != sub.EmployeeID && !sub.IsAdmin {
		writeError(w, http.StatusForbidden, "not authorized to view this chat task")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": t})
}

func (s *Server) handleListChatTasks(w http.ResponseWriter, r *http.Request) {
	if s.taskSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "chat task service unavailable")
		return
	}
	requestedEmp := r.URL.Query().Get("employee_id")
	employeeID := requestedEmp
	serviceRead := s.isServiceScope(r, "service:chat_tasks_read")
	if !serviceRead {
		sub, ok := s.requireUser(w, r, requestedEmp)
		if !ok {
			return
		}
		employeeID = sub.EmployeeID
		if !sub.IsAdmin && requestedEmp != "" && requestedEmp != sub.EmployeeID {
			writeError(w, http.StatusForbidden, "not authorized to list these chat tasks")
			return
		}
	}
	tasks, err := s.taskSvc.List(r.Context(), employeeID, task.Status(r.URL.Query().Get("status")))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list chat tasks")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks, "total": len(tasks)})
}

func (s *Server) handleUpdateChatTask(w http.ResponseWriter, r *http.Request) {
	if s.taskSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "chat task service unavailable")
		return
	}
	var req struct {
		ApprovalID string      `json:"approval_id,omitempty"`
		Status     task.Status `json:"status,omitempty"`
		ResultJSON string      `json:"result_json,omitempty"`
		Error      string      `json:"error,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	id := r.PathValue("id")
	ctx := r.Context()
	serviceWrite := s.isServiceScope(r, "service:chat_tasks_write")
	if !serviceWrite {
		sub, ok := s.requireUser(w, r, "")
		if !ok {
			return
		}
		existing, err := s.taskSvc.Get(ctx, id)
		if err != nil || (existing.EmployeeID != sub.EmployeeID && !sub.IsAdmin) {
			writeError(w, http.StatusForbidden, "not authorized to update this chat task")
			return
		}
	}
	var t *task.Task
	var err error
	switch {
	case req.ApprovalID != "":
		t, err = s.taskSvc.BindApproval(ctx, id, req.ApprovalID)
	case req.Status != "":
		t, err = s.taskSvc.Transition(ctx, id, req.Status, req.ResultJSON, req.Error)
	default:
		writeError(w, http.StatusBadRequest, "approval_id or status is required")
		return
	}
	if err != nil {
		if task.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "chat task not found")
			return
		}
		if task.IsConflict(err) || task.IsDuplicate(err) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": t})
}

func (s *Server) handleAppendAudit(w http.ResponseWriter, r *http.Request) {
	if s.auditSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "audit service unavailable")
		return
	}
	var req struct {
		EmployeeID   string `json:"employee_id"`
		DepartmentID string `json:"department_id,omitempty"`
		ResourceID   string `json:"resource_id"`
		Operation    string `json:"operation"`
		Decision     string `json:"decision"`
		Reason       string `json:"reason"`
		Source       string `json:"source,omitempty"`
		Details      string `json:"details,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !s.isServiceScope(r, "service:audit_append") {
		sub, ok := s.requireUser(w, r, req.EmployeeID)
		if !ok {
			return
		}
		req.EmployeeID = sub.EmployeeID
	}
	if req.EmployeeID == "" || req.ResourceID == "" || req.Decision == "" {
		writeError(w, http.StatusBadRequest, "employee_id, resource_id and decision are required")
		return
	}
	entry := audit.Entry{
		ID:           fmt.Sprintf("exec-%d", time.Now().UnixNano()),
		EmployeeID:   req.EmployeeID,
		DepartmentID: req.DepartmentID,
		ResourceID:   req.ResourceID,
		Operation:    req.Operation,
		Decision:     req.Decision,
		Reason:       req.Reason,
		Timestamp:    time.Now(),
		Source:       req.Source,
		Details:      req.Details,
	}
	if entry.Source == "" {
		entry.Source = "agent_execution"
	}
	if err := s.auditSvc.Log(r.Context(), entry); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to record audit entry")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"entry": entry})
}

func (s *Server) handleDataSchema(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"datasets": []string{"hr_employees", "fin_payroll", "fin_department_expenses", "qa_test_cases", "qa_bugs"},
		"aggregations": []string{"", "count", "avg_salary", "max_salary", "min_salary",
			"dept_salary_expenditure", "dept_employee_count", "payroll_summary", "highest_paid", "lowest_paid"},
		"filters": []string{"department", "joining_year", "status", "employee_id", "month",
			"min_salary", "max_salary", "location", "module", "severity", "priority"},
	})
}

func (s *Server) handleDataQuery(w http.ResponseWriter, r *http.Request) {
	if s.dataSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "business data service unavailable")
		return
	}
	var q data.QueryRequest
	if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sub, ok := s.requireUser(w, r, q.EmployeeID)
	if !ok {
		return
	}
	q.EmployeeID = sub.EmployeeID
	result, err := s.dataSvc.Query(r.Context(), &q)
	if err != nil {
		if errors.Is(err, data.ErrUnauthorized) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}
