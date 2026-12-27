cd C:\Users\saiku\Downloads\pipelock-main
timeout /t 3 >nul
echo "=== Testing authorize endpoint ==="
curl -s -X POST http://127.0.0.1:8888/api/v1/orgguard/authorize ^
  -H "Authorization: Bearer token-emp-1" ^
  -H "Content-Type: application/json" ^
  -d "{\"employee_id\":\"emp-hr-1\",\"resource_id\":\"res-finance-confidential\",\"operation\":\"READ\",\"department_id\":\"dept-finance\"}"
echo ""
echo "=== Done ==="
