package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

func doAuthRequest(method, url, token string, body interface{}) (int, string) {
	var bodyBytes []byte
	var err error
	if body != nil {
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return 0, `{"error":"marshal failed"}`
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
		return 0, `{"error":"` + err.Error() + `"}`
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func main() {
	base := "http://127.0.0.1:8889/api/v1/orgguard"
	token := "token-emp-1"

	// Step 1: Authorize emp-1 READ res-public (should ALLOW)
	fmt.Println("=== Test 1: Authorize emp-1 READ res-public ===")
	code, body := doAuthRequest("POST", base+"/authorize", token, map[string]interface{}{
		"employee_id": "emp-1",
		"resource_id": "res-public",
		"operation":   "READ",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 2: Authorize emp-1 READ res-hr-salaries (should DENY - CONFIDENTIAL cross-dept)
	fmt.Println("=== Test 2: Authorize emp-1 READ res-hr-salaries ===")
	code, body = doAuthRequest("POST", base+"/authorize", token, map[string]interface{}{
		"employee_id": "emp-1",
		"resource_id": "res-hr-salaries",
		"operation":   "READ",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 3: Authorize emp-1 EXPORT res-hr-restricted (should REQUIRE_APPROVAL)
	fmt.Println("=== Test 3: Authorize emp-1 EXPORT res-hr-restricted ===")
	code, body = doAuthRequest("POST", base+"/authorize", token, map[string]interface{}{
		"employee_id": "emp-1",
		"resource_id": "res-hr-restricted",
		"operation":   "EXPORT",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 4: Create approval for emp-1 EXPORT res-hr-restricted (as test-admin)
	// The approval endpoint requires approval:manage permission checked via requirePermission middleware
	// which extracts employee_id from body
	fmt.Println("=== Test 4: Create approval (test-admin) ===")
	code, body = doAuthRequest("POST", base+"/approvals", token, map[string]interface{}{
		"employee_id":    "test-admin",
		"resource_id":    "res-hr-restricted",
		"operation":      "EXPORT",
		"department_id":  "dept-hr",
		"reason":         "Employee needs to export HR restricted records for audit",
		"requested_by":   "emp-1",
		"effective_from": time.Now().Format(time.RFC3339),
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 5: Check audit log
	fmt.Println("=== Test 5: Audit log ===")
	code, body = doAuthRequest("GET", base+"/audit", token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)
}
