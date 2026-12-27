// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	_ "modernc.org/sqlite"
)

type server struct {
	cfg          Config
	org          *OrgGuardClient
	ai           AIProvider
	runner       *TaskRunner
	watcherToken string
	mu           sync.Mutex
	history      map[string][]Turn
	eventMu      sync.RWMutex
	eventSubs    map[string]map[chan ChatEvent]bool
	eventHistory map[string][]ChatEvent
	chatMsgDB    *sql.DB
}

type AuthRequest struct {
	EmployeeID string `json:"employee_id"`
	Token      string `json:"token"`
}

type AuthResponse struct {
	EmployeeID   string   `json:"employee_id"`
	Name         string   `json:"name"`
	Email        string   `json:"email,omitempty"`
	DepartmentID string   `json:"department_id,omitempty"`
	Designation  string   `json:"designation,omitempty"`
	Status       string   `json:"status,omitempty"`
	Token        string   `json:"token"`
	Valid        bool     `json:"valid"`
	Permissions  []string `json:"permissions,omitempty"`
	History      []map[string]string `json:"history,omitempty"`
}

type ChatRequest struct {
	EmployeeID   string `json:"employee_id"`
	Token        string `json:"token"`
	Prompt       string `json:"prompt"`
	DepartmentID string `json:"department_id,omitempty"` // ignored: identity service is authoritative
	ConversationID string `json:"conversation_id,omitempty"`
}

type ChatResponse struct {
	Verdict      string           `json:"verdict"`
	Reason       string           `json:"reason"`
	Result       string           `json:"result,omitempty"`
	EmployeeID   string           `json:"employee_id"`
	DepartmentID string           `json:"department_id,omitempty"`
	ApprovalID   string           `json:"approval_id,omitempty"`
	TaskID       string           `json:"task_id,omitempty"`
	ResourceID   string           `json:"resource_id,omitempty"`
	Operation    string           `json:"operation,omitempty"`
	Intent       string           `json:"intent,omitempty"`
	TaskType     string           `json:"task_type,omitempty"`
	Confidence   float64          `json:"confidence,omitempty"`
	DataResult   *DataQueryResult `json:"data_result,omitempty"`
	CodeProposal *CodeProposal    `json:"code_proposal,omitempty"`
	ApplyResult  *ApplyResult     `json:"apply_result,omitempty"`
	TestResult   *ExecutionResult `json:"test_result,omitempty"`
	Resumed      bool             `json:"resumed,omitempty"`
}

type ApprovalRequest struct {
	EmployeeID   string `json:"employee_id"`
	ResourceID   string `json:"resource_id"`
	Operation    string `json:"operation"`
	DepartmentID string `json:"department_id,omitempty"`
	Reason       string `json:"reason"`
	RequestedBy  string `json:"requested_by"`
	Token        string `json:"token"`
}

type ApproveRequest struct {
	ApproverID string `json:"approver_id"`
	Token      string `json:"token"`
}

type RejectRequest struct {
	ApproverID string `json:"approver_id"`
	Reason     string `json:"reason"`
	Token      string `json:"token"`
}

type chatMessage struct {
	ID            string    `json:"id"`
	EmployeeID    string    `json:"employee_id"`
	Role          string    `json:"role"`
	Content       string    `json:"content"`
	Timestamp     time.Time `json:"timestamp"`
	TaskID        string    `json:"task_id,omitempty"`
	ApprovalID    string    `json:"approval_id,omitempty"`
	Verdict       string    `json:"verdict,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	ConversationID string   `json:"conversation_id,omitempty"`
}

func (s *server) saveChatMessage(employeeID, role, content, taskID, approvalID, verdict, conversationID string) {
	if s.chatMsgDB == nil {
		return
	}
	now := time.Now()
	id := fmt.Sprintf("msg-%d", now.UnixNano())
	_, err := s.chatMsgDB.ExecContext(context.Background(),
		`INSERT INTO chat_messages (id, employee_id, role, content, timestamp, task_id, approval_id, verdict, reason, conversation_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, employeeID, role, content, now.Format(time.RFC3339Nano),
		nullStr(taskID), nullStr(approvalID), nullStr(verdict), nil, nullStr(conversationID),
	)
	if err != nil {
		log.Printf("failed to save chat message: %v", err)
	}
}

