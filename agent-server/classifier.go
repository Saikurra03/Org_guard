// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ToolPlan is the structured classification of a natural-language request.
// DepartmentID is informational only and always derives from the verified
// employee record; authorization is never based on this field.
type ToolPlan struct {
	ResourceID         string            `json:"resource_id"`
	Operation          string            `json:"operation"`
	Intent             string            `json:"intent"`
	TaskType           string            `json:"task_type"`
	DepartmentID       string            `json:"department_id,omitempty"`
	Confidence         float64           `json:"confidence"`
	NeedsClarification bool              `json:"needs_clarification"`
	Reason             string            `json:"reason"`
	Dataset            string            `json:"dataset,omitempty"`
	Aggregation        string            `json:"aggregation,omitempty"`
	SortBy             string            `json:"sort_by,omitempty"`
	SortDir            string            `json:"sort_dir,omitempty"`
	Limit              int               `json:"limit,omitempty"`
	Filters            map[string]string `json:"filters,omitempty"`
	TargetFile         string            `json:"target_file,omitempty"`
	Color              string            `json:"color,omitempty"`
	TestCommand        string            `json:"test_command,omitempty"`
}

var typoMap = map[string]string{
	"chnage": "change", "chaange": "change", "udate": "update", "eddit": "edit",
	"emplpoyee": "employee", "emplyee": "employee", "employees": "employees",
	"depatment": "department", "departmnt": "department", "salery": "salary",
	"salries": "salaries", "payrll": "payroll", "logn": "login", "regstration": "registration",
	"tets": "test", "tsting": "testing", "buton": "button", "buttton": "button",
	"finacial": "finance", "finace": "finance", "deelopment": "development",
	"eployees": "employees", "joned": "joined", "jning": "joining",
	"highest-paid": "highest paid", "lowest-paid": "lowest paid", "top-paid": "top paid",
	"department-wise": "department wise",
}

var yearRe = regexp.MustCompile(`\b(202[0-9]|203[0-9])\b`)
var topNRe = regexp.MustCompile(`\b(\d{1,3})\b`)
var fileRe = regexp.MustCompile(`\b([a-zA-Z0-9_-]+\.(?:html|css|js|tsx|ts|go|py|json|md))\b`)

var numberWords = map[string]int{
	"one": 1, "two": 2, "three": 3, "four": 4, "five": 5,
	"six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10,
	"twenty": 20, "twenty-five": 25, "fifty": 50,
}

func extractLimit(norm string) int {
	if m := topNRe.FindStringSubmatch(norm); len(m) > 1 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= 500 {
			return n
		}
	}
	for word, n := range numberWords {
		if hasWord(norm, "top "+word, "first "+word, word+" highest", word+" employees", word+" records") {
			return n
		}
	}
	return 0
}

var colorMap = map[string]string{
	"blue": "#2563eb", "red": "#dc2626", "green": "#16a34a", "black": "#111827",
	"white": "#ffffff", "purple": "#7c3aed", "orange": "#ea580c", "yellow": "#eab308",
}

func normalizePrompt(prompt string) string {
	low := strings.ToLower(prompt)
	words := strings.Fields(low)
	for i, w := range words {
		clean := strings.TrimFunc(w, func(r rune) bool {
			return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
		})
		if fixed, ok := typoMap[clean]; ok {
			words[i] = strings.Replace(w, clean, fixed, 1)
		}
	}
	return " " + strings.Join(words, " ") + " "
}

func hasWord(normalized string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(normalized, " "+w+" ") {
			return true
		}
	}
	return false
}

func hasAny(normalized string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(normalized, w) {
			return true
		}
	}
	return false
}

