$headers = @{Authorization="Bearer test-token"}
$response = Invoke-RestMethod -Uri "http://127.0.0.1:8889/api/v1/orgguard/employees/emp-1" -Method GET -Headers $headers
$response | ConvertTo-Json
