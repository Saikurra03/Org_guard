// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// HRRecord is a synthetic business record for HR/Finance (distinct from
// orgguard Employee which represents identity/auth data).
type HRRecord struct {
	EmployeeID       string    `json:"employee_id"`
	Name             string    `json:"name"`
	Department       string    `json:"department"`
	Designation      string    `json:"designation"`
	JoiningDate      time.Time `json:"joining_date"`
	Salary           int       `json:"salary,omitempty"`
	EmploymentStatus string    `json:"employment_status"`
	Location         string    `json:"location"`
}

// QueryRequest describes an HR or Finance data request.
type QueryRequest struct {
	EmployeeID   string `json:"employee_id"`
	Department   string `json:"department,omitempty"`
	Designation  string `json:"designation,omitempty"`
	Status       string `json:"status,omitempty"`
	Location     string `json:"location,omitempty"`
	JoiningYear  int    `json:"joining_year,omitempty"`
	Aggregation  string `json:"aggregation,omitempty"`
	Limit        int    `json:"limit,omitempty"`
	Offset       int    `json:"offset,omitempty"`
	FieldScope   string `json:"field_scope,omitempty"`
	Verdict      string `json:"verdict,omitempty"`
}

// QueryResult is the result of an HR or Finance query.
type QueryResult struct {
	Verdict         string              `json:"verdict"`
	Reason          string              `json:"reason"`
	Dataset         string              `json:"dataset"`
	Columns         []string            `json:"columns"`
	Rows            []map[string]any    `json:"rows"`
	RedactedColumns []string            `json:"redacted_columns,omitempty"`
	Aggregation     string              `json:"aggregation,omitempty"`
	Summary         string              `json:"summary,omitempty"`
	RowCount        int                 `json:"row_count"`
}

// HRDB is the HR/Finance business database handle.
type HRDB struct {
	*sql.DB
	path string
}

// NewHRDB opens (or creates) the HR/Finance SQLite database and seeds it with
// synthetic employee records if empty.
func NewHRDB(dbPath string) (*HRDB, error) {
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	hdb := &HRDB{DB: db, path: dbPath}

	if err := hdb.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}

	count, err := hdb.countEmployees()
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("count employees: %w", err)
	}
	if count == 0 {
		if err := hdb.seed(); err != nil {
			db.Close()
			return nil, fmt.Errorf("seed: %w", err)
		}
		if seeded, err := hdb.countEmployees(); err == nil {
			count = seeded
		}
		log.Printf("HR/Finance database seeded with %d synthetic employee records", count)
	}

	return hdb, nil
}

// Close releases the database connection.
func (d *HRDB) Close() error {
	return d.DB.Close()
}

