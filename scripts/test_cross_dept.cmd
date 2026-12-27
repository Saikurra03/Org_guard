cd C:\Users\saiku\Downloads\pipelock-main
echo "=== Test: emp-1 reads res-finance-confidential (CONFIDENTIAL, cross-dept) ==="
curl -s -X POST http://127.0.0.1:8889/api/v1/orgguard/authorize ^
  -H "Authorization: Bearer token-emp-1" ^
  -H "Content-Type: application/json" ^
  -d "{\"employee_id\":\"emp-1\",\"resource_id\":\"res-finance-confidential\",\"operation\":\"READ\",\"department_id\":\"dept-1\"}"
echo ""
echo "=== Done ==="
