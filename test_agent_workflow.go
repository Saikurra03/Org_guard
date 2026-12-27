package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

func doJSON(method, url, token string, body interface{}) (int, string, map[string][]string) {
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
	agentBase := "http://127.0.0.1:8081"
	orgBase := "http://127.0.0.1:8889/api/v1/orgguard"
	token := "token-emp-1"

	// Step 1: Login as test-admin through agent server
	fmt.Println("=== Step 1: Login to agent server ===")
	code, body, _ := doJSON("POST", agentBase+"/login", "", map[string]interface{}{
		"employee_id": "test-admin",
		"token":       token,
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 2: Get permissions through agent server
	fmt.Println("=== Step 2: Check permissions ===")
	code, body, _ = doJSON("POST", agentBase+"/permissions", token, map[string]interface{}{
		"employee_id": "test-admin",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 3: List resources through agent server
	fmt.Println("=== Step 3: List resources ===")
	code, body, _ = doJSON("GET", agentBase+"/resources?token="+token, token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 4: Get individual resource through agent server
	fmt.Println("=== Step 4: Get resource res-hr-restricted ===")
	code, body, _ = doJSON("GET", agentBase+"/resources/res-hr-restricted?token="+token, token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 5: Search resources through agent server
	fmt.Println("=== Step 5: Search resources (q=hr) ===")
	code, body, _ = doJSON("GET", agentBase+"/resources/search?q=hr&token="+token, token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 6: Create approval through agent server (test-admin has approval:manage)
	fmt.Println("=== Step 6: Create approval through agent server ===")
	code, body, _ = doJSON("POST", agentBase+"/approvals", token, map[string]interface{}{
		"employee_id":    "emp-1",
		"resource_id":    "res-hr-restricted",
		"operation":      "EXPORT",
		"reason":         "Employee emp-1 needs to export HR restricted records",
		"requested_by":   "emp-1",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Parse approval ID from response
	var apprResp struct {
		ID string `json:"id"`
	}
	json.Unmarshal([]byte(body), &apprResp)
	apprID := apprResp.ID
	if apprID == "" {
		apprID = "APR-0003"
	}
	fmt.Printf("Approval ID: %s\n\n", apprID)

	// Step 7: Approve through agent server
	fmt.Println("=== Step 7: Approve through agent server ===")
	code, body, _ = doJSON("POST", agentBase+"/approvals/"+apprID+"/approve", token, map[string]interface{}{
		"approver_id": "test-admin",
		"token":       token,
		"reason":      "Approved for audit",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 8: Authorize emp-1 EXPORT res-hr-restricted (should ALLOW via active approval)
	fmt.Println("=== Step 8: Authorize after approval ===")
	code, body, _ = doJSON("POST", orgBase+"/authorize", token, map[string]interface{}{
		"employee_id": "emp-1",
		"resource_id": "res-hr-restricted",
		"operation":   "EXPORT",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 9: Verify audit log
	fmt.Println("=== Step 9: Audit log ===")
	code, body, _ = doJSON("GET", orgBase+"/audit", token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 10: List all approvals
	fmt.Println("=== Step 10: List approvals ===")
	code, body, _ = doJSON("GET", orgBase+"/approvals", token, nil)
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 11: Unauthorized - emp-1 without approval:manage tries to approve
	fmt.Println("=== Step 11: Unauthorized approve by emp-1 ===")
	code, body, _ = doJSON("POST", orgBase+"/approvals/"+apprID+"/reject", token, map[string]interface{}{
		"employee_id": "emp-1",
		"approver_id": "emp-1",
		"reason":      "Unauthorized",
	})
	fmt.Printf("Status: %d\nBody: %s\n\n", code, body)

	// Step 12: Self-approval prevention - test-admin tries to approve their own request
	// Create a request where test-admin is both requester and would-be approver
	fmt.Println("=== Step 12: Self-approval prevention ===")
	code, body, _ = doJSON("POST", agentBase+"/approvals", token, map[string]interface{}{
		"employee_id":    "test-admin",
		"resource_id":    "res-public",
		"operation":      "READ",
		"reason":         "Self-approval test",
		"requested_by":   "test-admin",
	})
	fmt.Printf("Create self-request Status: %d\nBody: %s\n\n", code, body)
	var selfResp struct {
		ID string `json:"id"`
	}
	json.Unmarshal([]byte(body), &selfResp)
	selfID := selfResp.ID
	if selfID != "" {
		code, body, _ = doJSON("POST", agentBase+"/approvals/"+selfID+"/approve", token, map[string]interface{}{
			"approver_id": "test-admin",
			"token":       token,
			"reason":      "Self-approve",
		})
		fmt.Printf("Self-approve Status: %d\nBody: %s\n\n", code, body)
	}
}
