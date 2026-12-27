// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

// Package data provides an isolated business database for synthetic HR,
// Finance and Testing records. Every query is gated by the OrgGuard
// authorization engine before any row is read, and applies field-level
// redaction on REDACT verdicts.
package data

import (
	"fmt"
	"time"
)

// QueryRequest describes an authorized business-data query.
type QueryRequest struct {
	EmployeeID  string            `json:"employee_id"`
	ResourceID  string            `json:"resource_id"`
	Operation   string            `json:"operation"`
	Dataset     string            `json:"dataset"`
	Aggregation string            `json:"aggregation,omitempty"`
	FieldScope  string            `json:"field_scope,omitempty"`
	RowScope    string            `json:"row_scope,omitempty"`
	RowDept     string            `json:"row_dept,omitempty"`
	SortBy      string            `json:"sort_by,omitempty"`
	SortDir     string            `json:"sort_dir,omitempty"`
	Filters     map[string]string `json:"filters,omitempty"`
	Limit       int               `json:"limit,omitempty"`
}

// QueryResult holds rows (or aggregation rows), applied redaction and verdict.
type QueryResult struct {
	Verdict         string           `json:"verdict"`
	Reason          string           `json:"reason"`
	ResourceID      string           `json:"resource_id"`
	Dataset         string           `json:"dataset"`
	Aggregation     string           `json:"aggregation,omitempty"`
	Columns         []string         `json:"columns"`
	Rows            []map[string]any `json:"rows"`
	RedactedColumns []string         `json:"redacted_columns,omitempty"`
	QueriedAt       time.Time        `json:"queried_at"`
}

// Validate checks the request against allowlisted datasets, aggregations and filters.
func (q *QueryRequest) Validate() error {
	if q.EmployeeID == "" {
		return fmt.Errorf("employee_id is required")
	}
	if q.ResourceID == "" {
		return fmt.Errorf("resource_id is required")
	}
	if q.Operation == "" {
		q.Operation = "READ"
	}
	switch q.Operation {
	case "READ", "WRITE", "EXPORT", "DELETE":
	default:
		return fmt.Errorf("invalid operation: %q", q.Operation)
	}
	if !IsAllowedDataset(q.Dataset) {
		return fmt.Errorf("unsupported dataset: %q", q.Dataset)
	}
	if q.Aggregation != "" && !IsAllowedAggregation(q.Aggregation) {
		return fmt.Errorf("unsupported aggregation: %q", q.Aggregation)
	}
	for k := range q.Filters {
		if !IsAllowedFilter(k) {
			return fmt.Errorf("unsupported filter: %q", k)
		}
	}
	if q.SortBy != "" && !IsAllowedSort(q.SortBy) {
		return fmt.Errorf("unsupported sort column: %q", q.SortBy)
	}
	if q.SortDir != "" && q.SortDir != "ASC" && q.SortDir != "DESC" {
		return fmt.Errorf("invalid sort direction: %q", q.SortDir)
	}
	if q.Limit < 0 || q.Limit > 500 {
		return fmt.Errorf("limit must be between 1 and 500")
	}
	if q.Limit == 0 {
		q.Limit = 100
	}
	return nil
}

var allowedDatasets = map[string]bool{
	"hr_employees":           true,
	"fin_payroll":            true,
	"fin_department_expenses": true,
	"qa_test_cases":          true,
	"qa_bugs":                true,
}

var allowedAggregations = map[string]bool{
	"":                        true,
	"count":                   true,
	"avg_salary":              true,
	"max_salary":              true,
	"min_salary":              true,
	"dept_salary_expenditure": true,
	"dept_employee_count":     true,
	"payroll_summary":         true,
	"highest_paid":            true,
	"lowest_paid":             true,
}

var allowedFilters = map[string]bool{
	"department":   true,
	"joining_year": true,
	"status":       true,
	"employee_id":  true,
	"month":        true,
	"min_salary":   true,
	"max_salary":   true,
	"location":     true,
	"module":       true,
	"severity":     true,
	"priority":     true,
}

// IsAllowedDataset reports whether dataset is a supported business table.
func IsAllowedDataset(d string) bool { return allowedDatasets[d] }

// IsAllowedAggregation reports whether aggregation is allowlisted.
func IsAllowedAggregation(a string) bool { return allowedAggregations[a] }

// IsAllowedFilter reports whether key is an allowlisted filter parameter.
func IsAllowedFilter(k string) bool { return allowedFilters[k] }

var allowedSorts = map[string]bool{
	"employee_id": true, "name": true, "department": true, "designation": true,
	"joining_date": true, "salary": true, "employment_status": true, "location": true,
	"month": true, "id": true, "title": true, "severity": true, "priority": true,
}

// IsAllowedSort reports whether column is an allowlisted ORDER BY column.
func IsAllowedSort(column string) bool { return allowedSorts[column] }
