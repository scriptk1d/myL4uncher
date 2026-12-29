@echo off
REM MIT License
REM Copyright (c) 2026 scriptk1d
setlocal EnableDelayedExpansion

if not exist "go.mod" (
    echo ERROR: go.mod not found in %CD%. Run this script from the myL4uncher root directory.
    exit /b 1
)

set "EXPECTED_VERSION=dev"
for /f "tokens=2 delims==" %%A in ('findstr /c:"var AppVersion" internal\app\version.go') do (
    set "RAW=%%~A"
    set "RAW=!RAW: =!"
    set "EXPECTED_VERSION=!RAW:"=!"
)

set "OUT_BIN=myl4uncher.exe"
if exist "%OUT_BIN%" del /f /q "%OUT_BIN%"

set "CGO_ENABLED=0"
echo Building myL4uncher v%EXPECTED_VERSION% (CGO_ENABLED=0)...
go build -trimpath -ldflags="-s -w -H=windowsgui -X github.com/scriptk1d/myL4uncher/internal/app.AppVersion=%EXPECTED_VERSION%" -o "%OUT_BIN%" ./cmd/myl4uncher
if errorlevel 1 exit /b 1
echo Built myL4uncher v%EXPECTED_VERSION% successfully -^> %CD%\%OUT_BIN%
