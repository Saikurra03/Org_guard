$headers = @{Authorization="Bearer test-token"; "Content-Type"="application/json"}
$body = @{employee_id="emp-1"; resource_id="res-finance-confidential"; operation="READ"; department_id="dept-finance"} | ConvertTo-Json
$response = Invoke-RestMethod -Uri "http://127.0.0.1:8889/api/v1/orgguard/authorize" -Method POST -Headers $headers -Body $body
$response | ConvertTo-Json
