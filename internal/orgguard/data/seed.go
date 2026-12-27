// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package data

import (
	"context"
	"fmt"
)

// SeedIfEmpty populates deterministic synthetic business data when
// hr_employees has no rows. Returns true when seeding occurred.
func (s *SQLiteStore) SeedIfEmpty(ctx context.Context) (bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM hr_employees").Scan(&count); err != nil {
		return false, fmt.Errorf("check business seed: %w", err)
	}
	if count > 0 {
		return false, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin business seed: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	departments := []string{"Development", "HR", "Finance", "Testing"}
	designations := map[string][]string{
		"Development": {"Software Engineer", "Senior Engineer", "Lead Developer", "Frontend Developer", "Backend Developer", "DevOps Engineer"},
		"HR":          {"HR Executive", "HR Analyst", "HR Manager", "Talent Specialist", "Recruiter"},
		"Finance":     {"Accountant", "Financial Analyst", "Finance Manager", "Payroll Specialist", "Auditor"},
		"Testing":     {"QA Tester", "QA Engineer", "QA Lead", "Automation Engineer", "SDET"},
	}
	locations := []string{"Bengaluru", "Hyderabad", "Pune", "Chennai", "Mumbai"}
	firstNames := []string{
		"Ananya", "Rohan", "Meera", "Arjun", "Priya", "Vikram", "Neha", "Karan", "Sneha", "Aditya",
		"Kavya", "Nikhil", "Divya", "Siddharth", "Pooja", "Rahul", "Ishita", "Varun", "Shruti", "Manish",
		"Riya", "Amit", "Nandini", "Saurabh", "Tanvi", "Gaurav", "Anjali", "Rajesh", "Simran", "Deepak",
	}
	lastNames := []string{
		"Sharma", "Reddy", "Nair", "Patel", "Iyer", "Kumar", "Joshi", "Mehta", "Rao", "Gupta",
		"Kulkarni", "Singh", "Verma", "Kapoor", "Menon", "Pillai", "Deshmukh", "Bose", "Das", "Malhotra",
	}

	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO hr_employees (employee_id, name, department, designation, joining_date, salary, employment_status, location)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return false, err
	}
	payrollStmt, err := tx.PrepareContext(ctx,
		`INSERT INTO fin_payroll (id, employee_id, month, gross_salary, deductions, net_salary) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return false, err
	}

	months := []string{"2026-09", "2026-10", "2026-11"}
	for i := 0; i < 100; i++ {
		dept := departments[i%len(departments)]
		empID := fmt.Sprintf("EMP-%04d", i+1)
		name := firstNames[i%len(firstNames)] + " " + lastNames[(i*7)%len(lastNames)]
		desigList := designations[dept]
		designation := desigList[(i/len(departments))%len(desigList)]
		year := 2022 + (i % 5)
		month := 1 + (i % 12)
		day := 1 + (i % 27)
		joiningDate := fmt.Sprintf("%04d-%02d-%02d", year, month, day)
		salary := 42000.0 + float64((i*1730)%98000)
		status := "active"
		if i%17 == 0 {
			status = "on_leave"
		}
		if i%29 == 0 {
			status = "suspended"
		}
		loc := locations[(i*3)%len(locations)]
		if _, err := stmt.ExecContext(ctx, empID, name, dept, designation, joiningDate, salary, status, loc); err != nil {
			return false, fmt.Errorf("seed employee %s: %w", empID, err)
		}
		for _, m := range months {
			gross := salary
			ded := 0.12 * salary
			net := gross - ded
			pid := fmt.Sprintf("PAY-%s-%s", empID, m)
			if _, err := payrollStmt.ExecContext(ctx, pid, empID, m, gross, ded, net); err != nil {
				return false, fmt.Errorf("seed payroll %s: %w", pid, err)
			}
		}
	}

	expenseStmt, err := tx.PrepareContext(ctx,
		`INSERT INTO fin_department_expenses (department, quarter, budget, spent) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return false, err
	}
	budgets := map[string]float64{"Development": 4200000, "HR": 1800000, "Finance": 1500000, "Testing": 2100000}
	for _, d := range departments {
		b := budgets[d]
		if _, err := expenseStmt.ExecContext(ctx, d, "2026-Q4", b, b*0.78); err != nil {
			return false, err
		}
	}

	cases := [][6]string{
		{"LOGIN-01", "Login", "Verify login with valid credentials", "Enter registered email and password, click Login", "User is redirected to dashboard", "High"},
		{"LOGIN-02", "Login", "Verify login with invalid password", "Enter valid email and wrong password, click Login", "Error message displayed and access denied", "High"},
		{"LOGIN-03", "Login", "Verify blue login button style", "Open login page and inspect primary button", "Button uses blue background (#2563eb)", "Medium"},
		{"UI-01", "UI", "Verify responsive login layout", "Resize viewport to 375px and 1440px", "No horizontal overflow, button visible", "Medium"},
		{"AUTH-01", "Authorization", "Verify cross-department denial", "Request HR salary data as Finance employee", "DENY verdict recorded in audit log", "High"},
		{"APPROVAL-01", "Approval", "Verify APR-XXXX approval resumption", "Trigger REQUIRE_APPROVAL and approve as manager", "Original task resumes and returns result", "High"},
		{"HR-01", "HR", "Verify 2025 joining-date query", "Query hr_employees with joining_year=2025", "Only 2025 joining dates returned", "Medium"},
		{"FIN-01", "Finance", "Verify average salary calculation", "Query avg_salary aggregation", "Result matches arithmetic mean of salaries", "Medium"},
		{"QA-01", "Testing", "Verify test-case generation", "Generate test cases for login module", "Structured cases with steps and expected results", "Low"},
		{"SEC-01", "Security", "Verify self-approval prevention", "Requester attempts to approve own APR request", "403 error, approval remains pending", "High"},
	}
	caseStmt, err := tx.PrepareContext(ctx,
		`INSERT INTO qa_test_cases (id, module, title, steps, expected, priority) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return false, err
	}
	for _, c := range cases {
		if _, err := caseStmt.ExecContext(ctx, c[0], c[1], c[2], c[3], c[4], c[5]); err != nil {
			return false, err
		}
	}

	bugs := [][6]string{
		{"BUG-001", "Login", "Login button color incorrect on mobile", "Major", "open", "emp-test-1"},
		{"BUG-002", "UI", "Header overlaps form at 375px", "Medium", "open", "emp-test-2"},
		{"BUG-003", "Approval", "Notification toast missing task correlation", "Minor", "resolved", "emp-test-1"},
		{"BUG-004", "Authorization", "Cross-department label ambiguous", "Medium", "open", "emp-dev-1"},
	}
	bugStmt, err := tx.PrepareContext(ctx,
		`INSERT INTO qa_bugs (id, module, title, severity, status, reported_by) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return false, err
	}
	for _, b := range bugs {
		if _, err := bugStmt.ExecContext(ctx, b[0], b[1], b[2], b[3], b[4], b[5]); err != nil {
			return false, err
		}
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit business seed: %w", err)
	}
	return true, nil
}
