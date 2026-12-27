// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package data

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
)

// SQLiteStore stores synthetic business records in a dedicated SQLite file,
// separate from OrgGuard authorization metadata.
type SQLiteStore struct {
	db     *sql.DB
	path   string
	closed bool
}

// NewSQLiteStore opens or creates the business SQLite database at path.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create business store directory: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open business store: %w", err)
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=FULL",
		"PRAGMA busy_timeout=5000",
	} {
		if _, err := db.ExecContext(context.Background(), pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("set pragma %q: %w", pragma, err)
		}
	}
	store := &SQLiteStore{db: db, path: path}
	if err := store.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate business store: %w", err)
	}
	return store, nil
}

func (s *SQLiteStore) migrate(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS hr_employees (
    employee_id       TEXT PRIMARY KEY,
    name              TEXT NOT NULL,
    department        TEXT NOT NULL,
    designation       TEXT NOT NULL,
    joining_date      TEXT NOT NULL,
    salary            REAL NOT NULL,
    employment_status TEXT NOT NULL,
    location          TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS fin_payroll (
    id            TEXT PRIMARY KEY,
    employee_id   TEXT NOT NULL,
    month         TEXT NOT NULL,
    gross_salary  REAL NOT NULL,
    deductions    REAL NOT NULL,
    net_salary    REAL NOT NULL
);
CREATE TABLE IF NOT EXISTS fin_department_expenses (
    department TEXT PRIMARY KEY,
    quarter    TEXT NOT NULL,
    budget     REAL NOT NULL,
    spent      REAL NOT NULL
);
CREATE TABLE IF NOT EXISTS qa_test_cases (
    id       TEXT PRIMARY KEY,
    module   TEXT NOT NULL,
    title    TEXT NOT NULL,
    steps    TEXT NOT NULL,
    expected TEXT NOT NULL,
    priority TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS qa_bugs (
    id          TEXT PRIMARY KEY,
    module      TEXT NOT NULL,
    title       TEXT NOT NULL,
    severity    TEXT NOT NULL,
    status      TEXT NOT NULL,
    reported_by TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_hr_dept ON hr_employees(department);
CREATE INDEX IF NOT EXISTS idx_hr_joining ON hr_employees(joining_date);
CREATE INDEX IF NOT EXISTS idx_payroll_month ON fin_payroll(month);
`
	_, err := s.db.ExecContext(ctx, ddl)
	return err
}

func filterClause(dataset string, filters map[string]string) (string, []any, error) {
	var parts []string
	var args []any
	if len(filters) == 0 {
		return "", nil, nil
	}
	for key, val := range filters {
		if val == "" {
			continue
		}
		switch dataset + "." + key {
		case "hr_employees.department", "fin_department_expenses.department":
			parts = append(parts, "LOWER(department) = LOWER(?)")
			args = append(args, val)
		case "hr_employees.joining_year":
			if _, err := strconv.Atoi(val); err != nil || len(val) != 4 {
				return "", nil, fmt.Errorf("invalid joining_year filter")
			}
			parts = append(parts, "substr(joining_date, 1, 4) = ?")
			args = append(args, val)
		case "hr_employees.status":
			parts = append(parts, "employment_status = ?")
			args = append(args, val)
		case "hr_employees.employee_id", "fin_payroll.employee_id":
			parts = append(parts, "employee_id = ?")
			args = append(args, val)
		case "hr_employees.location":
			parts = append(parts, "location = ?")
			args = append(args, val)
		case "hr_employees.min_salary":
			v, err := strconv.ParseFloat(val, 64)
			if err != nil {
				return "", nil, fmt.Errorf("invalid min_salary filter")
			}
			parts = append(parts, "salary >= ?")
			args = append(args, v)
		case "hr_employees.max_salary":
			v, err := strconv.ParseFloat(val, 64)
			if err != nil {
				return "", nil, fmt.Errorf("invalid max_salary filter")
			}
			parts = append(parts, "salary <= ?")
			args = append(args, v)
		case "fin_payroll.month":
			parts = append(parts, "month = ?")
			args = append(args, val)
		case "qa_test_cases.module", "qa_bugs.module":
			parts = append(parts, "module = ?")
			args = append(args, val)
		case "qa_test_cases.priority":
			parts = append(parts, "priority = ?")
			args = append(args, val)
		case "qa_bugs.severity":
			parts = append(parts, "severity = ?")
			args = append(args, val)
		default:
			return "", nil, fmt.Errorf("filter %q not supported for dataset %q", key, dataset)
		}
	}
	return " WHERE " + strings.Join(parts, " AND "), args, nil
}

// QueryRows executes a parameterized query against the allowlisted dataset
// columns and aggregations.
func (s *SQLiteStore) QueryRows(ctx context.Context, q *QueryRequest, allowedColumns []string) ([]string, []map[string]any, error) {
	where, args, err := filterClause(q.Dataset, q.Filters)
	if err != nil {
		return nil, nil, err
	}
	if q.RowScope == "own_department" {
		if q.RowDept == "" {
			return nil, nil, fmt.Errorf("%w: missing row department scope", ErrUnauthorized)
		}
		if where == "" {
			where = " WHERE "
		} else {
			where += " AND "
		}
		where += "department = ?"
		args = append(args, q.RowDept)
	}
	query, cols, aggArgs, err := buildQuery(q, where, args, allowedColumns)
	if err != nil {
		return nil, nil, err
	}
	rows, err := s.db.QueryContext(ctx, query, aggArgs...)
	if err != nil {
		return nil, nil, fmt.Errorf("execute business query: %w", err)
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, fmt.Errorf("scan business row: %w", err)
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			if b, ok := values[i].([]byte); ok {
				row[col] = string(b)
			} else {
				row[col] = values[i]
			}
		}
		out = append(out, row)
	}
	return cols, out, rows.Err()
}

func buildQuery(q *QueryRequest, where string, args []any, allowedColumns []string) (string, []string, []any, error) {
	switch q.Aggregation {
	case "":
		cols := append([]string(nil), allowedColumns...)
		order := " ORDER BY employee_id"
		if q.SortBy != "" {
			dir := "ASC"
			if q.SortDir == "DESC" {
				dir = "DESC"
			}
			order = " ORDER BY " + q.SortBy + " " + dir + ", employee_id ASC"
		}
		if q.Dataset == "hr_employees" {
			return "SELECT " + strings.Join(cols, ", ") + " FROM hr_employees" + where + order + " LIMIT ?", cols, append(args, q.Limit), nil
		}
		return "SELECT " + strings.Join(cols, ", ") + " FROM " + q.Dataset + where + order + " LIMIT ?", cols, append(args, q.Limit), nil
	case "count":
		cols := []string{"count"}
		return "SELECT COUNT(*) AS count FROM " + q.Dataset + where, cols, args, nil
	case "avg_salary":
		cols := []string{"average_salary", "employees"}
		return "SELECT ROUND(AVG(salary), 2) AS average_salary, COUNT(*) AS employees FROM hr_employees" + where, cols, args, nil
	case "max_salary", "min_salary", "highest_paid", "lowest_paid":
		fn := "MAX"
		if q.Aggregation == "min_salary" || q.Aggregation == "lowest_paid" {
			fn = "MIN"
		}
		cols := []string{"salary", "employee_id", "name", "department"}
		return "SELECT salary, employee_id, name, department FROM hr_employees WHERE salary = (SELECT " + fn + "(salary) FROM hr_employees" + where + ")" + where + " ORDER BY employee_id LIMIT 1", cols, append(append([]any{}, args...), args...), nil
	case "dept_salary_expenditure":
		cols := []string{"department", "total_salary", "employees"}
		return "SELECT department, ROUND(SUM(salary), 2) AS total_salary, COUNT(*) AS employees FROM hr_employees" + where + " GROUP BY department ORDER BY total_salary DESC", cols, args, nil
	case "dept_employee_count":
		cols := []string{"department", "employees"}
		return "SELECT department, COUNT(*) AS employees FROM hr_employees" + where + " GROUP BY department ORDER BY department", cols, args, nil
	case "payroll_summary":
		cols := []string{"month", "total_gross", "total_deductions", "total_net"}
		return "SELECT month, ROUND(SUM(gross_salary), 2) AS total_gross, ROUND(SUM(deductions), 2) AS total_deductions, ROUND(SUM(net_salary), 2) AS total_net FROM fin_payroll" + where + " GROUP BY month ORDER BY month", cols, args, nil
	default:
		return "", nil, nil, fmt.Errorf("unsupported aggregation: %q", q.Aggregation)
	}
}

// Close releases the database handle.
func (s *SQLiteStore) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return s.db.Close()
}
