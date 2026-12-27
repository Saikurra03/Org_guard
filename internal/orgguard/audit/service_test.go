// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package audit

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func tempDBPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, "audit.db")
}

func newTestService(t *testing.T) (*Service, func()) {
	t.Helper()
	path := tempDBPath(t)
	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	svc := NewService(store, NoopLogger{})
	return svc, func() {
		_ = store.Close()
	}
}

func TestEntryStatusChecks(t *testing.T) {
	tests := []struct {
		name   string
		entry  Entry
		allow  bool
		deny   bool
		redact bool
		approve bool
	}{
		{
			name:   "allow",
			entry:  Entry{Decision: "ALLOW"},
			allow:  true,
		},
		{
			name:  "deny",
			entry: Entry{Decision: "DENY"},
			deny:  true,
		},
		{
			name:   "redact",
			entry:  Entry{Decision: "REDACT"},
			redact: true,
		},
		{
			name:      "require_approval",
			entry:     Entry{Decision: "REQUIRE_APPROVAL"},
			approve: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.entry.IsAllow() != tt.allow {
				t.Errorf("IsAllow() = %v, want %v", tt.entry.IsAllow(), tt.allow)
			}
			if tt.entry.IsDeny() != tt.deny {
				t.Errorf("IsDeny() = %v, want %v", tt.entry.IsDeny(), tt.deny)
			}
			if tt.entry.IsRedact() != tt.redact {
				t.Errorf("IsRedact() = %v, want %v", tt.entry.IsRedact(), tt.redact)
			}
			if tt.entry.IsRequireApproval() != tt.approve {
				t.Errorf("IsRequireApproval() = %v, want %v", tt.entry.IsRequireApproval(), tt.approve)
			}
		})
	}
}

