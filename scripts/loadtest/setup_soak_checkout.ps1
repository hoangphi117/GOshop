param(
    [int]$Count = 200,
    [int]$SkuCount = 20,
    [int]$StockPerSku = 1000,
    [string]$BaseUrl = "http://127.0.0.1:8080",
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

$outPath = Join-Path $PSScriptRoot ".soak-tokens.json"
$cmdDir = Join-Path $repoRoot "backend\gomod\cmd"

# 1. Seed/upsert distinct loadtest users + 1 admin and mint fresh RS256 JWTs (no flash sale).
Push-Location $cmdDir
try {
    & go run ./seed-flash-users `
        -count "$Count" `
        -quota 10 `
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

# 2. Exclude any products in an active flash sale so we measure pure multi-SKU checkout soak.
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
    # No active flash sale is expected.
}

# 3. Pick $SkuCount active regular products and set exact starting stock = $StockPerSku.
$runId = [DateTime]::UtcNow.ToString("yyyyMMddHHmmss")
$selectedProducts = @()
$prodResp = Invoke-RestMethod -Method Get -Uri "$cleanBase/api/v1/products?limit=100&page=1" -Headers $adminHeaders
foreach ($p in $prodResp.data) {
    if ($selectedProducts.Count -ge $SkuCount) {
        break
    }
    if (-not $p.uuid -or $flashProductSet.ContainsKey($p.uuid) -or [double]$p.price -le 0) {
        continue
    }
    $adjustBody = @{
        product_uuid    = $p.uuid
        change_type     = "MANUAL_ADJUSTMENT"
        target_quantity = $StockPerSku
        note            = "k6 multi-SKU soak setup ($runId)"
    } | ConvertTo-Json
    try {
        Invoke-RestMethod -Method Post -Uri "$cleanBase/api/v1/admin/inventory/adjust" -Headers $adminHeaders -Body $adjustBody | Out-Null
        $selectedProducts += [pscustomobject]@{
            uuid          = $p.uuid
            name          = $p.name
            initial_stock = $StockPerSku
        }
    } catch {
        # Skip products without inventory rows if any.
    }
}

if ($selectedProducts.Count -lt [Math]::Min(5, $SkuCount)) {
    throw "Only prepared $($selectedProducts.Count) SKUs; expected at least $([Math]::Min(5, $SkuCount))"
}

# 4. Write updated .soak-tokens.json (UTF-8 without BOM so k6 JSON.parse succeeds).
$bundle | Add-Member -NotePropertyName "run_id" -NotePropertyValue $runId -Force
$bundle | Add-Member -NotePropertyName "products" -NotePropertyValue $selectedProducts -Force
$bundle | Add-Member -NotePropertyName "stock_per_sku" -NotePropertyValue $StockPerSku -Force

$jsonText = $bundle | ConvertTo-Json -Depth 6
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
[System.IO.File]::WriteAllText($outPath, $jsonText, $utf8NoBom)

Write-Host ""
Write-Host "Multi-SKU checkout soak target ready:"
Write-Host "  Run ID        : $runId"
Write-Host "  SKUs prepared : $($selectedProducts.Count) (stock=$StockPerSku each)"
Write-Host "  Hot SKUs (10%): $([Math]::Max(1, [Math]::Ceiling($selectedProducts.Count * 0.1)))"
Write-Host "  Users         : $($bundle.users.Count)"
Write-Host "  Tokens File   : $outPath"
