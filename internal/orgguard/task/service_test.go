// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package task

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "tasks.db"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return NewService(store)
}

func TestTaskLifecycle(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	task := &Task{
		EmployeeID:   "emp-dev-1",
		DepartmentID: "dept-dev",
		Prompt:       "Deploy the login page",
		PlanJSON:     `{"resource_id":"res-deploy-pipeline","operation":"READ"}`,
	}
	if err := svc.Create(ctx, task); err != nil {
		t.Fatalf("create: %v", err)
	}
	if task.ID == "" || task.Status != StatusPending {
		t.Fatalf("unexpected created task: %+v", task)
	}
	bound, err := svc.BindApproval(ctx, task.ID, "APR-0042")
	if err != nil || bound.ApprovalID != "APR-0042" {
		t.Fatalf("bind approval: %+v %v", bound, err)
	}
	got, err := svc.GetByApproval(ctx, "APR-0042")
	if err != nil || got.ID != task.ID {
		t.Fatalf("get by approval: %+v %v", got, err)
	}
	approved, err := svc.MarkApproved(ctx, "APR-0042")
	if err != nil || approved.Status != StatusApproved {
		t.Fatalf("mark approved: %+v %v", approved, err)
	}
	running, err := svc.Transition(ctx, task.ID, StatusRunning, "", "")
	if err != nil || running.Status != StatusRunning {
		t.Fatalf("transition running: %+v %v", running, err)
	}
	if _, err := svc.Transition(ctx, task.ID, StatusRunning, "", ""); !IsConflict(err) {
		t.Fatalf("expected conflict on duplicate run, got %v", err)
	}
	completed, err := svc.Transition(ctx, task.ID, StatusCompleted, `{"result":"ok"}`, "")
	if err != nil || completed.Status != StatusCompleted || completed.ResultJSON == "" {
		t.Fatalf("transition completed: %+v %v", completed, err)
	}
	if _, err := svc.MarkApproved(ctx, "APR-0042"); !IsConflict(err) {
		t.Fatalf("expected conflict after completion, got %v", err)
	}
}

func TestTaskRejectionAndRestartPersistence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "tasks.db")
	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	svc := NewService(store)
	task := &Task{EmployeeID: "emp-hr-1", Prompt: "Export HR records", PlanJSON: `{}`}
	if err := svc.Create(ctx, task); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := svc.BindApproval(ctx, task.ID, "APR-0099"); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if err := svc.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	reopened, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	restarted := NewService(reopened)
	rejected, err := restarted.MarkRejected(ctx, "APR-0099", "denied by approver")
	if err != nil || rejected.Status != StatusRejected {
		t.Fatalf("reject after restart: %+v %v", rejected, err)
	}
	if _, err := restarted.Transition(ctx, task.ID, StatusRunning, "", ""); !IsConflict(err) {
		t.Fatalf("expected conflict on rejected task, got %v", err)
	}
	list, err := restarted.List(ctx, "emp-hr-1", StatusRejected)
	if err != nil || len(list) != 1 {
		t.Fatalf("list rejected: %+v %v", list, err)
	}
}

func TestTaskValidation(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	if err := svc.Create(ctx, &Task{}); err == nil {
		t.Fatal("expected validation error")
	}
	bad := &Task{EmployeeID: "emp-1", Prompt: "hi", Status: "bogus"}
	if err := svc.Create(ctx, bad); err == nil {
		t.Fatal("expected invalid status error")
	}
	if _, err := svc.Get(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
