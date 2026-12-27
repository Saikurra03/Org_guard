$headers = @{Authorization="Bearer test-token"; "Content-Type"="application/json"}
$body = @{employee_id="emp-1"; token="token-emp-1"; prompt="Change the login button color"} | ConvertTo-Json
$response = Invoke-RestMethod -Uri "http://127.0.0.1:8081/chat" -Method POST -Headers $headers -Body $body
$response | ConvertTo-Json
