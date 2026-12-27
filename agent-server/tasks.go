// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ExecutionOutcome is the persisted and UI-visible result of an authorized task.
type ExecutionOutcome struct {
	Verdict      string           `json:"verdict"`
	Result       string           `json:"result"`
	DataResult   *DataQueryResult `json:"data_result,omitempty"`
	CodeProposal *CodeProposal    `json:"code_proposal,omitempty"`
	ApplyResult  *ApplyResult     `json:"apply_result,omitempty"`
	TestResult   *ExecutionResult `json:"test_result,omitempty"`
	ApprovalID   string           `json:"approval_id,omitempty"`
	TaskID       string           `json:"task_id,omitempty"`
	Resumed      bool             `json:"resumed,omitempty"`
}

type ExecuteInput struct {
	Employee   *Employee
	Token      string
	Prompt     string
	Plan       ToolPlan
	Decision   *AuthDecision
	ApprovalID string
	TaskID     string
	Resumed    bool
	History    []Turn
}

// TaskRunner performs authorized data retrieval, controlled test execution,
// code generation and AI-assisted departmental answers.
type TaskRunner struct {
	org          *OrgGuardClient
	ai           AIProvider
	config       Config
	ServiceToken string
}

func newTaskRunner(org *OrgGuardClient, ai AIProvider, cfg Config) *TaskRunner {
	return &TaskRunner{org: org, ai: ai, config: cfg}
}

func (tr *TaskRunner) Execute(ctx context.Context, in ExecuteInput) (*ExecutionOutcome, error) {
	out := &ExecutionOutcome{
		Verdict:    "ALLOW",
		ApprovalID: in.ApprovalID,
		TaskID:     in.TaskID,
		Resumed:    in.Resumed,
	}
	pc := promptContext{
		Employee: in.Employee,
		Plan:     in.Plan,
		Decision: in.Decision,
	}

	if dept, err := tr.org.GetDepartment(ctx, in.Employee.DepartmentID, in.Token); err == nil && dept != nil {
		pc.DepartmentName = dept.Name
	} else {
		pc.DepartmentName = personaFor(in.Employee.DepartmentID).Name
	}

	if in.Plan.TaskType == "conversation" {
		out.Result = fmt.Sprintf("Hello%s! I'm your OrgGuard %s assistant. I can help with authorized departmental tasks — querying employee records, calculating salaries, generating code, running tests, and requesting approval for restricted actions. What would you like to do?",
			optionalName(in.Employee.Name), personaFor(in.Employee.DepartmentID).Name)
		return out, nil
	}

	if in.Plan.Dataset != "" && in.Decision != nil &&
		(in.Decision.Verdict == "ALLOW" || in.Decision.Verdict == "REDACT") {
		q := &DataQueryRequest{
			EmployeeID:  in.Employee.ID,
			ResourceID:  in.Plan.ResourceID,
			Operation:   in.Plan.Operation,
			Dataset:     in.Plan.Dataset,
			Aggregation: in.Plan.Aggregation,
			SortBy:      in.Plan.SortBy,
			SortDir:     in.Plan.SortDir,
			Filters:     in.Plan.Filters,
			Limit:       in.Plan.Limit,
		}
		if q.Limit == 0 {
			q.Limit = 25
		}
		if dataRes, err := tr.org.QueryData(ctx, q, in.Token); err == nil {
			out.DataResult = dataRes
			pc.DataResult = dataRes
		} else {
			out.Result = fmt.Sprintf("❌ Authorized data retrieval failed: %v", err)
			return out, nil
		}
	}

	if in.Plan.TaskType == "testing" && in.Plan.TestCommand != "" {
		spec, err := testForCommand(in.Plan.TestCommand, tr.config.RepoRoot)
		if err == nil {
			res, runErr := runAllowlistedTest(ctx, spec)
			if runErr != nil {
				out.Result = fmt.Sprintf("❌ Test execution error: %v", runErr)
				return out, nil
			}
			out.TestResult = res
			pc.ExecutionResult = res
		}
	}

	if in.Plan.TaskType == "dev_code" {
		proposal, err := generateCode(ctx, tr.ai, pc, in.Prompt)
		if err != nil {
			out.Result = fmt.Sprintf("❌ Code generation failed: %v", err)
			return out, nil
		}
		if proposal.Content == "" {
			out.Result = "❌ Code generation returned no usable file content."
			return out, nil
		}
		// Verify path containment before showing the proposal.
		if _, err := validateWorkspacePath(tr.config.WorkspaceRoot, proposal.TargetFile); err != nil {
			out.Result = "❌ Generated target rejected: " + err.Error()
			return out, nil
		}
		out.CodeProposal = proposal
		pc.ExecutionResult = &ExecutionResult{
			Command:  "code_generate",
			ExitCode: 0,
			Passed:   true,
			Summary:  fmt.Sprintf("Generated diff for %s (not yet applied)", proposal.TargetFile),
			Output:   proposal.Diff,
		}
		// Approval-gated deployment executes a genuine allowlisted verification.
		if in.Resumed && in.Plan.ResourceID == "res-deploy-pipeline" {
			spec, err := testForCommand("login_validation", tr.config.RepoRoot)
			if err == nil {
				if res, runErr := runAllowlistedTest(ctx, spec); runErr == nil {
					out.TestResult = res
				}
			}
		}
	}

	answer, err := tr.ai.Complete(ctx, buildSystemPrompt(pc), in.History, in.Prompt)
	if err != nil {
		if out.CodeProposal != nil || out.DataResult != nil || out.TestResult != nil {
			out.Result = "⚠️ The AI provider is temporarily unavailable — showing verified results only.\n\n" + verifiedSummary(out)
			return out, nil
		}
		out.Result = "❌ AI response unavailable: " + err.Error()
		return out, nil
	}
	out.Result = answer
	return out, nil
}

