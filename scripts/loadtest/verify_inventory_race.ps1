param(
    [string]$TokensFile = (Join-Path $PSScriptRoot ".inv-tokens.json"),
    [string]$PostgresContainer = "goshop-postgres",
    [string]$PostgresUser = "postgres",
    [string]$OrderDb = "shopping_order",
    [string]$InventoryDb = "shopping_inventory",
    [int]$CancelCount = 3,
    [int]$ConsumerWaitSeconds = 15
)

$ErrorActionPreference = "Stop"

if (-not (Test-Path $TokensFile)) {
    throw "Missing tokens bundle at $TokensFile. Run setup_inventory_race.ps1 and inventory_race.js first."
}

$bundle = Get-Content $TokensFile -Raw | ConvertFrom-Json
$productUuid = $bundle.product_uuid
$initialStock = [int]$bundle.quota
$runId = $bundle.run_id
$baseUrl = ($bundle.base_url).TrimEnd("/")
$apiKey = $bundle.api_key
$runNote = "k6-inv-race:$runId"

$tokenByUser = @{}
foreach ($u in $bundle.users) {
    $tokenByUser[$u.user_uuid] = $u.token
}

function Invoke-PsqlScalar([string]$dbName, [string]$sql) {
    $out = & docker exec $PostgresContainer psql -U $PostgresUser -d $dbName -t -A -c $sql
    if ($LASTEXITCODE -ne 0) {
        throw "psql failed on db '$dbName': $sql"
    }
    return ($out | Out-String).Trim()
}

function Get-ProductStock {
    $raw = Invoke-PsqlScalar $InventoryDb "SELECT quantity FROM inventory_stocks WHERE product_uuid = '$productUuid' AND variant_uuid IS NULL LIMIT 1;"
    if ($raw -notmatch '^-?\d+$') {
        throw "Unexpected inventory quantity '$raw' for product $productUuid"
    }
    return [int]$raw
}

function Wait-ProductStock([int]$expected, [int]$timeoutSec) {
    $deadline = (Get-Date).AddSeconds($timeoutSec)
    $lastVal = -1
    while ((Get-Date) -lt $deadline) {
        $lastVal = Get-ProductStock
        if ($lastVal -eq $expected) {
            return $lastVal
        }
        Start-Sleep -Milliseconds 500
    }
    return $lastVal
}

function Assert-Eq([string]$label, $actual, $expected) {
    if ($actual -ne $expected) {
        throw "ASSERTION FAILED [$label]: expected=$expected actual=$actual"
    }
    Write-Host "[PASS] $label == $actual"
}

Write-Host "=== Step 1: Post-race PostgreSQL zero-overselling checks (run=$runId) ==="
$stockAfterRace = Get-ProductStock
Assert-Eq "Postgres inventory_stocks.quantity after race" $stockAfterRace 0

$activeOrders = [int](Invoke-PsqlScalar $OrderDb "SELECT COUNT(*) FROM orders.orders WHERE order_note = '$runNote' AND order_status <> 5;")
Assert-Eq "Postgres active orders created in this race run" $activeOrders $initialStock

$totalUnitsSold = [int](Invoke-PsqlScalar $OrderDb "SELECT COALESCE(SUM(oi.order_item_quantity), 0) FROM orders.order_items oi JOIN orders.orders o ON o.order_id = oi.order_item_order_id WHERE o.order_note = '$runNote' AND oi.order_item_product_uuid = '$productUuid' AND o.order_status <> 5;")
Assert-Eq "Postgres total units sold (0 oversold)" $totalUnitsSold $initialStock

$negativeStocks = [int](Invoke-PsqlScalar $InventoryDb "SELECT COUNT(*) FROM inventory_stocks WHERE quantity < 0;")
Assert-Eq "Postgres negative stock rows globally" $negativeStocks 0

$orderUuidsRaw = Invoke-PsqlScalar $OrderDb "SELECT string_agg('''' || order_uuid::text || '''', ',') FROM orders.orders WHERE order_note = '$runNote' AND order_status <> 5;"
if ($orderUuidsRaw) {
    $movementSum = [int](Invoke-PsqlScalar $InventoryDb "SELECT COALESCE(SUM(quantity_change), 0) FROM stock_movements WHERE product_uuid = '$productUuid' AND change_type = 'ORDER_PLACED' AND reference_id IN ($orderUuidsRaw);")
    Assert-Eq "Postgres stock_movements ORDER_PLACED net change" $movementSum (-$initialStock)
}

Write-Host "=== Step 2: Cancel $CancelCount winning orders and verify Kafka stock restoration ==="
$rowsRaw = Invoke-PsqlScalar $OrderDb "SELECT order_uuid || ',' || order_user_uuid FROM orders.orders WHERE order_note = '$runNote' AND order_status <> 5 ORDER BY order_id ASC LIMIT $CancelCount;"
$targets = @()
foreach ($line in ($rowsRaw -split "`r?`n")) {
    $trimmed = $line.Trim()
    if ($trimmed) {
        $parts = $trimmed.Split(",")
        $targets += [PSCustomObject]@{
            OrderUuid = $parts[0]
            UserUuid  = $parts[1]
        }
    }
}
Assert-Eq "Winning orders fetched for cancel test" $targets.Count $CancelCount

function Cancel-Order([string]$orderUuid, [string]$userUuid, [bool]$expectOk) {
    $tok = $tokenByUser[$userUuid]
    if (-not $tok) {
        throw "Missing JWT in $TokensFile for user $userUuid"
    }
    $headers = @{
        "Authorization" = "Bearer $tok"
        "Content-Type"  = "application/json"
    }
    if ($apiKey) {
        $headers["X-API-KEY"] = $apiKey
    }
    $body = '{"reason":"k6 inventory race cancel verification"}'
    try {
        $resp = Invoke-WebRequest -Method Patch -Uri "$baseUrl/api/v1/orders/$orderUuid/cancel" -Headers $headers -Body $body -UseBasicParsing
        if (-not $expectOk) {
            Write-Host "  Re-cancel $orderUuid returned HTTP $($resp.StatusCode)"
        }
    } catch {
        $status = 0
        if ($_.Exception.Response) {
            $status = [int]$_.Exception.Response.StatusCode
        }
        if ($expectOk) {
            throw "Cancel $orderUuid failed with HTTP ${status}: $($_.Exception.Message)"
        }
        Write-Host "  Re-cancel $orderUuid rejected as expected (HTTP $status)"
    }
}

foreach ($t in $targets) {
    Cancel-Order $t.OrderUuid $t.UserUuid $true
}

$stockAfterCancel = Wait-ProductStock $CancelCount $ConsumerWaitSeconds
Assert-Eq "Postgres inventory_stocks.quantity after cancelling $CancelCount orders" $stockAfterCancel $CancelCount

Write-Host "=== Step 3: Re-cancel same $CancelCount orders (idempotency check) ==="
foreach ($t in $targets) {
    Cancel-Order $t.OrderUuid $t.UserUuid $false
}

Start-Sleep -Seconds 2
$stockAfterRecancel = Get-ProductStock
Assert-Eq "Postgres inventory_stocks.quantity unchanged after duplicate cancel" $stockAfterRecancel $CancelCount

Write-Host ""
Write-Host "ALL REGULAR INVENTORY ZERO-OVERSELLING & RESTORE ASSERTIONS PASSED."
