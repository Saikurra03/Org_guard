// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"
)

func testCatalog() []ResourceInfo {
	return []ResourceInfo{
		{ID: "res-hr-records", Name: "Employee Records", OwnerDepartment: "dept-hr", Sensitivity: "RESTRICTED"},
		{ID: "res-payroll", Name: "Payroll System", OwnerDepartment: "dept-finance", Sensitivity: "RESTRICTED"},
		{ID: "res-financial-reports", Name: "Financial Reports", OwnerDepartment: "dept-finance", Sensitivity: "CONFIDENTIAL"},
		{ID: "res-source-code", Name: "Source Code Repository", OwnerDepartment: "dept-dev", Sensitivity: "CONFIDENTIAL"},
		{ID: "res-deploy-pipeline", Name: "Deployment Pipeline", OwnerDepartment: "dept-dev", Sensitivity: "RESTRICTED"},
		{ID: "res-test-plans", Name: "Test Plans", OwnerDepartment: "dept-testing", Sensitivity: "INTERNAL"},
		{ID: "res-bug-tracker", Name: "Bug Tracking System", OwnerDepartment: "dept-dev", Sensitivity: "INTERNAL"},
		{ID: "res-employee-directory", Name: "Employee Directory", OwnerDepartment: "dept-hr", Sensitivity: "INTERNAL"},
	}
}

func TestClassifierExamples(t *testing.T) {
	cases := []struct {
		name       string
		prompt     string
		dept       string
		resourceID string
		operation  string
		taskType   string
		agg        string
		filterKey  string
		filterVal  string
	}{
		{"dev button", "Change the login button to blue", "dept-dev", "res-source-code", "WRITE", "dev_code", "", "", ""},
		{"hr joined year", "Show employees who joined in 2025", "dept-hr", "res-employee-directory", "READ", "hr_query", "", "joining_year", "2025"},
		{"finance highest", "Who receives the highest salary?", "dept-finance", "res-financial-reports", "READ", "finance_query", "highest_paid", "", ""},
		{"qa login", "Test the login page", "dept-testing", "res-test-plans", "READ", "testing", "", "", ""},
		{"typo ui", "chnage the ui", "dept-hr", "res-source-code", "WRITE", "dev_code", "", "", ""},
		{"write employee records", "Write the employee records", "dept-hr", "res-hr-records", "WRITE", "hr_query", "", "", ""},
		{"deploy pipeline", "Deploy the pipeline", "dept-finance", "res-deploy-pipeline", "WRITE", "dev_code", "", "", ""},
		{"average salary", "Calculate average salary", "dept-finance", "res-financial-reports", "READ", "finance_query", "avg_salary", "", ""},
		{"dept expenditure", "Department-wise salary expenditure", "dept-finance", "res-financial-reports", "READ", "finance_query", "dept_salary_expenditure", "", ""},
		{"dev in hr", "Find active employees in Development", "dept-hr", "res-employee-directory", "READ", "hr_query", "", "department", "Development"},
		{"not testing", "Show the latest release notes", "dept-dev", "", "", "", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			emp := &Employee{ID: "emp-x", DepartmentID: tc.dept}
			plan := Classify(tc.prompt, emp, testCatalog())
			if tc.resourceID == "" {
				if !plan.NeedsClarification && plan.TaskType == "testing" {
					t.Fatalf("'latest' misclassified as testing: %+v", plan)
				}
				return
			}
			if plan.NeedsClarification {
				t.Fatalf("unexpected clarification: %s", plan.Reason)
			}
			if plan.ResourceID != tc.resourceID || plan.Operation != tc.operation || plan.TaskType != tc.taskType {
				t.Fatalf("got resource=%s op=%s type=%s, want %s/%s/%s (reason=%s)",
					plan.ResourceID, plan.Operation, plan.TaskType, tc.resourceID, tc.operation, tc.taskType, plan.Reason)
			}
			if tc.agg != "" && plan.Aggregation != tc.agg {
				t.Fatalf("aggregation=%s, want %s", plan.Aggregation, tc.agg)
			}
			if tc.filterKey != "" && plan.Filters[tc.filterKey] != tc.filterVal {
				t.Fatalf("filter %s=%s, want %s", tc.filterKey, plan.Filters[tc.filterKey], tc.filterVal)
			}
			if plan.DepartmentID != tc.dept {
				t.Fatalf("verified department mismatch: %s", plan.DepartmentID)
			}
		})
	}
}

func TestClassifierFlexibleQueries(t *testing.T) {
	cases := []struct {
		name, prompt, dept, taskType, sortBy, sortDir string
		limit                                       int
	}{
		{"top 5", "Show top 5 highest-paid employees", "dept-finance", "finance_query", "salary", "DESC", 5},
		{"top 10", "List the top 10 highest paid employees", "dept-finance", "finance_query", "salary", "DESC", 10},
		{"top twenty", "Show top twenty highest-paid employees", "dept-finance", "finance_query", "salary", "DESC", 20},
		{"lowest 5", "Show the 5 lowest paid employees", "dept-finance", "finance_query", "salary", "ASC", 5},
		{"hr top 5", "Show top 5 highest-paid employees", "dept-hr", "hr_query", "salary", "DESC", 5},
		{"casual", "Hello!", "dept-dev", "conversation", "", "", 0},
		{"capabilities", "What can you do?", "dept-hr", "conversation", "", "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := Classify(tc.prompt, &Employee{ID: "emp-x", DepartmentID: tc.dept}, testCatalog())
			if p.TaskType != tc.taskType || p.SortBy != tc.sortBy || p.SortDir != tc.sortDir || p.Limit != tc.limit {
				t.Fatalf("got %+v, want type=%s sort=%s/%s limit=%d", p, tc.taskType, tc.sortBy, tc.sortDir, tc.limit)
			}
		})
	}
}

func TestClassifierNeverTrustsClientDepartment(t *testing.T) {
	plan := Classify("Show employees who joined in 2025", &Employee{DepartmentID: "dept-finance"}, testCatalog())
	if plan.DepartmentID != "dept-finance" {
		t.Fatalf("plan department must come from verified employee: %+v", plan)
	}
}
