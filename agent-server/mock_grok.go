// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const mockModeFooter = "\n\n> AI mode: offline mock (set `GROK_API_KEY` and `GROK_MODEL` for live xAI Grok)."

// mockInference produces deterministic, context-grounded responses for offline
// demonstrations and automated tests. It consumes the exact same system prompt
// and conversation history as the live Grok client.
func mockInference(system, user string) string {
	if strings.Contains(system, "[TASK_TYPE: classify]") {
		return mockClassification(user)
	}
	if strings.Contains(system, "[TASK_TYPE: code_generate]") {
		return mockCodeGeneration(system, user)
	}
	if strings.Contains(system, "[TASK_TYPE: test_report]") {
		return mockTestReport(system)
	}

	var out strings.Builder
	if dept := extractMarker(system, "[DEPARTMENT: "); dept != "" {
		fmt.Fprintf(&out, "### %s Department Assistant\n\n", dept)
	}
	if dataJSON := extractBracketedJSON(system, "[AUTHORIZED DATA: "); dataJSON != "" {
		var res struct {
			Verdict         string           `json:"verdict"`
			Reason          string           `json:"reason"`
			Dataset         string           `json:"dataset"`
			Aggregation     string           `json:"aggregation,omitempty"`
			Columns         []string         `json:"columns"`
			Rows            []map[string]any `json:"rows"`
			RedactedColumns []string         `json:"redacted_columns,omitempty"`
		}
		if err := json.Unmarshal([]byte(dataJSON), &res); err == nil && len(res.Rows) > 0 {
			fmt.Fprintf(&out, "Authorized query against `%s` returned **%d** row(s) (verdict: `%s`).\n\n", res.Dataset, len(res.Rows), res.Verdict)
			if len(res.RedactedColumns) > 0 {
				fmt.Fprintf(&out, "Field-level redaction applied to: `%s`.\n\n", strings.Join(res.RedactedColumns, ", "))
			}
			out.WriteString(renderMarkdownTable(res.Rows, res.Columns))
			out.WriteString("\n")
		}
	}
	if execJSON := extractBracketedJSON(system, "[EXECUTION RESULT: "); execJSON != "" {
		var res struct {
			Command  string `json:"command"`
			ExitCode int    `json:"exit_code"`
			Passed   bool   `json:"passed"`
			Output   string `json:"output"`
			Summary  string `json:"summary"`
		}
		if err := json.Unmarshal([]byte(execJSON), &res); err == nil {
			status := "FAIL"
			if res.Passed {
				status = "PASS"
			}
			fmt.Fprintf(&out, "**Test execution: %s** (`%s`, exit code %d)\n\n%s\n\n", status, res.Command, res.ExitCode, res.Summary)
			if res.Output != "" {
				out.WriteString("```text\n" + trimOutput(res.Output, 1800) + "\n```\n")
			}
		}
	}
	if out.Len() == 0 {
		fmt.Fprintf(&out, "**Department assistant response**\n\nI processed your request: %s\n\n", strings.TrimSpace(user))
		out.WriteString("Authorized context and organizational records were checked before responding.\n")
	}
	out.WriteString(mockModeFooter)
	return out.String()
}

func mockClassification(user string) string {
	low := strings.ToLower(user)
	plan := map[string]any{
		"resource_id": "res-source-code", "operation": "READ", "intent": "general",
		"task_type": "general", "confidence": 0.55, "needs_clarification": false, "reason": "mock classification",
	}
	switch {
	case containsAny(low, "salary", "payroll", "highest", "average", "expenditure"):
		plan["resource_id"] = "res-financial-reports"
		plan["intent"] = "finance_query"
		plan["task_type"] = "finance_query"
		plan["confidence"] = 0.9
	case containsAny(low, "employee", "joined", "joining", "directory"):
		plan["resource_id"] = "res-employee-directory"
		plan["intent"] = "hr_query"
		plan["task_type"] = "hr_query"
		plan["confidence"] = 0.9
	case mockHasWord(low, "test", "testing", "qa", "bug", "regression"):
		plan["resource_id"] = "res-test-plans"
		plan["intent"] = "testing"
		plan["task_type"] = "testing"
		plan["confidence"] = 0.9
	case containsAny(low, "login", "button", "page", "ui", "code", "create", "change"):
		plan["resource_id"] = "res-source-code"
		plan["intent"] = "development"
		plan["task_type"] = "dev_code"
		plan["confidence"] = 0.9
	}
	b, _ := json.Marshal(plan)
	return string(b)
}

