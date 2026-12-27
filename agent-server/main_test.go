// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

// fakeOrgGuard is a stateful in-process OrgGuard API double for agent-server
// tests. Real ABAC, approval, task and business-data behavior is covered by
// the internal/orgguard package test suites.
type fakeOrgGuard struct {
	mu        sync.Mutex
	employees map[string]Employee
	resources []ResourceInfo
	perms     map[string]map[string]bool
	tasks     map[string]*ChatTask
	approvals map[string]*Approval
	counter   int
	approved  map[string]bool
	audit     []map[string]string
	taskByApr map[string]string
	tokens    map[string]string
}

func newFakeOrgGuard() *fakeOrgGuard {
	return &fakeOrgGuard{
		employees: map[string]Employee{
			"emp-hr-1":   {ID: "emp-hr-1", Name: "HR Manager", DepartmentID: "dept-hr", Status: "active"},
			"emp-hr-2":   {ID: "emp-hr-2", Name: "HR Analyst", DepartmentID: "dept-hr", Status: "active"},
			"emp-fin-1":  {ID: "emp-fin-1", Name: "Finance Manager", DepartmentID: "dept-finance", Status: "active"},
			"emp-dev-1":  {ID: "emp-dev-1", Name: "Lead Developer", DepartmentID: "dept-dev", Status: "active"},
			"emp-dev-2":  {ID: "emp-dev-2", Name: "Junior Developer", DepartmentID: "dept-dev", Status: "active"},
			"emp-test-1": {ID: "emp-test-1", Name: "QA Lead", DepartmentID: "dept-testing", Status: "active"},
			"emp-test-2": {ID: "emp-test-2", Name: "QA Tester", DepartmentID: "dept-testing", Status: "active"},
		},
		resources: testCatalog(),
		perms: map[string]map[string]bool{
			"emp-hr-1":   {"approval:manage": true, "resource:read": true, "resource:write": true},
			"emp-hr-2":   {"resource:read": true},
			"emp-fin-1":  {"approval:manage": true, "resource:read": true, "resource:write": true},
			"emp-dev-1":  {"resource:read": true, "resource:write": true},
			"emp-dev-2":  {"resource:read": true, "resource:write": true},
			"emp-test-1": {"resource:read": true, "resource:write": true},
			"emp-test-2": {"resource:read": true},
		},
		tasks:     make(map[string]*ChatTask),
		approvals: make(map[string]*Approval),
		approved:  make(map[string]bool),
		taskByApr: make(map[string]string),
		tokens: map[string]string{
			"token-emp-dev-1": "emp-dev-1", "token-emp-dev-2": "emp-dev-2",
			"token-emp-hr-1": "emp-hr-1", "token-emp-hr-2": "emp-hr-2",
			"token-emp-fin-1": "emp-fin-1", "token-emp-fin-2": "emp-fin-2",
			"token-emp-test-1": "emp-test-1", "token-emp-test-2": "emp-test-2",
		},
	}
}

func (f *fakeOrgGuard) handler() http.Handler {
	r := mux.NewRouter()
	r.HandleFunc("/api/v1/orgguard/session", f.session).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/orgguard/employees/{id}", f.getEmployee).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/orgguard/departments/{id}", f.getDepartment).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/orgguard/resources", f.listResources).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/orgguard/authorize", f.authorize).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/orgguard/permissions/check", f.checkPermission).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/orgguard/data/query", f.queryData).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/orgguard/chat-tasks", f.createTask).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/orgguard/chat-tasks", f.listTasks).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/orgguard/chat-tasks/{id}", f.getTask).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/orgguard/chat-tasks/{id}", f.updateTask).Methods(http.MethodPatch)
	r.HandleFunc("/api/v1/orgguard/approval-requests", f.createApproval).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/orgguard/approvals", f.createApproval).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/orgguard/approvals", f.listApprovals).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/orgguard/approvals/{id}/approve", f.approve).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/orgguard/approvals/{id}/reject", f.reject).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/orgguard/audit/entries", f.appendAudit).Methods(http.MethodPost)
	return r
}

