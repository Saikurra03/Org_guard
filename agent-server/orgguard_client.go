// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Employee struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Email        string   `json:"email,omitempty"`
	DepartmentID string   `json:"department_id,omitempty"`
	Designation  string   `json:"designation,omitempty"`
	Status       string   `json:"status,omitempty"`
	Permissions  []string `json:"permissions,omitempty"`
}

type Department struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type ResourceInfo struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Description     string `json:"description,omitempty"`
	Type            string `json:"type"`
	OwnerDepartment string `json:"owner_department_id"`
	Sensitivity     string `json:"sensitivity"`
}

type AuthDecision struct {
	Verdict      string `json:"verdict"`
	Reason       string `json:"reason"`
	EmployeeID   string `json:"employee_id"`
	ResourceID   string `json:"resource_id"`
	Operation    string `json:"operation"`
	DepartmentID string `json:"department_id"`
	EvaluatedAt  string `json:"evaluated_at"`
	RowScope     string `json:"row_scope,omitempty"`
	FieldScope   string `json:"field_scope,omitempty"`
	Approvable   bool   `json:"approvable,omitempty"`
	PolicyID     string `json:"policy_id,omitempty"`
	PolicyNumber int    `json:"policy_version_number,omitempty"`
}

type Approval struct {
	ID           string `json:"id"`
	EmployeeID   string `json:"employee_id"`
	ResourceID   string `json:"resource_id"`
	Operation    string `json:"operation"`
	DepartmentID string `json:"department_id,omitempty"`
	Reason       string `json:"reason"`
	Status       string `json:"status"`
	RequestedBy  string `json:"requested_by"`
	ApprovedBy   string `json:"approved_by,omitempty"`
	RejectedBy   string `json:"rejected_by,omitempty"`
	CreatedAt    string `json:"created_at"`
}

type ChatTask struct {
	ID           string `json:"id"`
	ApprovalID   string `json:"approval_id,omitempty"`
	EmployeeID   string `json:"employee_id"`
	DepartmentID string `json:"department_id"`
	Prompt       string `json:"prompt"`
	PlanJSON     string `json:"plan_json"`
	Status       string `json:"status"`
	ResultJSON   string `json:"result_json,omitempty"`
	Error        string `json:"error,omitempty"`
	CreatedAt    string `json:"created_at,omitempty"`
	UpdatedAt    string `json:"updated_at,omitempty"`
}

type DataQueryRequest struct {
	EmployeeID  string            `json:"employee_id"`
	ResourceID  string            `json:"resource_id"`
	Operation   string            `json:"operation"`
	Dataset     string            `json:"dataset"`
	Aggregation string            `json:"aggregation,omitempty"`
	SortBy      string            `json:"sort_by,omitempty"`
	SortDir     string            `json:"sort_dir,omitempty"`
	Filters     map[string]string `json:"filters,omitempty"`
	Limit       int               `json:"limit,omitempty"`
}

type SessionInfo struct {
	Authenticated bool   `json:"authenticated"`
	Bound         bool   `json:"bound"`
	EmployeeID    string `json:"employee_id"`
	EmployeeName  string `json:"employee_name"`
	DepartmentID  string `json:"department_id"`
	Designation   string `json:"designation"`
	CanApprove    bool   `json:"can_approve"`
}

type DataQueryResult struct {
	Verdict         string           `json:"verdict"`
	Reason          string           `json:"reason"`
	ResourceID      string           `json:"resource_id"`
	Dataset         string           `json:"dataset"`
	Aggregation     string           `json:"aggregation,omitempty"`
	Columns         []string         `json:"columns"`
	Rows            []map[string]any `json:"rows"`
	RedactedColumns []string         `json:"redacted_columns,omitempty"`
}

// OrgGuardClient talks to the OrgGuard ABAC API over authenticated HTTP.
type OrgGuardClient struct {
	base   string
	client *http.Client
	mu     sync.RWMutex
	cache  map[string][]ResourceInfo
	cached time.Time
}

func newOrgGuardClient(base string) *OrgGuardClient {
	return &OrgGuardClient{
		base:   strings.TrimRight(base, "/"),
		client: &http.Client{Timeout: 15 * time.Second},
		cache:  make(map[string][]ResourceInfo),
	}
}

