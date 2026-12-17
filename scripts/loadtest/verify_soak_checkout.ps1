param(
    [string]$TokensFile = "scripts/loadtest/.soak-tokens.json",
    [string]$SummaryFile = "scripts/loadtest/.soak-summary.json",
    [string]$PostgresContainer = "goshop-postgres"
)

$ErrorActionPreference = "Stop"

$repoRoot = Resolve-Path (Join-Path $PSScriptRoot "..\..")
$tokensPath = Join-Path $repoRoot $TokensFile
$summaryPath = Join-Path $repoRoot $SummaryFile

if (-not (Test-Path $tokensPath)) {
    throw "Missing $tokensPath (run setup_soak_checkout.ps1 first)"
}
$bundle = Get-Content $tokensPath -Raw | ConvertFrom-Json
$summary = if (Test-Path $summaryPath) { Get-Content $summaryPath -Raw | ConvertFrom-Json } else { $null }

$runId = $bundle.run_id
$failures = 0

function Assert-Check {
    param([string]$Label, [bool]$Ok, [string]$Detail)
    if ($Ok) {
        Write-Host "[PASS] $Label ($Detail)"
    } else {
        Write-Host "[FAIL] $Label ($Detail)"
        $script:failures++
    }
}

Write-Host "=== Step 1: Wait for orders.outbox_events drain (max 20s) ==="
$pendingOutbox = -1
for ($i = 0; $i -lt 20; $i++) {
    $raw = docker exec $PostgresContainer psql -U postgres -d shopping_order -t -A -c "SELECT count(*) FROM orders.outbox_events WHERE status = 'PENDING';"
    $pendingOutbox = [int]($raw.Trim())
    if ($pendingOutbox -eq 0) { break }
    Start-Sleep -Seconds 1
}
Assert-Check "orders.outbox_events drained (PENDING == 0)" ($pendingOutbox -eq 0) "pending=$pendingOutbox"

Write-Host "=== Step 2: Multi-SKU stock conservation across $($bundle.products.Count) SKUs ==="
$totalSoldOrders = 0
$totalStockDeducted = 0
$mismatchedSkus = 0
$negativeSkus = 0

foreach ($p in $bundle.products) {
    $uuid = $p.uuid
    $initStock = [int]$p.initial_stock

    $remRaw = docker exec $PostgresContainer psql -U postgres -d shopping_inventory -t -A -c "SELECT COALESCE(quantity, 0) FROM public.inventory_stocks WHERE product_uuid = '$uuid' AND variant_uuid IS NULL;"
    $remStock = [int]($remRaw.Trim())

    $soldRaw = docker exec $PostgresContainer psql -U postgres -d shopping_order -t -A -c "SELECT COALESCE(SUM(oi.order_item_quantity), 0) FROM orders.order_items oi JOIN orders.orders o ON o.order_id = oi.order_item_order_id WHERE oi.order_item_product_uuid = '$uuid' AND o.order_note = 'k6 soak $runId' AND o.order_status <> 5;"
    $soldQty = [int]($soldRaw.Trim())

    $deducted = $initStock - $remStock
    $totalSoldOrders += $soldQty
    $totalStockDeducted += $deducted

    if ($remStock -lt 0) { $negativeSkus++ }
    if ($deducted -ne $soldQty) {
        Write-Host "  [MISMATCH] SKU $uuid ($($p.name)): deducted=$deducted != sold=$soldQty (remaining=$remStock)"
        $mismatchedSkus++
    }
}

Assert-Check "Zero negative stock across all SKUs" ($negativeSkus -eq 0) "negative=$negativeSkus"
Assert-Check "Exact stock conservation (deducted == confirmed orders per SKU)" ($mismatchedSkus -eq 0) "mismatched=$mismatchedSkus, total_sold=$totalSoldOrders, total_deducted=$totalStockDeducted"

if ($summary) {
    Assert-Check "k6 HTTP 201 matches Postgres confirmed orders" ([int]$summary.http_201 -eq $totalSoldOrders) "k6_201=$($summary.http_201), pg_sold=$totalSoldOrders"
    Assert-Check "Zero 5xx / 429 during soak" ([int]$summary.http_5xx -eq 0 -and [int]$summary.http_429 -eq 0) "5xx=$($summary.http_5xx), 429=$($summary.http_429)"
}

Write-Host "=== Step 3: Container resource snapshot ==="
$statContainers = @("goshop-order", "goshop-inventory", "goshop-catalog", "goshop-postgres", "goshop-redis")
foreach ($cand in @("goshop-api", "goshop-api1", "goshop-api2", "goshop-nginx")) {
    if (docker ps --format "{{.Names}}" | Where-Object { $_ -eq $cand }) {
        $statContainers += $cand
    }
}
docker stats --no-stream --format "table {{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.MemPerc}}" @statContainers

if ($failures -gt 0) {
    Write-Host ""
    Write-Host "SOAK VERIFICATION FAILED ($failures assertions failed)."
    exit 1
}

Write-Host ""
Write-Host "ALL MULTI-SKU CHECKOUT SOAK ASSERTIONS PASSED."
