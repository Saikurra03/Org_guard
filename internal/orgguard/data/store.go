// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package data

import (
	"context"
	"errors"
)

// ErrUnauthorized is returned when authorization denies or defers a query.
var ErrUnauthorized = errors.New("business data access not authorized")

// Store defines parameterized business-data read operations.
type Store interface {
	QueryRows(ctx context.Context, q *QueryRequest, allowedColumns []string) ([]string, []map[string]any, error)
	SeedIfEmpty(ctx context.Context) (bool, error)
	Close() error
}