func (s *server) loadChatMessages(employeeID string) []chatMessage {
	if s.chatMsgDB == nil {
		return nil
	}
	rows, err := s.chatMsgDB.QueryContext(context.Background(),
		`SELECT id, employee_id, role, content, timestamp, task_id, approval_id, verdict, reason, conversation_id
		 FROM chat_messages WHERE employee_id = ? ORDER BY timestamp ASC, id ASC`,
		employeeID)
	if err != nil {
		log.Printf("failed to load chat messages: %v", err)
		return nil
	}
	defer rows.Close()
	var out []chatMessage
	for rows.Next() {
		var m chatMessage
		var taskID, approvalID, verdict, reason, timestamp, conversationID sql.NullString
		if err := rows.Scan(&m.ID, &m.EmployeeID, &m.Role, &m.Content, &timestamp, &taskID, &approvalID, &verdict, &reason, &conversationID); err != nil {
			continue
		}
		if timestamp.Valid {
			if t, err := time.Parse(time.RFC3339Nano, timestamp.String); err == nil {
				m.Timestamp = t
			}
		}
		m.TaskID = taskID.String
		m.ApprovalID = approvalID.String
		m.Verdict = verdict.String
		m.Reason = reason.String
		m.ConversationID = conversationID.String
		out = append(out, m)
	}
	return out
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

var knownPermissions = []string{
	"employee:manage", "employee:read",
	"department:manage", "department:read",
	"role:manage", "role:read",
	"resource:read", "resource:write", "resource:export", "resource:delete",
	"policy:manage", "audit:read", "approval:manage",
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	cfg := loadConfig()
	chatMsgDB, err := sql.Open("sqlite", cfg.OrgGuardDBPath)
	if err != nil {
		log.Fatalf("open chat message store: %v", err)
	}
	defer chatMsgDB.Close()
	chatMsgDB.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=FULL",
		"PRAGMA busy_timeout=5000",
	} {
		if _, err := chatMsgDB.ExecContext(context.Background(), pragma); err != nil {
			log.Fatalf("set pragma %q: %v", pragma, err)
		}
	}
	_, _ = chatMsgDB.ExecContext(context.Background(), `
CREATE TABLE IF NOT EXISTS chat_messages (
    id          TEXT PRIMARY KEY,
    employee_id TEXT NOT NULL,
    role        TEXT NOT NULL,
    content     TEXT NOT NULL,
    timestamp   TEXT NOT NULL,
    task_id     TEXT,
    approval_id TEXT,
    verdict     TEXT,
    reason      TEXT,
    conversation_id TEXT
);
CREATE INDEX IF NOT EXISTS idx_chat_messages_employee ON chat_messages(employee_id);
CREATE INDEX IF NOT EXISTS idx_chat_messages_timestamp ON chat_messages(timestamp);
CREATE INDEX IF NOT EXISTS idx_chat_messages_conversation ON chat_messages(conversation_id);
`)
	// Backward-compatible migration: add conversation_id column to existing tables
	_, _ = chatMsgDB.ExecContext(context.Background(),
		`ALTER TABLE chat_messages ADD COLUMN conversation_id TEXT`)
	s := &server{
		cfg:          cfg,
		org:          newOrgGuardClient(cfg.OrgGuardAPIBase),
		ai:           NewMultiProviderClient(cfg),
		watcherToken: strings.TrimSpace(os.Getenv("ORGGUARD_SERVICE_TOKEN")),
		history:      make(map[string][]Turn),
		eventSubs:    make(map[string]map[chan ChatEvent]bool),
		eventHistory: make(map[string][]ChatEvent),
		chatMsgDB:    chatMsgDB,
	}
	s.runner = newTaskRunner(s.org, s.ai, cfg)
	s.runner.ServiceToken = s.watcherToken
	s.startApprovalWatcher(context.Background())
	if err := os.MkdirAll(cfg.WorkspaceRoot, 0o750); err != nil {
		log.Printf("WARNING: could not create workspace %s: %v", cfg.WorkspaceRoot, err)
	}

	// Initialize HR/Finance business database (Step 6)
	hdb, err := NewHRDB(cfg.HRDBPath)
	if err != nil {
		log.Fatalf("failed to initialize HR/Finance database: %v", err)
	}
	defer hdb.Close()

	r := mux.NewRouter()
	r.HandleFunc("/health", s.healthHandler).Methods(http.MethodGet)
	r.HandleFunc("/config/ai", s.aiConfigHandler).Methods(http.MethodGet)
	r.HandleFunc("/ai/health", s.aiHealthHandler).Methods(http.MethodGet)
	r.HandleFunc("/login", s.loginHandler).Methods(http.MethodPost)
	r.HandleFunc("/chat", s.chatHandler).Methods(http.MethodPost)
	r.HandleFunc("/chat/history", s.chatHistoryHandler).Methods(http.MethodGet)
	r.HandleFunc("/chat/conversations", s.chatConversationsHandler).Methods(http.MethodGet)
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

	// HR/Finance department endpoints (Step 6)
	RegisterHRFinanceRoutes(r, hdb, s.org)

	if mpc, ok := s.ai.(*MultiProviderClient); ok {
		if mpc.Mode() == "offline" {
			log.Println("No AI provider keys configured - using offline mode (set GROQ_API_KEY, OPENROUTER_API_KEY, GEMINI_API_KEY, or MISTRAL_API_KEY)")
		} else {
			log.Printf("AI providers configured: primary=%s, fallback_enabled=%v", cfg.AIPrimaryProvider, cfg.AIFallbackEnabled)
			for _, status := range mpc.HealthStatus() {
				log.Printf("  Provider: %s, Model: %s, Priority: %d, Enabled: %v", status.Name, status.Model, status.Priority, status.Enabled)
			}
		}
	}
	log.Printf("OrgGuard AI agent server starting on %s (OrgGuard API: %s)", cfg.AgentPort, cfg.OrgGuardAPIBase)
	log.Fatal(http.ListenAndServe(cfg.AgentPort, corsMiddleware(r)))
}

