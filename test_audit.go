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

	// Check audit log without filter
	fmt.Println("=== Audit log (all) ===")
	code, body := doRequest("GET", base+"/audit", token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Check audit log for test-admin
	fmt.Println("=== Audit log (test-admin) ===")
	code, body = doRequest("GET", base+"/audit?employee_id=test-admin", token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Create a new approval for emp-1 EXPORT res-hr-restricted (as test-admin)
	// This time we need the approval to be for emp-1
	// But the middleware checks employee_id for approval:manage permission
	// So we need to use test-admin's ID for permission check
	// Let's see if we can pass approver_id separately
	fmt.Println("=== Create approval for emp-1 ===")
	code, body = doRequest("POST", base+"/approvals", token, map[string]interface{}{
		"employee_id":    "test-admin",  // Has approval:manage, used by middleware
		"resource_id":    "res-hr-restricted",
		"operation":      "EXPORT",
		"department_id":  "dept-hr",
		"reason":         "Employee emp-1 needs to export HR restricted records",
		"requested_by":   "emp-1",  // The actual employee requesting
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)
}
