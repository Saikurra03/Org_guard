// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package department

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func tempDBPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, "department.db")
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

func TestDepartmentValidate(t *testing.T) {
	tests := []struct {
		name    string
		dept    *Department
		wantErr bool
	}{
		{
			name:    "valid department",
			dept:    &Department{ID: "d1", Name: "Engineering"},
			wantErr: false,
		},
		{
			name:    "valid department with parent",
			dept:    &Department{ID: "d2", Name: "Frontend", ParentID: "d1"},
			wantErr: false,
		},
		{
			name:    "missing ID",
			dept:    &Department{Name: "Engineering"},
			wantErr: true,
		},
		{
			name:    "missing name",
			dept:    &Department{ID: "d1"},
			wantErr: true,
		},
		{
			name:    "self-parent",
			dept:    &Department{ID: "d1", Name: "Engineering", ParentID: "d1"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.dept.Validate()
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

func TestServiceCreateAndGetDepartment(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	dept := &Department{ID: "d1", Name: "Engineering", Description: "Engineering department"}
	if err := svc.CreateDepartment(ctx, dept); err != nil {
		t.Fatalf("failed to create department: %v", err)
	}

	got, err := svc.GetDepartment(ctx, "d1")
	if err != nil {
		t.Fatalf("failed to get department: %v", err)
	}

	if got.ID != "d1" {
		t.Errorf("expected ID d1, got %q", got.ID)
	}
	if got.Name != "Engineering" {
		t.Errorf("expected name Engineering, got %q", got.Name)
	}
	if got.Description != "Engineering department" {
		t.Errorf("expected description, got %q", got.Description)
	}
	if got.CreatedAt.IsZero() {
		t.Error("expected CreatedAt to be set")
	}
}

func TestServiceCreateDepartmentDuplicate(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	dept := &Department{ID: "d1", Name: "Engineering"}
	if err := svc.CreateDepartment(ctx, dept); err != nil {
		t.Fatalf("failed to create department: %v", err)
	}

	dup := &Department{ID: "d1", Name: "Engineering2"}
	err := svc.CreateDepartment(ctx, dup)
	if !IsDuplicate(err) {
		t.Fatalf("expected duplicate error, got %v", err)
	}
}

func TestServiceCreateDepartmentInvalidParent(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	// Create a department with a nonexistent parent
	dept := &Department{ID: "d1", Name: "Child", ParentID: "nonexistent"}
	err := svc.CreateDepartment(ctx, dept)
	if err == nil {
		t.Fatal("expected error for nonexistent parent department")
	}
}

func TestServiceListDepartments(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	for i, name := range []string{"Engineering", "Sales", "Marketing"} {
		dept := &Department{ID: "d" + string(rune('1'+i)), Name: name}
		if err := svc.CreateDepartment(ctx, dept); err != nil {
			t.Fatalf("failed to create department %s: %v", name, err)
		}
	}

	departments, err := svc.ListDepartments(ctx)
	if err != nil {
		t.Fatalf("failed to list departments: %v", err)
	}

	if len(departments) != 3 {
		t.Fatalf("expected 3 departments, got %d", len(departments))
	}
}

func TestServiceUpdateDepartment(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	dept := &Department{ID: "d1", Name: "Engineering", Description: "Old desc"}
	if err := svc.CreateDepartment(ctx, dept); err != nil {
		t.Fatalf("failed to create department: %v", err)
	}

	// Update name and description
	err := svc.UpdateDepartment(ctx, "d1", Department{Name: "Product Engineering", Description: "New desc"})
	if err != nil {
		t.Fatalf("failed to update department: %v", err)
	}

	got, err := svc.GetDepartment(ctx, "d1")
	if err != nil {
		t.Fatalf("failed to get department: %v", err)
	}

	if got.Name != "Product Engineering" {
		t.Errorf("expected name Product Engineering, got %q", got.Name)
	}
	if got.Description != "New desc" {
		t.Errorf("expected description New desc, got %q", got.Description)
	}
}

func TestServiceUpdateDepartmentCyclePrevention(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	// Create parent and child
	parent := &Department{ID: "d1", Name: "Parent"}
	child := &Department{ID: "d2", Name: "Child", ParentID: "d1"}
	if err := svc.CreateDepartment(ctx, parent); err != nil {
		t.Fatalf("failed to create parent: %v", err)
	}
	if err := svc.CreateDepartment(ctx, child); err != nil {
		t.Fatalf("failed to create child: %v", err)
	}

	// Try to make parent's parent = child (creates a cycle)
	err := svc.UpdateDepartment(ctx, "d1", Department{ParentID: "d2"})
	if err == nil {
		t.Fatal("expected error for creating a department cycle")
	}
}

func TestServiceGetDepartmentNotFound(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	_, err := svc.GetDepartment(ctx, "nonexistent")
	if !IsNotFound(err) {
		t.Fatalf("expected not found error, got %v", err)
	}
}

func TestServiceDepartmentExists(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	dept := &Department{ID: "d1", Name: "Engineering"}
	if err := svc.CreateDepartment(ctx, dept); err != nil {
		t.Fatalf("failed to create department: %v", err)
	}

	exists, err := svc.store.DepartmentExists(ctx, "d1")
	if err != nil {
		t.Fatalf("failed to check existence: %v", err)
	}
	if !exists {
		t.Error("expected department to exist")
	}

	exists, err = svc.store.DepartmentExists(ctx, "nonexistent")
	if err != nil {
		t.Fatalf("failed to check existence: %v", err)
	}
	if exists {
		t.Error("expected department to not exist")
	}
}

func TestPersistenceAfterRestart(t *testing.T) {
	t.Helper()
	path := tempDBPath(t)

	store1, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	svc1 := NewService(store1)

	ctx := context.Background()
	dept := &Department{ID: "d1", Name: "Engineering"}
	if err := svc1.CreateDepartment(ctx, dept); err != nil {
		t.Fatalf("failed to create department: %v", err)
	}

	if err := store1.Close(); err != nil {
		t.Fatalf("failed to close store: %v", err)
	}

	store2, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("failed to reopen store: %v", err)
	}
	defer store2.Close()
	svc2 := NewService(store2)

	got, err := svc2.GetDepartment(ctx, "d1")
	if err != nil {
		t.Fatalf("failed to get department after restart: %v", err)
	}
	if got.ID != "d1" || got.Name != "Engineering" {
		t.Errorf("expected department d1/Engineering after restart, got %s/%s", got.ID, got.Name)
	}
}

func TestStoreErrors(t *testing.T) {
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
}

func TestNowVariable(t *testing.T) {
	originalNow := Now
	defer func() { Now = originalNow }()

	fixedTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	Now = func() time.Time { return fixedTime }

	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()
	dept := &Department{ID: "d1", Name: "Engineering"}
	if err := svc.CreateDepartment(ctx, dept); err != nil {
		t.Fatalf("failed to create department: %v", err)
	}

	got, err := svc.GetDepartment(ctx, "d1")
	if err != nil {
		t.Fatalf("failed to get department: %v", err)
	}

	if !got.CreatedAt.Equal(fixedTime) {
		t.Errorf("expected CreatedAt %v, got %v", fixedTime, got.CreatedAt)
	}
}

var _ = errors.Is // ensure errors import is used if needed
