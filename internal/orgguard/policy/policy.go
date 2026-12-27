// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

// Package policy implements the authoritative, versioned, database-backed
// department/role/resource/operation access policy for OrgGuard.
package policy

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Effect is the decision produced by a matching policy rule.
type Effect string

const (
	EffectAllow            Effect = "ALLOW"
	EffectRequireApproval  Effect = "REQUIRE_APPROVAL"
	EffectRedact           Effect = "REDACT"
	EffectDeny             Effect = "DENY"
)

// RowScope describes server-side row filtering applied by data services.
type RowScope string

const (
	RowScopeAll          RowScope = "all"
	RowScopeOwnDept      RowScope = "own_department"
	RowScopeOrgDirectory RowScope = "org_directory"
	RowScopeNone         RowScope = "none"
)

// FieldScope describes which columns a data query may return.
type FieldScope string

const (
	FieldScopeBasic   FieldScope = "basic"
	FieldScopeFull    FieldScope = "full"
	FieldScopeRedact  FieldScope = "redact"
)

// Policy is a single versioned rule.
type Policy struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Effect      Effect     `json:"effect"`
	SubjectDept string     `json:"subject_department,omitempty"`
	SubjectRole string     `json:"subject_role,omitempty"`
	ResourceID  string     `json:"resource_id,omitempty"`
	Operation   string     `json:"operation,omitempty"`
	Approvable  bool       `json:"approvable"`
	RowScope    RowScope   `json:"row_scope,omitempty"`
	FieldScope  FieldScope `json:"field_scope,omitempty"`
	Priority    int        `json:"priority"`
	Enabled     bool       `json:"enabled"`
	Version     int        `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Decision is the evaluated policy result attached to an authorization decision.
type Decision struct {
	Effect      Effect
	Approvable  bool
	RowScope    RowScope
	FieldScope  FieldScope
	PolicyID    string
	Version     int
	Reason      string
}

// Evaluator is consumed by authz.Engine.
type Evaluator interface {
	Evaluate(ctx context.Context, departmentID, roleName, resourceID, operation string) (*Decision, error)
	CurrentVersion(ctx context.Context) (int, error)
}

// Validate checks a policy before persistence.
func (p *Policy) Validate() error {
	if p.Name == "" {
		return fmt.Errorf("policy name is required")
	}
	switch p.Effect {
	case EffectAllow, EffectRequireApproval, EffectRedact, EffectDeny:
	default:
		return fmt.Errorf("invalid effect: %q", p.Effect)
	}
	if p.Operation != "" {
		switch strings.ToUpper(p.Operation) {
		case "READ", "WRITE", "EXPORT", "DELETE":
		default:
			return fmt.Errorf("invalid operation: %q", p.Operation)
		}
	}
	if p.Approvable && p.Effect != EffectRequireApproval {
		return fmt.Errorf("only REQUIRE_APPROVAL policies can be approvable")
	}
	return nil
}
