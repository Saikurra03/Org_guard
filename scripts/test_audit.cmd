cd C:\Users\saiku\Downloads\pipelock-main
echo "=== Test: Audit endpoint ==="
curl -s -X GET http://127.0.0.1:8889/api/v1/orgguard/audit -H "Authorization: Bearer token-emp-1"
echo ""
echo "=== Done ==="
