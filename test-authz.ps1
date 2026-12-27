cd C:\Users\saiku\Downloads\pipelock-main
$headers = @{Authorization="Bearer test-token"; "Content-Type"="application/json"}
$body = @{employee_id="emp-1"; resource_id="res-1"; operation="READ"; department_id="dept-1"} | ConvertTo-Json
Invoke-WebRequest -Uri "http://127.0.0.1:8889/api/v1/orgguard/authorize" -Method POST -Headers $headers -Body $body
echo ""
echo "=== Done ==="