// Classify deterministically identifies intent, resource, operation, filters
// and task type, constrained to the registered OrgGuard resource catalog.
func Classify(prompt string, emp *Employee, catalog []ResourceInfo) ToolPlan {
	norm := normalizePrompt(prompt)
	plan := ToolPlan{
		Operation:    "READ",
		DepartmentID: emp.DepartmentID,
		Confidence:   0.35,
		Reason:       "no strong intent matched",
		Filters:      map[string]string{},
	}
	known := make(map[string]bool, len(catalog))
	for _, r := range catalog {
		known[r.ID] = true
	}

	// Ordinary conversation is not a task request; answer friendly without
	// touching data or authorization-gated operations.
	if isCasualConversation(norm) {
		plan.TaskType = "conversation"
		plan.Intent = "conversation"
		plan.NeedsClarification = false
		plan.Confidence = 0.99
		plan.Reason = "ordinary conversation"
		return plan
	}

	plan.Limit = extractLimit(norm)

	// Operation detection by specificity.
	switch {
	case hasWord(norm, "delete", "remove", "drop", "erase"):
		plan.Operation = "DELETE"
	case hasWord(norm, "export", "download", "dump", "extract"):
		plan.Operation = "EXPORT"
	case hasWord(norm, "create", "generate", "build", "change", "update", "modify", "edit", "fix", "add", "implement", "apply", "write", "deploy", "design", "make", "set"):
		plan.Operation = "WRITE"
	default:
		plan.Operation = "READ"
	}

	if m := fileRe.FindStringSubmatch(prompt); len(m) > 1 {
		plan.TargetFile = m[1]
	}
	for color, hex := range colorMap {
		if hasWord(norm, color) {
			plan.Color = hex
			break
		}
	}

	// Score each department intent using word-boundary matches.
	devScore := scoreWords(norm,
		[]string{"login", "registration", "register", "button", "ui", "component", "page", "frontend", "backend", "code", "source", "api", "feature", "css", "html", "style", "color", "deploy", "pipeline", "repository", "develop"}, 3)
	if plan.TargetFile != "" {
		devScore += 4
	}
	hrScore := scoreWords(norm,
		[]string{"employee", "employees", "joined", "joining", "hire", "hired", "directory", "designation", "status", "on_leave", "active", "located", "location", "hr"}, 3)
	finScore := scoreWords(norm,
		[]string{"salary", "salaries", "highest", "lowest", "average", "avg", "expenditure", "payroll", "budget", "expense", "paid", "compensation", "financial", "finance"}, 3)
	qaScore := scoreWords(norm,
		[]string{"test", "tests", "testing", "qa", "bug", "bugs", "regression", "validate", "verify", "defect", "suite"}, 5)
	if hasWord(norm, "case", "cases", "plan", "report") && qaScore > 0 {
		qaScore += 2
	}

	// Prevent substring traps such as "latest" being classified as testing.
	if hasAny(norm, "latest") && !hasWord(norm, "test", "tests", "testing", "qa", "bug", "bugs", "regression") {
		qaScore = 0
	}

	// Verified department provides a tie-breaker only, never authorization.
	switch emp.DepartmentID {
	case "dept-dev":
		devScore += 1.5
	case "dept-hr":
		hrScore += 1.5
	case "dept-finance":
		finScore += 1.5
	case "dept-testing":
		qaScore += 1.5
	}

	scores := []struct {
		kind  string
		score float64
	}{{"dev", devScore}, {"hr", hrScore}, {"finance", finScore}, {"qa", qaScore}}
	sort.Slice(scores, func(i, j int) bool { return scores[i].score > scores[j].score })
	best := scores[0]

	if best.score < 3 {
		plan.NeedsClarification = true
		plan.Reason = "request intent is ambiguous; clarify the department or action"
		if plan.Operation != "READ" {
			plan.Operation = "READ"
		}
		return plan
	}

	// HR salary-list requests are HR record requests (RESTRICTED, approval-gated),
	// not Finance confidential reports. Department affects classification only;
	// authorization still decides whether access is permitted.
	if best.kind == "finance" && emp.DepartmentID == "dept-hr" &&
		hasWord(norm, "highest", "top", "lowest", "paid", "salary", "salaries", "employees") &&
		!hasWord(norm, "average", "expenditure", "budget", "payroll", "expense", "reports", "report") {
		best.kind = "hr"
	}

	plan.Confidence = math.Min(0.95, 0.5+best.score*0.06)
	plan.Reason = "matched " + best.kind + " intent with verified department " + emp.DepartmentID

	switch best.kind {
	case "dev":
		plan.Intent = "development"
		plan.TaskType = "dev_code"
		plan.ResourceID = "res-source-code"
		if hasWord(norm, "deploy", "pipeline", "ci/cd", "production") {
			plan.ResourceID = "res-deploy-pipeline"
			plan.Intent = "deployment"
			plan.Operation = "WRITE"
		}
		if plan.TargetFile == "" {
			switch {
			case hasWord(norm, "register", "registration"):
				plan.TargetFile = "register.html"
			case hasWord(norm, "login"):
				plan.TargetFile = "login.html"
			case hasWord(norm, "button", "ui", "component", "page"):
				plan.TargetFile = "login.html"
			default:
				plan.TargetFile = "feature.txt"
			}
		}
	case "hr":
		plan.Intent = "hr_query"
		plan.TaskType = "hr_query"
		plan.Dataset = "hr_employees"
		if hasWord(norm, "salary", "salaries", "payroll", "compensation", "records", "personal", "highest paid", "highest-paid", "top paid") {
			plan.ResourceID = "res-hr-records"
		} else {
			plan.ResourceID = "res-employee-directory"
		}
		extractHRFilters(norm, &plan)
		extractSort(norm, &plan)
	case "finance":
		plan.Intent = "finance_query"
		plan.TaskType = "finance_query"
		plan.Dataset = "hr_employees"
		plan.ResourceID = "res-financial-reports"
		if hasWord(norm, "payroll", "payslip", "deduction") {
			plan.ResourceID = "res-payroll"
			plan.Dataset = "fin_payroll"
			plan.Aggregation = "payroll_summary"
		} else if extractTopN(norm, &plan) {
			// Top-N / bottom-N employee list returns actual ranked rows.
			plan.Aggregation = ""
		} else {
			extractFinanceAggregation(norm, &plan)
		}
	case "qa":
		plan.Intent = "testing"
		plan.TaskType = "testing"
		if hasWord(norm, "bug", "bugs", "defect", "issue") {
			plan.ResourceID = "res-bug-tracker"
			plan.Dataset = "qa_bugs"
		} else {
			plan.ResourceID = "res-test-plans"
			plan.Dataset = "qa_test_cases"
		}
		plan.TestCommand = selectTestCommand(norm)
	}

	if !known[plan.ResourceID] {
		plan.NeedsClarification = true
		plan.Reason = "classified resource is not registered in OrgGuard"
	}
	return plan
}

