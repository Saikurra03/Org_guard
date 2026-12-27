// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"errors"
)

// Store is the storage interface for classified resources.
type Store interface {
	// CreateResource inserts a new resource. Returns ErrDuplicate if the ID
	// already exists.
	CreateResource(ctx context.Context, r *Resource) error
	// GetResource retrieves a resource by ID. Returns ErrNotFound if missing.
	GetResource(ctx context.Context, id string) (*Resource, error)
	// ListResources returns all resources.
	ListResources(ctx context.Context) ([]*Resource, error)
	// UpdateResource updates an existing resource. Returns ErrNotFound if missing.
	UpdateResource(ctx context.Context, r *Resource) error
	// ResourceExists returns true if a resource with the given ID exists.
	ResourceExists(ctx context.Context, id string) (bool, error)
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
