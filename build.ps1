# MIT License
# Copyright (c) 2026 scriptk1d
$ErrorActionPreference = "Stop"

if (-not (Test-Path "go.mod")) {
    Write-Error "go.mod not found in $(Get-Location). Run this script from the myL4uncher root directory."
    exit 1
}

$VerMatch = Select-String -Path "internal/app/version.go" -Pattern 'var\s+AppVersion\s*=\s*"([^"]+)"' | Select-Object -First 1
$ExpectedVersion = if ($VerMatch) { $VerMatch.Matches[0].Groups[1].Value } else { "dev" }

$OutBin = "myl4uncher.exe"
if (Test-Path $OutBin) {
    Remove-Item -Force $OutBin
}

$env:CGO_ENABLED = "0"
Write-Host "Building myL4uncher v$ExpectedVersion (CGO_ENABLED=0)..."
go build -trimpath -ldflags="-s -w -H=windowsgui -X github.com/scriptk1d/myL4uncher/internal/app.AppVersion=$ExpectedVersion" -o $OutBin ./cmd/myl4uncher
Write-Host "Built myL4uncher v$ExpectedVersion successfully -> $(Join-Path (Get-Location) $OutBin)"
