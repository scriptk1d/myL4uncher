# MIT License
# Copyright (c) 2026 scriptk1d
$ErrorActionPreference = "Stop"

$ExpectedVersion = "0.2.0"

if (-not (Test-Path "go.mod")) {
    Write-Error "go.mod not found in $(Get-Location). Run this script from the myL4uncher root directory."
    exit 1
}

$OutBin = "myl4uncher.exe"
if (Test-Path $OutBin) {
    Remove-Item -Force $OutBin
}

$env:CGO_ENABLED = "0"
Write-Host "Building myL4uncher v$ExpectedVersion (CGO_ENABLED=0)..."
go build -trimpath -ldflags="-s -w -H=windowsgui -X github.com/scriptk1d/myL4uncher/internal/app.AppVersion=$ExpectedVersion" -o $OutBin ./cmd/myl4uncher
Write-Host "Built myL4uncher v$ExpectedVersion successfully -> $(Join-Path (Get-Location) $OutBin)"
