// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package identity

import (
	"context"
	"errors"
)

// Store is the storage interface for employee identities.
// Implementations are responsible for persistence; the service layer
// owns validation and business rules.
type Store interface {
	// CreateEmployee inserts a new employee. Returns ErrDuplicate if the ID
	// already exists.
	CreateEmployee(ctx context.Context, e *Employee) error
	// GetEmployee retrieves an employee by ID. Returns ErrNotFound if missing.
	GetEmployee(ctx context.Context, id string) (*Employee, error)
	// ListEmployees returns all employees.
	ListEmployees(ctx context.Context) ([]*Employee, error)
	// UpdateEmployee updates an existing employee. Returns ErrNotFound if missing.
	UpdateEmployee(ctx context.Context, e *Employee) error
	// EmployeeExists returns true if an employee with the given ID exists.
	EmployeeExists(ctx context.Context, id string) (bool, error)
	// Close releases any underlying resources.
	Close() error
}

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = newError("not found")

// ErrDuplicate is returned when a unique constraint is violated.
var ErrDuplicate = newError("duplicate")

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

func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound)
}

func IsDuplicate(err error) bool {
	return errors.Is(err, ErrDuplicate)
}
