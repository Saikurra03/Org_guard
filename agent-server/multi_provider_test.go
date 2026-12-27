// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type stubProvider struct {
	name     string
	priority int
	response string
	err      error
	mu       *sync.Mutex
	seen     *[]string
}

func (p *stubProvider) Name() string     { return p.name }
func (p *stubProvider) Priority() int    { return p.priority }
func (p *stubProvider) Enabled() bool    { return true }
func (p *stubProvider) HealthCheck(context.Context) ProviderStatus {
	return ProviderStatus{Name: p.name, Priority: p.priority, Enabled: true}
}
func (p *stubProvider) Complete(ctx context.Context, system string, history []Turn, user string) (string, error) {
	if p.mu != nil && p.seen != nil {
		p.mu.Lock()
		*p.seen = append(*p.seen, p.name+"|"+system+"|"+history[0].Content+"|"+user)
		p.mu.Unlock()
	}
	return p.response, p.err
}

func TestMultiProviderFallbackPreservesContext(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	primary := &stubProvider{name: "Groq", priority: 1, err: errors.New("rate limit reached"), mu: &mu, seen: &seen}
	fallback := &stubProvider{name: "OpenRouter", priority: 2, response: "fallback answer", mu: &mu, seen: &seen}
	mpc := &MultiProviderClient{
		providers: []AIProvider{primary, fallback},
		statuses: map[string]*ProviderStatus{
			"Groq":       {Name: "Groq", Enabled: true, Priority: 1},
			"OpenRouter": {Name: "OpenRouter", Enabled: true, Priority: 2},
		},
		config: Config{AIFallbackEnabled: true, AIPrimaryProvider: "groq"},
	}
	got, err := mpc.Complete(context.Background(), "SYS", []Turn{{Role: "user", Content: "prev"}}, "now")
	if err != nil || got != "fallback answer" {
		t.Fatalf("fallback failed: %q %v", got, err)
	}
	if len(seen) != 2 {
		t.Fatalf("expected both providers called, got %v", seen)
	}
	first := strings.SplitN(seen[0], "|", 2)[1]
	second := strings.SplitN(seen[1], "|", 2)[1]
	if first != second {
		t.Fatalf("context not preserved across provider switch:\n%s\n%s", first, second)
	}
	if mpc.ActiveProvider() != "OpenRouter" || !mpc.FallbackActivated() {
		t.Fatalf("active status wrong: %s %v", mpc.ActiveProvider(), mpc.FallbackActivated())
	}
	if !mpc.statuses["Groq"].FallbackActivated || mpc.statuses["Groq"].Connected {
		t.Fatalf("primary failure status wrong: %+v", mpc.statuses["Groq"])
	}
}

func TestFallbackDisabledAndAllProvidersFail(t *testing.T) {
	primary := &stubProvider{name: "Groq", priority: 1, err: errors.New("bad key")}
	fallback := &stubProvider{name: "Gemini", priority: 2, response: "should not be used"}
	mpc := &MultiProviderClient{
		providers: []AIProvider{primary, fallback},
		statuses:  map[string]*ProviderStatus{},
		config:    Config{AIFallbackEnabled: false, AIPrimaryProvider: "groq"},
	}
	if _, err := mpc.Complete(context.Background(), "s", nil, "u"); err == nil {
		t.Fatal("expected failure when fallback disabled")
	}
	if mpc.statuses != nil && len(mpc.statuses) > 0 {
		t.Fatal("fallback should not have been called")
	}
	mpc2 := &MultiProviderClient{
		providers: []AIProvider{
			&stubProvider{name: "Groq", priority: 1, err: errors.New("auth failed")},
			&stubProvider{name: "Mistral", priority: 2, err: errors.New("billing error")},
		},
		statuses: map[string]*ProviderStatus{},
		config:   Config{AIFallbackEnabled: true},
	}
	if _, err := mpc2.Complete(context.Background(), "s", nil, "u"); err == nil || !strings.Contains(err.Error(), "all AI providers failed") {
		t.Fatalf("expected honest all-fail error, got %v", err)
	}
}

func TestPrimaryProviderOrdering(t *testing.T) {
	cfg := Config{AIPrimaryProvider: "Gemini", AIFallbackEnabled: true}
	mpc := NewMultiProviderClient(cfg)
	// With no keys configured, providers is empty; test reorder helper directly.
	mpc.providers = []AIProvider{
		&stubProvider{name: "Groq", priority: 1},
		&stubProvider{name: "OpenRouter", priority: 2},
		&stubProvider{name: "Gemini", priority: 3},
	}
	mpc.reorderByPrimary()
	if mpc.providers[0].Name() != "Gemini" {
		t.Fatalf("primary provider not first: %s", mpc.providers[0].Name())
	}
}

func TestGeminiHeaderAndKeyRedaction(t *testing.T) {
	var gotKey string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-goog-api-key")
		if strings.Contains(r.URL.RawQuery, "key=") {
			http.Error(w, "key in query", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"OK"}]}}]}`)
	}))
	defer upstream.Close()
	p := &GeminiProvider{apiKey: "SECRET-KEY-12345", baseURL: upstream.URL, model: "gemini-2.5-flash", timeout: 5e9, name: "Gemini", priority: 3}
	got, err := p.Complete(context.Background(), "sys", nil, "hi")
	if err != nil || got != "OK" || gotKey != "SECRET-KEY-12345" {
		t.Fatalf("gemini failed: %q %v key=%q", got, err, gotKey)
	}
	mpc := &MultiProviderClient{config: Config{GeminiAPIKey: "SECRET-KEY-12345"}}
	if redacted := mpc.redact("request failed: https://x?key=SECRET-KEY-12345"); strings.Contains(redacted, "SECRET-KEY-12345") {
		t.Fatalf("API key leaked in error: %s", redacted)
	}
}

func TestLoadDotEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("# comment\nGROQ_API_KEY=from-file\nOPENROUTER_MODEL=model/from/file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(wd) }()
	_ = os.Unsetenv("GROQ_API_KEY")
	_ = os.Unsetenv("OPENROUTER_MODEL")
	_ = os.Setenv("MISTRAL_API_KEY", "from-process")
	loadDotEnv()
	if os.Getenv("GROQ_API_KEY") != "from-file" || os.Getenv("OPENROUTER_MODEL") != "model/from/file" {
		t.Fatal("dotenv values not loaded")
	}
	if os.Getenv("MISTRAL_API_KEY") != "from-process" {
		t.Fatal("process env was overridden")
	}
	_ = os.Unsetenv("GROQ_API_KEY")
	_ = os.Unsetenv("OPENROUTER_MODEL")
	_ = os.Unsetenv("MISTRAL_API_KEY")
}

func TestAIConfigHandlerReportsProviders(t *testing.T) {
	mpc := NewMultiProviderClient(Config{AIPrimaryProvider: "groq", AIFallbackEnabled: true, GroqAPIKey: "k1", OpenRouterAPIKey: "k2"})
	s := &server{cfg: Config{AIPrimaryProvider: "groq", AIFallbackEnabled: true}, ai: mpc}
	rec := httptest.NewRecorder()
	s.aiConfigHandler(rec, httptest.NewRequest(http.MethodGet, "/config/ai", nil))
	var cfg map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &cfg)
	if cfg["active_provider"] != "Groq" || cfg["mode"] != "multi-provider" {
		t.Fatalf("unexpected /config/ai: %+v", cfg)
	}
	if providers, ok := cfg["providers"].([]any); !ok || len(providers) != 2 {
		t.Fatalf("expected 2 providers: %+v", cfg)
	}
}
