$ErrorActionPreference = "Stop"
$OutDir = Join-Path $PSScriptRoot "build"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

# Pinned to the same Chocolate4U/Iran-sing-box-rules commit and SHA-256 values
# as .github/workflows/release.yml. Bump all three together.
$RulesCommit = "2cc0db37bb3c10e2ac98af7001fa66f5404fc55a"
$RulesBase = "https://raw.githubusercontent.com/Chocolate4U/Iran-sing-box-rules/$RulesCommit"
$RuleSets = @{
    "geosite-ir.srs" = @{ Url = "$RulesBase/geosite-ir.srs"; Sha256 = "59ad4f15d78b27017315da1de79ebb3250ad1ba7a870b2424319285f7864cbe0" }
    "geoip-ir.srs"   = @{ Url = "$RulesBase/geoip-ir.srs";   Sha256 = "6232647dadcaad527f749c9684222b0377521a1295b8370b821cb5ea3704e32d" }
}

foreach ($pair in $RuleSets.GetEnumerator()) {
    $dest = Join-Path $OutDir $pair.Key
    Write-Output "Fetching $($pair.Key)..."
    curl.exe -fsSL --retry 3 $pair.Value.Url -o $dest
    if ($LASTEXITCODE -ne 0) {
        throw "Failed to fetch $($pair.Key)"
    }
    $actual = (Get-FileHash $dest -Algorithm SHA256).Hash.ToLower()
    if ($actual -ne $pair.Value.Sha256) {
        Remove-Item $dest -Force
        throw "$($pair.Key) checksum mismatch: $actual"
    }
}
Write-Output "Iran .srs rule-sets ready in $OutDir"
