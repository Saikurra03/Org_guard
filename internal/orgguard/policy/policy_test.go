// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"context"
	"path/filepath"
	"testing"
)

func newTestStore(t *testing.T) *SQLiteStore {
	t.Helper()
	s, err := NewSQLiteStore(filepath.Join(t.TempDir(), "orgguard.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestBaselineMatrix(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	cases := []struct {
		dept, resource, op string
		want               Effect
		approvable         bool
		rowScope           RowScope
		fieldScope         FieldScope
	}{
		{"dept-dev", "res-source-code", "READ", EffectAllow, false, RowScopeAll, FieldScopeFull},
		{"dept-dev", "res-deploy-pipeline", "WRITE", EffectRequireApproval, true, RowScopeAll, FieldScopeFull},
		{"dept-dev", "res-employee-directory", "READ", EffectRequireApproval, true, RowScopeOrgDirectory, FieldScopeBasic},
		{"dept-dev", "res-hr-records", "READ", EffectRequireApproval, true, RowScopeOrgDirectory, FieldScopeBasic},
		{"dept-dev", "res-financial-reports", "READ", EffectDeny, false, RowScopeNone, ""},
		{"dept-dev", "res-payroll", "EXPORT", EffectDeny, false, RowScopeNone, ""},
		{"dept-hr", "res-employee-directory", "READ", EffectAllow, false, RowScopeOrgDirectory, FieldScopeBasic},
		{"dept-hr", "res-hr-records", "READ", EffectRequireApproval, true, RowScopeOrgDirectory, FieldScopeFull},
		{"dept-hr", "res-financial-reports", "READ", EffectDeny, false, RowScopeNone, ""},
		{"dept-finance", "res-financial-reports", "READ", EffectAllow, false, RowScopeAll, FieldScopeFull},
		{"dept-finance", "res-payroll", "READ", EffectRequireApproval, true, RowScopeAll, FieldScopeFull},
		{"dept-finance", "res-hr-records", "READ", EffectRequireApproval, true, RowScopeOrgDirectory, FieldScopeBasic},
		{"dept-testing", "res-test-plans", "READ", EffectAllow, false, RowScopeAll, FieldScopeBasic},
		{"dept-testing", "res-bug-tracker", "READ", EffectAllow, false, RowScopeAll, FieldScopeBasic},
		{"dept-testing", "res-deploy-pipeline", "WRITE", EffectDeny, false, RowScopeNone, ""},
		{"dept-testing", "res-hr-records", "READ", EffectDeny, false, RowScopeNone, ""},
	}
	for _, tc := range cases {
		d, err := s.Evaluate(ctx, tc.dept, "", tc.resource, tc.op)
		if err != nil {
			t.Fatalf("%s/%s/%s: %v", tc.dept, tc.resource, tc.op, err)
		}
		if d.Effect != tc.want || d.Approvable != tc.approvable || d.RowScope != tc.rowScope || d.FieldScope != tc.fieldScope {
			t.Errorf("%s/%s/%s: got %+v, want %s approvable=%v row=%s field=%s",
				tc.dept, tc.resource, tc.op, d, tc.want, tc.approvable, tc.rowScope, tc.fieldScope)
		}
	}
}

func TestVersionedPolicyChangeAndFailClosed(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	v1, err := s.CurrentVersion(ctx)
	if err != nil || v1 != 1 {
		t.Fatalf("initial version: %d %v", v1, err)
	}
	p := &Policy{
		ID: "pol-admin-allow", Name: "Admin test", Effect: EffectAllow,
		SubjectDept: "dept-dev", ResourceID: "res-financial-reports", Operation: "READ",
		Priority: 200, RowScope: RowScopeAll, FieldScope: FieldScopeFull,
	}
	if err := s.Save(ctx, p, "admin-1", "temporary override"); err != nil {
		t.Fatal(err)
	}
	if p.Version != 2 {
		t.Fatalf("expected version 2, got %d", p.Version)
	}
	d, _ := s.Evaluate(ctx, "dept-dev", "", "res-financial-reports", "READ")
	if d.Effect != EffectAllow {
		t.Fatalf("expected new policy effect ALLOW, got %+v", d)
	}
	if err := s.Disable(ctx, p.ID, "admin-1", "revert"); err != nil {
		t.Fatal(err)
	}
	d, _ = s.Evaluate(ctx, "dept-dev", "", "res-financial-reports", "READ")
	if d.Effect != EffectDeny {
		t.Fatalf("expected absolute DENY restored, got %+v", d)
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	bad := &Policy{Name: "bad", Effect: EffectAllow, Approvable: true}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected approvable ALLOW to be invalid")
	}
}
