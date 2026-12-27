// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ExecutionResult records a genuine command or apply outcome.
type ExecutionResult struct {
	Command  string `json:"command"`
	ExitCode int    `json:"exit_code"`
	Passed   bool   `json:"passed"`
	Output   string `json:"output"`
	Summary  string `json:"summary"`
}

// CodeProposal is a structured, previewable code change awaiting confirmation.
type CodeProposal struct {
	TargetFile  string `json:"target_file"`
	Diff        string `json:"diff"`
	Content     string `json:"content"`
	Explanation string `json:"explanation"`
}

// ApplyResult records an actual workspace write.
type ApplyResult struct {
	Applied     bool   `json:"applied"`
	TargetFile  string `json:"target_file"`
	BackupFile  string `json:"backup_file,omitempty"`
	Bytes       int    `json:"bytes"`
	Explanation string `json:"explanation"`
}

// validateWorkspacePath resolves rel inside root and rejects traversal and
// symlink escapes. Returns the clean absolute path.
func validateWorkspacePath(root, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") {
		return "", fmt.Errorf("target path must be relative to the authorized workspace")
	}
	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path traversal is not allowed")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	absRoot, err = filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", err
	}
	target := filepath.Join(absRoot, clean)
	relToRoot, err := filepath.Rel(absRoot, target)
	if err != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("target escapes authorized workspace")
	}
	// Check the nearest existing ancestor for symlink escape.
	probe := target
	for {
		if _, err := os.Lstat(probe); err == nil {
			resolved, err := filepath.EvalSymlinks(probe)
			if err != nil {
				return "", fmt.Errorf("resolve symlink: %w", err)
			}
			r, err := filepath.Rel(absRoot, resolved)
			if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
				return "", fmt.Errorf("symlink escapes authorized workspace")
			}
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe || parent == absRoot {
			break
		}
		probe = parent
	}
	return target, nil
}

// generateCode asks the AI provider for a structured diff and
// parses the resulting file content for safe preview and application.
func generateCode(ctx context.Context, ai AIProvider, pc promptContext, userPrompt string) (*CodeProposal, error) {
	target := pc.Plan.TargetFile
	if target == "" {
		target = "login.html"
	}
	system := fmt.Sprintf(`You are the OrgGuard %s development assistant. Generate source code for the requested task.
[TASK_TYPE: code_generate]
Target file: %s
Output ONLY a single fenced code block tagged diff containing a unified diff in this exact format:
--- a/%s
+++ b/%s
@@ -0,0 +1,N @@
+<complete file line>
Rules: Include the complete file content as added lines, use real HTML/CSS/JS/Go source, do not include any explanation, headings, Markdown prose, or internal context markers outside the diff block. Use color #2563eb for blue.`,
		personaFor(pc.Employee.DepartmentID).Name, target, target, target)
	response, err := ai.Complete(ctx, system, nil, userPrompt)
	if err != nil {
		return nil, err
	}
	diff, parsedTarget, content := parseCodeResponse(response, target)
	if !looksLikeCode(content) {
		return nil, fmt.Errorf("AI returned an unusable code response for %s", parsedTarget)
	}
	return &CodeProposal{
		TargetFile:  parsedTarget,
		Diff:        diff,
		Content:     content,
		Explanation: "Generated code proposal for " + parsedTarget,
	}, nil
}

func looksLikeCode(content string) bool {
	if content == "" || strings.Contains(content, "[DEPARTMENT:") || strings.Contains(content, "[TARGET_FILE:") ||
		strings.Contains(content, "[AUTHORIZATION:") || strings.Contains(content, "### ") {
		return false
	}
	low := strings.ToLower(content)
	markers := []string{"<!doctype", "<html", "<form", "<button", "<style", "<div", "func ", "package ", "def ", "const ", "export ", "class "}
	for _, m := range markers {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

func parseCodeResponse(response, defaultTarget string) (diff, target, content string) {
	target = defaultTarget
	diff = extractFence(response, "diff")
	if diff == "" {
		code := extractFence(response, "html", "css", "js", "tsx", "go", "py")
		if code != "" {
			diff = unifiedDiffFor(defaultTarget, code)
			content = code
			return diff, defaultTarget, code
		}
		// Treat plain response as full file content if it looks like markup/code.
		if strings.Contains(response, "<html") || strings.Contains(response, "func ") {
			content = strings.TrimSpace(response)
			diff = unifiedDiffFor(defaultTarget, content)
			return diff, defaultTarget, content
		}
		return "", defaultTarget, ""
	}
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "+++ b/") {
			if candidate := strings.TrimSpace(strings.TrimPrefix(line, "+++ b/")); candidate != "" {
				target = candidate
			}
		}
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			content += strings.TrimPrefix(line, "+") + "\n"
		}
	}
	return diff, target, strings.TrimRight(content, "\n") + "\n"
}

func extractFence(s string, langs ...string) string {
	for _, lang := range langs {
		open := "```" + lang
		idx := strings.Index(s, open)
		if idx < 0 {
			continue
		}
		rest := s[idx+len(open):]
		nl := strings.IndexByte(rest, '\n')
		if nl < 0 {
			continue
		}
		rest = rest[nl+1:]
		end := strings.Index(rest, "```")
		if end < 0 {
			continue
		}
		return rest[:end]
	}
	return ""
}

func unifiedDiffFor(path, content string) string {
	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n@@ -0,0 +1,%d @@\n", path, path, len(lines))
	for _, line := range lines {
		b.WriteString("+" + line + "\n")
	}
	return b.String()
}

// applyWorkspaceFile atomically writes an approved proposal to the workspace,
// keeping a backup of any existing file for rollback.
func applyWorkspaceFile(root string, proposal *CodeProposal) (*ApplyResult, error) {
	target, err := validateWorkspacePath(root, proposal.TargetFile)
	if err != nil {
		return nil, err
	}
	if proposal.Content == "" {
		return nil, fmt.Errorf("no file content in proposal")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return nil, fmt.Errorf("create workspace directory: %w", err)
	}
	backup := ""
	if _, err := os.Lstat(target); err == nil {
		backup = target + ".bak"
		if err := os.WriteFile(backup, mustReadFile(target), 0o600); err != nil {
			return nil, fmt.Errorf("backup existing file: %w", err)
		}
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, []byte(proposal.Content), 0o600); err != nil {
		return nil, fmt.Errorf("write temporary file: %w", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		if backup != "" {
			_ = os.Rename(backup, target)
		}
		return nil, fmt.Errorf("apply file atomically: %w", err)
	}
	rel, _ := filepath.Rel(root, target)
	backupRel := ""
	if backup != "" {
		backupRel, _ = filepath.Rel(root, backup)
	}
	return &ApplyResult{
		Applied:    true,
		TargetFile: filepath.ToSlash(rel),
		BackupFile: filepath.ToSlash(backupRel),
		Bytes:      len(proposal.Content),
	}, nil
}

func mustReadFile(path string) []byte {
	b, _ := os.ReadFile(path)
	return b
}