func (s *server) healthHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "healthy", "service": "orgguard-agent"})
}

func (s *server) aiConfigHandler(w http.ResponseWriter, r *http.Request) {
	mpc, ok := s.ai.(*MultiProviderClient)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"primary_provider":    s.cfg.AIPrimaryProvider,
			"fallback_enabled":    s.cfg.AIFallbackEnabled,
			"mode":                "offline",
			"active_provider":     "none",
			"providers":           []ProviderStatus{},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"primary_provider":    s.cfg.AIPrimaryProvider,
		"fallback_enabled":    s.cfg.AIFallbackEnabled,
		"mode":                mpc.Mode(),
		"active_provider":     mpc.ActiveProvider(),
		"fallback_activated":  mpc.FallbackActivated(),
		"providers":           mpc.HealthStatus(),
	})
}

func (s *server) aiHealthHandler(w http.ResponseWriter, r *http.Request) {
	mpc, ok := s.ai.(*MultiProviderClient)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":       "healthy",
			"service":      "orgguard-agent",
			"all_providers": false,
			"providers":    []ProviderStatus{},
		})
		return
	}
	providers := mpc.HealthStatus()
	allHealthy := true
	for _, p := range providers {
		if !p.Connected {
			allHealthy = false
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":       "healthy",
		"service":      "orgguard-agent",
		"all_providers": allHealthy,
		"providers":    providers,
	})
}

func (s *server) requireSession(w http.ResponseWriter, r *http.Request, requestedEmployeeID, token string) (*SessionInfo, bool) {
	if strings.TrimSpace(token) == "" {
		http.Error(w, `{"error":"authentication required"}`, http.StatusUnauthorized)
		return nil, false
	}
	session, err := s.org.SessionIdentity(r.Context(), token)
	if err != nil || !session.Bound || session.EmployeeID == "" {
		s.clearHistoryForEmployee(requestedEmployeeID)
		http.Error(w, `{"error":"access token not recognized by the running OrgGuard instance; sign in with a provisioned employee token"}`, http.StatusUnauthorized)
		return nil, false
	}
	if requestedEmployeeID != "" && requestedEmployeeID != session.EmployeeID {
		http.Error(w, `{"error":"access token does not belong to the specified Employee ID"}`, http.StatusForbidden)
		return nil, false
	}
	return session, true
}

func (s *server) clearHistoryForEmployee(employeeID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.history {
		if employeeID == "" || k == employeeID {
			delete(s.history, k)
		}
	}
}

func (s *server) historyKey(employeeID, token string) string {
	return employeeID
}

func (s *server) getHistory(employeeID, token string) []Turn {
	s.mu.Lock()
	defer s.mu.Unlock()
	turns, ok := s.history[employeeID]
	if !ok || len(turns) == 0 {
		msgs := s.loadChatMessages(employeeID)
		if len(msgs) > 0 {
			turns = make([]Turn, 0, len(msgs))
			for _, m := range msgs {
				turns = append(turns, Turn{Role: m.Role, Content: m.Content})
			}
			s.history[employeeID] = turns
		} else {
			turns = []Turn(nil)
		}
	}
	return append([]Turn(nil), turns...)
}

