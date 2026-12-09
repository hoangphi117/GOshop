param(
    [string]$TokensFile = (Join-Path $PSScriptRoot ".tokens.json"),
    [string]$RedisContainer = "goshop-redis",
    [string]$PostgresContainer = "goshop-postgres",
    [string]$PostgresUser = "postgres",
    [string]$OrderDb = "shopping_order",
    [string]$CatalogDb = "shopping_catalog",
    [int]$CancelCount = 3,
    [int]$ConsumerWaitSeconds = 15
)

$ErrorActionPreference = "Stop"

if (-not (Test-Path $TokensFile)) {
    throw "Missing tokens bundle at $TokensFile. Run seed_flash_users.ps1 and flash_sale_race.js first."
}

$bundle = Get-Content $TokensFile -Raw | ConvertFrom-Json
$saleUuid = $bundle.flash_sale_uuid
$productUuid = $bundle.product_uuid
$quota = [int]$bundle.quota
$baseUrl = ($bundle.base_url).TrimEnd("/")
$apiKey = $bundle.api_key

$tokenByUser = @{}
foreach ($u in $bundle.users) {
    $tokenByUser[$u.user_uuid] = $u.token
}

function Get-RedisStock {
    $key = "fs:stock:${saleUuid}:${productUuid}"
    $val = (& docker exec $RedisContainer redis-cli GET $key).Trim()
    if (-not $val -or $val -eq "(nil)") {
        throw "Redis key $key is missing"
    }
    return [int]$val
}

function Invoke-PsqlScalar([string]$dbName, [string]$sql) {
    $out = & docker exec $PostgresContainer psql -U $PostgresUser -d $dbName -t -A -c $sql
    if ($LASTEXITCODE -ne 0) {
        throw "psql failed on db '$dbName': $sql"
    }
    return ($out | Out-String).Trim()
}

function Wait-SoldCount([int]$expected, [int]$timeoutSec) {
    $sql = "SELECT fsi.sold_count FROM flash_sale_items fsi JOIN flash_sales fs ON fs.id = fsi.flash_sale_id WHERE fs.uuid = '$saleUuid' AND fsi.product_uuid = '$productUuid' LIMIT 1;"
    $deadline = (Get-Date).AddSeconds($timeoutSec)
    $lastVal = -1
    while ((Get-Date) -lt $deadline) {
        $raw = Invoke-PsqlScalar $CatalogDb $sql
        if ($raw -match '^\d+$') {
            $lastVal = [int]$raw
            if ($lastVal -eq $expected) {
                return $lastVal
            }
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

Write-Host "=== Step 1: Post-race Redis & Postgres checks ==="
$redisStock = Get-RedisStock
Assert-Eq "Redis fs:stock after race" $redisStock 0

$orderItemsCount = [int](Invoke-PsqlScalar $OrderDb "SELECT COUNT(*) FROM orders.order_items oi JOIN orders.orders o ON o.order_id = oi.order_item_order_id WHERE oi.order_item_flash_sale_uuid = '$saleUuid' AND o.order_status <> 5;")
Assert-Eq "Postgres active order_items count for flash sale" $orderItemsCount $quota

$soldCount = Wait-SoldCount $quota $ConsumerWaitSeconds
Assert-Eq "Postgres catalog flash_sale_items.sold_count after drain" $soldCount $quota

Write-Host "=== Step 2: Cancel $CancelCount winning orders and verify release ==="
$rowsRaw = Invoke-PsqlScalar $OrderDb "SELECT o.order_uuid || ',' || o.order_user_uuid FROM orders.orders o JOIN orders.order_items oi ON oi.order_item_order_id = o.order_id WHERE oi.order_item_flash_sale_uuid = '$saleUuid' AND o.order_status <> 5 ORDER BY o.order_id ASC LIMIT $CancelCount;"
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
        throw "Missing JWT in .tokens.json for user $userUuid"
    }
    $headers = @{
        "Authorization" = "Bearer $tok"
        "Content-Type"  = "application/json"
    }
    if ($apiKey) {
        $headers["X-API-KEY"] = $apiKey
    }
    $body = '{"reason":"k6 flash sale cancel verification"}'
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

$expectedAfterCancelSold = $quota - $CancelCount
$redisAfterCancel = Get-RedisStock
Assert-Eq "Redis fs:stock after cancelling $CancelCount orders" $redisAfterCancel $CancelCount

$soldAfterCancel = Wait-SoldCount $expectedAfterCancelSold $ConsumerWaitSeconds
Assert-Eq "Postgres sold_count after cancelling $CancelCount orders" $soldAfterCancel $expectedAfterCancelSold

Write-Host "=== Step 3: Re-cancel same $CancelCount orders (idempotency check) ==="
foreach ($t in $targets) {
    Cancel-Order $t.OrderUuid $t.UserUuid $false
}

Start-Sleep -Seconds 2
$redisAfterRecancel = Get-RedisStock
Assert-Eq "Redis fs:stock unchanged after duplicate cancel" $redisAfterRecancel $CancelCount

$soldAfterRecancel = Wait-SoldCount $expectedAfterCancelSold 5
Assert-Eq "Postgres sold_count unchanged after duplicate cancel" $soldAfterRecancel $expectedAfterCancelSold

Write-Host ""
Write-Host "ALL FLASH SALE POST-RACE & IDEMPOTENCY ASSERTIONS PASSED."
