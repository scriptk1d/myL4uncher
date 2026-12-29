# Technical Reference & Build Guide

> **Language**: English | [简体中文](../zh-CN/reference.md) · [Docs Home](./README.md)

For the complete internal architecture diagram and module contracts, see **[`docs/architecture.md`](../architecture.md)** and **[`AGENTS.md`](../../AGENTS.md)**.

## CLI & Single-Instance IPC Flags

Invoking `myl4uncher` while an instance is already running forwards the command via single-instance IPC:

| Flag | Behavior |
| :--- | :--- |
| *(no flags)* | Starts `myL4uncher` (shows collapsed Omni-Bar unless `SilentStartup` is enabled) |
| `--toggle` | Toggles the Main Floating Omni-Bar open or closed (ideal for Wayland compositor keybindings) |
| `--show` | Summons and focuses the Main Floating Omni-Bar |
| `--hide` / `--silent` | Hides the Main Floating Omni-Bar (or starts hidden in system tray on launch) |
| `--super` | Summons or closes the cursor-anchored Super Panel |
| `--settings` | Opens the Visual Settings & Tool Management window |
| `--feature <code>` | Opens a built-in feature directly (e.g. `myl4uncher --feature crypto.workbench` or `keepass.vault`) |

## Default Keyboard Shortcuts

| Shortcut | Scope | Action |
| :--- | :--- | :--- |
| `Alt + Space` | Global | Summon Main Omni-Bar; press again while open to dismiss |
| `Alt + Shift + C` | Global | Summon / dismiss cursor-anchored Super Panel |
| `Down Arrow` | Main Omni-Bar (empty) | Unfold pinned and high-frecency built-in tools |
| `Enter` / `Cmd/Ctrl + 1..9` | Omni-Bar / Super Panel | Activate selected or numbered candidate |
| `Cmd/Ctrl + K` | Main / Detached Window | Toggle Action Palette & live `nothing` OKLab theme switcher |
| `Cmd/Ctrl + D` | Main Omni-Bar | Detach active inline tool into a standalone Always-on-Top window |
| `Cmd/Ctrl + Shift + V` | Main Omni-Bar | Attach current system clipboard payload as context |
| `Cmd/Ctrl + ,` | Main Omni-Bar | Open Settings Center |
| `Alt + Up` | File Navigator | Navigate to parent directory |
| `Escape` | Main / Inline Tool | Close Action Palette -> clear `SubInput` -> exit inline tool -> clear query -> hide bar |

## Build, Cross-Compile & Test Commands

```bash
# Native zero-CGO build (stamps AppVersion from internal/app/version.go)
./build.sh          # Linux / macOS
.\build.ps1         # Windows PowerShell

# 3-OS static analysis
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet ./...

# Full unit & headless UI test suite
CGO_ENABLED=0 go test -count=1 -timeout 300s ./...

# Concurrency race detector suite
CGO_ENABLED=1 go test -race -count=1 -timeout 300s ./pkg/... ./internal/core/... ./internal/search/... ./internal/store/...

# Package Linux .deb / .rpm / PKGBUILD via MyGo CLI
CGO_ENABLED=0 go tool mygo build -platform linux/amd64 -o dist
```
