cd C:\Users\saiku\Downloads\pipelock-main
echo "=== Create Employee emp-hr-1 ==="
curl -s -X POST http://127.0.0.1:8889/api/v1/orgguard/employees ^
  -H "Authorization: Bearer test-token" ^
  -H "Content-Type: application/json" ^
  -d "{\"id\":\"emp-hr-1\",\"name\":\"HR Analyst\",\"email\":\"hr@example.com\",\"department_id\":\"dept-finance\",\"status\":\"active\"}"
echo ""
echo "=== Done ==="