func isCasualConversation(norm string) bool {
	trimmed := strings.TrimSpace(norm)
	if trimmed == "" {
		return false
	}
	words := strings.Fields(trimmed)
	if len(words) <= 3 {
		for _, w := range words {
			clean := strings.TrimFunc(w, func(r rune) bool {
				return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
			})
			switch clean {
			case "hi", "hello", "hey", "thanks", "thank", "bye", "goodbye", "morning", "evening", "ok", "okay":
				return true
			}
		}
	}
	return hasAny(norm, "what can you do", "who are you", "help me", "your name", "capabilities")
}

func scoreWords(norm string, words []string, weight float64) float64 {
	score := 0.0
	for _, w := range words {
		if hasWord(norm, w) || (strings.HasSuffix(w, "_") && hasAny(norm, strings.TrimSuffix(w, "_"))) {
			score += weight
		}
	}
	return score
}

func extractHRFilters(norm string, plan *ToolPlan) {
	if m := yearRe.FindStringSubmatch(norm); len(m) > 1 {
		plan.Filters["joining_year"] = m[1]
	}
	deptTitles := map[string]string{
		"development": "Development", "hr": "HR", "finance": "Finance", "testing": "Testing",
	}
	for d, title := range deptTitles {
		if hasWord(norm, d) {
			plan.Filters["department"] = title
		}
	}
	if hasWord(norm, "active") {
		plan.Filters["status"] = "active"
	}
	if hasWord(norm, "on_leave", "leave") {
		plan.Filters["status"] = "on_leave"
	}
	if hasWord(norm, "suspended") {
		plan.Filters["status"] = "suspended"
	}
	if plan.Operation == "READ" && hasWord(norm, "report", "count", "how many", "summary") {
		plan.Aggregation = "dept_employee_count"
	}
}