func (s *server) appendHistory(employeeID, token, user, assistant, conversationID string) {
	key := s.historyKey(employeeID, token)
	s.mu.Lock()
	defer s.mu.Unlock()
	turns := append(s.history[key], Turn{Role: "user", Content: user}, Turn{Role: "assistant", Content: assistant})
	if len(turns) > 20 {
		turns = turns[len(turns)-20:]
	}
	s.history[key] = turns
	s.saveChatMessage(employeeID, "user", user, "", "", "", conversationID)
	s.saveChatMessage(employeeID, "assistant", assistant, "", "", "", conversationID)
}

func (s *server) chatHistoryHandler(w http.ResponseWriter, r *http.Request) {
	empID := r.URL.Query().Get("employee_id")
	token := r.URL.Query().Get("token")
	if _, ok := s.requireSession(w, r, empID, token); !ok {
		return
	}
	turns := make([]map[string]string, 0)
	msgs := s.loadChatMessages(empID)
	for _, m := range msgs {
		turns = append(turns, map[string]string{
			"role":      m.Role,
			"content":   m.Content,
			"timestamp": m.Timestamp.Format(time.RFC3339),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"employee_id": empID, "turns": turns})
}

func (s *server) chatConversationsHandler(w http.ResponseWriter, r *http.Request) {
	empID := r.URL.Query().Get("employee_id")
	token := r.URL.Query().Get("token")
	if _, ok := s.requireSession(w, r, empID, token); !ok {
		return
	}
	msgs := s.loadChatMessages(empID)
	type convEntry struct {
		id           string
		title        string
		createdAt    time.Time
		lastActivity time.Time
		messageCount int
	}
	conversations := make(map[string]*convEntry)
	for _, m := range msgs {
		cid := m.ConversationID
		if cid == "" {
			cid = "default"
		}
		c, ok := conversations[cid]
		if !ok {
			title := ""
			if m.Role == "user" {
				title = m.Content
			}
			conversations[cid] = &convEntry{
				id:           cid,
				title:        title,
				createdAt:    m.Timestamp,
				lastActivity: m.Timestamp,
				messageCount: 1,
			}
			continue
		}
		c.messageCount++
		if m.Timestamp.After(c.lastActivity) {
			c.lastActivity = m.Timestamp
		}
		if c.title == "" && m.Role == "user" {
			c.title = m.Content
		}
	}
	type convOutput struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		CreatedAt   string `json:"created_at"`
		LastActivity string `json:"last_activity"`
		MessageCount int   `json:"message_count"`
	}
	result := make([]convOutput, 0, len(conversations))
	for _, c := range conversations {
		title := c.title
		if title == "" {
			title = "New conversation"
		}
		if len(title) > 60 {
			title = title[:57] + "..."
		}
		result = append(result, convOutput{
			ID:          c.id,
			Title:       title,
			CreatedAt:   c.createdAt.Format(time.RFC3339),
			LastActivity: c.lastActivity.Format(time.RFC3339),
			MessageCount: c.messageCount,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].LastActivity > result[j].LastActivity
	})
	writeJSON(w, http.StatusOK, map[string]any{"conversations": result})
}

func (s *server) loginHandler(w http.ResponseWriter, r *http.Request) {
	var req AuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		return
	}
	if _, ok := s.requireSession(w, r, req.EmployeeID, req.Token); !ok {
		return
	}
	emp, err := s.org.ValidateEmployee(r.Context(), req.EmployeeID, req.Token)
	if err != nil {
		http.Error(w, `{"error":"invalid credentials"}`, http.StatusUnauthorized)
		return
	}
	perms := s.getEmployeePermissions(r.Context(), req.EmployeeID, req.Token)
	history := make([]map[string]string, 0)
	msgs := s.loadChatMessages(req.EmployeeID)
	for _, m := range msgs {
		history = append(history, map[string]string{
			"role":      m.Role,
			"content":   m.Content,
			"timestamp": m.Timestamp.Format(time.RFC3339),
		})
	}
	writeJSON(w, http.StatusOK, AuthResponse{
		EmployeeID:   emp.ID,
		Name:         emp.Name,
		Email:        emp.Email,
		DepartmentID: emp.DepartmentID,
		Designation:  emp.Designation,
		Status:       emp.Status,
		Token:        req.Token,
		Valid:        true,
		Permissions:  perms,
		History:      history,
	})
}

