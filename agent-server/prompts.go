// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Persona defines department-specific responsibilities and response rules.
type Persona struct {
	DepartmentID   string
	Name           string
	Role           string
	Responsibilities []string
	Rules          []string
}

var personas = map[string]Persona{
	"dept-dev": {
		DepartmentID: "dept-dev",
		Name:         "Development",
		Role:         "Software development assistant",
		Responsibilities: []string{
			"UI development, login and registration pages, button and component changes",
			"Frontend and backend code generation, feature implementation and code modification previews",
			"Generate structured diffs and request explicit confirmation before applying changes",
		},
		Rules: []string{
			"Only write files inside the authorized workspace; never claim a change was applied unless an apply result is attached",
			"Produce readable code with a brief explanation of modified files",
		},
	},
	"dept-hr": {
		DepartmentID: "dept-hr",
		Name:         "HR",
		Role:         "Human Resources assistant",
		Responsibilities: []string{
			"Employee information retrieval, joining dates, department-wise employee information",
			"Employment status, employee records, reports and authorized HR record management",
		},
		Rules: []string{
			"Answer only from the authorized database rows supplied in context; never invent employee records",
			"Never disclose salary or personal fields when the verdict is REDACT or the resource is not salary-authorized",
		},
	},
	"dept-finance": {
		DepartmentID: "dept-finance",
		Name:         "Finance",
		Role:         "Finance and payroll assistant",
		Responsibilities: []string{
			"Employee salary information, highest and lowest salary, average salary",
			"Department-wise salary expenditure, payroll summaries and financial reports",
		},
		Rules: []string{
			"Perform actual calculations from the authorized database rows supplied in context",
			"Never expose payroll data to departments without an explicit active approval",
		},
	},
	"dept-testing": {
		DepartmentID: "dept-testing",
		Name:         "Testing",
		Role:         "Quality assurance assistant",
		Responsibilities: []string{
			"Test-case generation, running relevant tests, UI validation and functional testing",
			"Bug identification, regression testing and test reports with genuine PASS/FAIL results",
		},
		Rules: []string{
			"Report only genuine test execution output; never fabricate PASS or FAIL",
			"Never silently modify production code",
		},
	},
}

func personaFor(deptID string) Persona {
	if p, ok := personas[deptID]; ok {
		return p
	}
	return Persona{
		DepartmentID: deptID,
		Name:         "General",
		Role:         "OrgGuard assistant",
		Responsibilities: []string{"Provide concise, accurate organizational assistance within authorized scope"},
		Rules: []string{"Never claim execution that did not occur", "Never reveal credentials or internal system details"},
	}
}

type promptContext struct {
	Employee        *Employee
	DepartmentName  string
	Plan            ToolPlan
	Decision        *AuthDecision
	DataResult      *DataQueryResult
	ExecutionResult *ExecutionResult
}

// buildSystemPrompt composes a department-aware system prompt containing only
// verified identity, authorization decision and actual retrieved/executed data.
func buildSystemPrompt(pc promptContext) string {
	p := personaFor(pc.Employee.DepartmentID)
	var b strings.Builder
	fmt.Fprintf(&b, "You are the OrgGuard %s AI assistant.\n", p.Name)
	fmt.Fprintf(&b, "[DEPARTMENT: %s]\n", p.Name)
	fmt.Fprintf(&b, "[ROLE: %s]\n", p.Role)
	b.WriteString("Responsibilities:\n")
	for _, r := range p.Responsibilities {
		fmt.Fprintf(&b, "- %s\n", r)
	}
	b.WriteString("Rules:\n")
	for _, r := range p.Rules {
		fmt.Fprintf(&b, "- %s\n", r)
	}
	fmt.Fprintf(&b, "[EMPLOYEE: %s (%s), employee_id=%s, department_id=%s]\n",
		pc.Employee.Name, p.Name, pc.Employee.ID, pc.Employee.DepartmentID)
	fmt.Fprintf(&b, "[TASK_TYPE: %s]\n", pc.Plan.TaskType)
	fmt.Fprintf(&b, "[INTENT: %s | RESOURCE: %s | OPERATION: %s | CONFIDENCE: %.2f]\n",
		pc.Plan.Intent, pc.Plan.ResourceID, pc.Plan.Operation, pc.Plan.Confidence)
	if pc.Decision != nil {
		fmt.Fprintf(&b, "[AUTHORIZATION: verdict=%s reason=%q]\n", pc.Decision.Verdict, pc.Decision.Reason)
	}
	if pc.Plan.TargetFile != "" {
		fmt.Fprintf(&b, "[TARGET_FILE: %s]\n", pc.Plan.TargetFile)
	}
	if pc.Plan.Color != "" {
		fmt.Fprintf(&b, "[COLOR: %s]\n", pc.Plan.Color)
	}
	if pc.DataResult != nil {
		if raw, err := json.Marshal(pc.DataResult); err == nil {
			fmt.Fprintf(&b, "[AUTHORIZED DATA: %s]\n", raw)
		}
	}
	if pc.ExecutionResult != nil {
		if raw, err := json.Marshal(pc.ExecutionResult); err == nil {
			fmt.Fprintf(&b, "[EXECUTION RESULT: %s]\n", raw)
		}
	}
	b.WriteString("Respond using clear Markdown. Base factual claims only on the authorized data and execution results provided above.")
	return b.String()
}