func mockCodeGeneration(system, user string) string {
	target := extractMarker(system, "[TARGET_FILE: ")
	if target == "" {
		target = "login.html"
	}
	color := "#2563eb"
	if c := extractMarker(system, "[COLOR: "); c != "" {
		color = c
	}
	title := "Login"
	button := "Login"
	if strings.Contains(strings.ToLower(user), "register") || strings.Contains(strings.ToLower(user), "registration") {
		title = "Registration"
		button = "Register"
	}
	content := fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <title>%s</title>
  <style>
    body { font-family: system-ui, sans-serif; background: #f8fafc; display: grid; place-items: center; min-height: 100vh; margin: 0; }
    form { background: #fff; padding: 24px; border-radius: 10px; box-shadow: 0 4px 20px rgba(15,23,42,.08); width: 320px; }
    label { display: block; margin: 12px 0 4px; font-size: 14px; color: #1e293b; }
    input { width: 100%%; padding: 8px; box-sizing: border-box; border: 1px solid #cbd5e1; border-radius: 6px; }
    button { width: 100%%; margin-top: 18px; padding: 10px; color: #fff; background: %s; border: none; border-radius: 6px; cursor: pointer; font-weight: 600; }
  </style>
</head>
<body>
  <form id="auth-form">
    <h2>%s</h2>
    <label for="username">Username</label>
    <input id="username" name="username" required />
    <label for="password">Password</label>
    <input id="password" name="password" type="password" required />
    <button type="submit" id="login-button">%s</button>
  </form>
</body>
</html>
`, title, color, title, button)
	diff := unifiedDiff(target, content)
	return fmt.Sprintf("Generated `%s` for the requested development task.\n\n```diff\n%s```\n\nConfirm with **Apply** to write the file into the authorized workspace.%s", target, diff, mockModeFooter)
}

func unifiedDiff(path, content string) string {
	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n@@ -0,0 +1,%d @@\n", path, path, len(lines))
	for _, line := range lines {
		b.WriteString("+" + line + "\n")
	}
	return b.String()
}

func mockTestReport(system string) string {
	if execJSON := extractBracketedJSON(system, "[EXECUTION RESULT: "); execJSON != "" {
		return mockInference(system, "")
	}
	return "No test execution result was attached." + mockModeFooter
}

func extractMarker(system, prefix string) string {
	idx := strings.Index(system, prefix)
	if idx < 0 {
		return ""
	}
	rest := system[idx+len(prefix):]
	end := strings.Index(rest, "]")
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(rest[:end])
}

func extractBracketedJSON(system, prefix string) string {
	idx := strings.Index(system, prefix)
	if idx < 0 {
		return ""
	}
	rest := system[idx+len(prefix):]
	depth := 0
	inString := false
	escaped := false
	for i, ch := range rest {
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inString {
			escaped = true
			continue
		}
		if ch == '"' {
			inString = !inString
		}
		if inString {
			continue
		}
		switch ch {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return rest[:i+1]
			}
		}
	}
	return ""
}

func renderMarkdownTable(rows []map[string]any, cols []string) string {
	if len(rows) == 0 {
		return "_No rows._"
	}
	if len(cols) == 0 {
		cols = make([]string, 0, len(rows[0]))
		for k := range rows[0] {
			cols = append(cols, k)
		}
		sort.Strings(cols)
	}
	var b strings.Builder
	b.WriteString("| " + strings.Join(cols, " | ") + " |\n")
	sep := make([]string, len(cols))
	for i := range sep {
		sep[i] = "---"
	}
	b.WriteString("| " + strings.Join(sep, " | ") + " |\n")
	for _, row := range rows {
		vals := make([]string, len(cols))
		for i, c := range cols {
			vals[i] = fmt.Sprint(row[c])
		}
		b.WriteString("| " + strings.Join(vals, " | ") + " |\n")
	}
	return b.String()
}

func trimOutput(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n... (truncated)"
}

func containsAny(low string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}

func mockHasWord(low string, words ...string) bool {
	for _, w := range words {
		if wordBoundary(low, w) {
			return true
		}
	}
	return false
}

func wordBoundary(s, word string) bool {
	w := " " + word + " "
	return strings.Contains(" "+s+" ", w)
}
