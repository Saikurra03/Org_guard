cd C:\Users\saiku\Downloads\pipelock-main
echo "=== Create Department dept-finance ==="
curl -s -X POST http://127.0.0.1:8889/api/v1/orgguard/departments ^
  -H "Authorization: Bearer test-token" ^
  -H "Content-Type: application/json" ^
  -d "{\"id\":\"dept-finance\",\"name\":\"Finance\",\"description\":\"Finance department\"}"
echo ""
echo "=== Create Employee emp-hr-1 ==="
curl -s -X POST http://127.0.0.1:8889/api/v1/orgguard/employees ^
  -H "Authorization: Bearer test-token" ^
  -H "Content-Type: application/json" ^
  -d "{\"employee_id\":\"emp-hr-1\",\"name\":\"HR Analyst\",\"email\":\"hr@example.com\",\"department_id\":\"dept-finance\",\"status\":\"active\"}"
echo ""
echo "=== Create Role role-hr-reader ==="
curl -s -X POST http://127.0.0.1:8889/api/v1/orgguard/roles ^
  -H "Authorization: Bearer test-token" ^
  -H "Content-Type: application/json" ^
  -d "{\"id\":\"role-hr-reader\",\"name\":\"HR Reader\",\"description\":\"HR read access\",\"department_id\":\"dept-finance\",\"permissions\":[\"resource:read\"]}"
echo ""
echo "=== Assign role to emp-hr-1 ==="
curl -s -X POST http://127.0.0.1:8889/api/v1/orgguard/roles/role-hr-reader/assign ^
  -H "Authorization: Bearer test-token" ^
  -H "Content-Type: application/json" ^
  -d "{\"employee_id\":\"emp-hr-1\"}"
echo ""
echo "=== Create Resource res-finance-confidential ==="
curl -s -X POST http://127.0.0.1:8889/api/v1/orgguard/resources ^
  -H "Authorization: Bearer test-token" ^
  -H "Content-Type: application/json" ^
  -d "{\"id\":\"res-finance-confidential\",\"name\":\"Finance Confidential Records\",\"type\":\"database\",\"owner_department_id\":\"dept-finance\",\"sensitivity\":\"CONFIDENTIAL\"}"
echo ""
echo "=== Done seeding ==="
