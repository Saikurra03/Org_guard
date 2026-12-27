package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

func doJSON(method, url, token string, body interface{}) (int, string, http.Header) {
	var bodyBytes []byte
	var err error
	if body != nil {
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return 0, `{"error":"marshal failed"}`, nil
		}
	}
	req, _ := http.NewRequest(method, url, bytes.NewReader(bodyBytes))
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, `{"error":"` + err.Error() + `"}`, nil
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func main() {
	orgBase := "http://127.0.0.1:8889/api/v1/orgguard"
	token := "token-test-admin"

	fmt.Println("==============================================")
	fmt.Println("PHASE 1 RUNTIME VERIFICATION - FULL WORKFLOW")
	fmt.Println("==============================================\n")

	// === TEST 1: Authorization DENY (emp-1 EXPORT res-hr-restricted, no permission) ===
	fmt.Println("--- TEST 1: Authorization DENY (no permission) ---")
	code, body, _ := doJSON("POST", orgBase+"/authorize", token, map[string]interface{}{
		"employee_id": "emp-1",
		"resource_id": "res-hr-restricted",
		"operation":   "EXPORT",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// === TEST 2: Add resource:export to test-admin's admin role ===
	fmt.Println("--- TEST 2: Grant resource:export to test-admin ---")
	// First get the admin role
	code, body, _ = doJSON("GET", orgBase+"/roles/role-admin", token, nil)
	fmt.Printf("Get role Status: %d\nBody: %s\n\n", code, body)

	// Update the admin role to add resource:export
	code, body, _ = doJSON("PATCH", orgBase+"/roles/role-admin", token, map[string]interface{}{
		"employee_id":   "test-admin",
		"permissions":   []string{"employee:manage", "department:manage", "role:manage", "resource:write", "resource:export", "approval:manage"},
	})
	fmt.Printf("Update role Status: %d\nBody: %s\n\n", code, body)

	// === TEST 3: Authorization REQUIRE_APPROVAL (has permission, RESTRICTED, no approval) ===
	fmt.Println("--- TEST 3: Authorization REQUIRE_APPROVAL ---")
	code, body, _ = doJSON("POST", orgBase+"/authorize", token, map[string]interface{}{
		"employee_id": "test-admin",
		"resource_id": "res-hr-restricted",
		"operation":   "EXPORT",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// === TEST 4: Create approval through OrgGuard API ===
	fmt.Println("--- TEST 4: Create approval (APR-XXXX) ---")
	code, body, _ = doJSON("POST", orgBase+"/approvals", token, map[string]interface{}{
		"employee_id":    "test-admin",
		"resource_id":    "res-hr-restricted",
		"operation":      "EXPORT",
		"department_id":  "dept-hr",
		"reason":         "Employee needs to export HR restricted records for audit",
		"requested_by":   "emp-1",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Parse approval ID
	var apprResp struct {
		Approval struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"approval"`
	}
	json.Unmarshal([]byte(body), &apprResp)
	apprID := apprResp.Approval.ID
	fmt.Printf(">>> APPROVAL ID: %s <<<\n\n", apprID)

	// === TEST 5: Approve through OrgGuard API ===
	fmt.Println("--- TEST 5: Approve approval ---")
	code, body, _ = doJSON("POST", orgBase+"/approvals/"+apprID+"/approve", token, map[string]interface{}{
		"employee_id": "test-admin",
		"approver_id": "test-admin",
		"reason":      "Approved for audit",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// === TEST 6: Authorization ALLOW (via active approval) ===
	fmt.Println("--- TEST 6: Authorization ALLOW (via active approval) ---")
	code, body, _ = doJSON("POST", orgBase+"/authorize", token, map[string]interface{}{
		"employee_id": "test-admin",
		"resource_id": "res-hr-restricted",
		"operation":   "EXPORT",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// === TEST 7: Verify APR ID in audit log ===
	fmt.Println("--- TEST 7: APR ID in audit log ---")
	code, body, _ = doJSON("GET", orgBase+"/audit", token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// === TEST 8: Verify APR ID in approval list ===
	fmt.Println("--- TEST 8: APR ID in approval list ---")
	code, body, _ = doJSON("GET", orgBase+"/approvals", token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// === TEST 9: Unauthorized - emp-1 without approval:manage ===
	fmt.Println("--- TEST 9: Unauthorized access ---")
	code, body, _ = doJSON("POST", orgBase+"/approvals/"+apprID+"/reject", token, map[string]interface{}{
		"employee_id": "emp-1",
		"approver_id": "emp-1",
		"reason":      "Unauthorized",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// === TEST 10: Self-approval prevention ===
	fmt.Println("--- TEST 10: Self-approval prevention ---")
	// Create a new request where test-admin is both requester and would-be approver
	code, body, _ = doJSON("POST", orgBase+"/approvals", token, map[string]interface{}{
		"employee_id":    "test-admin",
		"resource_id":    "res-public",
		"operation":      "READ",
		"reason":         "Self-approval test",
		"requested_by":   "test-admin",
	})
	fmt.Printf("Create self-request Status: %d\nBody: %s\n", code, body)
	var selfResp struct {
		Approval struct {
			ID string `json:"id"`
		} `json:"approval"`
	}
	json.Unmarshal([]byte(body), &selfResp)
	selfID := selfResp.Approval.ID
	if selfID != "" {
		code, body, _ = doJSON("POST", orgBase+"/approvals/"+selfID+"/approve", token, map[string]interface{}{
			"employee_id": "test-admin",
			"approver_id": "test-admin",
			"reason":      "Self-approve attempt",
		})
		fmt.Printf("Self-approve Status: %d\nBody: %s\n\n", code, body)
	}

	// === TEST 11: Reject an approval ===
	fmt.Println("--- TEST 11: Reject approval ---")
	// Create a new approval to reject
	code, body, _ = doJSON("POST", orgBase+"/approvals", token, map[string]interface{}{
		"employee_id":    "test-admin",
		"resource_id":    "res-invoices",
		"operation":      "READ",
		"reason":         "Test rejection",
		"requested_by":   "emp-1",
	})
	var rejectResp struct {
		Approval struct {
			ID string `json:"id"`
		} `json:"approval"`
	}
	json.Unmarshal([]byte(body), &rejectResp)
	rejectID := rejectResp.Approval.ID
	if rejectID != "" {
		code, body, _ = doJSON("POST", orgBase+"/approvals/"+rejectID+"/reject", token, map[string]interface{}{
			"employee_id": "test-admin",
			"approver_id": "test-admin",
			"reason":      "Not authorized",
		})
		fmt.Printf("Reject Status: %d\nBody: %s\n\n", code, body)
	}

	fmt.Println("==============================================")
	fmt.Println("VERIFICATION COMPLETE")
	fmt.Println("==============================================")
}
