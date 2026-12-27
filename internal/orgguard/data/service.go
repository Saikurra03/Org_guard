// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package data

import (
	"context"
	"fmt"
	"time"

	"github.com/luckyPipewrench/pipelock/internal/orgguard/authz"
	"github.com/luckyPipewrench/pipelock/internal/orgguard/identity"
)

var deptToBusinessName = map[string]string{
	"dept-dev": "Development", "dept-hr": "HR",
	"dept-finance": "Finance", "dept-testing": "Testing",
}

// Service gates business-data queries through OrgGuard authorization and
// applies resource-scoped column restriction and field-level redaction.
type Service struct {
	store       Store
	engine      *authz.Engine
	identitySvc *identity.Service
}

// NewService creates a business-data service.
func NewService(store Store, engine *authz.Engine, identitySvc ...*identity.Service) *Service {
	s := &Service{store: store, engine: engine}
	if len(identitySvc) > 0 {
		s.identitySvc = identitySvc[0]
	}
	return s
}

// SetIdentityService installs the verified identity service for row scoping.
func (s *Service) SetIdentityService(svc *identity.Service) { s.identitySvc = svc }

type resourcePolicy struct {
	datasets      map[string]bool
	salaryAllowed bool
}

var resourcePolicies = map[string]resourcePolicy{
	"res-employee-directory": {
		datasets:      map[string]bool{"hr_employees": true},
		salaryAllowed: false,
	},
	"res-hr-records": {
		datasets:      map[string]bool{"hr_employees": true, "fin_payroll": true},
		salaryAllowed: true,
	},
	"res-financial-reports": {
		datasets:      map[string]bool{"hr_employees": true, "fin_department_expenses": true, "fin_payroll": true},
		salaryAllowed: true,
	},
	"res-payroll": {
		datasets:      map[string]bool{"fin_payroll": true, "fin_department_expenses": true},
		salaryAllowed: true,
	},
	"res-test-plans": {
		datasets:      map[string]bool{"qa_test_cases": true},
		salaryAllowed: false,
	},
	"res-bug-tracker": {
		datasets:      map[string]bool{"qa_bugs": true, "qa_test_cases": true},
		salaryAllowed: false,
	},
}

var datasetColumns = map[string][]string{
	"hr_employees":            {"employee_id", "name", "department", "designation", "joining_date", "salary", "employment_status", "location"},
	"fin_payroll":             {"id", "employee_id", "month", "gross_salary", "deductions", "net_salary"},
	"fin_department_expenses": {"department", "quarter", "budget", "spent"},
	"qa_test_cases":           {"id", "module", "title", "steps", "expected", "priority"},
	"qa_bugs":                 {"id", "module", "title", "severity", "status", "reported_by"},
}

var sensitiveColumns = map[string]bool{
	"salary":        true,
	"gross_salary":  true,
	"deductions":    true,
	"net_salary":    true,
	"location":      true,
	"employment_status": true,
}

var salaryAggregations = map[string]bool{
	"avg_salary":              true,
	"max_salary":              true,
	"min_salary":              true,
	"dept_salary_expenditure": true,
	"highest_paid":            true,
	"lowest_paid":             true,
	"payroll_summary":         true,
}

// SeedIfEmpty populates synthetic business records when the database is empty.
func (s *Service) SeedIfEmpty(ctx context.Context) (bool, error) {
	return s.store.SeedIfEmpty(ctx)
}