func (s *server) getEmployeePermissions(ctx context.Context, employeeID, token string) []string {
	perms := make([]string, 0)
	for _, p := range knownPermissions {
		has, err := s.org.CheckPermission(ctx, employeeID, p, token)
		if err == nil && has {
			perms = append(perms, p)
		}
	}
	return perms
}

func (s *server) permissionsHandler(w http.ResponseWriter, r *http.Request) {
	var req AuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		return
	}
	if _, ok := s.requireSession(w, r, req.EmployeeID, req.Token); !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"employee_id": req.EmployeeID,
		"permissions": s.getEmployeePermissions(r.Context(), req.EmployeeID, req.Token),
	})
}

func (s *server) chatHandler(w http.ResponseWriter, r *http.Request) {
	var req ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		http.Error(w, `{"error":"prompt is required"}`, http.StatusBadRequest)
		return
	}
	ctx := r.Context()

	if _, ok := s.requireSession(w, r, req.EmployeeID, req.Token); !ok {
		return
	}
	emp, err := s.org.ValidateEmployee(ctx, req.EmployeeID, req.Token)
	if err != nil {
		http.Error(w, `{"error":"authentication failed"}`, http.StatusUnauthorized)
		return
	}
	catalog, err := s.org.ListResources(ctx, req.Token)
	if err != nil {
		http.Error(w, `{"error":"resource catalog unavailable"}`, http.StatusInternalServerError)
		return
	}
	plan := Classify(req.Prompt, emp, catalog)
	plan = RefineWithAI(ctx, s.ai, req.Prompt, emp, catalog, plan)

	resp := ChatResponse{
		EmployeeID:   req.EmployeeID,
		DepartmentID: emp.DepartmentID,
		ResourceID:   plan.ResourceID,
		Operation:    plan.Operation,
		Intent:       plan.Intent,
		TaskType:     plan.TaskType,
		Confidence:   plan.Confidence,
	}
	if plan.NeedsClarification {
		resp.Verdict = "CLARIFY"
		resp.Reason = plan.Reason
		resp.Result = "❓ " + plan.Reason + " Please restate the department or task."
		writeJSON(w, http.StatusOK, resp)
		return
	}

	if plan.TaskType == "conversation" {
		outcome, err := s.runner.Execute(ctx, ExecuteInput{
			Employee: emp, Token: req.Token, Prompt: req.Prompt, Plan: plan,
			History: s.getHistory(emp.ID, req.Token),
		})
		if err == nil {
			resp.Verdict = "ALLOW"
			resp.Result = outcome.Result
			s.appendHistory(emp.ID, req.Token, req.Prompt, outcome.Result, req.ConversationID)
		} else {
			resp.Verdict = "DENY"
			resp.Result = FormatOutcomeError(err)
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	decision, err := s.org.Authorize(ctx, emp.ID, req.Token, plan.ResourceID, plan.Operation, emp.DepartmentID)
	if err != nil {
		http.Error(w, `{"error":"authorization service unavailable"}`, http.StatusInternalServerError)
		return
	}
	resp.Verdict = decision.Verdict
	resp.Reason = decision.Reason

	switch decision.Verdict {
	case "ALLOW":
		outcome, err := s.runner.Execute(ctx, ExecuteInput{
			Employee: emp, Token: req.Token, Prompt: req.Prompt,
			Plan: plan, Decision: decision, History: s.getHistory(emp.ID, req.Token),
		})
		if err != nil {
			resp.Result = FormatOutcomeError(err)
		} else {
			if outcome.CodeProposal != nil {
				planJSON, _ := json.Marshal(plan)
				resultJSON, _ := json.Marshal(outcome)
				if task, err := s.org.CreateChatTask(ctx, &ChatTask{
					EmployeeID: emp.ID, DepartmentID: emp.DepartmentID,
					Prompt: req.Prompt, PlanJSON: string(planJSON),
					Status: "pending", ResultJSON: string(resultJSON),
				}, req.Token); err == nil {
					outcome.TaskID = task.ID
					resp.TaskID = task.ID
				}
			}
			applyOutcome(&resp, outcome)
			s.appendHistory(emp.ID, req.Token, req.Prompt, outcome.Result, req.ConversationID)
		}
	case "REDACT":
		if decision.FieldScope == "" || decision.FieldScope == "none" {
			resp.Verdict = "DENY"
			resp.Result = "❌ Access denied: " + decision.Reason
			break
		}
		outcome, err := s.runner.Execute(ctx, ExecuteInput{
			Employee: emp, Token: req.Token, Prompt: req.Prompt,
			Plan: plan, Decision: decision, History: s.getHistory(emp.ID, req.Token),
		})
		if err != nil {
			resp.Result = FormatOutcomeError(err)
		} else {
			applyOutcome(&resp, outcome)
			s.appendHistory(emp.ID, req.Token, req.Prompt, outcome.Result, req.ConversationID)
		}
	case "DENY":
		resp.Result = "❌ Access denied: " + decision.Reason
	case "REQUIRE_APPROVAL":
		if !decision.Approvable {
			resp.Verdict = "DENY"
			resp.Result = "❌ Access denied: " + decision.Reason
			break
		}
		appr, task, err := s.createApprovalForPlan(ctx, emp, req.Token, req.Prompt, plan, decision.Reason)
		if err != nil {
			resp.Result = "⏸️ Requires approval: " + decision.Reason + " (" + err.Error() + ")"
			break
		}
		resp.ApprovalID = appr.ID
		resp.TaskID = task.ID
		resp.Result = fmt.Sprintf("⏸️ Approval required: %s\n\nRequest **%s** was created for an authorized approver to review. No restricted data was shown and your task will resume automatically after approval.",
			decision.Reason, appr.ID)
	default:
		resp.Result = "❌ Unknown verdict: " + decision.Verdict
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) createApprovalForPlan(ctx context.Context, emp *Employee, token, prompt string, plan ToolPlan, decisionReason string) (*Approval, *ChatTask, error) {
	planJSON, err := json.Marshal(plan)
	if err != nil {
		return nil, nil, fmt.Errorf("could not serialize task plan")
	}
	task, err := s.org.CreateChatTask(ctx, &ChatTask{
		EmployeeID: emp.ID, DepartmentID: emp.DepartmentID,
		Prompt: prompt, PlanJSON: string(planJSON), Status: "pending",
	}, token)
	if err != nil {
		return nil, nil, fmt.Errorf("could not persist pending task: %v", err)
	}
	reason := fmt.Sprintf("Requester %s (%s) requested %s on resource %s; reason: %s; prompt: %s",
		emp.ID, emp.DepartmentID, plan.Operation, plan.ResourceID, decisionReason, prompt)
	appr, err := s.org.CreateApprovalRequest(ctx, map[string]string{
		"employee_id": emp.ID, "resource_id": plan.ResourceID, "operation": plan.Operation,
		"reason": reason, "requested_by": emp.ID, "task_id": task.ID,
	}, token)
	if err != nil {
		return nil, nil, fmt.Errorf("approval creation failed: %v", err)
	}
	_, _ = s.org.UpdateChatTask(ctx, task.ID, map[string]string{"approval_id": appr.ID}, token)
	return appr, task, nil
}

func applyOutcome(resp *ChatResponse, out *ExecutionOutcome) {
	resp.Result = out.Result
	resp.DataResult = out.DataResult
	resp.CodeProposal = out.CodeProposal
	resp.ApplyResult = out.ApplyResult
	resp.TestResult = out.TestResult
	resp.Resumed = out.Resumed
	if out.ApprovalID != "" {
		resp.ApprovalID = out.ApprovalID
	}
	if out.TaskID != "" {
		resp.TaskID = out.TaskID
	}
}

func (s *server) listApprovalsHandler(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, r.URL.Query().Get("employee_id"), r.URL.Query().Get("token")); !ok {
		return
	}
	approvals, err := s.org.ListApprovals(r.Context(),
		r.URL.Query().Get("employee_id"), r.URL.Query().Get("status"), r.URL.Query().Get("token"))
	if err != nil {
		http.Error(w, `{"error":"failed to list approvals"}`, http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approvals": approvals, "total": len(approvals)})
}

func (s *server) createApprovalHandler(w http.ResponseWriter, r *http.Request) {
	var req ApprovalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	if _, ok := s.requireSession(w, r, req.EmployeeID, req.Token); !ok {
		return
	}
	emp, err := s.org.ValidateEmployee(ctx, req.EmployeeID, req.Token)
	if err != nil {
		http.Error(w, `{"error":"authentication failed"}`, http.StatusUnauthorized)
		return
	}
	has, err := s.org.CheckPermission(ctx, req.EmployeeID, "approval:manage", req.Token)
	if err != nil || !has {
		http.Error(w, `{"error":"insufficient permissions: employee lacks approval:manage"}`, http.StatusForbidden)
		return
	}
	req.DepartmentID = emp.DepartmentID
	req.RequestedBy = req.EmployeeID
	appr, err := s.org.CreateApprovalManage(ctx, map[string]string{
		"employee_id": req.EmployeeID, "resource_id": req.ResourceID, "operation": req.Operation,
		"department_id": req.DepartmentID, "reason": req.Reason, "requested_by": req.RequestedBy,
	}, req.Token)
	if err != nil {
		http.Error(w, `{"error":"failed to create approval request"}`, http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"approval": appr})
}

func (s *server) approveHandler(w http.ResponseWriter, r *http.Request) {
	approvalID := mux.Vars(r)["id"]
	var req ApproveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	if req.ApproverID == "" {
		http.Error(w, `{"error":"approver_id is required"}`, http.StatusBadRequest)
		return
	}
	if _, ok := s.requireSession(w, r, req.ApproverID, req.Token); !ok {
		return
	}
	has, err := s.org.CheckPermission(ctx, req.ApproverID, "approval:manage", req.Token)
	if err != nil || !has {
		http.Error(w, `{"error":"insufficient permissions: employee lacks approval:manage"}`, http.StatusForbidden)
		return
	}
	if _, err := s.org.ValidateEmployee(ctx, req.ApproverID, req.Token); err != nil {
		http.Error(w, `{"error":"approver authentication failed"}`, http.StatusUnauthorized)
		return
	}
	if err := s.org.Approve(ctx, approvalID, req.ApproverID, req.Token); err != nil {
		http.Error(w, `{"error":"failed to approve request: `+err.Error()+`"}`, http.StatusBadRequest)
		return
	}
	task, err := s.org.GetChatTaskByApproval(ctx, approvalID, req.Token)
	if task != nil && !isTerminalTask(task.Status) {
		_, _ = s.org.UpdateChatTask(ctx, task.ID, map[string]string{"status": "approved"}, req.Token)
	}
	outcome, err := s.runner.ResumeApprovedTask(ctx, approvalID, req.Token)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "approved", "approval_id": approvalID, "task_id": taskIDOrEmpty(task),
			"resumed": false, "execution_error": err.Error(),
		})
		return
	}
	if task != nil {
		s.appendHistory(task.EmployeeID, req.Token, task.Prompt, outcome.Result, "")
	}
	approverName := req.ApproverID
	if emp, err := s.org.ValidateEmployee(ctx, req.ApproverID, req.Token); err == nil && emp.Name != "" {
		approverName = emp.Name
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "approved", "approval_id": approvalID, "task_id": outcome.TaskID,
		"approved_by": req.ApproverID, "approved_by_name": approverName,
		"resumed": true, "result": outcome.Result, "data_result": outcome.DataResult,
		"code_proposal": outcome.CodeProposal, "test_result": outcome.TestResult,
	})
}

