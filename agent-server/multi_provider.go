// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Turn is a single conversation-history entry sent to an AI provider.
type Turn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// grokMessage is a message in OpenAI-compatible chat format.
type grokMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// grokRequest is a request to an OpenAI-compatible chat completions endpoint.
type grokRequest struct {
	Model       string        `json:"model"`
	Messages    []grokMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	MaxTokens   int           `json:"max_tokens"`
}

// grokResponse is a response from an OpenAI-compatible chat completions endpoint.
type grokResponse struct {
	Choices []struct {
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}
type ProviderStatus struct {
	Name             string    `json:"name"`
	Model            string    `json:"model"`
	BaseURL          string    `json:"base_url"`
	Enabled          bool      `json:"enabled"`
	Connected        bool      `json:"connected"`
	LastSuccess      time.Time `json:"last_success,omitempty"`
	LastError        string    `json:"last_error,omitempty"`
	LastErrorTime    time.Time `json:"last_error_time,omitempty"`
	ResponseTimeMs   int64     `json:"response_time_ms,omitempty"`
	FallbackActivated bool     `json:"fallback_activated,omitempty"`
	Priority         int       `json:"priority"`
}

// AIProvider is the interface for an AI inference provider.
type AIProvider interface {
	Name() string
	Priority() int
	Enabled() bool
	Complete(ctx context.Context, systemPrompt string, history []Turn, userPrompt string) (string, error)
	HealthCheck(ctx context.Context) ProviderStatus
}

// MultiProviderClient manages multiple AI providers with automatic fallback.
type MultiProviderClient struct {
	providers    []AIProvider
	mu           sync.RWMutex
	statuses     map[string]*ProviderStatus
	config       Config
	lastUsed     string
	lastFallback bool
}

// NewMultiProviderClient creates a multi-provider client from configuration.
func NewMultiProviderClient(cfg Config) *MultiProviderClient {
	mpc := &MultiProviderClient{
		config:   cfg,
		statuses: make(map[string]*ProviderStatus),
	}

	// Provider 1: Groq (Primary)
	if cfg.GroqAPIKey != "" {
		gp := &GroqProvider{
			apiKey:  cfg.GroqAPIKey,
			baseURL: cfg.GroqBaseURL,
			model:   cfg.GroqModel,
			timeout: cfg.AIRequestTimeout,
			name:    "Groq",
			priority: 1,
		}
		mpc.providers = append(mpc.providers, gp)
		mpc.statuses["Groq"] = &ProviderStatus{
			Name:     "Groq",
			Model:    cfg.GroqModel,
			BaseURL:  cfg.GroqBaseURL,
			Enabled:  true,
			Priority: 1,
		}
	}

	// Provider 2: OpenRouter (Fallback 1)
	if cfg.OpenRouterAPIKey != "" {
		op := &OpenRouterProvider{
			apiKey:  cfg.OpenRouterAPIKey,
			baseURL: cfg.OpenRouterBaseURL,
			model:   cfg.OpenRouterModel,
			timeout: cfg.AIRequestTimeout,
			name:    "OpenRouter",
			priority: 2,
		}
		mpc.providers = append(mpc.providers, op)
		mpc.statuses["OpenRouter"] = &ProviderStatus{
			Name:     "OpenRouter",
			Model:    cfg.OpenRouterModel,
			BaseURL:  cfg.OpenRouterBaseURL,
			Enabled:  true,
			Priority: 2,
		}
	}

	// Provider 3: Gemini (Fallback 2)
	if cfg.GeminiAPIKey != "" {
		gp := &GeminiProvider{
			apiKey:  cfg.GeminiAPIKey,
			baseURL: cfg.GeminiBaseURL,
			model:   cfg.GeminiModel,
			timeout: cfg.AIRequestTimeout,
			name:    "Gemini",
			priority: 3,
		}
		mpc.providers = append(mpc.providers, gp)
		mpc.statuses["Gemini"] = &ProviderStatus{
			Name:     "Gemini",
			Model:    cfg.GeminiModel,
			BaseURL:  cfg.GeminiBaseURL,
			Enabled:  true,
			Priority: 3,
		}
	}

	// Provider 4: Mistral (Fallback 3)
	if cfg.MistralAPIKey != "" {
		mp := &MistralProvider{
			apiKey:  cfg.MistralAPIKey,
			baseURL: cfg.MistralBaseURL,
			model:   cfg.MistralModel,
			timeout: cfg.AIRequestTimeout,
			name:    "Mistral",
			priority: 4,
		}
		mpc.providers = append(mpc.providers, mp)
		mpc.statuses["Mistral"] = &ProviderStatus{
			Name:     "Mistral",
			Model:    cfg.MistralModel,
			BaseURL:  cfg.MistralBaseURL,
			Enabled:  true,
			Priority: 4,
		}
	}

	mpc.reorderByPrimary()
	return mpc
}

func (mpc *MultiProviderClient) reorderByPrimary() {
	primary := strings.ToLower(strings.TrimSpace(mpc.config.AIPrimaryProvider))
	if primary == "" {
		return
	}
	for i, p := range mpc.providers {
		if strings.EqualFold(p.Name(), primary) && i > 0 {
			ordered := make([]AIProvider, 0, len(mpc.providers))
			ordered = append(ordered, p)
			ordered = append(ordered, mpc.providers[:i]...)
			ordered = append(ordered, mpc.providers[i+1:]...)
			mpc.providers = ordered
			break
		}
	}
}

func (mpc *MultiProviderClient) redact(errText string) string {
	errText = strings.Join(strings.Fields(errText), " ")
	if len(errText) > 160 {
		errText = errText[:160] + "..."
	}
	for _, key := range []string{
		mpc.config.GroqAPIKey, mpc.config.OpenRouterAPIKey,
		mpc.config.GeminiAPIKey, mpc.config.MistralAPIKey,
	} {
		if key != "" {
			errText = strings.ReplaceAll(errText, key, "[REDACTED]")
		}
	}
	return errText
}

// Complete attempts completion with the first available provider, falling
// back through the priority order on failures.
func (mpc *MultiProviderClient) Complete(ctx context.Context, systemPrompt string, history []Turn, userPrompt string) (string, error) {
	var lastErr error

	mpc.mu.RLock()
	providers := make([]AIProvider, len(mpc.providers))
	copy(providers, mpc.providers)
	fallbackEnabled := mpc.config.AIFallbackEnabled
	mpc.mu.RUnlock()

	if !fallbackEnabled && len(providers) > 1 {
		providers = providers[:1]
	}

	for i, provider := range providers {
		if !provider.Enabled() {
			continue
		}

		start := time.Now()
		result, err := provider.Complete(ctx, systemPrompt, history, userPrompt)
		elapsed := time.Since(start).Milliseconds()

		mpc.mu.Lock()
		if status, ok := mpc.statuses[provider.Name()]; ok {
			if err != nil {
				status.Connected = false
				status.LastError = mpc.redact(err.Error())
				status.LastErrorTime = time.Now()
				status.ResponseTimeMs = elapsed
				status.FallbackActivated = true
			} else {
				status.Connected = true
				status.LastSuccess = time.Now()
				status.LastError = ""
				status.ResponseTimeMs = elapsed
				status.FallbackActivated = i > 0
				mpc.lastUsed = provider.Name()
				mpc.lastFallback = i > 0
			}
		}
		mpc.mu.Unlock()

		if err != nil {
			lastErr = err
			continue
		}

		return result, nil
	}

	if lastErr != nil {
		return "", fmt.Errorf("all AI providers failed: %s", mpc.redact(lastErr.Error()))
	}
	return "", errors.New("no AI providers available")
}

// LastUsed returns the name of the provider that last produced a response.
func (mpc *MultiProviderClient) LastUsed() string {
	mpc.mu.RLock()
	defer mpc.mu.RUnlock()
	return mpc.lastUsed
}

// FallbackActivated reports whether the last successful response used a fallback provider.
func (mpc *MultiProviderClient) FallbackActivated() bool {
	mpc.mu.RLock()
	defer mpc.mu.RUnlock()
	return mpc.lastFallback
}

// Mode returns the current operational mode.
func (mpc *MultiProviderClient) Mode() string {
	mpc.mu.RLock()
	defer mpc.mu.RUnlock()

	enabledCount := 0
	for _, p := range mpc.providers {
		if p.Enabled() {
			enabledCount++
		}
	}
	if enabledCount == 0 {
		return "offline"
	}
	return "multi-provider"
}

// HealthStatus returns the status of all providers.
func (mpc *MultiProviderClient) HealthStatus() []ProviderStatus {
	mpc.mu.RLock()
	defer mpc.mu.RUnlock()

	result := make([]ProviderStatus, 0, len(mpc.statuses))
	for _, s := range mpc.statuses {
		result = append(result, *s)
	}
	return result
}

// ActiveProvider returns the name of the provider that would be used first.
func (mpc *MultiProviderClient) ActiveProvider() string {
	mpc.mu.RLock()
	defer mpc.mu.RUnlock()

	if mpc.lastUsed != "" {
		return mpc.lastUsed
	}
	for _, p := range mpc.providers {
		if p.Enabled() {
			return p.Name()
		}
	}
	return "none"
}

// Enabled returns true if at least one provider is enabled.
func (mpc *MultiProviderClient) Enabled() bool {
	mpc.mu.RLock()
	defer mpc.mu.RUnlock()

	for _, p := range mpc.providers {
		if p.Enabled() {
			return true
		}
	}
	return false
}

// HealthCheck returns an aggregate health status for the MultiProviderClient.
func (mpc *MultiProviderClient) HealthCheck(ctx context.Context) ProviderStatus {
	mpc.mu.RLock()
	defer mpc.mu.RUnlock()

	anyConnected := false
	for _, s := range mpc.statuses {
		if s.Connected {
			anyConnected = true
		}
	}

	return ProviderStatus{
		Name:     "multi-provider",
		Model:    "multiple",
		BaseURL:  "multiple",
		Enabled:  mpc.Enabled(),
		Priority: 0,
		Connected: anyConnected,
		LastError: "",
	}
}

// Name returns the provider type name.
func (mpc *MultiProviderClient) Name() string { return "multi-provider" }

// Priority returns the priority of the highest-priority enabled provider.
func (mpc *MultiProviderClient) Priority() int {
	mpc.mu.RLock()
	defer mpc.mu.RUnlock()

	for _, p := range mpc.providers {
		if p.Enabled() {
			return p.Priority()
		}
	}
	return 999
}

// ---------------- Groq Provider ----------------

type GroqProvider struct {
	apiKey  string
	baseURL string
	model   string
	timeout time.Duration
	name    string
	priority int
}

func (p *GroqProvider) Name() string { return p.name }
func (p *GroqProvider) Priority() int { return p.priority }
func (p *GroqProvider) Enabled() bool { return p.apiKey != "" }

func (p *GroqProvider) Complete(ctx context.Context, systemPrompt string, history []Turn, userPrompt string) (string, error) {
	return p.completeOpenAICompatible(ctx, systemPrompt, history, userPrompt)
}

func (p *GroqProvider) completeOpenAICompatible(ctx context.Context, systemPrompt string, history []Turn, userPrompt string) (string, error) {
	messages := []grokMessage{{Role: "system", Content: systemPrompt}}
	start := 0
	if len(history) > 6 {
		start = len(history) - 6
	}
	for _, h := range history[start:] {
		if h.Role == "user" || h.Role == "assistant" {
			messages = append(messages, grokMessage{Role: h.Role, Content: h.Content})
		}
	}
	messages = append(messages, grokMessage{Role: "user", Content: userPrompt})

	body, err := json.Marshal(grokRequest{
		Model:       p.model,
		Messages:    messages,
		Temperature: 0.2,
		MaxTokens:   1600,
	})
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	endpoint := strings.TrimRight(p.baseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)

	client := &http.Client{Timeout: p.timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return "", errors.New("authentication failed")
	case http.StatusForbidden:
		return "", errors.New("access forbidden")
	case http.StatusTooManyRequests:
		return "", errors.New("rate limit reached")
	case http.StatusNotFound:
		return "", errors.New("model not found")
	case http.StatusOK:
	default:
		return "", fmt.Errorf("API returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw))[:min(240, len(raw))])
	}

	var parsed grokResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", fmt.Errorf("API error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", errors.New("empty response")
	}
	return parsed.Choices[0].Message.Content, nil
}

func (p *GroqProvider) HealthCheck(ctx context.Context) ProviderStatus {
	return ProviderStatus{
		Name:     p.name,
		Model:    p.model,
		BaseURL:  p.baseURL,
		Enabled:  p.apiKey != "",
		Priority: p.priority,
	}
}

// ---------------- OpenRouter Provider ----------------

type OpenRouterProvider struct {
	apiKey  string
	baseURL string
	model   string
	timeout time.Duration
	name    string
	priority int
}

func (p *OpenRouterProvider) Name() string { return p.name }
func (p *OpenRouterProvider) Priority() int { return p.priority }
func (p *OpenRouterProvider) Enabled() bool { return p.apiKey != "" }

func (p *OpenRouterProvider) Complete(ctx context.Context, systemPrompt string, history []Turn, userPrompt string) (string, error) {
	return p.completeOpenAICompatible(ctx, systemPrompt, history, userPrompt)
}

func (p *OpenRouterProvider) completeOpenAICompatible(ctx context.Context, systemPrompt string, history []Turn, userPrompt string) (string, error) {
	messages := []grokMessage{{Role: "system", Content: systemPrompt}}
	start := 0
	if len(history) > 6 {
		start = len(history) - 6
	}
	for _, h := range history[start:] {
		if h.Role == "user" || h.Role == "assistant" {
			messages = append(messages, grokMessage{Role: h.Role, Content: h.Content})
		}
	}
	messages = append(messages, grokMessage{Role: "user", Content: userPrompt})

	body, err := json.Marshal(grokRequest{
		Model:       p.model,
		Messages:    messages,
		Temperature: 0.2,
		MaxTokens:   1600,
	})
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	endpoint := strings.TrimRight(p.baseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("HTTP-Referer", "https://orgguard.local")
	req.Header.Set("X-Title", "OrgGuard AI Agent")

	client := &http.Client{Timeout: p.timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return "", errors.New("authentication failed")
	case http.StatusForbidden:
		return "", errors.New("access forbidden")
	case http.StatusTooManyRequests:
		return "", errors.New("rate limit reached")
	case http.StatusNotFound:
		return "", errors.New("model not found")
	case http.StatusOK:
	default:
		return "", fmt.Errorf("API returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw))[:min(240, len(raw))])
	}

	var parsed grokResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", fmt.Errorf("API error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", errors.New("empty response")
	}
	return parsed.Choices[0].Message.Content, nil
}

func (p *OpenRouterProvider) HealthCheck(ctx context.Context) ProviderStatus {
	return ProviderStatus{
		Name:     p.name,
		Model:    p.model,
		BaseURL:  p.baseURL,
		Enabled:  p.apiKey != "",
		Priority: p.priority,
	}
}

// ---------------- Gemini Provider ----------------

type GeminiProvider struct {
	apiKey  string
	baseURL string
	model   string
	timeout time.Duration
	name    string
	priority int
}

func (p *GeminiProvider) Name() string { return p.name }
func (p *GeminiProvider) Priority() int { return p.priority }
func (p *GeminiProvider) Enabled() bool { return p.apiKey != "" }

func (p *GeminiProvider) Complete(ctx context.Context, systemPrompt string, history []Turn, userPrompt string) (string, error) {
	// Build Gemini contents from system prompt + history + user prompt
	var contents []geminiContent

	// System prompt as first user message with context
	systemContent := geminiPart{Text: systemPrompt + "\n\n" + userPrompt}
	contents = append(contents, geminiContent{Role: "user", Parts: []geminiPart{systemContent}})

	// Add history
	for _, h := range history {
		role := "user"
		if h.Role == "assistant" {
			role = "model"
		}
		contents = append(contents, geminiContent{Role: role, Parts: []geminiPart{{Text: h.Content}}})
	}

	body, err := json.Marshal(geminiRequest{
		Contents: contents,
		GenerationConfig: geminiConfig{
			Temperature:     0.2,
			MaxOutputTokens: 1600,
		},
	})
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	endpoint := strings.TrimRight(p.baseURL, "/") + "/models/" + p.model + ":generateContent"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", p.apiKey)

	client := &http.Client{Timeout: p.timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return "", errors.New("authentication failed")
	case http.StatusForbidden:
		return "", errors.New("access forbidden")
	case http.StatusTooManyRequests:
		return "", errors.New("rate limit reached")
	case http.StatusNotFound:
		return "", errors.New("model not found")
	case http.StatusOK:
	default:
		return "", fmt.Errorf("API returned status %d", resp.StatusCode)
	}

	var parsed geminiResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", errors.New("empty response")
	}
	return parsed.Candidates[0].Content.Parts[0].Text, nil
}

func (p *GeminiProvider) HealthCheck(ctx context.Context) ProviderStatus {
	return ProviderStatus{
		Name:     p.name,
		Model:    p.model,
		BaseURL:  p.baseURL,
		Enabled:  p.apiKey != "",
		Priority: p.priority,
	}
}

// ---------------- Mistral Provider ----------------

type MistralProvider struct {
	apiKey  string
	baseURL string
	model   string
	timeout time.Duration
	name    string
	priority int
}

func (p *MistralProvider) Name() string { return p.name }
func (p *MistralProvider) Priority() int { return p.priority }
func (p *MistralProvider) Enabled() bool { return p.apiKey != "" }

func (p *MistralProvider) Complete(ctx context.Context, systemPrompt string, history []Turn, userPrompt string) (string, error) {
	return p.completeOpenAICompatible(ctx, systemPrompt, history, userPrompt)
}

func (p *MistralProvider) completeOpenAICompatible(ctx context.Context, systemPrompt string, history []Turn, userPrompt string) (string, error) {
	messages := []grokMessage{{Role: "system", Content: systemPrompt}}
	start := 0
	if len(history) > 6 {
		start = len(history) - 6
	}
	for _, h := range history[start:] {
		if h.Role == "user" || h.Role == "assistant" {
			messages = append(messages, grokMessage{Role: h.Role, Content: h.Content})
		}
	}
	messages = append(messages, grokMessage{Role: "user", Content: userPrompt})

	body, err := json.Marshal(grokRequest{
		Model:       p.model,
		Messages:    messages,
		Temperature: 0.2,
		MaxTokens:   1600,
	})
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	endpoint := strings.TrimRight(p.baseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)

	client := &http.Client{Timeout: p.timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return "", errors.New("authentication failed")
	case http.StatusForbidden:
		return "", errors.New("access forbidden")
	case http.StatusTooManyRequests:
		return "", errors.New("rate limit reached")
	case http.StatusNotFound:
		return "", errors.New("model not found")
	case http.StatusOK:
	default:
		return "", fmt.Errorf("API returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw))[:min(240, len(raw))])
	}

	var parsed grokResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", fmt.Errorf("API error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", errors.New("empty response")
	}
	return parsed.Choices[0].Message.Content, nil
}

func (p *MistralProvider) HealthCheck(ctx context.Context) ProviderStatus {
	return ProviderStatus{
		Name:     p.name,
		Model:    p.model,
		BaseURL:  p.baseURL,
		Enabled:  p.apiKey != "",
		Priority: p.priority,
	}
}

// ---------------- Gemini types ----------------

type geminiContent struct {
	Role  string        `json:"role"`
	Parts []geminiPart  `json:"parts"`
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiRequest struct {
	Contents          []geminiContent  `json:"contents"`
	GenerationConfig  geminiConfig     `json:"generationConfig"`
}

type geminiConfig struct {
	Temperature      float64 `json:"temperature"`
	MaxOutputTokens  int     `json:"maxOutputTokens"`
}

type geminiResponse struct {
	Candidates []geminiCandidate `json:"candidates"`
}

type geminiCandidate struct {
	Content geminiContent `json:"content"`
}

// Compile-time interface checks
var _ AIProvider = (*GroqProvider)(nil)
var _ AIProvider = (*OpenRouterProvider)(nil)
var _ AIProvider = (*GeminiProvider)(nil)
var _ AIProvider = (*MistralProvider)(nil)
