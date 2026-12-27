// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package audit

import (
	"context"
	"fmt"
	"sync"
)

// Service implements OrgGuard audit logging business logic.
// It wraps a Store and provides logging and querying capabilities.
type Service struct {
	store  Store
	logger Logger

	// Broadcast channels for live SSE streaming of audit events.
	mu        sync.RWMutex
	subscribers map[chan Entry]struct{}
}

// NewService creates a Service backed by the given Store and Logger.
func NewService(store Store, logger Logger) *Service {
	return &Service{
		store:        store,
		logger:       logger,
		subscribers:  make(map[chan Entry]struct{}),
	}
}

// Log writes an audit entry to both the store and the logger, and broadcasts
// to all SSE subscribers.
func (s *Service) Log(ctx context.Context, entry Entry) error {
	if entry.ID == "" {
		entry.ID = fmt.Sprintf("audit-%d", entry.Timestamp.UnixNano())
	}
	if entry.Timestamp.IsZero() {
		entry.Timestamp = Now()
	}

	if err := s.store.CreateEntry(ctx, &entry); err != nil {
		return fmt.Errorf("store audit entry: %w", err)
	}

	if s.logger != nil {
		if err := s.logger.Log(entry); err != nil {
			// Logger failure must not block audit logging to store.
		}
	}

	// Broadcast to all SSE subscribers (non-blocking).
	s.mu.RLock()
	for ch := range s.subscribers {
		select {
		case ch <- entry:
		default:
			// Channel full - skip this subscriber for this event.
		}
	}
	s.mu.RUnlock()

	return nil
}

// Subscribe registers a channel to receive live audit events via SSE.
func (s *Service) Subscribe(ch chan Entry) {
	s.mu.Lock()
	s.subscribers[ch] = struct{}{}
	s.mu.Unlock()
}

// Unsubscribe removes a channel from SSE subscribers.
func (s *Service) Unsubscribe(ch chan Entry) {
	s.mu.Lock()
	delete(s.subscribers, ch)
	s.mu.Unlock()
	close(ch)
}

// ListEntries returns audit entries matching the filter.
func (s *Service) ListEntries(ctx context.Context, filter EntryFilter) ([]*Entry, error) {
	entries, err := s.store.ListEntries(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("list entries: %w", err)
	}
	return entries, nil
}

// Close releases the underlying store and closes all subscriber channels.
func (s *Service) Close() error {
	s.mu.Lock()
	for ch := range s.subscribers {
		close(ch)
	}
	s.subscribers = make(map[chan Entry]struct{})
	s.mu.Unlock()
	return s.store.Close()
}

// String helpers for decision filtering.

// DecisionIsAllow returns true if the decision string represents ALLOW.
func DecisionIsAllow(decision string) bool {
	return decision == "ALLOW"
}

// DecisionIsDeny returns true if the decision string represents DENY.
func DecisionIsDeny(decision string) bool {
	return decision == "DENY"
}

// DecisionIsRedact returns true if the decision string represents REDACT.
func DecisionIsRedact(decision string) bool {
	return decision == "REDACT"
}

// DecisionIsRequireApproval returns true if the decision string represents REQUIRE_APPROVAL.
func DecisionIsRequireApproval(decision string) bool {
	return decision == "REQUIRE_APPROVAL"
}