func (s *server) rejectHandler(w http.ResponseWriter, r *http.Request) {
	approvalID := mux.Vars(r)["id"]
	var req RejectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	if _, ok := s.requireSession(w, r, req.ApproverID, req.Token); !ok {
		return
	}
	has, err := s.org.CheckPermission(ctx, req.ApproverID, "approval:manage", req.Token)
	if err != nil || !has {
		http.Error(w, `{"error":"insufficient permissions: employee lacks approval:manage"}`, http.StatusForbidden)
		return
	}
	if err := s.org.Reject(ctx, approvalID, req.ApproverID, req.Reason, req.Token); err != nil {
		http.Error(w, `{"error":"failed to reject request: `+err.Error()+`"}`, http.StatusBadRequest)
		return
	}
	if task, err := s.org.GetChatTaskByApproval(ctx, approvalID, req.Token); err == nil && task != nil {
		_, _ = s.org.UpdateChatTask(ctx, task.ID, map[string]string{"status": "rejected", "error": req.Reason}, req.Token)
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "rejected", "approval_id": approvalID})
}

func (s *server) getTaskHandler(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	token := r.URL.Query().Get("token")
	session, ok := s.requireSession(w, r, "", token)
	if !ok {
		return
	}
	task, err := s.org.GetChatTask(r.Context(), id, token)
	if err != nil || task == nil || (task.EmployeeID != session.EmployeeID && session.EmployeeID != "") {
		http.Error(w, `{"error":"task not found"}`, http.StatusNotFound)
		return
	}
	var outcome *ExecutionOutcome
	if task.ResultJSON != "" {
		_ = json.Unmarshal([]byte(task.ResultJSON), &outcome)
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task, "outcome": outcome})
}

