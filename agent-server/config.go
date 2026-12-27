// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config holds agent-server runtime configuration sourced from environment
// variables. No secrets are written to files or returned to the frontend.
type Config struct {
	OrgGuardAPIBase string
	AgentPort       string

	// Multi-Provider AI Configuration
	AIPrimaryProvider  string
	AIFallbackEnabled  bool
	AIRequestTimeout   time.Duration

	// Groq – Primary
	GroqAPIKey   string
	GroqBaseURL  string
	GroqModel    string

	// OpenRouter – Fallback 1
	OpenRouterAPIKey  string
	OpenRouterBaseURL string
	OpenRouterModel   string

	// Google Gemini – Fallback 2
	GeminiAPIKey  string
	GeminiBaseURL string
	GeminiModel   string

	// Mistral – Fallback 3
	MistralAPIKey  string
	MistralBaseURL string
	MistralModel   string

	WorkspaceRoot string
	RepoRoot      string
	HRDBPath      string
	OrgGuardDBPath string
}

func loadConfig() Config {
	loadDotEnv()
	cfg := Config{
		OrgGuardAPIBase: envDefault("ORGGUARD_API_BASE", "http://127.0.0.1:8889"),
		AgentPort:       envDefault("AGENT_PORT", ":8081"),

		AIPrimaryProvider:  envDefault("AI_PRIMARY_PROVIDER", "groq"),
		AIFallbackEnabled:  envDefault("AI_FALLBACK_ENABLED", "true") == "true",
		AIRequestTimeout:   time.Duration(envInt("AI_REQUEST_TIMEOUT", 60)) * time.Second,

		// Groq – Primary
		GroqAPIKey:   strings.TrimSpace(os.Getenv("GROQ_API_KEY")),
		GroqBaseURL:  envDefault("GROQ_BASE_URL", "https://api.groq.com/openai/v1"),
		GroqModel:    envDefault("GROQ_MODEL", "llama-3.1-70b-versatile"),

		// OpenRouter – Fallback 1
		OpenRouterAPIKey:  strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY")),
		OpenRouterBaseURL: envDefault("OPENROUTER_BASE_URL", "https://openrouter.ai/api/v1"),
		OpenRouterModel:   envDefault("OPENROUTER_MODEL", "anthropic/claude-sonnet-5.6"),

		// Google Gemini – Fallback 2
		GeminiAPIKey:  strings.TrimSpace(os.Getenv("GEMINI_API_KEY")),
		GeminiBaseURL: envDefault("GEMINI_BASE_URL", "https://generativelanguage.googleapis.com/v1beta"),
		GeminiModel:   envDefault("GEMINI_MODEL", "gemini-2.5-flash"),

		// Mistral – Fallback 3
		MistralAPIKey:  strings.TrimSpace(os.Getenv("MISTRAL_API_KEY")),
		MistralBaseURL: envDefault("MISTRAL_BASE_URL", "https://api.mistral.ai/v1"),
		MistralModel:   envDefault("MISTRAL_MODEL", "mistral-small-latest"),

		WorkspaceRoot: strings.TrimSpace(os.Getenv("ORGGUARD_WORKSPACE")),
		RepoRoot:      envDefault("ORGGUARD_REPO_ROOT", ".."),
		HRDBPath:      envDefault("ORGGUARD_HR_DB", "data/hr_finance.db"),
		OrgGuardDBPath: envDefault("ORGGUARD_DB_PATH", "data/orgguard.db"),
	}

	// Mock mode when no provider keys are configured
	hasAnyKey := cfg.GroqAPIKey != "" || cfg.OpenRouterAPIKey != "" ||
		cfg.GeminiAPIKey != "" || cfg.MistralAPIKey != ""

	if !hasAnyKey {
		cfg.GroqModel = "local-mock"
		cfg.OpenRouterModel = "local-mock"
		cfg.GeminiModel = "local-mock"
		cfg.MistralModel = "local-mock"
	}

	if abs, err := filepath.Abs(cfg.RepoRoot); err == nil {
		cfg.RepoRoot = abs
	}
	if cfg.WorkspaceRoot == "" {
		cfg.WorkspaceRoot = filepath.Join(cfg.RepoRoot, "agent-workspace")
	} else if abs, err := filepath.Abs(cfg.WorkspaceRoot); err == nil {
		cfg.WorkspaceRoot = abs
	}
	if !filepath.IsAbs(cfg.HRDBPath) {
		cfg.HRDBPath = filepath.Join(cfg.RepoRoot, cfg.HRDBPath)
	}
	if abs, err := filepath.Abs(cfg.HRDBPath); err == nil {
		cfg.HRDBPath = abs
	}
	if !filepath.IsAbs(cfg.OrgGuardDBPath) {
		cfg.OrgGuardDBPath = filepath.Join(cfg.RepoRoot, cfg.OrgGuardDBPath)
	}
	if abs, err := filepath.Abs(cfg.OrgGuardDBPath); err == nil {
		cfg.OrgGuardDBPath = abs
	}
	return cfg
}

// loadDotEnv loads KEY=VALUE pairs from the nearest .env file without
// overriding variables already set in the process environment.
func loadDotEnv() {
	paths := dotEnvCandidates()
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
			if line == "" || strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			key := strings.TrimSpace(parts[0])
			val := strings.TrimSpace(parts[1])
			if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
				val = val[1 : len(val)-1]
			}
			if key == "" {
				continue
			}
			if _, exists := os.LookupEnv(key); !exists {
				_ = os.Setenv(key, val)
			}
		}
		return
	}
}

func dotEnvCandidates() []string {
	out := make([]string, 0, 3)
	if exe, err := os.Executable(); err == nil {
		out = append(out, filepath.Join(filepath.Dir(exe), ".env"))
	}
	if wd, err := os.Getwd(); err == nil {
		out = append(out, filepath.Join(wd, ".env"), filepath.Join(filepath.Dir(wd), ".env"))
	}
	return out
}

func envDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func envFloat(key string, fallback float64) float64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 || f > 2 {
		return fallback
	}
	return f
}
