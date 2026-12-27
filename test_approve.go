package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

func doRequest(method, url, token string, body interface{}) (int, string) {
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

	// Test 1: Get the approval we just created
	fmt.Println("=== Test 1: Get approval APR-0001 ===")
	code, body := doRequest("GET", base+"/approvals/APR-0001", token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Test 2: Approve APR-0001 as test-admin
	fmt.Println("=== Test 2: Approve APR-0001 ===")
	code, body = doRequest("POST", base+"/approvals/APR-0001/approve", token, map[string]interface{}{
		"employee_id": "test-admin",
		"approver_id": "test-admin",
		"reason":      "Approved for audit purposes",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Test 3: Verify approval is now approved
	fmt.Println("=== Test 3: Verify approval status ===")
	code, body = doRequest("GET", base+"/approvals/APR-0001", token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Test 4: Authorize emp-1 EXPORT res-hr-restricted again (should now ALLOW via active approval)
	fmt.Println("=== Test 4: Authorize after approval ===")
	code, body = doRequest("POST", base+"/authorize", token, map[string]interface{}{
		"employee_id": "emp-1",
		"resource_id": "res-hr-restricted",
		"operation":   "EXPORT",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Test 5: Check audit log
	fmt.Println("=== Test 5: Audit log ===")
	code, body = doRequest("GET", base+"/audit?employee_id=emp-1", token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Test 6: List all approvals
	fmt.Println("=== Test 6: List approvals ===")
	code, body = doRequest("GET", base+"/approvals", token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Test 7: Unauthorized employee (emp-1 without approval:manage) tries to approve
	fmt.Println("=== Test 7: Unauthorized approve by emp-1 ===")
	code, body = doRequest("POST", base+"/approvals/APR-0001/reject", token, map[string]interface{}{
		"employee_id": "emp-1",
		"approver_id": "emp-1",
		"reason":      "Unauthorized attempt",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)
}