func (c *OrgGuardClient) do(ctx context.Context, method, path, token string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("marshal request: %w", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return resp.StatusCode, raw, err
}

func (c *OrgGuardClient) SessionIdentity(ctx context.Context, token string) (*SessionInfo, error) {
	code, raw, err := c.do(ctx, http.MethodGet, "/api/v1/orgguard/session", token, nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("session unavailable (%d)", code)
	}
	var s SessionInfo
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func (c *OrgGuardClient) ValidateEmployee(ctx context.Context, employeeID, token string) (*Employee, error) {
	code, raw, err := c.do(ctx, http.MethodGet, "/api/v1/orgguard/employees/"+url.PathEscape(employeeID), token, nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("employee not found or unauthorized")
	}
	var resp struct {
		Employee Employee `json:"employee"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return &resp.Employee, nil
}

func (c *OrgGuardClient) GetDepartment(ctx context.Context, id, token string) (*Department, error) {
	code, raw, err := c.do(ctx, http.MethodGet, "/api/v1/orgguard/departments/"+url.PathEscape(id), token, nil)
	if err != nil || code != http.StatusOK {
		return nil, err
	}
	var resp struct {
		Department Department `json:"department"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return &resp.Department, nil
}

func (c *OrgGuardClient) ListResources(ctx context.Context, token string) ([]ResourceInfo, error) {
	c.mu.RLock()
	if time.Since(c.cached) < 20*time.Second && len(c.cache[token]) > 0 {
		out := append([]ResourceInfo(nil), c.cache[token]...)
		c.mu.RUnlock()
		return out, nil
	}
	c.mu.RUnlock()
	code, raw, err := c.do(ctx, http.MethodGet, "/api/v1/orgguard/resources", token, nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("resource listing failed with status %d", code)
	}
	var resp struct {
		Resources []ResourceInfo `json:"resources"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.cache[token] = resp.Resources
	c.cached = time.Now()
	c.mu.Unlock()
	return resp.Resources, nil
}

func (c *OrgGuardClient) Authorize(ctx context.Context, employeeID, token, resourceID, operation, departmentID string) (*AuthDecision, error) {
	return c.AuthorizeWithApproval(ctx, "", employeeID, token, resourceID, operation, departmentID)
}

func (c *OrgGuardClient) AuthorizeWithApproval(ctx context.Context, approvalID, employeeID, token, resourceID, operation, departmentID string) (*AuthDecision, error) {
	body := map[string]string{
		"employee_id": employeeID,
		"resource_id": resourceID,
		"operation":   operation,
	}
	if departmentID != "" {
		body["department_id"] = departmentID
	}
	if approvalID != "" {
		body["approval_id"] = approvalID
	}
	code, raw, err := c.do(ctx, http.MethodPost, "/api/v1/orgguard/authorize", token, body)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("authorization failed with status %d", code)
	}
	var resp struct {
		Decision AuthDecision `json:"decision"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return &resp.Decision, nil
}

func (c *OrgGuardClient) CheckPermission(ctx context.Context, employeeID, permission, token string) (bool, error) {
	code, raw, err := c.do(ctx, http.MethodPost, "/api/v1/orgguard/permissions/check", token,
		map[string]string{"employee_id": employeeID, "permission_id": permission})
	if err != nil || code != http.StatusOK {
		return false, err
	}
	var resp struct {
		HasPermission bool `json:"has_permission"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return false, err
	}
	return resp.HasPermission, nil
}

func (c *OrgGuardClient) ListApprovals(ctx context.Context, employeeID, status, token string) ([]Approval, error) {
	q := url.Values{}
	if employeeID != "" {
		q.Set("employee_id", employeeID)
	}
	if status != "" {
		q.Set("status", status)
	}
	path := "/api/v1/orgguard/approvals"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	code, raw, err := c.do(ctx, http.MethodGet, path, token, nil)
	if err != nil || code != http.StatusOK {
		return nil, err
	}
	var resp struct {
		Approvals []Approval `json:"approvals"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return resp.Approvals, nil
}

func (c *OrgGuardClient) CreateApprovalRequest(ctx context.Context, req map[string]string, token string) (*Approval, error) {
	code, raw, err := c.do(ctx, http.MethodPost, "/api/v1/orgguard/approval-requests", token, req)
	if err != nil {
		return nil, err
	}
	if code != http.StatusCreated && code != http.StatusOK {
		return nil, fmt.Errorf("approval request creation failed (%d): %s", code, strings.TrimSpace(string(raw)))
	}
	var resp struct {
		Approval Approval `json:"approval"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return &resp.Approval, nil
}

func (c *OrgGuardClient) CreateApprovalManage(ctx context.Context, req map[string]string, token string) (*Approval, error) {
	code, raw, err := c.do(ctx, http.MethodPost, "/api/v1/orgguard/approvals", token, req)
	if err != nil {
		return nil, err
	}
	if code != http.StatusCreated && code != http.StatusOK {
		return nil, fmt.Errorf("approval creation failed (%d): %s", code, strings.TrimSpace(string(raw)))
	}
	var resp struct {
		Approval Approval `json:"approval"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return &resp.Approval, nil
}

func (c *OrgGuardClient) Approve(ctx context.Context, approvalID, approverID, token string) error {
	code, raw, err := c.do(ctx, http.MethodPost, "/api/v1/orgguard/approvals/"+url.PathEscape(approvalID)+"/approve", token,
		map[string]string{"approver_id": approverID})
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("approval failed (%d): %s", code, strings.TrimSpace(string(raw)))
	}
	return nil
}

func (c *OrgGuardClient) Reject(ctx context.Context, approvalID, approverID, reason, token string) error {
	code, raw, err := c.do(ctx, http.MethodPost, "/api/v1/orgguard/approvals/"+url.PathEscape(approvalID)+"/reject", token,
		map[string]string{"approver_id": approverID, "reason": reason})
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("rejection failed (%d): %s", code, strings.TrimSpace(string(raw)))
	}
	return nil
}

func (c *OrgGuardClient) CreateChatTask(ctx context.Context, t *ChatTask, token string) (*ChatTask, error) {
	code, raw, err := c.do(ctx, http.MethodPost, "/api/v1/orgguard/chat-tasks", token, t)
	if err != nil {
		return nil, err
	}
	if code != http.StatusCreated && code != http.StatusOK {
		return nil, fmt.Errorf("create chat task failed (%d): %s", code, strings.TrimSpace(string(raw)))
	}
	var resp struct {
		Task ChatTask `json:"task"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return &resp.Task, nil
}

func (c *OrgGuardClient) GetChatTask(ctx context.Context, id, token string) (*ChatTask, error) {
	code, raw, err := c.do(ctx, http.MethodGet, "/api/v1/orgguard/chat-tasks/"+url.PathEscape(id), token, nil)
	if err != nil || code != http.StatusOK {
		return nil, err
	}
	var resp struct {
		Task ChatTask `json:"task"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return &resp.Task, nil
}

func (c *OrgGuardClient) GetChatTaskByApproval(ctx context.Context, approvalID, token string) (*ChatTask, error) {
	code, raw, err := c.do(ctx, http.MethodGet, "/api/v1/orgguard/chat-tasks?employee_id=&status=", token, nil)
	if err != nil || code != http.StatusOK {
		return nil, err
	}
	var resp struct {
		Tasks []ChatTask `json:"tasks"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	for i := range resp.Tasks {
		if resp.Tasks[i].ApprovalID == approvalID {
			return &resp.Tasks[i], nil
		}
	}
	return nil, nil
}

func (c *OrgGuardClient) UpdateChatTask(ctx context.Context, id string, patch map[string]string, token string) (*ChatTask, error) {
	code, raw, err := c.do(ctx, http.MethodPatch, "/api/v1/orgguard/chat-tasks/"+url.PathEscape(id), token, patch)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("update chat task failed (%d): %s", code, strings.TrimSpace(string(raw)))
	}
	var resp struct {
		Task ChatTask `json:"task"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return &resp.Task, nil
}

func (c *OrgGuardClient) QueryData(ctx context.Context, q *DataQueryRequest, token string) (*DataQueryResult, error) {
	code, raw, err := c.do(ctx, http.MethodPost, "/api/v1/orgguard/data/query", token, q)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("authorized data query denied (%d): %s", code, strings.TrimSpace(string(raw)))
	}
	var res DataQueryResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (c *OrgGuardClient) AppendAudit(ctx context.Context, employeeID, resourceID, operation, decision, reason, token string) error {
	code, _, err := c.do(ctx, http.MethodPost, "/api/v1/orgguard/audit/entries", token, map[string]string{
		"employee_id": employeeID, "resource_id": resourceID, "operation": operation,
		"decision": decision, "reason": reason, "source": "agent_execution",
	})
	if err != nil {
		return err
	}
	if code != http.StatusCreated && code != http.StatusOK {
		return fmt.Errorf("audit entry failed with status %d", code)
	}
	return nil
}
