// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package identity

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func tempDBPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, "identity.db")
}

func newTestService(t *testing.T) (*Service, func()) {
	t.Helper()
	path := tempDBPath(t)
	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	svc := NewService(store)
	return svc, func() {
		_ = store.Close()
	}
}

func TestEmployeeValidate(t *testing.T) {
	tests := []struct {
		name    string
		emp     *Employee
		wantErr bool
	}{
		{
			name:    "valid active employee",
			emp:     &Employee{ID: "e1", Name: "Alice", Status: StatusActive},
			wantErr: false,
		},
		{
			name:    "valid suspended employee",
			emp:     &Employee{ID: "e2", Name: "Bob", Status: StatusSuspended},
			wantErr: false,
		},
		{
			name:    "missing ID",
			emp:     &Employee{Name: "Alice", Status: StatusActive},
			wantErr: true,
		},
		{
			name:    "missing name",
			emp:     &Employee{ID: "e1", Status: StatusActive},
			wantErr: true,
		},
		{
			name:    "invalid status",
			emp:     &Employee{ID: "e1", Name: "Alice", Status: "invalid"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.emp.Validate()
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestEmployeeIsActive(t *testing.T) {
	e := &Employee{ID: "e1", Name: "Alice", Status: StatusActive}
	if !e.IsActive() {
		t.Fatal("expected active employee to be active")
	}

	e.Status = StatusSuspended
	if e.IsActive() {
		t.Fatal("expected suspended employee to not be active")
	}
}

func TestServiceCreateAndGetEmployee(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	emp := &Employee{ID: "e1", Name: "Alice", Email: "alice@example.com", Status: StatusActive}
	if err := svc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	got, err := svc.GetEmployee(ctx, "e1")
	if err != nil {
		t.Fatalf("failed to get employee: %v", err)
	}

	if got.ID != "e1" {
		t.Errorf("expected ID e1, got %q", got.ID)
	}
	if got.Name != "Alice" {
		t.Errorf("expected name Alice, got %q", got.Name)
	}
	if got.Email != "alice@example.com" {
		t.Errorf("expected email alice@example.com, got %q", got.Email)
	}
	if got.Status != StatusActive {
		t.Errorf("expected status active, got %q", got.Status)
	}
	if got.CreatedAt.IsZero() {
		t.Error("expected CreatedAt to be set")
	}
	if got.UpdatedAt.IsZero() {
		t.Error("expected UpdatedAt to be set")
	}
}

func TestServiceCreateEmployeeDuplicate(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	emp := &Employee{ID: "e1", Name: "Alice", Status: StatusActive}
	if err := svc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	// Try to create again with same ID
	dup := &Employee{ID: "e1", Name: "Alice2", Status: StatusActive}
	err := svc.CreateEmployee(ctx, dup)
	if !IsDuplicate(err) {
		t.Fatalf("expected duplicate error, got %v", err)
	}
}

func TestServiceCreateEmployeeValidation(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	// Missing ID
	err := svc.CreateEmployee(ctx, &Employee{Name: "Alice", Status: StatusActive})
	if err == nil {
		t.Fatal("expected validation error for missing ID")
	}

	// Missing name
	err = svc.CreateEmployee(ctx, &Employee{ID: "e1", Status: StatusActive})
	if err == nil {
		t.Fatal("expected validation error for missing name")
	}

	// Nil employee
	err = svc.CreateEmployee(ctx, nil)
	if err == nil {
		t.Fatal("expected error for nil employee")
	}
}

func TestServiceListEmployees(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	// Create three employees
	for i, name := range []string{"Alice", "Bob", "Charlie"} {
		emp := &Employee{ID: "e" + string(rune('1'+i)), Name: name, Status: StatusActive}
		if err := svc.CreateEmployee(ctx, emp); err != nil {
			t.Fatalf("failed to create employee %s: %v", name, err)
		}
	}

	employees, err := svc.ListEmployees(ctx)
	if err != nil {
		t.Fatalf("failed to list employees: %v", err)
	}

	if len(employees) != 3 {
		t.Fatalf("expected 3 employees, got %d", len(employees))
	}
}

func TestServiceUpdateEmployee(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	emp := &Employee{ID: "e1", Name: "Alice", Email: "alice@old.com", Status: StatusActive}
	if err := svc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	// Update name and email
	err := svc.UpdateEmployee(ctx, "e1", Employee{Name: "Alice Smith", Email: "alice@new.com"})
	if err != nil {
		t.Fatalf("failed to update employee: %v", err)
	}

	got, err := svc.GetEmployee(ctx, "e1")
	if err != nil {
		t.Fatalf("failed to get employee: %v", err)
	}

	if got.Name != "Alice Smith" {
		t.Errorf("expected name Alice Smith, got %q", got.Name)
	}
	if got.Email != "alice@new.com" {
		t.Errorf("expected email alice@new.com, got %q", got.Email)
	}
}

func TestServiceUpdateEmployeeNotFound(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	err := svc.UpdateEmployee(ctx, "nonexistent", Employee{Name: "Nobody"})
	if !IsNotFound(err) {
		t.Fatalf("expected not found error, got %v", err)
	}
}

func TestServiceSuspendAndActivateEmployee(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	emp := &Employee{ID: "e1", Name: "Alice", Status: StatusActive}
	if err := svc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	// Suspend
	if err := svc.SuspendEmployee(ctx, "e1"); err != nil {
		t.Fatalf("failed to suspend employee: %v", err)
	}

	active, err := svc.IsEmployeeActive(ctx, "e1")
	if err != nil {
		t.Fatalf("failed to check employee status: %v", err)
	}
	if active {
		t.Error("expected employee to not be active after suspension")
	}

	// Activate
	if err := svc.ActivateEmployee(ctx, "e1"); err != nil {
		t.Fatalf("failed to activate employee: %v", err)
	}

	active, err = svc.IsEmployeeActive(ctx, "e1")
	if err != nil {
		t.Fatalf("failed to check employee status: %v", err)
	}
	if !active {
		t.Error("expected employee to be active after activation")
	}
}

func TestServiceGetEmployeeNotFound(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	_, err := svc.GetEmployee(ctx, "nonexistent")
	if !IsNotFound(err) {
		t.Fatalf("expected not found error, got %v", err)
	}
}

func TestServiceEmployeeExists(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	emp := &Employee{ID: "e1", Name: "Alice", Status: StatusActive}
	if err := svc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	exists, err := svc.store.EmployeeExists(ctx, "e1")
	if err != nil {
		t.Fatalf("failed to check existence: %v", err)
	}
	if !exists {
		t.Error("expected employee to exist")
	}

	exists, err = svc.store.EmployeeExists(ctx, "nonexistent")
	if err != nil {
		t.Fatalf("failed to check existence: %v", err)
	}
	if exists {
		t.Error("expected employee to not exist")
	}
}

func TestServicePersistenceAfterRestart(t *testing.T) {
	t.Helper()
	path := tempDBPath(t)

	// First service instance: create an employee
	store1, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	svc1 := NewService(store1)

	ctx := context.Background()
	emp := &Employee{ID: "e1", Name: "Alice", Status: StatusActive}
	if err := svc1.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	// Close first instance
	if err := store1.Close(); err != nil {
		t.Fatalf("failed to close store: %v", err)
	}

	// Second service instance: read the same employee
	store2, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("failed to reopen store: %v", err)
	}
	defer store2.Close()
	svc2 := NewService(store2)

	got, err := svc2.GetEmployee(ctx, "e1")
	if err != nil {
		t.Fatalf("failed to get employee after restart: %v", err)
	}
	if got.ID != "e1" || got.Name != "Alice" {
		t.Errorf("expected employee e1/Alice after restart, got %s/%s", got.ID, got.Name)
	}
}

func TestStoreErrors(t *testing.T) {
	// Test that IsNotFound and IsDuplicate work correctly
	if !IsNotFound(ErrNotFound) {
		t.Error("IsNotFound should return true for ErrNotFound")
	}
	if IsNotFound(ErrDuplicate) {
		t.Error("IsNotFound should return false for ErrDuplicate")
	}
	if !IsDuplicate(ErrDuplicate) {
		t.Error("IsDuplicate should return true for ErrDuplicate")
	}
	if IsDuplicate(ErrNotFound) {
		t.Error("IsDuplicate should return false for ErrNotFound")
	}

	// Test error wrapping
	wrapped := fmt.Errorf("wrap: %w", ErrNotFound)
	if !errors.Is(wrapped, ErrNotFound) {
		t.Error("wrapped error should match ErrNotFound via errors.Is")
	}
}

func TestEmployeeValidateStatus(t *testing.T) {
	if err := StatusActive.ValidateStatus(); err != nil {
		t.Errorf("active status should be valid: %v", err)
	}
	if err := StatusSuspended.ValidateStatus(); err != nil {
		t.Errorf("suspended status should be valid: %v", err)
	}
	if err := Status("invalid").ValidateStatus(); err == nil {
		t.Error("invalid status should return error")
	}
}

func TestNowVariable(t *testing.T) {
	originalNow := Now
	defer func() { Now = originalNow }()

	fixedTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	Now = func() time.Time { return fixedTime }

	emp := &Employee{ID: "e1", Name: "Test", Status: StatusActive}
	if err := emp.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()
	if err := svc.CreateEmployee(ctx, emp); err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}

	got, err := svc.GetEmployee(ctx, "e1")
	if err != nil {
		t.Fatalf("failed to get employee: %v", err)
	}

	if !got.CreatedAt.Equal(fixedTime) {
		t.Errorf("expected CreatedAt %v, got %v", fixedTime, got.CreatedAt)
	}
}
