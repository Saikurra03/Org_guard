// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

// Package department implements department management for OrgGuard.
package department

import (
	"fmt"
	"time"
)

// Department represents an organizational unit.
type Department struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	ParentID    string    `json:"parent_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Validate checks that the department has required fields.
func (d *Department) Validate() error {
	if d.ID == "" {
		return fmt.Errorf("department ID is required")
	}
	if d.Name == "" {
		return fmt.Errorf("department name is required")
	}
	if d.ParentID == d.ID {
		return fmt.Errorf("department cannot be its own parent")
	}
	return nil
}

// Now returns the current time. Exposed for testing.
var Now = time.Now