func (d *HRDB) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS employees (
    employee_id        TEXT PRIMARY KEY,
    name               TEXT NOT NULL,
    department         TEXT NOT NULL,
    designation        TEXT NOT NULL,
    joining_date       TEXT NOT NULL,
    salary             INTEGER NOT NULL,
    employment_status  TEXT NOT NULL,
    location           TEXT NOT NULL,
    created_at         TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX IF NOT EXISTS idx_employees_department ON employees(department);
CREATE INDEX IF NOT EXISTS idx_employees_status ON employees(employment_status);
CREATE INDEX IF NOT EXISTS idx_employees_joining_date ON employees(joining_date);
CREATE INDEX IF NOT EXISTS idx_employees_location ON employees(location);
`
	_, err := d.Exec(schema)
	return err
}

func (d *HRDB) countEmployees() (int, error) {
	var n int
	err := d.QueryRow("SELECT COUNT(*) FROM employees").Scan(&n)
	return n, err
}

// seed inserts 100 synthetic employee records across HR, Finance, Development,
// and Testing departments.
func (d *HRDB) seed() error {
	firstNames := []string{"Aarav", "Ananya", "Aditi", "Arjun", "Aisha", "Kabir", "Kavya", "Krishna", "Kiara", "Rohan", "Riya", "Rahul", "Saanvi", "Siddharth", "Sanya", "Vihaan", "Vanya", "Vivaan", "Ishaan", "Diya", "Aryan", "Myra", "Reyansh", "Alaya", "Atharv", "Avni", "Dhruv", "Sai", "Tanvi", "Advait", "Meera", "Rudra", "Zoya", "Yuvaan", "Naira", "Vihan", "Anika", "Kian", "Pari", "Ayaan", "Shaurya", "Inaya", "Atharva", "Mira", "Zain", "Sara", "Kiaan", "Aalia", "Vihaan", "Tara", "Ahaan", "Nikki", "Reyansh", "Kiara", "Adhiraj", "Myra", "Vihaan", "Saanvi", "Kabir", "Aanya", "Rudra", "Anika", "Dhruv", "Saanvi", "Aarav", "Kavya", "Arjun", "Diya", "Sai", "Riya", "Vivaan", "Aisha", "Krishna", "Rohan", "Kabir", "Tanvi", "Vihaan", "Aarav", "Ananya", "Siddharth", "Sanya", "Ishaan", "Diya"}
	lastNames := []string{"Sharma", "Reddy", "Patel", "Singh", "Kumar", "Gupta", "Agarwal", "Joshi", "Desai", "Iyer", "Nair", "Menon", "Rao", "Rao", "Naidu", "Reddy", "Chowdary", "Raju", "Babu", "Lakshmi", "Devi", "Kumar", "Rani", "Prasad", "Raj", "Sri", "Varma", "Raju", "Kumar", "Reddy", "Singh", "Sharma", "Patel", "Gupta", "Joshi", "Desai", "Iyer", "Nair", "Menon", "Rao", "Naidu", "Chowdary", "Raju", "Lakshmi", "Devi", "Prasad", "Raj", "Sri", "Varma", "Raju", "Kumar", "Reddy", "Singh", "Sharma", "Patel", "Gupta", "Joshi", "Desai", "Iyer", "Nair", "Menon", "Rao", "Naidu", "Chowdary", "Raju", "Lakshmi", "Devi", "Prasad", "Raj", "Sri", "Varma", "Raju", "Kumar", "Reddy", "Singh", "Sharma", "Patel", "Gupta", "Joshi", "Desai", "Iyer", "Nair", "Menon", "Rao", "Naidu", "Chowdary", "Raju", "Lakshmi", "Devi", "Prasad", "Raj", "Sri", "Varma", "Raju"}
	departments := []string{"Development", "HR", "Finance", "Testing"}
	designations := map[string][]string{
		"Development":  {"Software Engineer", "Senior Software Engineer", "Tech Lead", "Engineering Manager", "DevOps Engineer", "QA Automation Engineer"},
		"HR":           {"HR Manager", "HR Executive", "Recruiter", "HR Business Partner", "Payroll Specialist", "Training Coordinator"},
		"Finance":      {"Finance Manager", "Accountant", "Financial Analyst", "Payroll Accountant", "Budget Analyst", "Auditor"},
		"Testing":      {"QA Engineer", "Senior QA Engineer", "Test Lead", "Test Automation Engineer", "Performance Tester", "Manual Tester"},
	}
	locations := []string{"Hyderabad", "Bangalore", "Chennai", "Pune", "Mumbai", "Delhi", "Kolkata", "Kochi"}
	statuses := []string{"active", "active", "active", "active", "on_leave", "suspended"}

	baseSalary := map[string]int{
		"Development": 65000,
		"HR":          55000,
		"Finance":     60000,
		"Testing":     58000,
	}

	rng := rand.New(rand.NewSource(time.Now().UnixNano()))

	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for i := 1; i <= 100; i++ {
		empID := fmt.Sprintf("EMP-%03d", i)
		dept := departments[rng.Intn(len(departments))]
		desigs := designations[dept]
		designation := desigs[rng.Intn(len(desigs))]

		start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		end := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
		joining := start.Add(time.Duration(rng.Int63n(int64(end.Sub(start)))))

		base := baseSalary[dept]
		salary := base + rng.Intn(40000)

		status := statuses[rng.Intn(len(statuses))]
		location := locations[rng.Intn(len(locations))]
		firstName := firstNames[rng.Intn(len(firstNames))]
		lastName := lastNames[rng.Intn(len(lastNames))]
		name := firstName + " " + lastName

		joiningStr := joining.Format("2006-01-02")

		_, err := tx.Exec(
			"INSERT INTO employees (employee_id, name, department, designation, joining_date, salary, employment_status, location) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
			empID, name, dept, designation, joiningStr, salary, status, location,
		)
		if err != nil {
			return fmt.Errorf("insert employee %s: %w", empID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	return nil
}

// Query executes an HR or Finance query with parameterized SQL and field-level
// redaction. Salary is only visible to Finance department employees.
func (d *HRDB) Query(req QueryRequest) (*QueryResult, error) {
	var query strings.Builder
	query.WriteString("SELECT employee_id, name, department, designation, joining_date, salary, employment_status, location FROM employees WHERE 1=1")
	args := []any{}

	if req.Department != "" {
		query.WriteString(" AND department = ?")
		args = append(args, req.Department)
	}
	if req.Designation != "" {
		query.WriteString(" AND designation = ?")
		args = append(args, req.Designation)
	}
	if req.Status != "" {
		query.WriteString(" AND employment_status = ?")
		args = append(args, req.Status)
	}
	if req.Location != "" {
		query.WriteString(" AND location = ?")
		args = append(args, req.Location)
	}
	if req.JoiningYear > 0 {
		query.WriteString(" AND strftime('%Y', joining_date) = ?")
		args = append(args, fmt.Sprintf("%d", req.JoiningYear))
	}

	query.WriteString(" ORDER BY employee_id")

	if req.Limit > 0 {
		query.WriteString(" LIMIT ?")
		args = append(args, req.Limit)
	}
	if req.Offset > 0 {
		query.WriteString(" OFFSET ?")
		args = append(args, req.Offset)
	}

	rows, err := d.DB.Query(query.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("columns: %w", err)
	}

	// Salary visibility derives strictly from the authoritative authorization
	// decision's field scope — never from a caller-supplied department filter.
	salaryAuthorized := (req.FieldScope == "" || req.FieldScope == "full") && req.Verdict != "REDACT"
	redacted := []string{}
	if !salaryAuthorized {
		redacted = append(redacted, "salary")
	}

	result := &QueryResult{
		Verdict:         "ALLOW",
		Reason:          "authorized HR/Finance data query",
		Dataset:         "hr_employees",
		Columns:         cols,
		Rows:            []map[string]any{},
		RedactedColumns: redacted,
		Aggregation:     req.Aggregation,
	}

	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}

		row := make(map[string]any)
		for i, col := range cols {
			val := values[i]
			if col == "salary" && contains(redacted, "salary") {
				row[col] = "[REDACTED]"
			} else if t, ok := val.(time.Time); ok {
				row[col] = t.Format("2006-01-02")
			} else {
				row[col] = val
			}
		}
		result.Rows = append(result.Rows, row)
	}
	result.RowCount = len(result.Rows)

	if req.Aggregation != "" && salaryAuthorized {
		aggResult, err := d.computeAggregation(req)
		if err != nil {
			return nil, fmt.Errorf("aggregation: %w", err)
		}
		result = aggResult
		result.RedactedColumns = redacted
		result.Verdict = "ALLOW"
		result.Reason = "authorized finance aggregation query"
	}

	if len(result.Rows) > 0 {
		result.Summary = fmt.Sprintf("Returned %d row(s) from hr_employees dataset", len(result.Rows))
	} else {
		result.Summary = "No matching records found"
	}

	return result, nil
}

func (d *HRDB) computeAggregation(req QueryRequest) (*QueryResult, error) {
	var query string
	var args []any
	columns := []string{}
	resultRows := []map[string]any{}

	switch req.Aggregation {
	case "highest_paid":
		query = "SELECT employee_id, name, department, designation, salary, employment_status, location FROM employees ORDER BY salary DESC LIMIT 1"
		columns = []string{"employee_id", "name", "department", "designation", "salary", "employment_status", "location"}
	case "lowest_paid":
		query = "SELECT employee_id, name, department, designation, salary, employment_status, location FROM employees ORDER BY salary ASC LIMIT 1"
		columns = []string{"employee_id", "name", "department", "designation", "salary", "employment_status", "location"}
	case "avg_salary":
		query = "SELECT AVG(salary) as average_salary FROM employees"
		columns = []string{"average_salary"}
	case "dept_salary_expenditure":
		query = "SELECT department, COUNT(*) as employee_count, SUM(salary) as total_salary, AVG(salary) as average_salary FROM employees GROUP BY department ORDER BY department"
		columns = []string{"department", "employee_count", "total_salary", "average_salary"}
	case "count":
		query = "SELECT COUNT(*) as employee_count FROM employees"
		columns = []string{"employee_count"}
	default:
		return nil, fmt.Errorf("unsupported aggregation: %s", req.Aggregation)
	}

	r, err := d.DB.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("aggregation query: %w", err)
	}
	defer r.Close()

	for r.Next() {
		values := make([]any, len(columns))
		ptrs := make([]any, len(columns))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := r.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("scan aggregation: %w", err)
		}
		row := make(map[string]any)
		for i, col := range columns {
			row[col] = values[i]
		}
		resultRows = append(resultRows, row)
	}

	summary := ""
	switch req.Aggregation {
	case "highest_paid":
		if len(resultRows) > 0 {
			summary = fmt.Sprintf("Highest paid employee: %s (%s) - %s", resultRows[0]["name"], resultRows[0]["department"], formatCurrency(resultRows[0]["salary"]))
		}
	case "lowest_paid":
		if len(resultRows) > 0 {
			summary = fmt.Sprintf("Lowest paid employee: %s (%s) - %s", resultRows[0]["name"], resultRows[0]["department"], formatCurrency(resultRows[0]["salary"]))
		}
	case "avg_salary":
		if len(resultRows) > 0 {
			summary = fmt.Sprintf("Average salary across all employees: %s", formatCurrency(resultRows[0]["average_salary"]))
		}
	case "dept_salary_expenditure":
		total := 0
		for _, row := range resultRows {
			total += toInt(row["total_salary"])
		}
		summary = fmt.Sprintf("Department-wise salary expenditure for %d department(s); total payroll: %s", len(resultRows), formatCurrency(total))
	case "count":
		if len(resultRows) > 0 {
			summary = fmt.Sprintf("Total employee count: %d", toInt(resultRows[0]["employee_count"]))
		}
	}

	return &QueryResult{
		Verdict:         "ALLOW",
		Reason:          "authorized finance aggregation query",
		Dataset:         "hr_employees",
		Columns:         columns,
		Rows:            resultRows,
		RedactedColumns: []string{},
		Aggregation:     req.Aggregation,
		Summary:         summary,
		RowCount:        len(resultRows),
	}, nil
}

func formatCurrency(v any) string {
	switch n := v.(type) {
	case int64:
		return fmt.Sprintf("₹%d", n)
	case float64:
		return fmt.Sprintf("₹%.0f", n)
	case int:
		return fmt.Sprintf("₹%d", n)
	default:
		return fmt.Sprintf("₹%v", v)
	}
}

func toInt(v any) int {
	switch n := v.(type) {
	case int64:
		return int(n)
	case float64:
		return int(n)
	case int:
		return n
	default:
		return 0
	}
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

// CSVExport returns the query results as CSV for download/export.
func (d *HRDB) CSVExport(req QueryRequest) (io.Reader, error) {
	res, err := d.Query(req)
	if err != nil {
		return nil, err
	}
	if len(res.Rows) == 0 {
		return strings.NewReader(""), nil
	}

	var b strings.Builder
	w := csv.NewWriter(&b)

	if err := w.Write(res.Columns); err != nil {
		return nil, err
	}

	for _, row := range res.Rows {
		record := make([]string, len(res.Columns))
		for i, col := range res.Columns {
			record[i] = fmt.Sprintf("%v", row[col])
		}
		if err := w.Write(record); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return strings.NewReader(b.String()), nil
}

// DepartmentList returns the list of known departments.
func DepartmentList() []string {
	return []string{"Development", "HR", "Finance", "Testing"}
}

// DesignationList returns valid designations per department.
func DesignationList() map[string][]string {
	return map[string][]string{
		"Development":  {"Software Engineer", "Senior Software Engineer", "Tech Lead", "Engineering Manager", "DevOps Engineer", "QA Automation Engineer"},
		"HR":           {"HR Manager", "HR Executive", "Recruiter", "HR Business Partner", "Payroll Specialist", "Training Coordinator"},
		"Finance":      {"Finance Manager", "Accountant", "Financial Analyst", "Payroll Accountant", "Budget Analyst", "Auditor"},
		"Testing":      {"QA Engineer", "Senior QA Engineer", "Test Lead", "Test Automation Engineer", "Performance Tester", "Manual Tester"},
	}
}
