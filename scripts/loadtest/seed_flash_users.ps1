param(
    [int]$Count = 500,
    [int]$Quota = 10,
    [int]$PerUserLimit = 1,
    [string]$BaseUrl = "http://localhost:8080",
    [string]$ProductUuid = "",
    [double]$SalePrice = 0,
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

$outPath = Join-Path $PSScriptRoot ".tokens.json"
$cmdDir = Join-Path $repoRoot "backend\gomod\cmd"

$goArgs = @(
    "run", "./seed-flash-users",
    "-count", "$Count",
    "-quota", "$Quota",
    "-per-user-limit", "$PerUserLimit",
    "-base-url", $BaseUrl,
    "-district-id", "$DistrictId",
    "-ward-code", $WardCode,
    "-out", $outPath
)
if ($ProductUuid) {
    $goArgs += @("-product-uuid", $ProductUuid)
}
if ($SalePrice -gt 0) {
    $goArgs += @("-sale-price", "$SalePrice")
}

Push-Location $cmdDir
try {
    & go @goArgs
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }
} finally {
    Pop-Location
}
