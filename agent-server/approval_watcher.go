// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

type ChatEvent struct {
	Type           string           `json:"type"`
	ApprovalID     string           `json:"approval_id"`
	TaskID         string           `json:"task_id,omitempty"`
	EmployeeID     string           `json:"employee_id"`
	ApprovedBy     string           `json:"approved_by,omitempty"`
	ApprovedByName string           `json:"approved_by_name,omitempty"`
	RejectedBy     string           `json:"rejected_by,omitempty"`
	RejectedByName string           `json:"rejected_by_name,omitempty"`
	Result         string           `json:"result,omitempty"`
	DataResult     *DataQueryResult `json:"data_result,omitempty"`
	CodeProposal   *CodeProposal    `json:"code_proposal,omitempty"`
	TestResult     *ExecutionResult `json:"test_result,omitempty"`
	Reason         string           `json:"reason,omitempty"`
	Timestamp      time.Time        `json:"timestamp"`
}

var chatTaskIDRe = regexp.MustCompile(`\[chat_task_id=([^\]]+)\]`)

func (s *server) publishChatEvent(ev ChatEvent) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now()
	}
	s.eventMu.Lock()
	if s.eventHistory == nil {
		s.eventHistory = make(map[string][]ChatEvent)
	}
	hist := append(s.eventHistory[ev.EmployeeID], ev)
	if len(hist) > 50 {
		hist = hist[len(hist)-50:]
	}
	s.eventHistory[ev.EmployeeID] = hist
	subs := s.eventSubs[ev.EmployeeID]
	for ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
	s.eventMu.Unlock()
}

func (s *server) subscribeChatEvents(employeeID string) chan ChatEvent {
	ch := make(chan ChatEvent, 32)
	s.eventMu.Lock()
	if s.eventSubs == nil {
		s.eventSubs = make(map[string]map[chan ChatEvent]bool)
	}
	if s.eventSubs[employeeID] == nil {
		s.eventSubs[employeeID] = make(map[chan ChatEvent]bool)
	}
	s.eventSubs[employeeID][ch] = true
	s.eventMu.Unlock()
	return ch
}

func (s *server) unsubscribeChatEvents(employeeID string, ch chan ChatEvent) {
	s.eventMu.Lock()
	if subs := s.eventSubs[employeeID]; subs != nil {
		delete(subs, ch)
		if len(subs) == 0 {
			delete(s.eventSubs, employeeID)
		}
	}
	s.eventMu.Unlock()
	close(ch)
}

