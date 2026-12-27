cd C:\Users\saiku\Downloads\pipelock-main
$headers = @{Authorization="Bearer test-token"; "Content-Type"="application/json"}
$body = @{employee_id="emp-1"; token="token-emp-1"} | ConvertTo-Json
$response = Invoke-RestMethod -Uri "http://127.0.0.1:8081/login" -Method POST -Headers $headers -Body $body
$response | ConvertTo-Json
