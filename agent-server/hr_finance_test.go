// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"
)

func TestHRDBSeedAndQuery(t *testing.T) {
	hdb, err := NewHRDB(t.TempDir() + "/hr_test.db")
	if err != nil {
		t.Fatalf("failed to create HRDB: %v", err)
	}
	defer hdb.Close()

	// Verify 100 records seeded
	count, err := hdb.countEmployees()
	if err != nil {
		t.Fatalf("failed to count employees: %v", err)
	}
	if count != 100 {
		t.Fatalf("expected 100 employees, got %d", count)
	}

	// Query all employees in a department
	result, err := hdb.Query(QueryRequest{EmployeeID: "EMP-001", Department: "Development"})
	if err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if result.RowCount == 0 {
		t.Fatalf("expected Development department to have employees")
	}
	for _, row := range result.Rows {
		if row["department"] != "Development" {
			t.Fatalf("expected Development department, got %v", row["department"])
		}
	}

	// Query single employee by joining year + department
	result2, err := hdb.Query(QueryRequest{
		EmployeeID:   "EMP-001",
		Department:   "Development",
		JoiningYear:  2025,
	})
	if err != nil {
		t.Fatalf("query failed: %v", err)
	}
	for _, row := range result2.Rows {
		if row["department"] != "Development" {
			t.Fatalf("expected Development department, got %v", row["department"])
		}
		joining := row["joining_date"].(string)
		if joining[:4] != "2025" {
			t.Fatalf("expected joining year 2025, got %s", joining)
		}
	}
}

func TestHRDBRedactionNonFinance(t *testing.T) {
	hdb, err := NewHRDB(t.TempDir() + "/hr_redact_test.db")
	if err != nil {
		t.Fatalf("failed to create HRDB: %v", err)
	}
	defer hdb.Close()

	// Basic field scope (non-salary authorization) redacts salary regardless of query filter.
	result, err := hdb.Query(QueryRequest{
		EmployeeID: "EMP-001",
		Department: "Finance",
		FieldScope: "basic",
	})
	if err != nil {
		t.Fatalf("query failed: %v", err)
	}

	if len(result.RedactedColumns) == 0 {
		t.Fatal("expected salary to be redacted for non-finance query")
	}
	if !contains(result.RedactedColumns, "salary") {
		t.Fatalf("expected salary in redacted_columns, got %v", result.RedactedColumns)
	}

	// Check that salary field shows [REDACTED]
	for _, row := range result.Rows {
		if row["salary"] != "[REDACTED]" {
			t.Fatalf("expected salary to be [REDACTED], got %v", row["salary"])
		}
	}
}

func TestHRDBFinanceAggregation(t *testing.T) {
	hdb, err := NewHRDB(t.TempDir() + "/hr_finance_test.db")
	if err != nil {
		t.Fatalf("failed to create HRDB: %v", err)
	}
	defer hdb.Close()

	// Finance aggregation - avg_salary
	result, err := hdb.Query(QueryRequest{
		EmployeeID:   "EMP-001",
		Department:   "Finance",
		Aggregation:  "avg_salary",
	})
	if err != nil {
		t.Fatalf("avg_salary query failed: %v", err)
	}
	if result.Aggregation != "avg_salary" {
		t.Fatalf("expected avg_salary aggregation, got %s", result.Aggregation)
	}
	if len(result.Rows) != 1 {
		t.Fatalf("expected 1 row for avg_salary, got %d", len(result.Rows))
	}
	if result.Columns[0] != "average_salary" {
		t.Fatalf("expected average_salary column, got %s", result.Columns[0])
	}

	// Highest paid
	result2, err := hdb.Query(QueryRequest{
		EmployeeID:   "EMP-001",
		Department:   "Finance",
		Aggregation:  "highest_paid",
	})
	if err != nil {
		t.Fatalf("highest_paid query failed: %v", err)
	}
	if len(result2.Rows) != 1 {
		t.Fatalf("expected 1 row for highest_paid, got %d", len(result2.Rows))
	}

	// Lowest paid
	result3, err := hdb.Query(QueryRequest{
		EmployeeID:   "EMP-001",
		Department:   "Finance",
		Aggregation:  "lowest_paid",
	})
	if err != nil {
		t.Fatalf("lowest_paid query failed: %v", err)
	}
	if len(result3.Rows) != 1 {
		t.Fatalf("expected 1 row for lowest_paid, got %d", len(result3.Rows))
	}

	// Department-wise expenditure
	result4, err := hdb.Query(QueryRequest{
		EmployeeID:   "EMP-001",
		Department:   "Finance",
		Aggregation:  "dept_salary_expenditure",
	})
	if err != nil {
		t.Fatalf("dept_salary_expenditure query failed: %v", err)
	}
	if len(result4.Rows) != 4 {
		t.Fatalf("expected 4 departments, got %d", len(result4.Rows))
	}
}

func TestHRDBFiltering(t *testing.T) {
	hdb, err := NewHRDB(t.TempDir() + "/hr_filter_test.db")
	if err != nil {
		t.Fatalf("failed to create HRDB: %v", err)
	}
	defer hdb.Close()

	// Filter by department
	result, err := hdb.Query(QueryRequest{
		EmployeeID: "EMP-001",
		Department: "HR",
	})
	if err != nil {
		t.Fatalf("department filter query failed: %v", err)
	}
	for _, row := range result.Rows {
		if row["department"] != "HR" {
			t.Fatalf("expected all rows to be HR department, got %v", row["department"])
		}
	}
	if result.RowCount == 0 {
		t.Fatal("expected HR department to have employees")
	}

	// Filter by joining year
	result2, err := hdb.Query(QueryRequest{
		EmployeeID:   "EMP-001",
		JoiningYear:  2025,
	})
	if err != nil {
		t.Fatalf("joining year filter query failed: %v", err)
	}
	for _, row := range result2.Rows {
		joining := row["joining_date"].(string)
		if joining[:4] != "2025" {
			t.Fatalf("expected joining year 2025, got %s", joining)
		}
	}
}

func TestHRDBExport(t *testing.T) {
	hdb, err := NewHRDB(t.TempDir() + "/hr_export_test.db")
	if err != nil {
		t.Fatalf("failed to create HRDB: %v", err)
	}
	defer hdb.Close()

	reader, err := hdb.CSVExport(QueryRequest{
		EmployeeID: "EMP-001",
		Limit:      5,
	})
	if err != nil {
		t.Fatalf("CSV export failed: %v", err)
	}

	// Read the CSV content
	buf := make([]byte, 4096)
	n, err := reader.Read(buf)
	if err != nil && err.Error() != "EOF" {
		t.Fatalf("failed to read CSV: %v", err)
	}
	content := string(buf[:n])
	if content == "" {
		t.Fatal("expected non-empty CSV content")
	}
	if !strings.Contains(content, "employee_id") {
		t.Fatalf("expected employee_id column in CSV, got: %s", content[:100])
	}
}