// chatEventsHandler streams approval-driven task events to the original chat.
func (s *server) chatEventsHandler(w http.ResponseWriter, r *http.Request) {
	empID := r.URL.Query().Get("employee_id")
	token := r.URL.Query().Get("token")
	if _, ok := s.requireSession(w, r, empID, token); !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, `{"error":"streaming unsupported"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	_, _ = fmt.Fprint(w, "event: connected\ndata: {\"type\":\"connected\"}\n\n")
	flusher.Flush()

	// Replay events missed while disconnected so the original chat recovers state.
	sinceUnix := int64(0)
	if raw := r.Header.Get("Last-Event-ID"); raw != "" {
		sinceUnix, _ = strconv.ParseInt(raw, 10, 64)
	} else if raw := r.URL.Query().Get("since"); raw != "" {
		sinceUnix, _ = strconv.ParseInt(raw, 10, 64)
	}
	s.eventMu.RLock()
	missed := append([]ChatEvent(nil), s.eventHistory[empID]...)
	s.eventMu.RUnlock()
	for _, ev := range missed {
		if ev.Timestamp.UnixNano() <= sinceUnix {
			continue
		}
		data, _ := json.Marshal(ev)
		_, _ = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.Timestamp.UnixNano(), ev.Type, string(data))
		flusher.Flush()
	}

	ch := s.subscribeChatEvents(empID)
	defer s.unsubscribeChatEvents(empID, ch)
	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, "event: heartbeat\ndata: {\"type\":\"heartbeat\"}\n\n")
			flusher.Flush()
		case ev := <-ch:
			data, _ := json.Marshal(ev)
			_, _ = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.Timestamp.UnixNano(), ev.Type, string(data))
			flusher.Flush()
		}
	}
}

// startApprovalWatcher detects approvals/rejections made from the OrgGuard
// dashboard and automatically resumes or cancels the persisted chat task.
func (s *server) startApprovalWatcher(ctx context.Context) {
	go func() {
		token := s.watcherToken
		if token == "" {
			log.Println("approval watcher disabled: ORGGUARD_SERVICE_TOKEN is not configured")
			return
		}
		seen := make(map[string]string)
		seeded := false
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				approvals, err := s.org.ListApprovals(ctx, "", "", token)
				if err != nil {
					continue
				}
				if !seeded {
					for _, a := range approvals {
						seen[a.ID] = a.Status
						if a.Status == "approved" || a.Status == "rejected" {
							if err := s.handleApprovalTransition(ctx, a, token); err != nil {
								log.Printf("startup reconciliation %s (%s): %v", a.ID, a.Status, err)
							}
						}
					}
					seeded = true
					continue
				}
				for _, a := range approvals {
					prev, known := seen[a.ID]
					seen[a.ID] = a.Status
					if a.Status != "approved" && a.Status != "rejected" {
						continue
					}
					if known && prev == a.Status {
						continue
					}
					if err := s.handleApprovalTransition(ctx, a, token); err != nil {
						log.Printf("approval transition %s (%s): %v", a.ID, a.Status, err)
					}
				}
			}
		}
	}()
}

func (s *server) handleApprovalTransition(ctx context.Context, appr Approval, token string) error {
	task, err := s.org.GetChatTaskByApproval(ctx, appr.ID, token)
	if err != nil {
		return err
	}
	if task == nil {
		if m := chatTaskIDRe.FindStringSubmatch(appr.Reason); len(m) > 1 {
			task, _ = s.org.GetChatTask(ctx, m[1], token)
		}
	}
	if task == nil {
		return nil
	}
	if isTerminalTask(task.Status) {
		return nil
	}

	actor := appr.ApprovedBy
	if appr.Status == "rejected" {
		actor = appr.RejectedBy
	}
	actorName := actor
	if actor != "" {
		if emp, err := s.org.ValidateEmployee(ctx, actor, token); err == nil && emp.Name != "" {
			actorName = emp.Name
		}
	}

	ev := ChatEvent{
		ApprovalID: appr.ID, TaskID: task.ID, EmployeeID: task.EmployeeID,
		Timestamp: time.Now(),
	}

	if appr.Status == "approved" {
		ev.Type = "task_resumed"
		ev.ApprovedBy = actor
		ev.ApprovedByName = actorName
		outcome, err := s.runner.ResumeApprovedTask(ctx, appr.ID, token)
		if err != nil {
			return err
		}
		ev.Result = outcome.Result
		ev.DataResult = outcome.DataResult
		ev.CodeProposal = outcome.CodeProposal
		ev.TestResult = outcome.TestResult
		if s.chatMsgDB != nil {
			s.saveChatMessage(task.EmployeeID, "user", task.Prompt, task.ID, appr.ID, "", "")
			s.saveChatMessage(task.EmployeeID, "assistant", outcome.Result, task.ID, appr.ID, outcome.Verdict, "")
		}
		_ = s.org.AppendAudit(ctx, task.EmployeeID, appr.ResourceID, appr.Operation, "ALLOW",
			fmt.Sprintf("approval %s by %s (%s) resumed chat task %s", appr.ID, actorName, actor, task.ID), token)
	} else {
		ev.Type = "task_rejected"
		ev.RejectedBy = actor
		ev.RejectedByName = actorName
		ev.Reason = "Rejected by " + actorName + " (" + actor + ")"
		_, _ = s.org.UpdateChatTask(ctx, task.ID, map[string]string{"status": "rejected", "error": ev.Reason}, token)
		_ = s.org.AppendAudit(ctx, task.EmployeeID, appr.ResourceID, appr.Operation, "DENY",
			fmt.Sprintf("approval %s rejected by %s (%s); chat task %s not executed", appr.ID, actorName, actor, task.ID), token)
	}
	s.publishChatEvent(ev)
	return nil
}
