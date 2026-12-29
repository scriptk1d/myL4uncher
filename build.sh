#!/bin/sh
# MIT License
# Copyright (c) 2026 scriptk1d
set -eu

if [ ! -f "go.mod" ]; then
    echo "ERROR: go.mod not found in $(pwd). Run this script from the myL4uncher root directory." >&2
    exit 1
fi

EXPECTED_VERSION="$(sed -n 's/.*var AppVersion = "\([^"]*\)".*/\1/p' internal/app/version.go | head -n 1)"
if [ -z "$EXPECTED_VERSION" ]; then
    EXPECTED_VERSION="dev"
fi

OUT_BIN="myl4uncher"
if [ -f "$OUT_BIN" ]; then
    echo "Removing stale binary: $OUT_BIN"
    rm -f "$OUT_BIN"
fi

echo "Building myL4uncher v${EXPECTED_VERSION} (CGO_ENABLED=0)..."
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X github.com/scriptk1d/myL4uncher/internal/app.AppVersion=${EXPECTED_VERSION}" -o "$OUT_BIN" ./cmd/myl4uncher

echo "Built myL4uncher v${EXPECTED_VERSION} successfully -> $(pwd)/$OUT_BIN"