// ResumeApprovedTask re-authorizes and executes the original chat request
// correlated with an APR-XXXX approval. It refuses duplicate execution.
func (tr *TaskRunner) ResumeApprovedTask(ctx context.Context, approvalID, token string) (*ExecutionOutcome, error) {
	task, err := tr.org.GetChatTaskByApproval(ctx, approvalID, token)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, fmt.Errorf("no pending chat task correlated with %s", approvalID)
	}
	if task.Status != "approved" && task.Status != "pending" {
		return nil, fmt.Errorf("task %s cannot be resumed from status %q", task.ID, task.Status)
	}
	claim, err := tr.org.UpdateChatTask(ctx, task.ID, map[string]string{"status": "running"}, token)
	if err != nil {
		return nil, fmt.Errorf("duplicate or invalid resume blocked: %w", err)
	}

	var plan ToolPlan
	if err := json.Unmarshal([]byte(task.PlanJSON), &plan); err != nil {
		_ = tr.failTask(ctx, task.ID, token, err)
		return nil, err
	}
	serviceResume := tr.ServiceToken != "" && token == tr.ServiceToken
	var emp *Employee
	if serviceResume {
		emp = &Employee{ID: task.EmployeeID, DepartmentID: task.DepartmentID}
	} else {
		emp, err = tr.org.ValidateEmployee(ctx, task.EmployeeID, token)
		if err != nil {
			_ = tr.failTask(ctx, task.ID, token, err)
			return nil, err
		}
	}
	decision, err := tr.org.AuthorizeWithApproval(ctx, approvalID, emp.ID, token, plan.ResourceID, plan.Operation, emp.DepartmentID)
	if err != nil {
		_ = tr.failTask(ctx, task.ID, token, err)
		return nil, err
	}
	if decision.Verdict != "ALLOW" {
		msg := fmt.Sprintf("re-authorization did not permit execution: %s (%s)", decision.Verdict, decision.Reason)
		_, _ = tr.org.UpdateChatTask(ctx, task.ID, map[string]string{"status": "failed", "error": msg}, token)
		return &ExecutionOutcome{Verdict: decision.Verdict, Result: "❌ " + msg, ApprovalID: approvalID, TaskID: task.ID, Resumed: true}, nil
	}

	outcome, err := tr.Execute(ctx, ExecuteInput{
		Employee:   emp,
		Token:      token,
		Prompt:     task.Prompt,
		Plan:       plan,
		Decision:   decision,
		ApprovalID: approvalID,
		TaskID:     task.ID,
		Resumed:    true,
	})
	if err != nil {
		_ = tr.failTask(ctx, task.ID, token, err)
		return nil, err
	}
	raw, _ := json.Marshal(outcome)
	if _, err := tr.org.UpdateChatTask(ctx, claim.ID, map[string]string{
		"status": "completed", "result_json": string(raw),
	}, token); err != nil {
		return nil, err
	}
	_ = tr.org.AppendAudit(ctx, emp.ID, plan.ResourceID, plan.Operation, "ALLOW",
		fmt.Sprintf("approved task %s resumed and executed via %s", task.ID, approvalID), token)
	return outcome, nil
}

func optionalName(name string) string {
	if name == "" {
		return ""
	}
	return ", " + name
}

func verifiedSummary(out *ExecutionOutcome) string {
	var parts []string
	if out.CodeProposal != nil {
		parts = append(parts, fmt.Sprintf("Generated `%s` and prepared it for your review below.", out.CodeProposal.TargetFile))
	}
	if out.DataResult != nil {
		parts = append(parts, fmt.Sprintf("Authorized query on `%s` returned %d row(s) (verdict: %s).",
			out.DataResult.Dataset, len(out.DataResult.Rows), out.DataResult.Verdict))
	}
	if out.TestResult != nil {
		status := "PASS"
		if !out.TestResult.Passed {
			status = "FAIL"
		}
		parts = append(parts, fmt.Sprintf("Test `%s`: %s.", out.TestResult.Command, status))
	}
	return strings.Join(parts, "\n\n")
}

func (tr *TaskRunner) failTask(ctx context.Context, taskID, token string, cause error) error {
	_, err := tr.org.UpdateChatTask(ctx, taskID, map[string]string{
		"status": "failed", "error": cause.Error(),
	}, token)
	return err
}

// FormatOutcomeError turns a runner error into a safe user-facing message.
func FormatOutcomeError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if strings.Contains(msg, "already running") || strings.Contains(msg, "already") {
		return "⏸️ This approved task has already been executed."
	}
	return "❌ Execution failed: " + msg
}
