// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateWorkspacePath(t *testing.T) {
	root := t.TempDir()
	for _, bad := range []string{"", "../escape.txt", "/etc/passwd", "a/../../b", ".."} {
		if _, err := validateWorkspacePath(root, bad); err == nil {
			t.Fatalf("expected rejection for %q", bad)
		}
	}
	got, err := validateWorkspacePath(root, "login.html")
	if err != nil || !strings.HasSuffix(got, filepath.Join("login.html")) {
		t.Fatalf("valid path rejected: %s %v", got, err)
	}
	link := filepath.Join(root, "escape-link")
	if err := os.Symlink(t.TempDir(), link); err == nil {
		if _, err := validateWorkspacePath(root, "escape-link/secret.txt"); err == nil {
			t.Fatal("expected symlink escape rejection")
		}
	}
}

func TestParseAndApplyProposal(t *testing.T) {
	response := "```diff\n--- a/login.html\n+++ b/login.html\n@@ -0,0 +1,3 @@\n+<html>\n+<body>Login</body>\n+</html>\n```"
	diff, target, content := parseCodeResponse(response, "login.html")
	if target != "login.html" || !strings.Contains(content, "<html>") || !strings.Contains(diff, "+<html>") {
		t.Fatalf("parse failed: target=%s diff=%q content=%q", target, diff, content)
	}
	root := t.TempDir()
	proposal := &CodeProposal{TargetFile: target, Diff: diff, Content: content}
	applied, err := applyWorkspaceFile(root, proposal)
	if err != nil || !applied.Applied || applied.Bytes == 0 {
		t.Fatalf("apply failed: %+v %v", applied, err)
	}
	data, err := os.ReadFile(filepath.Join(root, "login.html"))
	if err != nil || !strings.Contains(string(data), "<body>Login</body>") {
		t.Fatalf("file not written: %s %v", data, err)
	}
	// Second apply creates a backup and succeeds atomically.
	proposal.Content = "<html><body>Updated</body></html>\n"
	second, err := applyWorkspaceFile(root, proposal)
	if err != nil || second.BackupFile == "" {
		t.Fatalf("second apply failed: %+v %v", second, err)
	}
}

func TestMockInferenceGroundedAndHonest(t *testing.T) {
	system := "[DEPARTMENT: Finance]\n[TASK_TYPE: finance_query]\n" +
		`[AUTHORIZED DATA: {"verdict":"ALLOW","dataset":"hr_employees","aggregation":"avg_salary","columns":["average_salary"],"rows":[{"average_salary":72000}]}]`
	out := mockInference(system, "Calculate average salary")
	if !strings.Contains(out, "72000") || !strings.Contains(out, "Finance") || !strings.Contains(out, "offline mock") {
		t.Fatalf("unexpected mock output: %s", out)
	}
	code := mockInference("[DEPARTMENT: Development]\n[TASK_TYPE: code_generate]\n[TARGET_FILE: login.html]\n[COLOR: #2563eb]", "Create login page")
	if !strings.Contains(code, "```diff") || !strings.Contains(code, "#2563eb") {
		t.Fatalf("unexpected code generation: %s", code)
	}
}
