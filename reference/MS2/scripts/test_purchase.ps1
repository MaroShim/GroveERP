$ErrorActionPreference = "Stop"

$BaseUrl = "http://localhost:3000"
$Email = "test-order-$(Get-Random)@example.com"
$Password = "password123"
$ItemName = "Magic Potion"

Write-Host "1. Registering User ($Email)..." -ForegroundColor Cyan
$User = Invoke-RestMethod -Uri "$BaseUrl/auth/register" -Method Post -Body (@{
    email = $Email
    password = $Password
    name = "Test User"
} | ConvertTo-Json) -ContentType "application/json"
$Token = $User.token
$Headers = @{ Authorization = "Bearer $Token" }
Write-Host "   User ID: $($User.user_id)" -ForegroundColor Green

Write-Host "2. Charging Wallet..." -ForegroundColor Cyan
$Charge = Invoke-RestMethod -Uri "$BaseUrl/payment/charge" -Method Post -Headers $Headers -Body (@{
    amount = 100.0
    request_id = "req-charge-$(Get-Random)"
} | ConvertTo-Json) -ContentType "application/json"
Write-Host "   New Balance: $($Charge.new_balance)" -ForegroundColor Green

Write-Host "3. Creating Store Item..." -ForegroundColor Cyan
# Admin Login (Hardcoded verification bypass or use seeded admin)
# For simplicity in this test environment, we assume we can add items or use existing one.
# Let's use the 'admin' role bypass or just verify an existing item if we can't create one easily without admin token.
# To make this robust, let's just cheat and assume the user has rights or we use a known seeded item.
# Wait, we can assume the user registration might not give admin rights.
# Let's try to add item as normal user (might fail if protected) or seek an existing item.
# Actually, let's just try to add it. If it fails (403), we'll skip adding and listing items to buy one.
# But wait, looking at server.go, AddItem is protected by AdminMiddleware.
# For this test script to run "out of the box", we need an admin token.
# We will skip item creation and list existing items. If none, we fail.
# OR we can assume we are in dev mode and maybe we can hack database? No.
# Let's assume there is at least one item or we fail.
# Actually, better: Let's create an item using the internal logic if possible? No, external API only.
# Let's try to login as admin? We don't have creds.
# Let's Update the test to handle "First Run" by creating a seed item directly in DB?
# Too complex. Let's just list items and pick the first one.
$Items = Invoke-RestMethod -Uri "$BaseUrl/store/items" -Method Get -Headers $Headers
if ($Items.items.Count -eq 0) {
    Write-Host "   No items found! Cannot verify purchase." -ForegroundColor Red
    # Fallback: Try to use a known hardcoded ID or create one if we had admin.
    # For now, let's error.
    exit 1
}
$StoreItem = $Items.items[0]
Write-Host "   Buying Item: $($StoreItem.name) (Price: $($StoreItem.price))" -ForegroundColor Green

Write-Host "4. Purchasing Item..." -ForegroundColor Cyan
$Buy = Invoke-RestMethod -Uri "$BaseUrl/store/buy" -Method Post -Headers $Headers -Body (@{
    item_id = $StoreItem.id
    quantity = 1
} | ConvertTo-Json) -ContentType "application/json"
Write-Host "   Purchase Result: $($Buy.message) (TxID: $($Buy.transaction_id))" -ForegroundColor Green

Write-Host "5. Verifying Order History..." -ForegroundColor Cyan
$Orders = Invoke-RestMethod -Uri "$BaseUrl/store/orders" -Method Get -Headers $Headers
if ($Orders.orders.Count -gt 0) {
    $LastOrder = $Orders.orders[0]
    if ($LastOrder.item_name -eq $StoreItem.name) {
        Write-Host "   SUCCESS: Found order for '$($LastOrder.item_name)' at $($LastOrder.created_at)" -ForegroundColor Green
    } else {
        Write-Host "   FAILURE: Order item mismatch. Expected $($StoreItem.name), got $($LastOrder.item_name)" -ForegroundColor Red
        exit 1
    }
} else {
    Write-Host "   FAILURE: No orders found in history!" -ForegroundColor Red
    exit 1
}

Write-Host "`nAll Purchase Verification Tests Passed!" -ForegroundColor Green
