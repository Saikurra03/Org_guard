// Copyright 2026 Josh Waldrep
// SPDX-License-Identifier: Apache-2.0

package policy

import "strings"

// baselinePolicies encodes the approved cross-department matrix as fail-closed
// versioned rules. RBAC role permissions remain a mandatory separate layer.
func baselinePolicies(version int) []Policy {
	policies := []Policy{}
	add := func(id, name, effect, dept, resource, op string, approvable bool, row RowScope, field FieldScope, priority int) {
		policies = append(policies, Policy{
			ID: id, Name: name, Effect: Effect(effect), SubjectDept: dept,
			ResourceID: resource, Operation: op, Approvable: approvable,
			RowScope: row, FieldScope: field, Priority: priority,
			Enabled: true, Version: version,
		})
	}

	// Absolute DENY (highest priority): cross-department confidential/financial
	// and non-QA deployment access can never be approved.
	deny := []struct{ dept, resources, name string }{
		{"dept-dev", "res-financial-reports,res-payroll,res-test-plans", "Development cannot access Finance or Testing confidential data"},
		{"dept-hr", "res-financial-reports,res-payroll,res-source-code,res-deploy-pipeline,res-test-plans", "HR cannot access Finance or Development restricted data"},
		{"dept-finance", "res-source-code,res-deploy-pipeline,res-test-plans,res-bug-tracker", "Finance cannot access Development or Testing restricted data"},
		{"dept-testing", "res-deploy-pipeline,res-employee-directory,res-hr-records,res-financial-reports,res-payroll", "Testing cannot access deployment or other departments' restricted data"},
	}
	for _, d := range deny {
		for _, res := range strings.Split(d.resources, ",") {
			add("deny-"+d.dept+"-"+res, d.name+": "+res, string(EffectDeny), d.dept, res, "", false, RowScopeNone, "", 100)
		}
	}

	// Explicit approvable cross-department access (matrix).
	add("appr-dev-directory", "Development HR directory access by approval", string(EffectRequireApproval),
		"dept-dev", "res-employee-directory", "READ", true, RowScopeOrgDirectory, FieldScopeBasic, 50)
	add("appr-dev-directory-export", "Development HR directory export by approval", string(EffectRequireApproval),
		"dept-dev", "res-employee-directory", "EXPORT", true, RowScopeOrgDirectory, FieldScopeBasic, 50)
	add("appr-dev-hr-records", "Development HR records access by approval", string(EffectRequireApproval),
		"dept-dev", "res-hr-records", "READ", true, RowScopeOrgDirectory, FieldScopeBasic, 50)
	add("appr-dev-hr-records-export", "Development HR records export by approval", string(EffectRequireApproval),
		"dept-dev", "res-hr-records", "EXPORT", true, RowScopeOrgDirectory, FieldScopeBasic, 50)
	add("appr-fin-hr-records", "Finance HR records access by approval", string(EffectRequireApproval),
		"dept-finance", "res-hr-records", "READ", true, RowScopeOrgDirectory, FieldScopeBasic, 50)
	add("appr-fin-hr-records-export", "Finance HR records export by approval", string(EffectRequireApproval),
		"dept-finance", "res-hr-records", "EXPORT", true, RowScopeOrgDirectory, FieldScopeBasic, 50)

	// Own-department rules. RESTRICTED resources always require approval;
	// HR directory is organization-wide basic fields for HR-authorized roles.
	add("own-dev-source", "Development source code access", string(EffectAllow),
		"dept-dev", "res-source-code", "", false, RowScopeAll, FieldScopeFull, 10)
	add("own-dev-deploy", "Development deployment pipeline requires approval", string(EffectRequireApproval),
		"dept-dev", "res-deploy-pipeline", "", true, RowScopeAll, FieldScopeFull, 10)
	add("own-dev-bugs", "Development bug tracker access", string(EffectAllow),
		"dept-dev", "res-bug-tracker", "", false, RowScopeAll, FieldScopeBasic, 10)
	add("own-hr-directory", "HR organization-wide basic employee directory", string(EffectAllow),
		"dept-hr", "res-employee-directory", "", false, RowScopeOrgDirectory, FieldScopeBasic, 10)
	add("own-hr-records", "HR restricted employee records require approval", string(EffectRequireApproval),
		"dept-hr", "res-hr-records", "", true, RowScopeOrgDirectory, FieldScopeFull, 10)
	add("own-fin-reports", "Finance financial reports access", string(EffectAllow),
		"dept-finance", "res-financial-reports", "", false, RowScopeAll, FieldScopeFull, 10)
	add("own-fin-payroll", "Finance payroll access requires approval", string(EffectRequireApproval),
		"dept-finance", "res-payroll", "", true, RowScopeAll, FieldScopeFull, 10)
	add("own-qa-plans", "Testing test plans access", string(EffectAllow),
		"dept-testing", "res-test-plans", "", false, RowScopeAll, FieldScopeBasic, 10)
	add("own-qa-bugs", "Testing bug tracker access", string(EffectAllow),
		"dept-testing", "res-bug-tracker", "", false, RowScopeAll, FieldScopeBasic, 10)

	return policies
}
