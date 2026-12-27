// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var goBinary = `C:\g\go\bin\go.exe`

type allowlistedTest struct {
	command []string
	cwd     string
	label   string
}

func testForCommand(key, repoRoot string) (allowlistedTest, error) {
	agentDir := filepath.Join(repoRoot, "agent-server")
	if info, err := os.Stat(agentDir); err == nil && info.IsDir() {
		cwd := agentDir
		switch key {
		case "go_unit":
			return allowlistedTest{command: []string{goBinary, "test", "-count=1", "./..."}, cwd: cwd, label: "go test ./..."}, nil
		case "go_vet":
			return allowlistedTest{command: []string{goBinary, "vet", "./..."}, cwd: cwd, label: "go vet ./..."}, nil
		case "login_validation":
			return allowlistedTest{command: []string{goBinary, "test", "-count=1", "-run", "TestClassifier", "./..."}, cwd: cwd, label: "go test -run TestClassifier ./..."}, nil
		case "frontend_build":
			return allowlistedTest{command: []string{"npm", "--prefix", "agent-frontend", "run", "build"}, cwd: repoRoot, label: "npm --prefix agent-frontend run build"}, nil
		default:
			return allowlistedTest{}, fmt.Errorf("test command %q is not allowlisted", key)
		}
	}
	cwd := repoRoot
	switch key {
	case "go_unit":
		return allowlistedTest{command: []string{goBinary, "test", "-count=1", "./..."}, cwd: cwd, label: "go test ./..."}, nil
	case "go_vet":
		return allowlistedTest{command: []string{goBinary, "vet", "./..."}, cwd: cwd, label: "go vet ./..."}, nil
	case "login_validation":
		return allowlistedTest{command: []string{goBinary, "test", "-count=1", "-run", "TestClassifier", "./..."}, cwd: cwd, label: "go test -run TestClassifier ./..."}, nil
	case "frontend_build":
		return allowlistedTest{command: []string{"npm", "run", "build"}, cwd: cwd, label: "npm run build"}, nil
	default:
		return allowlistedTest{}, fmt.Errorf("test command %q is not allowlisted", key)
	}
}

// runAllowlistedTest executes a fixed, non-shell command with a strict timeout
// and returns genuine process output and exit status.
func runAllowlistedTest(ctx context.Context, spec allowlistedTest) (*ExecutionResult, error) {
	runCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, spec.command[0], spec.command[1:]...)
	cmd.Dir = spec.cwd
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	result := &ExecutionResult{
		Command: spec.label,
		Output:  text,
	}
	if err != nil {
		result.ExitCode = 1
		result.Passed = false
		result.Summary = "Test command failed (non-zero exit status)."
	} else {
		result.ExitCode = 0
		result.Passed = true
		result.Summary = "Test command completed successfully (exit code 0)."
	}
	return result, nil
}