func extractSort(norm string, plan *ToolPlan) {
	switch {
	case hasWord(norm, "salary", "highest", "top", "richest", "most paid", "highest paid", "highest-paid"):
		plan.SortBy, plan.SortDir = "salary", "DESC"
		if hasWord(norm, "lowest", "least", "bottom", "poorest", "lowest paid", "lowest-paid") {
			plan.SortDir = "ASC"
		}
	case hasWord(norm, "recent", "newest", "latest hires", "new hires", "joined recently"):
		plan.SortBy, plan.SortDir = "joining_date", "DESC"
	case hasWord(norm, "oldest", "earliest", "longest"):
		plan.SortBy, plan.SortDir = "joining_date", "ASC"
	case hasWord(norm, "alphabetical", "sort by name", "by name"):
		plan.SortBy, plan.SortDir = "name", "ASC"
	}
	if hasWord(norm, "ascending") {
		plan.SortDir = "ASC"
	}
	if hasWord(norm, "descending") {
		plan.SortDir = "DESC"
	}
}

func extractTopN(norm string, plan *ToolPlan) bool {
	ranked := hasWord(norm, "highest", "top", "richest", "most", "lowest", "least", "bottom", "ranked") &&
		hasWord(norm, "salary", "paid", "pay", "compensation", "employees", "earners")
	if ranked || plan.Limit > 0 {
		plan.SortBy = "salary"
		plan.SortDir = "DESC"
		if hasWord(norm, "lowest", "least", "bottom", "poorest") {
			plan.SortDir = "ASC"
		}
		if plan.Limit == 0 {
			plan.Limit = 10
		}
		return true
	}
	return false
}

func extractFinanceAggregation(norm string, plan *ToolPlan) {
	switch {
	case hasWord(norm, "highest", "max", "maximum", "top", "richest", "most"):
		plan.Aggregation = "highest_paid"
	case hasWord(norm, "lowest", "min", "minimum", "least"):
		plan.Aggregation = "lowest_paid"
	case hasWord(norm, "average", "avg", "mean"):
		plan.Aggregation = "avg_salary"
	case hasWord(norm, "expenditure", "department-wise", "dept-wise", "by department", "total per department"):
		plan.Aggregation = "dept_salary_expenditure"
	case hasWord(norm, "count", "how many"):
		plan.Aggregation = "count"
	}
}

func selectTestCommand(norm string) string {
	switch {
	case hasWord(norm, "vet", "static"):
		return "go_vet"
	case hasWord(norm, "build", "frontend", "ui"):
		return "frontend_build"
	case hasWord(norm, "login", "classifier", "validation", "functional"):
		return "login_validation"
	default:
		return "go_unit"
	}
}

// RefineWithAI optionally asks the AI provider to refine low-confidence classifications.
// The returned plan is always deterministically validated against the catalog
// and the four legal operations before replacing the deterministic result.
func RefineWithAI(ctx context.Context, ai AIProvider, prompt string, emp *Employee, catalog []ResourceInfo, fallback ToolPlan) ToolPlan {
	if fallback.Confidence >= 0.6 || ai == nil {
		return fallback
	}
	ids := make([]string, 0, len(catalog))
	for _, r := range catalog {
		ids = append(ids, r.ID)
	}
	system := "[TASK_TYPE: classify]\nReturn strict JSON with keys resource_id, operation, intent, task_type, confidence.\n" +
		"Allowed resource_id values: " + strings.Join(ids, ",") + "\nAllowed operations: READ,WRITE,EXPORT,DELETE."
	raw, err := ai.Complete(ctx, system, nil, prompt)
	if err != nil {
		return fallback
	}
	var candidate ToolPlan
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &candidate); err != nil {
		return fallback
	}
	validResource := false
	for _, r := range catalog {
		if r.ID == candidate.ResourceID {
			validResource = true
			break
		}
	}
	validOp := candidate.Operation == "READ" || candidate.Operation == "WRITE" ||
		candidate.Operation == "EXPORT" || candidate.Operation == "DELETE"
	if !validResource || !validOp || candidate.Confidence <= fallback.Confidence || candidate.Confidence > 1 {
		return fallback
	}
	candidate.DepartmentID = emp.DepartmentID
	candidate.Reason = "Grok-assisted classification (deterministically validated)"
	candidate.Filters = fallback.Filters
	candidate.Aggregation = fallback.Aggregation
	candidate.Dataset = fallback.Dataset
	candidate.TargetFile = fallback.TargetFile
	return candidate
}