func TestServiceLogAndList(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	now := time.Now()
	entry := &Entry{
		ID:            "a1",
		EmployeeID:    "e1",
		EmployeeName:  "Alice",
		DepartmentID:  "dept-1",
		DepartmentName: "Engineering",
		ResourceID:    "r1",
		ResourceName:  "Customer DB",
		Operation:     "READ",
		Decision:      "ALLOW",
		Reason:        "authorized access",
		Timestamp:     now,
		Source:        "mcp",
		Details:       "tool call authorized",
	}

	if err := svc.Log(ctx, *entry); err != nil {
		t.Fatalf("failed to log audit entry: %v", err)
	}

	entries, err := svc.ListEntries(ctx, EntryFilter{})
	if err != nil {
		t.Fatalf("failed to list entries: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if entries[0].ID != "a1" {
		t.Errorf("expected ID a1, got %q", entries[0].ID)
	}
	if entries[0].EmployeeID != "e1" {
		t.Errorf("expected employee e1, got %q", entries[0].EmployeeID)
	}
	if entries[0].Decision != "ALLOW" {
		t.Errorf("expected decision ALLOW, got %q", entries[0].Decision)
	}
}

func TestServiceListFilterByEmployee(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	entries := []Entry{
		{ID: "a1", EmployeeID: "e1", ResourceID: "r1", Operation: "READ", Decision: "ALLOW", Reason: "test", Timestamp: time.Now(), Source: "mcp"},
		{ID: "a2", EmployeeID: "e2", ResourceID: "r1", Operation: "READ", Decision: "DENY", Reason: "test", Timestamp: time.Now(), Source: "mcp"},
		{ID: "a3", EmployeeID: "e1", ResourceID: "r2", Operation: "WRITE", Decision: "ALLOW", Reason: "test", Timestamp: time.Now(), Source: "api"},
	}

	for _, e := range entries {
		if err := svc.Log(ctx, e); err != nil {
			t.Fatalf("failed to log entry: %v", err)
		}
	}

	// Filter by employee e1
	filtered, err := svc.ListEntries(ctx, EntryFilter{EmployeeID: "e1"})
	if err != nil {
		t.Fatalf("failed to list entries: %v", err)
	}
	if len(filtered) != 2 {
		t.Fatalf("expected 2 entries for employee e1, got %d", len(filtered))
	}

	// Filter by employee e2
	filtered, err = svc.ListEntries(ctx, EntryFilter{EmployeeID: "e2"})
	if err != nil {
		t.Fatalf("failed to list entries: %v", err)
	}
	if len(filtered) != 1 {
		t.Fatalf("expected 1 entry for employee e2, got %d", len(filtered))
	}
}

func TestServiceListFilterByDecision(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	entries := []Entry{
		{ID: "a1", EmployeeID: "e1", ResourceID: "r1", Operation: "READ", Decision: "ALLOW", Reason: "test", Timestamp: time.Now(), Source: "mcp"},
		{ID: "a2", EmployeeID: "e1", ResourceID: "r1", Operation: "WRITE", Decision: "DENY", Reason: "test", Timestamp: time.Now(), Source: "mcp"},
		{ID: "a3", EmployeeID: "e1", ResourceID: "r1", Operation: "EXPORT", Decision: "DENY", Reason: "test", Timestamp: time.Now(), Source: "mcp"},
		{ID: "a4", EmployeeID: "e1", ResourceID: "r1", Operation: "READ", Decision: "REDACT", Reason: "test", Timestamp: time.Now(), Source: "api"},
	}

	for _, e := range entries {
		if err := svc.Log(ctx, e); err != nil {
			t.Fatalf("failed to log entry: %v", err)
		}
	}

	denied, err := svc.ListEntries(ctx, EntryFilter{Decision: "DENY"})
	if err != nil {
		t.Fatalf("failed to list entries: %v", err)
	}
	if len(denied) != 2 {
		t.Fatalf("expected 2 denied entries, got %d", len(denied))
	}

	allowed, err := svc.ListEntries(ctx, EntryFilter{Decision: "ALLOW"})
	if err != nil {
		t.Fatalf("failed to list entries: %v", err)
	}
	if len(allowed) != 1 {
		t.Fatalf("expected 1 allowed entry, got %d", len(allowed))
	}
}

func TestDecisionHelpers(t *testing.T) {
	if !DecisionIsAllow("ALLOW") {
		t.Error("expected ALLOW to be allow")
	}
	if DecisionIsAllow("DENY") {
		t.Error("expected DENY to not be allow")
	}

	if !DecisionIsDeny("DENY") {
		t.Error("expected DENY to be deny")
	}
	if DecisionIsDeny("ALLOW") {
		t.Error("expected ALLOW to not be deny")
	}

	if !DecisionIsRedact("REDACT") {
		t.Error("expected REDACT to be redact")
	}
	if DecisionIsRedact("ALLOW") {
		t.Error("expected ALLOW to not be redact")
	}

	if !DecisionIsRequireApproval("REQUIRE_APPROVAL") {
		t.Error("expected REQUIRE_APPROVAL to be require_approval")
	}
	if DecisionIsRequireApproval("ALLOW") {
		t.Error("expected ALLOW to not be require_approval")
	}
}

func TestPersistenceAfterRestart(t *testing.T) {
	t.Helper()
	path := tempDBPath(t)

	store1, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	svc1 := NewService(store1, NoopLogger{})

	ctx := context.Background()
	entry := Entry{
		ID:         "a1",
		EmployeeID: "e1",
		ResourceID: "r1",
		Operation:  "READ",
		Decision:   "ALLOW",
		Reason:     "test",
		Timestamp:  time.Now(),
		Source:     "mcp",
	}
	if err := svc1.Log(ctx, entry); err != nil {
		t.Fatalf("failed to log entry: %v", err)
	}

	if err := store1.Close(); err != nil {
		t.Fatalf("failed to close store: %v", err)
	}

	store2, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("failed to reopen store: %v", err)
	}
	defer store2.Close()
	svc2 := NewService(store2, NoopLogger{})

	entries, err := svc2.ListEntries(ctx, EntryFilter{})
	if err != nil {
		t.Fatalf("failed to list entries after restart: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry after restart, got %d", len(entries))
	}
	if entries[0].ID != "a1" {
		t.Errorf("expected ID a1 after restart, got %q", entries[0].ID)
	}
}

func TestStoreErrors(t *testing.T) {
	if !IsNotFound(ErrNotFound) {
		t.Error("IsNotFound should return true for ErrNotFound")
	}
}
