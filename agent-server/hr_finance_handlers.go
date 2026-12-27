// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
)

func RegisterHRFinanceRoutes(r *mux.Router, hdb *HRDB, org *OrgGuardClient) {
	h := &HRFinanceHandler{db: hdb, org: org}
	r.HandleFunc("/api/hr/employees", h.handleHREmployees).Methods(http.MethodGet)
	r.HandleFunc("/api/hr/department-report", h.handleDepartmentReport).Methods(http.MethodGet)
	r.HandleFunc("/api/finance/salary-report", h.handleFinanceReport).Methods(http.MethodGet)
	r.HandleFunc("/api/finance/expenditure", h.handleFinanceExpenditure).Methods(http.MethodGet)
	r.HandleFunc("/api/hr/export", h.handleHRExport).Methods(http.MethodGet)
}

// HRFinanceHandler serves HR and Finance data queries.
type HRFinanceHandler struct {
	db  *HRDB
	org *OrgGuardClient
}

// authenticatedIdentity resolves the token-bound employee and rejects
// impersonation via query parameters.
func (h *HRFinanceHandler) authenticatedIdentity(w http.ResponseWriter, req *http.Request) (*Employee, string, bool) {
	token := req.URL.Query().Get("token")
	if token == "" {
		http.Error(w, `{"error":"token is required"}`, http.StatusUnauthorized)
		return nil, "", false
	}
	session, err := h.org.SessionIdentity(req.Context(), token)
	if err != nil || !session.Bound || session.EmployeeID == "" {
		http.Error(w, `{"error":"employee-bound access token is required"}`, http.StatusForbidden)
		return nil, "", false
	}
	if provided := req.URL.Query().Get("employee_id"); provided != "" && provided != session.EmployeeID {
		http.Error(w, `{"error":"employee identity does not match authenticated token"}`, http.StatusForbidden)
		return nil, "", false
	}
	emp, err := h.org.ValidateEmployee(req.Context(), session.EmployeeID, token)
	if err != nil {
		http.Error(w, `{"error":"authentication failed"}`, http.StatusUnauthorized)
		return nil, "", false
	}
	return emp, token, true
}

func authorizeData(w http.ResponseWriter, h *HRFinanceHandler, ctx context.Context, employeeID, token, resource, operation, deptID string) *AuthDecision {
	decision, err := h.org.Authorize(ctx, employeeID, token, resource, operation, deptID)
	if err != nil {
		http.Error(w, `{"error":"authorization service unavailable"}`, http.StatusInternalServerError)
		return nil
	}
	if decision.Verdict != "ALLOW" && decision.Verdict != "REDACT" {
		http.Error(w, `{"error":"`+decision.Verdict+`: `+decision.Reason+`"}`, http.StatusForbidden)
		return nil
	}
	return decision
}

func (h *HRFinanceHandler) handleHREmployees(w http.ResponseWriter, req *http.Request) {
	emp, token, ok := h.authenticatedIdentity(w, req)
	if !ok {
		return
	}
	decision := authorizeData(w, h, req.Context(), emp.ID, token, "res-hr-records", "READ", emp.DepartmentID)
	if decision == nil {
		return
	}

	reqQ := QueryRequest{
		EmployeeID:   emp.ID,
		Department:   req.URL.Query().Get("department"),
		Designation:  req.URL.Query().Get("designation"),
		Status:       req.URL.Query().Get("status"),
		Location:     req.URL.Query().Get("location"),
		JoiningYear:  parseInt(req.URL.Query().Get("joining_year")),
		Limit:        parseInt(req.URL.Query().Get("limit")),
		Offset:       parseInt(req.URL.Query().Get("offset")),
		FieldScope:   decision.FieldScope,
		Verdict:      decision.Verdict,
	}

	result, err := h.db.Query(reqQ)
	if err != nil {
		http.Error(w, `{"error":"query failed: `+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *HRFinanceHandler) handleDepartmentReport(w http.ResponseWriter, req *http.Request) {
	emp, token, ok := h.authenticatedIdentity(w, req)
	if !ok {
		return
	}
	decision := authorizeData(w, h, req.Context(), emp.ID, token, "res-employee-directory", "READ", emp.DepartmentID)
	if decision == nil {
		return
	}

	reqQ := QueryRequest{EmployeeID: emp.ID, Aggregation: "count", FieldScope: decision.FieldScope, Verdict: decision.Verdict}
	result, err := h.db.Query(reqQ)
	if err != nil {
		http.Error(w, `{"error":"query failed: `+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"verdict":         result.Verdict,
		"reason":          result.Reason,
		"total_employees": result.RowCount,
		"redacted_columns": result.RedactedColumns,
	})
}

func (h *HRFinanceHandler) handleFinanceReport(w http.ResponseWriter, req *http.Request) {
	emp, token, ok := h.authenticatedIdentity(w, req)
	if !ok {
		return
	}
	if !strings.EqualFold(emp.DepartmentID, "dept-finance") {
		http.Error(w, `{"error":"salary reports are restricted to Finance department"}`, http.StatusForbidden)
		return
	}
	decision := authorizeData(w, h, req.Context(), emp.ID, token, "res-payroll", "READ", emp.DepartmentID)
	if decision == nil {
		return
	}

	agg := req.URL.Query().Get("aggregation")
	if agg == "" {
		agg = "avg_salary"
	}
	reqQ := QueryRequest{EmployeeID: emp.ID, Aggregation: agg, FieldScope: decision.FieldScope, Verdict: decision.Verdict}
	result, err := h.db.Query(reqQ)
	if err != nil {
		http.Error(w, `{"error":"query failed: `+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *HRFinanceHandler) handleFinanceExpenditure(w http.ResponseWriter, req *http.Request) {
	emp, token, ok := h.authenticatedIdentity(w, req)
	if !ok {
		return
	}
	if !strings.EqualFold(emp.DepartmentID, "dept-finance") {
		http.Error(w, `{"error":"salary expenditure reports are restricted to Finance department"}`, http.StatusForbidden)
		return
	}
	decision := authorizeData(w, h, req.Context(), emp.ID, token, "res-payroll", "READ", emp.DepartmentID)
	if decision == nil {
		return
	}
	reqQ := QueryRequest{EmployeeID: emp.ID, Aggregation: "dept_salary_expenditure", FieldScope: decision.FieldScope, Verdict: decision.Verdict}
	result, err := h.db.Query(reqQ)
	if err != nil {
		http.Error(w, `{"error":"query failed: `+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *HRFinanceHandler) handleHRExport(w http.ResponseWriter, req *http.Request) {
	emp, token, ok := h.authenticatedIdentity(w, req)
	if !ok {
		return
	}
	decision := authorizeData(w, h, req.Context(), emp.ID, token, "res-hr-records", "EXPORT", emp.DepartmentID)
	if decision == nil {
		return
	}
	if decision.FieldScope == "basic" || decision.FieldScope == "redact" {
		http.Error(w, `{"error":"salary fields are not permitted in export"}`, http.StatusForbidden)
		return
	}
	reqQ := QueryRequest{EmployeeID: emp.ID, Limit: 1000, FieldScope: decision.FieldScope, Verdict: decision.Verdict}
	result, err := h.db.Query(reqQ)
	if err != nil {
		http.Error(w, `{"error":"export failed: `+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="hr_employees_export.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write(result.Columns)
	for _, row := range result.Rows {
		record := make([]string, len(result.Columns))
		for i, col := range result.Columns {
			record[i] = fmt.Sprint(row[col])
		}
		_ = cw.Write(record)
	}
	cw.Flush()
}

func parseInt(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}
