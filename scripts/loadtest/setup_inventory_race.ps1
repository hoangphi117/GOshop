param(
    [int]$Count = 500,
    [int]$Stock = 50,
    [string]$BaseUrl = "http://127.0.0.1:8080",
    [string]$ProductUuid = "",
    [int]$DistrictId = 1442,
    [string]$WardCode = "21211",
    [string]$EnvFile = "backend/.env"
)

$ErrorActionPreference = "Stop"

$repoRoot = Resolve-Path (Join-Path $PSScriptRoot "..\..")
$resolvedEnv = Join-Path $repoRoot $EnvFile
if (Test-Path $resolvedEnv) {
    Get-Content $resolvedEnv | ForEach-Object {
        $line = $_.Trim()
        if ($line -and -not $line.StartsWith("#") -and $line.Contains("=")) {
            $parts = $line.Split("=", 2)
            $key = $parts[0].Trim()
            $val = $parts[1].Trim().Trim('"').Trim("'")
            if (-not [Environment]::GetEnvironmentVariable($key, "Process")) {
                [Environment]::SetEnvironmentVariable($key, $val, "Process")
            }
        }
    }
}

$outPath = Join-Path $PSScriptRoot ".inv-tokens.json"
$cmdDir = Join-Path $repoRoot "backend\gomod\cmd"

# 1. Seed/upsert 500 distinct loadtest users + 1 admin and mint fresh RS256 JWTs (no flash sale).
Push-Location $cmdDir
try {
    & go run ./seed-flash-users `
        -count "$Count" `
        -quota "$Stock" `
        -base-url "$BaseUrl" `
        -district-id "$DistrictId" `
        -ward-code "$WardCode" `
        -skip-flash-sale `
        -out "$outPath"
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }
} finally {
    Pop-Location
}

$bundle = Get-Content $outPath -Raw | ConvertFrom-Json
$cleanBase = $BaseUrl.TrimEnd("/")
$apiKey = $bundle.api_key
$adminHeaders = @{
    "Authorization" = "Bearer $($bundle.admin_token)"
    "Content-Type"  = "application/json"
    "Accept"        = "application/json"
}
if ($apiKey) {
    $adminHeaders["X-API-KEY"] = $apiKey
}

# 2. Collect products currently in an active flash sale so we strictly test regular PostgreSQL inventory.
$flashProductSet = @{}
try {
    $fsResp = Invoke-RestMethod -Method Get -Uri "$cleanBase/api/v1/flash-sales/active" -Headers $adminHeaders
    if ($fsResp.data -and $fsResp.data.items) {
        foreach ($fi in $fsResp.data.items) {
            if ($fi.product_uuid) {
                $flashProductSet[$fi.product_uuid] = $true
            }
        }
    }
} catch {
    # No active flash sale (404/204) is fine.
}

# 3. Resolve a regular product not in any active flash sale.
$chosenUuid = $ProductUuid.Trim()
$chosenName = ""
if (-not $chosenUuid) {
    $prodResp = Invoke-RestMethod -Method Get -Uri "$cleanBase/api/v1/products?limit=50&page=1" -Headers $adminHeaders
    foreach ($p in $prodResp.data) {
        if ($p.uuid -and -not $flashProductSet.ContainsKey($p.uuid) -and [double]$p.price -gt 0) {
            $chosenUuid = $p.uuid
            $chosenName = $p.name
            break
        }
    }
}
if (-not $chosenUuid) {
    throw "Could not find a regular (non-flash-sale) product via $cleanBase/api/v1/products"
}
if ($flashProductSet.ContainsKey($chosenUuid)) {
    throw "Product $chosenUuid is currently in an active flash sale. Pass a different -ProductUuid."
}

# 4. Set exact PostgreSQL inventory target_quantity = $Stock via Admin Inventory API.
$runId = [DateTime]::UtcNow.ToString("yyyyMMddHHmmss")
$adjustBody = @{
    product_uuid    = $chosenUuid
    change_type     = "MANUAL_ADJUSTMENT"
    target_quantity = $Stock
    note            = "k6 inventory zero-oversell race setup ($runId)"
} | ConvertTo-Json

$adjResp = Invoke-RestMethod -Method Post -Uri "$cleanBase/api/v1/admin/inventory/adjust" -Headers $adminHeaders -Body $adjustBody
if (-not $adjResp) {
    throw "Failed to set target stock=$Stock for product $chosenUuid"
}

# 5. Persist target metadata into .inv-tokens.json for inventory_race.js and verify_inventory_race.ps1.
$bundle.product_uuid = $chosenUuid
$bundle.product_name = $chosenName
$bundle.quota = $Stock
$bundle | Add-Member -NotePropertyName "run_id" -NotePropertyValue $runId -Force
$json = $bundle | ConvertTo-Json -Depth 6
[System.IO.File]::WriteAllText($outPath, $json, [System.Text.UTF8Encoding]::new($false))

Write-Host ""
Write-Host "Inventory race target ready:"
Write-Host "  Run ID       : $runId"
Write-Host "  Product UUID : $chosenUuid ($chosenName)"
Write-Host "  Exact Stock  : $Stock (regular PostgreSQL inventory, non-flash-sale)"
Write-Host "  Users        : $($bundle.users.Count)"
Write-Host "  Tokens File  : $outPath"