func writeFake(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeOrgGuard) session(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	if tok == "" {
		tok = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	empID := f.tokens[tok]
	writeFake(w, http.StatusOK, map[string]any{
		"authenticated": true, "bound": empID != "", "employee_id": empID,
	})
}

func (f *fakeOrgGuard) getEmployee(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	emp, ok := f.employees[mux.Vars(r)["id"]]
	if !ok {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	writeFake(w, http.StatusOK, map[string]any{"employee": emp})
}

func (f *fakeOrgGuard) getDepartment(w http.ResponseWriter, r *http.Request) {
	names := map[string]string{"dept-hr": "HR", "dept-finance": "Finance", "dept-dev": "Development", "dept-testing": "Testing"}
	id := mux.Vars(r)["id"]
	writeFake(w, http.StatusOK, map[string]any{"department": Department{ID: id, Name: names[id]}})
}

func (f *fakeOrgGuard) listResources(w http.ResponseWriter, r *http.Request) {
	writeFake(w, http.StatusOK, map[string]any{"resources": f.resources})
}

func (f *fakeOrgGuard) authorize(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EmployeeID   string `json:"employee_id"`
		ResourceID   string `json:"resource_id"`
		Operation    string `json:"operation"`
		DepartmentID string `json:"department_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	f.mu.Lock()
	defer f.mu.Unlock()
	decision := AuthDecision{EmployeeID: req.EmployeeID, ResourceID: req.ResourceID,
		Operation: req.Operation, DepartmentID: req.DepartmentID}
	key := req.EmployeeID + "|" + req.ResourceID + "|" + req.Operation
	allowed := f.perms[req.EmployeeID][permForOp(req.Operation)]
	if !allowed {
		decision.Verdict, decision.Reason = "DENY", "lacks required permission"
	} else {
		var target *ResourceInfo
		for i := range f.resources {
			if f.resources[i].ID == req.ResourceID {
				target = &f.resources[i]
				break
			}
		}
		if target == nil {
			decision.Verdict, decision.Reason = "DENY", "resource not found"
		} else {
			empDept := f.employees[req.EmployeeID].DepartmentID
			own := target.OwnerDepartment == empDept || (empDept == "dept-testing" && target.ID == "res-bug-tracker")
			basicResources := map[string]bool{
				"res-employee-directory": true, "res-test-plans": true, "res-bug-tracker": true,
			}
			decision.FieldScope = "full"
			if basicResources[target.ID] {
				decision.FieldScope = "basic"
			}
			decision.RowScope = "all"
			approvableCross := (empDept == "dept-dev" && (target.ID == "res-employee-directory" || target.ID == "res-hr-records")) ||
				(empDept == "dept-finance" && target.ID == "res-hr-records")
			switch {
			case own:
				if target.Sensitivity == "RESTRICTED" {
					decision.Approvable = true
					if f.approved[key] {
						decision.Verdict, decision.Reason = "ALLOW", "via active approval"
					} else {
						decision.Verdict, decision.Reason = "REQUIRE_APPROVAL", "restricted resource requires approval"
					}
				} else {
					decision.Verdict, decision.Reason = "ALLOW", "authorized"
				}
			case approvableCross && (req.Operation == "READ" || req.Operation == "EXPORT"):
				decision.Approvable = true
				decision.FieldScope = "basic"
				decision.RowScope = "org_directory"
				if f.approved[key] {
					decision.Verdict, decision.Reason = "ALLOW", "via active approval"
				} else {
					decision.Verdict, decision.Reason = "REQUIRE_APPROVAL", "cross-department approvable by policy"
				}
			default:
				decision.Verdict, decision.Reason = "DENY", "absolute policy denial"
			}
		}
	}
	if decision.Verdict == "" {
		decision.Verdict, decision.Reason = "DENY", "resource not found"
	}
	writeFake(w, http.StatusOK, map[string]any{"decision": decision})
}

func permForOp(op string) string {
	switch op {
	case "WRITE":
		return "resource:write"
	case "EXPORT":
		return "resource:export"
	case "DELETE":
		return "resource:delete"
	default:
		return "resource:read"
	}
}

func (f *fakeOrgGuard) checkPermission(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EmployeeID   string `json:"employee_id"`
		PermissionID string `json:"permission_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	f.mu.Lock()
	defer f.mu.Unlock()
	writeFake(w, http.StatusOK, map[string]any{"has_permission": f.perms[req.EmployeeID][req.PermissionID]})
}

func (f *fakeOrgGuard) queryData(w http.ResponseWriter, r *http.Request) {
	var req DataQueryRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	res := &DataQueryResult{Verdict: "ALLOW", ResourceID: req.ResourceID, Dataset: req.Dataset,
		Aggregation: req.Aggregation, Columns: []string{"employee_id", "name", "department", "salary"},
		Rows: []map[string]any{
			{"employee_id": "EMP-0001", "name": "Ananya Sharma", "department": "Development", "salary": 72130},
			{"employee_id": "EMP-0002", "name": "Rohan Reddy", "department": "HR", "salary": 61890},
		}}
	if req.Aggregation == "avg_salary" {
		res.Columns = []string{"average_salary"}
		res.Rows = []map[string]any{{"average_salary": 67010}}
	}
	if req.Aggregation == "highest_paid" {
		res.Columns = []string{"salary", "employee_id", "name", "department"}
		res.Rows = []map[string]any{{"salary": 139710, "employee_id": "EMP-0099", "name": "Test User", "department": "Finance"}}
	}
	writeFake(w, http.StatusOK, res)
}

func (f *fakeOrgGuard) createTask(w http.ResponseWriter, r *http.Request) {
	var t ChatTask
	_ = json.NewDecoder(r.Body).Decode(&t)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counter++
	t.ID = fmt.Sprintf("task-%d", f.counter)
	t.Status = "pending"
	copyTask := t
	f.tasks[t.ID] = &copyTask
	writeFake(w, http.StatusCreated, map[string]any{"task": copyTask})
}

func (f *fakeOrgGuard) listTasks(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ChatTask, 0, len(f.tasks))
	for _, t := range f.tasks {
		out = append(out, *t)
	}
	writeFake(w, http.StatusOK, map[string]any{"tasks": out})
}

func (f *fakeOrgGuard) getTask(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.tasks[mux.Vars(r)["id"]]
	if !ok {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	writeFake(w, http.StatusOK, map[string]any{"task": t})
}

func (f *fakeOrgGuard) updateTask(w http.ResponseWriter, r *http.Request) {
	var patch map[string]string
	_ = json.NewDecoder(r.Body).Decode(&patch)
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.tasks[mux.Vars(r)["id"]]
	if !ok {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	if t.Status == "completed" || t.Status == "running" && patch["status"] == "running" {
		http.Error(w, `{"error":"conflict"}`, http.StatusConflict)
		return
	}
	if v := patch["approval_id"]; v != "" {
		t.ApprovalID = v
		f.taskByApr[v] = t.ID
	}
	if v := patch["status"]; v != "" {
		t.Status = v
	}
	if v := patch["result_json"]; v != "" {
		t.ResultJSON = v
	}
	writeFake(w, http.StatusOK, map[string]any{"task": t})
}

func (f *fakeOrgGuard) createApproval(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EmployeeID  string `json:"employee_id"`
		ResourceID  string `json:"resource_id"`
		Operation   string `json:"operation"`
		Reason      string `json:"reason"`
		RequestedBy string `json:"requested_by"`
		TaskID      string `json:"task_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counter++
	id := fmt.Sprintf("APR-%04d", f.counter)
	a := &Approval{ID: id, EmployeeID: req.EmployeeID, ResourceID: req.ResourceID,
		Operation: req.Operation, Reason: req.Reason, RequestedBy: req.RequestedBy, Status: "pending"}
	f.approvals[id] = a
	if req.TaskID != "" {
		f.taskByApr[id] = req.TaskID
		if t := f.tasks[req.TaskID]; t != nil {
			t.ApprovalID = id
		}
	}
	f.audit = append(f.audit, map[string]string{"id": id, "decision": "REQUIRE_APPROVAL", "reason": req.Reason})
	writeFake(w, http.StatusCreated, map[string]any{"approval": a})
}

func (f *fakeOrgGuard) listApprovals(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Approval, 0, len(f.approvals))
	for _, a := range f.approvals {
		out = append(out, *a)
	}
	writeFake(w, http.StatusOK, map[string]any{"approvals": out, "total": len(out)})
}

func (f *fakeOrgGuard) approve(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var req struct {
		ApproverID string `json:"approver_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.approvals[id]
	if !ok {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	if a.RequestedBy == req.ApproverID {
		http.Error(w, `{"error":"requester cannot approve their own request"}`, http.StatusBadRequest)
		return
	}
	if a.Status != "pending" {
		http.Error(w, `{"error":"approval is not pending"}`, http.StatusBadRequest)
		return
	}
	a.Status, a.ApprovedBy = "approved", req.ApproverID
	f.approved[a.EmployeeID+"|"+a.ResourceID+"|"+a.Operation] = true
	if tid := f.taskByApr[id]; tid != "" && f.tasks[tid] != nil && f.tasks[tid].Status == "pending" {
		f.tasks[tid].Status = "approved"
	}
	writeFake(w, http.StatusOK, map[string]any{"approval": a})
}

func (f *fakeOrgGuard) reject(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.approvals[id]
	if !ok {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	a.Status = "rejected"
	writeFake(w, http.StatusOK, map[string]any{"approval": a})
}

func (f *fakeOrgGuard) appendAudit(w http.ResponseWriter, r *http.Request) {
	var entry map[string]string
	_ = json.NewDecoder(r.Body).Decode(&entry)
	f.mu.Lock()
	f.audit = append(f.audit, entry)
	f.mu.Unlock()
	writeFake(w, http.StatusCreated, map[string]any{"entry": entry})
}

func setupAgentTest(t *testing.T) (*mux.Router, *server, string, string) {
	t.Helper()
	fake := newFakeOrgGuard()
	orgHTTP := httptest.NewServer(fake.handler())
	t.Cleanup(orgHTTP.Close)

	cfg := loadConfig()
	cfg.OrgGuardAPIBase = orgHTTP.URL
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	cfg.RepoRoot = cwd
	cfg.WorkspaceRoot = filepath.Join(t.TempDir(), "workspace")
	_ = os.MkdirAll(cfg.RepoRoot, 0o750)
	_ = os.MkdirAll(cfg.WorkspaceRoot, 0o750)

	// Use a mock AI provider for testing
	mockAI := &mockAIProvider{responses: make(map[string]string)}

	s := &server{
		cfg: cfg, org: newOrgGuardClient(orgHTTP.URL),
		ai: mockAI, history: make(map[string][]Turn),
		eventSubs: make(map[string]map[chan ChatEvent]bool),
		eventHistory: make(map[string][]ChatEvent),
	}
	s.runner = newTaskRunner(s.org, s.ai, cfg)
	return newTestRouter(s), s, cfg.WorkspaceRoot, cfg.RepoRoot
}

// mockAIProvider is a test double that returns canned AI responses.
type mockAIProvider struct {
	responses   map[string]string
	callCount   int
	lastPrompt  string
	lastSystem  string
	shouldFail  bool
	failError   error
}

func (m *mockAIProvider) Name() string { return "mock" }
func (m *mockAIProvider) Priority() int { return 1 }
func (m *mockAIProvider) Enabled() bool { return true }

func (m *mockAIProvider) Complete(ctx context.Context, systemPrompt string, history []Turn, userPrompt string) (string, error) {
	m.callCount++
	m.lastSystem = systemPrompt
	m.lastPrompt = userPrompt
	if m.shouldFail {
		return "", m.failError
	}
	// Return a canned response based on the prompt type
	if strings.Contains(systemPrompt, "[TASK_TYPE: code_generate]") {
		return mockCodeGeneration(systemPrompt, userPrompt), nil
	}
	if strings.Contains(systemPrompt, "[TASK_TYPE: test_report]") {
		return mockTestReport(systemPrompt), nil
	}
	// Check if we have authorized data in the system prompt
	if dataJSON := extractBracketedJSON(systemPrompt, "[AUTHORIZED DATA: "); dataJSON != "" {
		return mockInference(systemPrompt, userPrompt), nil
	}
	return mockInference(systemPrompt, userPrompt), nil
}

func (m *mockAIProvider) HealthCheck(ctx context.Context) ProviderStatus {
	return ProviderStatus{
		Name:     "mock",
		Model:    "local-mock",
		BaseURL:  "local",
		Enabled:  true,
		Priority: 1,
		Connected: true,
	}
}

func newTestRouter(s *server) *mux.Router {
	r := mux.NewRouter()
	r.HandleFunc("/health", s.healthHandler).Methods(http.MethodGet)
	r.HandleFunc("/config/ai", s.aiConfigHandler).Methods(http.MethodGet)
	r.HandleFunc("/ai/health", s.aiHealthHandler).Methods(http.MethodGet)
	r.HandleFunc("/login", s.loginHandler).Methods(http.MethodPost)
	r.HandleFunc("/chat", s.chatHandler).Methods(http.MethodPost)
	r.HandleFunc("/chat/history", s.chatHistoryHandler).Methods(http.MethodGet)
	r.HandleFunc("/chat/events", s.chatEventsHandler).Methods(http.MethodGet)
	r.HandleFunc("/chat/tasks/{id}", s.getTaskHandler).Methods(http.MethodGet)
	r.HandleFunc("/chat/tasks/{id}/apply", s.applyTaskHandler).Methods(http.MethodPost)
	r.HandleFunc("/permissions", s.permissionsHandler).Methods(http.MethodPost)
	r.HandleFunc("/approvals", s.listApprovalsHandler).Methods(http.MethodGet)
	r.HandleFunc("/approvals", s.createApprovalHandler).Methods(http.MethodPost)
	r.HandleFunc("/approvals/{id}/approve", s.approveHandler).Methods(http.MethodPost)
	r.HandleFunc("/approvals/{id}/reject", s.rejectHandler).Methods(http.MethodPost)
	r.HandleFunc("/resources", s.listResourcesHandler).Methods(http.MethodGet)
	r.HandleFunc("/resources/search", s.searchResourcesHandler).Methods(http.MethodGet)
	r.HandleFunc("/resources/{id}", s.getResourceHandler).Methods(http.MethodGet)
	return r
}

func agentDo(t *testing.T, r http.Handler, method, path string, body any) (int, ChatResponse, map[string]any) {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var chat ChatResponse
	var generic map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &chat)
	_ = json.Unmarshal(rec.Body.Bytes(), &generic)
	return rec.Code, chat, generic
}

func TestDepartmentChatExecutions(t *testing.T) {
	r, _, _, _ := setupAgentTest(t)
	cases := []struct {
		name, emp, prompt, verdict string
		wantRows                   bool
		wantCode                   bool
		wantTest                   bool
	}{
		{"HR 2025", "emp-hr-1", "Show employees who joined in 2025", "ALLOW", true, false, false},
		{"Finance avg", "emp-fin-1", "Calculate average salary", "ALLOW", true, false, false},
		{"Finance highest", "emp-fin-1", "Who receives the highest salary?", "ALLOW", true, false, false},
		{"Dev code", "emp-dev-1", "Create a login page with a blue login button", "ALLOW", false, true, false},
		{"QA test", "emp-test-1", "Test the login page", "ALLOW", false, false, true},
		{"Cross-dept financial DENY", "emp-hr-1", "Show financial reports", "DENY", false, false, false},
		{"Cross-dept unauthorized DELETE DENY", "emp-test-2", "Delete the source code", "DENY", false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, chat, _ := agentDo(t, r, http.MethodPost, "/chat", map[string]string{
				"employee_id": tc.emp, "token": "token-" + tc.emp, "prompt": tc.prompt,
				"department_id": "dept-finance",
			})
			if code != http.StatusOK || chat.Verdict != tc.verdict {
				t.Fatalf("status=%d verdict=%s want=%s result=%s", code, chat.Verdict, tc.verdict, chat.Result)
			}
			if chat.DepartmentID == "dept-finance" && tc.emp != "emp-fin-1" {
				t.Fatal("client-supplied department identity was trusted")
			}
			if tc.wantRows && (chat.DataResult == nil || len(chat.DataResult.Rows) == 0) {
				t.Fatalf("expected genuine data rows: %+v", chat.DataResult)
			}
			if tc.wantCode && chat.CodeProposal == nil {
				t.Fatalf("expected code proposal: %+v", chat.CodeProposal)
			}
			if tc.wantTest && (chat.TestResult == nil || !chat.TestResult.Passed) {
				t.Fatalf("expected genuine passing test result: %+v", chat.TestResult)
			}
		})
	}
}

func TestApprovalToExecutionAndRejection(t *testing.T) {
	r, _, _, _ := setupAgentTest(t)
	code, chat, _ := agentDo(t, r, http.MethodPost, "/chat", map[string]string{
		"employee_id": "emp-dev-1", "token": "token-emp-dev-1", "prompt": "Deploy the login page",
	})
	if code != http.StatusOK || chat.Verdict != "REQUIRE_APPROVAL" || chat.ApprovalID == "" || chat.TaskID == "" {
		t.Fatalf("expected REQUIRE_APPROVAL with APR-XXXX and task: %+v", chat)
	}
	if !strings.HasPrefix(chat.ApprovalID, "APR-") {
		t.Fatalf("approval ID must preserve APR-XXXX format: %s", chat.ApprovalID)
	}
	code, _, generic := agentDo(t, r, http.MethodGet, "/approvals?employee_id=emp-dev-1&status=pending&token=token-emp-dev-1", nil)
	if code != http.StatusOK || generic["total"] == nil {
		t.Fatalf("GET /approvals failed: %d %+v", code, generic)
	}

	code, _, resumed := agentDo(t, r, http.MethodPost, "/approvals/"+chat.ApprovalID+"/approve", map[string]string{
		"approver_id": "emp-hr-1", "token": "token-emp-hr-1",
	})
	if code != http.StatusOK || resumed["resumed"] != true || resumed["result"] == nil || resumed["code_proposal"] == nil {
		t.Fatalf("approval did not resume execution: %d %+v", code, resumed)
	}
	if !strings.Contains(stringify(resumed["result"]), "mock") {
		t.Fatalf("resumed result not produced by mock pipeline: %s", stringify(resumed["result"]))
	}

	code, _, dup := agentDo(t, r, http.MethodPost, "/approvals/"+chat.ApprovalID+"/approve", map[string]string{
		"approver_id": "emp-hr-1", "token": "token-emp-hr-1",
	})
	if code == http.StatusOK && dup["resumed"] == true {
		t.Fatalf("duplicate execution was not prevented: %+v", dup)
	}

	code, chat2, _ := agentDo(t, r, http.MethodPost, "/chat", map[string]string{
		"employee_id": "emp-dev-2", "token": "token-emp-dev-2", "prompt": "Deploy the login page",
	})
	if code != http.StatusOK || chat2.Verdict != "REQUIRE_APPROVAL" || chat2.ApprovalID == "" {
		t.Fatalf("second approval request failed: %+v", chat2)
	}
	code, _, rejected := agentDo(t, r, http.MethodPost, "/approvals/"+chat2.ApprovalID+"/reject", map[string]string{
		"approver_id": "emp-fin-1", "token": "token-emp-fin-1", "reason": "Not authorized",
	})
	if code != http.StatusOK || rejected["status"] != "rejected" {
		t.Fatalf("reject failed: %d %+v", code, rejected)
	}
}

func TestDevelopmentApplyAndAudit(t *testing.T) {
	r, s, workspace, _ := setupAgentTest(t)
	code, chat, _ := agentDo(t, r, http.MethodPost, "/chat", map[string]string{
		"employee_id": "emp-dev-1", "token": "token-emp-dev-1", "prompt": "Create a login page with a blue login button",
	})
	if code != http.StatusOK || chat.CodeProposal == nil || chat.TaskID == "" {
		t.Fatalf("expected code proposal with task: %+v", chat)
	}
	code, _, applied := agentDo(t, r, http.MethodPost, "/chat/tasks/"+chat.TaskID+"/apply", map[string]string{
		"employee_id": "emp-dev-1", "token": "token-emp-dev-1",
	})
	if code != http.StatusOK || applied["status"] != "applied" {
		t.Fatalf("apply failed: %d %+v", code, applied)
	}
	content, err := os.ReadFile(filepath.Join(workspace, "login.html"))
	if err != nil || !strings.Contains(string(content), "#2563eb") {
		t.Fatalf("applied file missing expected blue button: %v %s", err, content)
	}
	if len(s.getHistory("emp-dev-1", "token-emp-dev-1")) < 2 {
		t.Fatal("conversation history not maintained")
	}
}

func TestGrokFailureHonesty(t *testing.T) {
	r, s, _, _ := setupAgentTest(t)
	// Set the mock provider to fail
	if mock, ok := s.ai.(*mockAIProvider); ok {
		mock.shouldFail = true
		mock.failError = errors.New("upstream error")
	}
	code, chat, _ := agentDo(t, r, http.MethodPost, "/chat", map[string]string{
		"employee_id": "emp-dev-1", "token": "token-emp-dev-1", "prompt": "Create a login page",
	})
	if code != http.StatusOK || !strings.Contains(chat.Result, "Code generation failed") {
		t.Fatalf("expected honest AI failure, got %d %s", code, chat.Result)
	}
}

func TestCrossDepartmentAndDenyCreateApprovals(t *testing.T) {
	r, _, _, _ := setupAgentTest(t)
	for _, tc := range []struct{ emp, prompt, verdict string }{
		{"emp-hr-1", "Show top 5 highest-paid employees", "REQUIRE_APPROVAL"},
		{"emp-hr-1", "Show financial reports", "DENY"},
		{"emp-test-2", "Delete the source code", "DENY"},
	} {
		code, chat, _ := agentDo(t, r, http.MethodPost, "/chat", map[string]string{
			"employee_id": tc.emp, "token": "token-" + tc.emp, "prompt": tc.prompt,
		})
		if code != http.StatusOK || chat.Verdict != tc.verdict {
			t.Fatalf("%s: verdict=%s want=%s result=%s", tc.prompt, chat.Verdict, tc.verdict, chat.Result)
		}
		if tc.verdict == "DENY" {
			if chat.ApprovalID != "" {
				t.Fatalf("%s: DENY must never create an approval, got %+v", tc.prompt, chat)
			}
		} else if chat.ApprovalID == "" || chat.TaskID == "" || !strings.HasPrefix(chat.ApprovalID, "APR-") {
			t.Fatalf("%s: expected APR-XXXX approval + task, got %+v", tc.prompt, chat)
		}
	}
}

func TestApprovalWatcherResumesAndRejectsWithActorName(t *testing.T) {
	r, s, _, _ := setupAgentTest(t)
	ctx := context.Background()
	_, chat, _ := agentDo(t, r, http.MethodPost, "/chat", map[string]string{
		"employee_id": "emp-dev-1", "token": "token-emp-dev-1", "prompt": "Deploy the login page",
	})
	if chat.Verdict != "REQUIRE_APPROVAL" || chat.ApprovalID == "" {
		t.Fatalf("expected approval request: %+v", chat)
	}
	ch := s.subscribeChatEvents("emp-dev-1")
	defer s.unsubscribeChatEvents("emp-dev-1", ch)

	// Approve via the OrgGuard dashboard path (OrgGuard API directly), then watcher resumes.
	if err := s.org.Approve(ctx, chat.ApprovalID, "emp-hr-1", "token-emp-hr-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.handleApprovalTransition(ctx, Approval{
		ID: chat.ApprovalID, Status: "approved", ApprovedBy: "emp-hr-1",
		ResourceID: chat.ResourceID, Operation: chat.Operation, EmployeeID: "emp-dev-1",
	}, "token-emp-hr-1"); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-ch:
		if ev.Type != "task_resumed" || ev.ApprovedByName != "HR Manager" || ev.Result == "" {
			t.Fatalf("unexpected resume event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no resume event emitted")
	}

	// Rejection path emits task_rejected with rejecter identity and no execution.
	code2, chat2, _ := agentDo(t, r, http.MethodPost, "/chat", map[string]string{
		"employee_id": "emp-dev-2", "token": "token-emp-dev-2", "prompt": "Deploy the login page",
	})
	if chat2.Verdict != "REQUIRE_APPROVAL" || chat2.ApprovalID == "" {
		t.Fatalf("expected second approval request (status=%d): %+v", code2, chat2)
	}
	ch2 := s.subscribeChatEvents("emp-dev-2")
	defer s.unsubscribeChatEvents("emp-dev-2", ch2)
	if err := s.org.Reject(ctx, chat2.ApprovalID, "emp-fin-1", "Not authorized", "token-emp-fin-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.handleApprovalTransition(ctx, Approval{
		ID: chat2.ApprovalID, Status: "rejected", RejectedBy: "emp-fin-1",
		ResourceID: chat2.ResourceID, Operation: chat2.Operation, EmployeeID: "emp-dev-2",
	}, "token-emp-fin-1"); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-ch2:
		if ev.Type != "task_rejected" || ev.RejectedByName != "Finance Manager" || ev.Result != "" {
			t.Fatalf("unexpected reject event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no reject event emitted")
	}
	task, err := s.org.GetChatTask(ctx, chat2.TaskID, "token-emp-fin-1")
	if err != nil || task.Status != "rejected" {
		t.Fatalf("task should be rejected, got %+v %v", task, err)
	}
}

func TestChatEventsReplayOnReconnect(t *testing.T) {
	r, s, _, _ := setupAgentTest(t)
	s.publishChatEvent(ChatEvent{
		Type: "task_resumed", ApprovalID: "APR-0099", TaskID: "task-99",
		EmployeeID: "emp-dev-1", ApprovedByName: "Finance Manager",
		Result: "Recovered result", Timestamp: time.Now(),
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv := httptest.NewServer(r)
	defer srv.Close()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/chat/events?employee_id=emp-dev-1&token=token-emp-dev-1&since=0", nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 4096)
	var out strings.Builder
	for i := 0; i < 5 && !strings.Contains(out.String(), "Recovered result"); i++ {
		n, err := resp.Body.Read(buf)
		out.Write(buf[:n])
		if err != nil {
			break
		}
	}
	if !strings.Contains(out.String(), "event: task_resumed") || !strings.Contains(out.String(), "Recovered result") {
		t.Fatalf("replayed event missing: %s", out.String())
	}
}

func TestAgentRejectsIdentityMismatch(t *testing.T) {
	r, _, _, _ := setupAgentTest(t)
	code, _, _ := agentDo(t, r, http.MethodPost, "/login", map[string]string{
		"employee_id": "emp-dev-1", "token": "token-emp-test-2",
	})
	if code != http.StatusForbidden {
		t.Fatalf("QA Tester token logging in as Lead Developer: got %d, want 403", code)
	}
	code, _, _ = agentDo(t, r, http.MethodPost, "/chat", map[string]string{
		"employee_id": "emp-hr-1", "token": "token-emp-dev-2",
		"prompt": "Show employees who joined in 2025",
	})
	if code != http.StatusForbidden {
		t.Fatalf("Junior Developer token chatting as HR Manager: got %d, want 403", code)
	}
	code, _, _ = agentDo(t, r, http.MethodPost, "/chat", map[string]string{
		"employee_id": "emp-dev-1", "token": "test-token",
		"prompt": "Create a login page",
	})
	if code != http.StatusUnauthorized {
		t.Fatalf("unbound shared token on /chat: got %d, want 401", code)
	}
}

func stringify(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}
