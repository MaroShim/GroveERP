$LoginRes = curl.exe -s -X POST http://localhost:3000/auth.v1.AuthService/Login -H "Content-Type: application/json" --data-binary "@login_payload.json"
$Token = ($LoginRes | ConvertFrom-Json).token
Write-Host "Obtained Token: $Token"

Write-Host "`nTesting Admin Access (Should be Forbidden)..."
curl.exe -v http://localhost:3000/admin/stats -H "Authorization: Bearer $Token"

Write-Host "`nPromoting user to admin..."
docker exec -i deploy-postgres-1 psql -U user -d ms2db -c "UPDATE users SET role = 'admin' WHERE email = 'tester@example.com';"

Write-Host "`nLogging in again to get new token with admin role..."
$LoginRes = curl.exe -s -X POST http://localhost:3000/auth.v1.AuthService/Login -H "Content-Type: application/json" --data-binary "@login_payload.json"
$Token = ($LoginRes | ConvertFrom-Json).token
Write-Host "Obtained New Token: $Token"

Write-Host "`nTesting Admin Access (Should be Allowed)..."
curl.exe -v http://localhost:3000/admin/stats -H "Authorization: Bearer $Token"
