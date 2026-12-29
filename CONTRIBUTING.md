# Contributing to myL4uncher

Thank you for your interest in contributing to **myL4uncher**!

## Core Engineering Principles

1. **100% Pure-Go, Zero-CGO (`CGO_ENABLED=0`)**: Every package in `myL4uncher` must compile and pass tests with `CGO_ENABLED=0` across Linux, Windows, and macOS. Do not introduce CGO dependencies or WebView runtimes.
2. **Solid Opaque `nothing` v0.6.0 Surfaces & `0px` Sharp Corners**: Reuse atomic controls from `github.com/scriptk1d/nothing` (`card`, `button`, `input`, `keymap`, `explorer`, `theme`, `palette`, `updater`) via `internal/uikit`. Keep all surfaces `Alpha(1.0)` opaque, keep `Theme.Radius = -2` (`0px` square edges), and ensure every window mounts `ui.PopoverMenus`.
3. **Code Hygiene & Bilingual UX**: Write all Go comments and YAML files strictly in English (zero CJK characters in comments or YAML). Keep user-facing strings localized across `en-US` and `zh-CN` via `internal/i18n`, and verify UI changes with headless `ui.NewTester` tests.
4. **Never Commit Build Artifacts**: Keep compiled binaries and `dist/` outputs out of commits.

## Development Setup

### Prerequisites

- **Go 1.27+**

### Build & Test Commands

```bash
# Build myl4uncher binary (zero CGO)
./build.sh

# Run 3-OS static analysis
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet ./...

# Run core & headless UI test suite
CGO_ENABLED=0 go test -count=1 -timeout 300s ./...

# Run concurrency race-detector suite on domain & storage packages
CGO_ENABLED=1 go test -race -count=1 -timeout 240s ./pkg/... ./internal/core/... ./internal/search/... ./internal/store/...
```

## Pull Request Workflow

1. Fork the repository and create a topic branch from `main`.
2. Make focused, well-tested changes following existing `internal/` and `pkg/` conventions.
3. Verify `go vet ./...` and `go test ./...` pass with `CGO_ENABLED=0`.
4. Open a Pull Request and ensure all CI gates (`docs-hygiene` / `full-pipeline-qa`) pass.

## Licensing

By contributing, you agree that your contributions will be licensed under the repository's **[MIT License](./LICENSE)**.
