// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package department

import (
	"context"
	"errors"
)

// Store is the storage interface for departments.
type Store interface {
	// CreateDepartment inserts a new department. Returns ErrDuplicate if the ID
	// already exists.
	CreateDepartment(ctx context.Context, d *Department) error
	// GetDepartment retrieves a department by ID. Returns ErrNotFound if missing.
	GetDepartment(ctx context.Context, id string) (*Department, error)
	// ListDepartments returns all departments.
	ListDepartments(ctx context.Context) ([]*Department, error)
	// UpdateDepartment updates an existing department. Returns ErrNotFound if missing.
	UpdateDepartment(ctx context.Context, d *Department) error
	// DepartmentExists returns true if a department with the given ID exists.
	DepartmentExists(ctx context.Context, id string) (bool, error)
	// Close releases any underlying resources.
	Close() error
}

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = newError("not found")

// ErrDuplicate is returned when a unique constraint is violated.
var ErrDuplicate = newError("duplicate")

func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound)
}

func IsDuplicate(err error) bool {
	return errors.Is(err, ErrDuplicate)
}

type storeError struct {
	msg string
}

func newError(msg string) error {
	return &storeError{msg: msg}
}

func (e *storeError) Error() string {
	return e.msg
}

func (e *storeError) Is(target error) bool {
	t, ok := target.(*storeError)
	return ok && e.msg == t.msg
}