func (s *server) applyTaskHandler(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var req struct {
		EmployeeID string `json:"employee_id"`
		Token      string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	if _, ok := s.requireSession(w, r, req.EmployeeID, req.Token); !ok {
		return
	}
	emp, err := s.org.ValidateEmployee(ctx, req.EmployeeID, req.Token)
	if err != nil {
		http.Error(w, `{"error":"authentication failed"}`, http.StatusUnauthorized)
		return
	}
	task, err := s.org.GetChatTask(ctx, id, req.Token)
	if err != nil || task == nil || task.EmployeeID != emp.ID {
		http.Error(w, `{"error":"task not found or not owned by employee"}`, http.StatusNotFound)
		return
	}
	var outcome ExecutionOutcome
	if err := json.Unmarshal([]byte(task.ResultJSON), &outcome); err != nil || outcome.CodeProposal == nil {
		http.Error(w, `{"error":"task has no code proposal to apply"}`, http.StatusBadRequest)
		return
	}
	decision, err := s.org.Authorize(ctx, emp.ID, req.Token, "res-source-code", "WRITE", emp.DepartmentID)
	if err != nil || decision.Verdict != "ALLOW" {
		http.Error(w, `{"error":"write authorization required before applying changes"}`, http.StatusForbidden)
		return
	}
	if _, err := validateWorkspacePath(s.cfg.WorkspaceRoot, outcome.CodeProposal.TargetFile); err != nil {
		http.Error(w, `{"error":"invalid workspace path"}`, http.StatusBadRequest)
		return
	}
	applied, err := applyWorkspaceFile(s.cfg.WorkspaceRoot, outcome.CodeProposal)
	if err != nil {
		http.Error(w, `{"error":"apply failed: `+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}
	outcome.ApplyResult = applied
	raw, _ := json.Marshal(outcome)
	_, _ = s.org.UpdateChatTask(ctx, id, map[string]string{"result_json": string(raw)}, req.Token)
	_ = s.org.AppendAudit(ctx, emp.ID, "res-source-code", "WRITE", "ALLOW",
		fmt.Sprintf("applied code change to %s (%d bytes)", applied.TargetFile, applied.Bytes), req.Token)
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "applied", "apply_result": applied, "task_id": id,
	})

	// Run genuine allowlisted validation after a confirmed apply.
	spec, err := testForCommand("login_validation", s.cfg.RepoRoot)
	if err == nil {
		if res, runErr := runAllowlistedTest(ctx, spec); runErr == nil {
			_ = s.org.AppendAudit(ctx, emp.ID, "res-source-code", "READ", "ALLOW",
				fmt.Sprintf("post-apply validation passed=%v command=%s", res.Passed, res.Command), req.Token)
		}
	}
}