// Query authorizes the request before reading any row.
func (s *Service) Query(ctx context.Context, q *QueryRequest) (*QueryResult, error) {
	if err := q.Validate(); err != nil {
		return nil, err
	}
	policy, ok := resourcePolicies[q.ResourceID]
	if !ok {
		return nil, fmt.Errorf("%w: no business data policy for resource %q", ErrUnauthorized, q.ResourceID)
	}
	if !policy.datasets[q.Dataset] {
		return nil, fmt.Errorf("%w: dataset %q not accessible via resource %q", ErrUnauthorized, q.Dataset, q.ResourceID)
	}
	if salaryAggregations[q.Aggregation] && !policy.salaryAllowed {
		return nil, fmt.Errorf("%w: salary aggregation requires a salary-authorized resource", ErrUnauthorized)
	}
	if s.engine == nil {
		return nil, fmt.Errorf("%w: authorization engine unavailable", ErrUnauthorized)
	}

	decision, err := s.engine.Authorize(ctx, authz.AuthorizationRequest{
		EmployeeID:   q.EmployeeID,
		ResourceID:   q.ResourceID,
		Operation:    authz.Operation(q.Operation),
		Timestamp:    time.Now(),
	})
	if err != nil {
		return nil, fmt.Errorf("%w: authorization failed: %v", ErrUnauthorized, err)
	}
	if decision.Verdict == authz.DecisionDeny || decision.Verdict == authz.DecisionRequireApproval {
		return nil, fmt.Errorf("%w: %s", ErrUnauthorized, decision.Reason)
	}

	fieldScope := decision.FieldScope
	if fieldScope == "" {
		fieldScope = q.FieldScope
	}
	salaryAllowed := policy.salaryAllowed && fieldScope != "basic" && fieldScope != "redact"
	columns := allowedColumnsFor(q.Dataset, salaryAllowed)
	if fieldScope == "basic" {
		columns = basicColumns(q.Dataset, columns)
	}
	if q.SortBy != "" && !containsColumn(columns, q.SortBy) {
		return nil, fmt.Errorf("%w: cannot sort by %q with this resource", ErrUnauthorized, q.SortBy)
	}
	if salaryAggregations[q.Aggregation] && !salaryAllowed {
		return nil, fmt.Errorf("%w: salary aggregation requires salary-authorized field scope", ErrUnauthorized)
	}

	// Server-side row-level scope derived from the authoritative decision.
	switch decision.RowScope {
	case "none":
		return nil, fmt.Errorf("%w: row scope none", ErrUnauthorized)
	case "own_department":
		if s.identitySvc == nil {
			return nil, fmt.Errorf("%w: identity service unavailable for row scoping", ErrUnauthorized)
		}
		emp, err := s.identitySvc.GetEmployee(ctx, q.EmployeeID)
		if err != nil {
			return nil, fmt.Errorf("%w: identity lookup failed", ErrUnauthorized)
		}
		name, ok := deptToBusinessName[emp.DepartmentID]
		if !ok {
			return nil, fmt.Errorf("%w: no row scope for department %q", ErrUnauthorized, emp.DepartmentID)
		}
		q.RowDept = name
		q.RowScope = "own_department"
	case "org_directory", "all":
		q.RowScope = "org_directory"
	default:
		q.RowScope = "all"
	}

	columnNames, rows, err := s.store.QueryRows(ctx, q, columns)
	if err != nil {
		return nil, err
	}

	redacted := make([]string, 0)
	if decision.Verdict == authz.DecisionRedact || fieldScope == "redact" {
		for _, col := range columnNames {
			if sensitiveColumns[col] {
				redacted = append(redacted, col)
			}
		}
		for _, row := range rows {
			for _, col := range redacted {
				row[col] = "[REDACTED]"
			}
		}
	}

	return &QueryResult{
		Verdict:         string(decision.Verdict),
		Reason:          decision.Reason,
		ResourceID:      q.ResourceID,
		Dataset:         q.Dataset,
		Aggregation:     q.Aggregation,
		Columns:         columnNames,
		Rows:            rows,
		RedactedColumns: redacted,
		QueriedAt:       time.Now(),
	}, nil
}

func allowedColumnsFor(dataset string, salaryAllowed bool) []string {
	src := datasetColumns[dataset]
	out := make([]string, 0, len(src))
	for _, col := range src {
		if !salaryAllowed && (col == "salary" || col == "gross_salary" || col == "deductions" || col == "net_salary") {
			continue
		}
		out = append(out, col)
	}
	return out
}

var sensitiveDataColumns = map[string]bool{
	"salary": true, "gross_salary": true, "deductions": true, "net_salary": true,
	"budget": true, "spent": true,
}

func basicColumns(dataset string, cols []string) []string {
	out := make([]string, 0, len(cols))
	for _, c := range cols {
		if !sensitiveDataColumns[c] {
			out = append(out, c)
		}
	}
	return out
}

func containsColumn(cols []string, target string) bool {
	for _, c := range cols {
		if c == target {
			return true
		}
	}
	return false
}

// Close releases the business store.
func (s *Service) Close() error { return s.store.Close() }
