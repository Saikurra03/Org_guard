package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type AuthRequest struct {
	EmployeeID string `json:"employee_id"`
	Token      string `json:"token"`
}

func main() {
	req := AuthRequest{EmployeeID: "test-admin", Token: "token-emp-1"}
	body, _ := json.Marshal(req)
	fmt.Printf("Sending body: %s\n", string(body))
	resp, err := http.Post("http://127.0.0.1:8081/login", "application/json", bytes.NewReader(body))
	if err != nil {
		fmt.Println("Error:", err)
		return
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	fmt.Printf("Status: %d\nBody: %s\n", resp.StatusCode, string(b))
}