func (s *server) listResourcesHandler(w http.ResponseWriter, r *http.Request) {
	resources, err := s.org.ListResources(r.Context(), r.URL.Query().Get("token"))
	if err != nil {
		http.Error(w, `{"error":"failed to fetch resources"}`, http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resources": resources})
}

func (s *server) getResourceHandler(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	resources, err := s.org.ListResources(r.Context(), r.URL.Query().Get("token"))
	if err != nil {
		http.Error(w, `{"error":"failed to fetch resources"}`, http.StatusInternalServerError)
		return
	}
	for _, res := range resources {
		if res.ID == id {
			writeJSON(w, http.StatusOK, map[string]any{"resource": res})
			return
		}
	}
	http.Error(w, `{"error":"resource not found"}`, http.StatusNotFound)
}

func (s *server) searchResourcesHandler(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(r.URL.Query().Get("q"))
	resources, err := s.org.ListResources(r.Context(), r.URL.Query().Get("token"))
	if err != nil {
		http.Error(w, `{"error":"failed to fetch resources"}`, http.StatusInternalServerError)
		return
	}
	filtered := make([]ResourceInfo, 0)
	for _, res := range resources {
		if strings.Contains(strings.ToLower(res.Name), q) ||
			strings.Contains(strings.ToLower(res.Description), q) ||
			strings.Contains(strings.ToLower(res.ID), q) {
			filtered = append(filtered, res)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"query": q, "total": len(filtered), "resources": filtered})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func taskIDOrEmpty(t *ChatTask) string {
	if t == nil {
		return ""
	}
	return t.ID
}

func isTerminalTask(status string) bool {
	switch status {
	case "completed", "failed", "rejected", "expired", "revoked":
		return true
	default:
		return false
	}
}

