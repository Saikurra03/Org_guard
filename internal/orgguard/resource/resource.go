// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

// Package resource implements organizational resource classification for OrgGuard.
// Resource sensitivity is orthogonal to DLP pattern severity -- it represents
// the organization's classification of a protected resource (e.g. a database,
// API endpoint, or file store) independent of content-based scanning findings.
package resource

import (
	"fmt"
	"time"
)

// Sensitivity represents the organizational classification of a resource.
type Sensitivity string

const (
	// Publicly accessible information with no access restrictions.
	SensitivityPublic Sensitivity = "PUBLIC"
	// Internal information intended for organization-wide consumption.
	SensitivityInternal Sensitivity = "INTERNAL"
	// Sensitive information requiring role-based access control.
	SensitivityConfidential Sensitivity = "CONFIDENTIAL"
	// Highly restricted information requiring explicit authorization.
	SensitivityRestricted Sensitivity = "RESTRICTED"
)

// IsValid returns true if s is a defined sensitivity level.
func (s Sensitivity) IsValid() bool {
	switch s {
	case SensitivityPublic, SensitivityInternal, SensitivityConfidential, SensitivityRestricted:
		return true
	default:
		return false
	}
}

// Resource represents a protected organizational asset.
type Resource struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Description  string       `json:"description,omitempty"`
	Type         string       `json:"type"`            // e.g. "database", "api_endpoint", "file_store", "mcp_tool"
	OwnerDeptID  string       `json:"owner_department_id"`
	Sensitivity  Sensitivity  `json:"sensitivity"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

// Validate checks that the resource has required fields and a valid sensitivity.
func (r *Resource) Validate() error {
	if r.ID == "" {
		return fmt.Errorf("resource ID is required")
	}
	if r.Name == "" {
		return fmt.Errorf("resource name is required")
	}
	if r.Type == "" {
		return fmt.Errorf("resource type is required")
	}
	if r.OwnerDeptID == "" {
		return fmt.Errorf("owner department ID is required")
	}
	if !r.Sensitivity.IsValid() {
		return fmt.Errorf("invalid sensitivity: %q (must be PUBLIC, INTERNAL, CONFIDENTIAL, or RESTRICTED)", r.Sensitivity)
	}
	return nil
}

// Now returns the current time. Exposed for testing.
var Now = time.Now
