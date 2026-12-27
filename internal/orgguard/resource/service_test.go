// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func tempDBPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, "resource.db")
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

func TestResourceValidate(t *testing.T) {
	tests := []struct {
		name    string
		res     *Resource
		wantErr bool
	}{
		{
			name:    "valid public resource",
			res:     &Resource{ID: "r1", Name: "Public API", Type: "api_endpoint", OwnerDeptID: "d1", Sensitivity: SensitivityPublic},
			wantErr: false,
		},
		{
			name:    "valid restricted resource",
			res:     &Resource{ID: "r2", Name: "Secret DB", Type: "database", OwnerDeptID: "d2", Sensitivity: SensitivityRestricted},
			wantErr: false,
		},
		{
			name:    "missing ID",
			res:     &Resource{Name: "Test", Type: "api", OwnerDeptID: "d1", Sensitivity: SensitivityPublic},
			wantErr: true,
		},
		{
			name:    "missing name",
			res:     &Resource{ID: "r1", Type: "api", OwnerDeptID: "d1", Sensitivity: SensitivityPublic},
			wantErr: true,
		},
		{
			name:    "missing type",
			res:     &Resource{ID: "r1", Name: "Test", OwnerDeptID: "d1", Sensitivity: SensitivityPublic},
			wantErr: true,
		},
		{
			name:    "missing owner department",
			res:     &Resource{ID: "r1", Name: "Test", Type: "api", Sensitivity: SensitivityPublic},
			wantErr: true,
		},
		{
			name:    "invalid sensitivity",
			res:     &Resource{ID: "r1", Name: "Test", Type: "api", OwnerDeptID: "d1", Sensitivity: "TOP_SECRET"},
			wantErr: true,
		},
		{
			name:    "empty sensitivity",
			res:     &Resource{ID: "r1", Name: "Test", Type: "api", OwnerDeptID: "d1"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.res.Validate()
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

func TestResourceSensitivityIsValid(t *testing.T) {
	if !SensitivityPublic.IsValid() {
		t.Error("PUBLIC should be valid")
	}
	if !SensitivityInternal.IsValid() {
		t.Error("INTERNAL should be valid")
	}
	if !SensitivityConfidential.IsValid() {
		t.Error("CONFIDENTIAL should be valid")
	}
	if !SensitivityRestricted.IsValid() {
		t.Error("RESTRICTED should be valid")
	}
	if Sensitivity("INVALID").IsValid() {
		t.Error("INVALID should not be valid")
	}
}

func TestServiceCreateAndGetResource(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	res := &Resource{
		ID:          "r1",
		Name:        "Customer Database",
		Description: "Contains customer PII",
		Type:        "database",
		OwnerDeptID: "d1",
		Sensitivity: SensitivityConfidential,
	}
	if err := svc.CreateResource(ctx, res); err != nil {
		t.Fatalf("failed to create resource: %v", err)
	}

	got, err := svc.GetResource(ctx, "r1")
	if err != nil {
		t.Fatalf("failed to get resource: %v", err)
	}

	if got.ID != "r1" {
		t.Errorf("expected ID r1, got %q", got.ID)
	}
	if got.Name != "Customer Database" {
		t.Errorf("expected name Customer Database, got %q", got.Name)
	}
	if got.Type != "database" {
		t.Errorf("expected type database, got %q", got.Type)
	}
	if got.OwnerDeptID != "d1" {
		t.Errorf("expected owner d1, got %q", got.OwnerDeptID)
	}
	if got.Sensitivity != SensitivityConfidential {
		t.Errorf("expected sensitivity CONFIDENTIAL, got %q", got.Sensitivity)
	}
	if got.CreatedAt.IsZero() {
		t.Error("expected CreatedAt to be set")
	}
}

func TestServiceCreateResourceDuplicate(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	res := &Resource{ID: "r1", Name: "Test", Type: "api", OwnerDeptID: "d1", Sensitivity: SensitivityPublic}
	if err := svc.CreateResource(ctx, res); err != nil {
		t.Fatalf("failed to create resource: %v", err)
	}

	dup := &Resource{ID: "r1", Name: "Test2", Type: "api", OwnerDeptID: "d1", Sensitivity: SensitivityPublic}
	err := svc.CreateResource(ctx, dup)
	if !IsDuplicate(err) {
		t.Fatalf("expected duplicate error, got %v", err)
	}
}

func TestServiceListResources(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	for i, name := range []string{"Public API", "Internal Wiki", "Confidential DB"} {
		res := &Resource{
			ID:          "r" + string(rune('1'+i)),
			Name:        name,
			Type:        "api",
			OwnerDeptID: "d1",
			Sensitivity: SensitivityInternal,
		}
		if err := svc.CreateResource(ctx, res); err != nil {
			t.Fatalf("failed to create resource %s: %v", name, err)
		}
	}

	resources, err := svc.ListResources(ctx)
	if err != nil {
		t.Fatalf("failed to list resources: %v", err)
	}

	if len(resources) != 3 {
		t.Fatalf("expected 3 resources, got %d", len(resources))
	}
}

func TestServiceUpdateResource(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	res := &Resource{ID: "r1", Name: "Test", Type: "api", OwnerDeptID: "d1", Sensitivity: SensitivityInternal}
	if err := svc.CreateResource(ctx, res); err != nil {
		t.Fatalf("failed to create resource: %v", err)
	}

	updates := Resource{Name: "Updated Test", Sensitivity: SensitivityConfidential}
	if err := svc.UpdateResource(ctx, "r1", updates); err != nil {
		t.Fatalf("failed to update resource: %v", err)
	}

	got, err := svc.GetResource(ctx, "r1")
	if err != nil {
		t.Fatalf("failed to get resource: %v", err)
	}

	if got.Name != "Updated Test" {
		t.Errorf("expected name Updated Test, got %q", got.Name)
	}
	if got.Sensitivity != SensitivityConfidential {
		t.Errorf("expected sensitivity CONFIDENTIAL, got %q", got.Sensitivity)
	}
}

func TestServiceUpdateResourceNotFound(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	err := svc.UpdateResource(ctx, "nonexistent", Resource{Name: "Nobody"})
	if !IsNotFound(err) {
		t.Fatalf("expected not found error, got %v", err)
	}
}

func TestServiceGetResourceNotFound(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()

	_, err := svc.GetResource(ctx, "nonexistent")
	if !IsNotFound(err) {
		t.Fatalf("expected not found error, got %v", err)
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
	res := &Resource{ID: "r1", Name: "Test DB", Type: "database", OwnerDeptID: "d1", Sensitivity: SensitivityRestricted}
	if err := svc1.CreateResource(ctx, res); err != nil {
		t.Fatalf("failed to create resource: %v", err)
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

	got, err := svc2.GetResource(ctx, "r1")
	if err != nil {
		t.Fatalf("failed to get resource after restart: %v", err)
	}
	if got.ID != "r1" || got.Name != "Test DB" {
		t.Errorf("expected resource r1/Test DB after restart, got %s/%s", got.ID, got.Name)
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

	fixedTime := time.Date(2026, 6, 15, 10, 30, 0, 0, time.UTC)
	Now = func() time.Time { return fixedTime }

	svc, cleanup := newTestService(t)
	defer cleanup()

	ctx := context.Background()
	res := &Resource{ID: "r1", Name: "Test", Type: "api", OwnerDeptID: "d1", Sensitivity: SensitivityPublic}
	if err := svc.CreateResource(ctx, res); err != nil {
		t.Fatalf("failed to create resource: %v", err)
	}

	got, err := svc.GetResource(ctx, "r1")
	if err != nil {
		t.Fatalf("failed to get resource: %v", err)
	}

	if !got.CreatedAt.Equal(fixedTime) {
		t.Errorf("expected CreatedAt %v, got %v", fixedTime, got.CreatedAt)
	}
}
