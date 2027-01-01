# myL4uncher Engineering Handover

**Repository:** `scriptk1d/myL4uncher`

**Current Release:** `v0.6.2` (annotated tag `55c783c3630e141be51d382c5d9ae1038c3789db`)

**HEAD Commit:** `ea4d9032db68a32cad7d97e265c20ca6cad8310e` (`main`)

**App ID (reverse-DNS):** `io.github.scriptk1d.myl4uncher`

**License:** MIT

This document gives an engineer taking over `myL4uncher` an accurate, current map of the codebase, invariants, build/test workflows, release pipeline, known gotchas, and immediate maintenance items as of `v0.6.2`.

> **Note on `AGENTS.md` drift:** The repository's `AGENTS.md` is slightly out of date — it still references `nothing v0.8.0` and `v0.6.0`, omits the `screenshot`, `screenrec`, and `screencap` packages, and does not reflect the `v0.6.1`/`v0.6.2` changes. Treat `go.mod`, `.github/workflows/ci.yml`, and this handover as the authoritative snapshot until `AGENTS.md` is updated.

## 1. Snapshot & Toolchain

| Item | Current Value | 
| ----- | ----- | 
| Go version (`go.mod`) | `go 1.27.5` | 
| Direct dependencies | `github.com/godbus/dbus/v5 v5.2.4`, `github.com/klauspost/compress v1.21.0`, `github.com/scriptk1d/nothing v0.9.1`, `golang.org/x/crypto v0.62.0`, `golang.org/x/net v0.65.0`, `golang.org/x/text v0.45.0` | 
| Key indirect dependencies | `github.com/egoist/mygo v1.0.0-beta.17`, `github.com/ebitengine/purego v0.11.3`, `github.com/cloudflare/circl v1.6.2`, `github.com/go-text/typesetting v0.3.5`, `golang.org/x/image v0.46.0`, `golang.org/x/sys v0.51.0` | 
| Build targets | `linux/{amd64,arm64,loong64}`, `windows/{amd64,arm64}`, `darwin/{arm64,amd64}` | 
| CGO policy | `CGO_ENABLED=0` for all production builds & cross-OS `go vet` | 
| Linux GUI runtime | GTK 4.14+ (verified live on GTK 4.18.6) | 
| Release artifacts | 25 published assets on GitHub Releases | 

## 2. Repository Layout

```
cmd/myl4uncher/
  main.go                     # Entry point; PrepareLinuxRuntime + SyncLinuxRendererEnv + App.Run
  rsrc_windows_amd64.syso     # Windows icon/manifest resources
  rsrc_windows_arm64.syso

internal/
  app/                        # Application lifecycle, hotkeys, panel WM, pin overlay, snip host, version
    app.go                    # Application struct, newApplication, HandleCommandArgs
    hotkeys.go                # Global shortcut registration & toolShortcutDescription
    linux_runtime.go          # SyncLinuxRendererEnv / computeLinuxRendererEnvSync (MYGO_GPU=0)
    panel_wm.go               # Main Panel & Super Panel window management
    pin_window.go             # F2 1:1 desktop pin windows & Wayland drag positioning
    startup_regression_test.go
    version.go                # Canonical AppVersion constant
  appicon/                    # Embedded/resolved application icons
  builtin/                    # Built-in tools & command modules:
    apps/                     # App launcher & indexing
    calc/                     # Calculator
    clipboard/                # Clipboard history
    codec/                    # Encoding/decoding utilities
    colornotes/               # Color picker & notes
    fileshare/                # Local HTTP file sharing
    keepass/                  # KeePass vault integration
    navigator/                # Quick navigation
    nettopo/                  # Network topology viewer
    screenrec/                # Screen Recorder Studio (with live annotation)
    screenshot/               # F1 full-screen mask snip & direct on-screen annotation
  core/                       # Core abstractions, feature registry, platform-agnostic contracts
  i18n/                       # EN / zh-CN localization strings
  search/                     # Fuzzy matching & ranking
  store/                      # Persistent config, migrations (ConfigVersion 7), state storage
    config.go
    store_test.go
  ui/                         # Reusable UI components & views
  uikit/                      # Theme & surface helpers (0px sharp solid opaque surfaces)

pkg/
  cryptolab/                  # Crypto helpers
  httpfileshare/              # Embedded HTTP file server
  keepass/                    # KeePass KDBX parsing/access
  nettopo/                    # Network topology discovery
  screencap/                  # Cross-OS screen capture, clipboard, window detection
    capture_linux.go          # X11 ffmpeg x11grab + Wayland portal libgio ctypes fallback
    windows.go                # ParseXWinInfoCandidates & window structs
    windows_linux.go          # X11 IsViewable filtering & self-window exclusion
    windows_test.go
  screenrec/                  # Cross-OS screen recording backend
  sysfallback/                # OS fallback helpers
  totp/                       # TOTP generation
  updater/                    # Self-updater matching release artifact naming

scripts/
  gen_flatpak_sources.go      # Generates Flatpak offline Go module sources
  sign_macos_bundle.sh        # macOS bundle signing helper
  windows_installer_hooks.nsh # NSIS installer hooks

packaging/
  flatpak/
    io.github.scriptk1d.myl4uncher.metainfo.xml

.github/
  dependabot.yml
  workflows/ci.yml            # Multi-OS CGO=0 build/vet, -race tests, hygiene & docs parity checks
  workflows/release.yml       # Builds, packages, checksums, and publishes 25 release assets

build.sh / build.ps1 / build.bat
mygo.json                     # App metadata & version (must match version.go)
docs/                         # en/ & zh-CN/ user docs + features/RELEASE_HIGHLIGHTS.md

```

## 3. Hard Engineering & CI Invariants

CI (`.github/workflows/ci.yml`) enforces most of these automatically; violations will break `main` or release builds:

 1. **Zero CGO in production:** Every target (`linux/{amd64,arm64,loong64}`, `windows/{amd64,arm64}`, `darwin/{arm64,amd64}`) must pass `CGO_ENABLED=0 go build` and `go vet`.

 2. **No direct `mygo` imports:** `.go` files must never import `github.com/egoist/mygo` directly. Route all GUI/runtime calls through `github.com/scriptk1d/nothing`.

 3. **No `replace` directives in `go.mod`:** All dependencies must resolve cleanly from published versions.

 4. **Version synchronization:** The following three files must carry the exact same version string:

    * `internal/app/version.go` (`AppVersion`)

    * `mygo.json` (`"version"`)

    * `packaging/flatpak/io.github.scriptk1d.myl4uncher.metainfo.xml`
      Also update `docs/features/RELEASE_HIGHLIGHTS.md` for each release.

 5. **No CJK characters in Go comments or YAML:** Keep all comments in `.go` files and all `.yml`/`.yaml` files strictly ASCII/English.

 6. **Brand hygiene:** Do not use competitor brand names in UI text, code comments, identifiers, or docs.

 7. **Docs parity & link integrity:** Maintain 1-to-1 file parity between `docs/en/` and `docs/zh-CN/` with zero broken relative Markdown links.

 8. **Product vs. Engineering doc separation:** Keep user-facing UI, `README.md`, `README.zh-CN.md`, and `docs/{en,zh-CN}/` free of internal engineering jargon (`Pure-Go`, `CGO_ENABLED=0`, `MyGo`, `scriptk1d/nothing`, `GPU`, `OKLab`, etc.).

 9. **Visual surface invariant:** All root/panel windows use `0px` sharp solid opaque surfaces (`Theme.Radius = -2`, applied via `uikit.ApplyRootSurface`).

10. **Release artifact naming convention:** Always follow `<app>-v<version>-<os>-<arch>[-<variant>].<ext>` so the built-in updater in `pkg/updater/` can match OS and architecture reliably.

## 4. Recent Release History

| Version | Commit | Highlights | 
| ----- | ----- | ----- | 
| `v0.6.2` | `ea4d903` | Fixed `v0.6.1` startup 1 GB stack overflow (`toolShortcutDescription` self-recursion), added `MYGO_GPU=0` sync on virtual/Cairo Linux displays (`virtio_gpu` SIGSEGV fix), fixed `HandleCommandArgs` arg index bug, filtered unmapped X11 windows during `F1` hover snap, added `ffmpeg x11grab` and `libgio-2.0.so.0` `ctypes` capture fallbacks, bumped `ConfigVersion` to `7`. | 
| `v0.6.1` | `cd17e84` | Replaced standalone screenshot window flow with `F1` full-screen mask snip + direct on-screen annotation and `F2` 1:1 desktop pin; hardened Wayland capture and clipboard handling. | 
| `v0.6.0` | `1c9255e` / `582808e` | Added Screenshot & Pin Studio, Screen Recorder Studio with live annotation, and cross-OS clipboard hardening. | 
| `v0.5.0` | `8462892` | UI1–UI6 redesign, modal safety guards, sticky Undo, upgraded to `nothing v0.9.1`. | 
| `v0.4.8` | `1b31009` | Panel summon/positioning rewrite and redesigned Software Updates UI. | 
| `v0.4.7` | `2312e26` | Wayland IME focus recovery and post-suspend global shortcut re-binding. | 
| `v0.4.6` | `ddfbdd8` | Adopted Linux Wayland reverse-DNS portal app ID `io.github.scriptk1d.myl4uncher`. | 

## 5. Configuration & Migrations (`internal/store/config.go`)

* **Current schema:** `ConfigVersion = 7`.

* **Override data directory:** Set `MYL4UNCHER_DATA_DIR` for isolated testing/debugging without touching the user's real profile.

* **No ghost map merging:** On load, if the JSON config already specifies `feature_shortcuts`, `custom_aliases`, `disabled_features`, or `pinned_super_panel`, `json.Unmarshal` must **not** merge stale defaults from `DefaultConfig` back in.

* **Legacy migration:** `"screenshot.studio": "F1"` is migrated automatically to `"screenshot.snip": "F1"` (verified live from a `config_version: 5` fixture upgraded to `config_version: 7`).

## 6. Local Development, Testing & Verification

### Quick Build & Test Commands

```
# Run race-detector tests on core non-GUI packages
CGO_ENABLED=1 go test -race ./pkg/... ./internal/core/... ./internal/search/... ./internal/store/...

# Run all unit tests (including headless app startup regressions)
go test ./...

# Cross-platform CGO=0 build & vet check (example: Linux amd64)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o ./myl4uncher ./cmd/myl4uncher

# Other targets (run for each before tagging)
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./...
CGO_ENABLED=0 GOOS=linux GOARCH=loong64 go build ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...
CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build ./...

```

Platform build scripts also exist at the repo root: `build.sh`, `build.ps1`, and `build.bat`.

### Live GUI Smoke Testing on Linux

Because startup/renderer/Wayland bugs do not always surface in unit tests, run a real binary before cutting a release:

```
# Isolate config & expose raw GTK diagnostics if debugging crashes
MYL4UNCHER_DATA_DIR=/tmp/myl4-smoke \
NOTHING_RAW_GTK_STDERR=1 \
./myl4uncher

```

For headless CI-like visual verification on Linux, run under `Xvfb` + `dbus-daemon` + `xdotool`:

1. Confirm zero `libvulkan_*.so` / `libLLVM` mappings in `/proc/<pid>/maps` when `GSK_RENDERER=cairo` or `GDK_DISABLE=vulkan` is set.

2. Exercise the core flows end-to-end:

   * Main Panel (e.g. type `128*64` and verify calculation)

   * Super Panel summon & Settings window

   * `F1` Full-Screen Mask Snip: hover-snap onto another visible window, draw an on-screen annotation (e.g. red rectangle), capture/copy

   * `F2` 1:1 Desktop Pin: verify geometry, drag repositioning, and dismiss (`dismissPin` sets `PinItem.Visible = false`)

3. For programmatic UI tests inside `internal/app/`, use `ui.NewTester` and `newApplication(applyOSTheme bool)` plus the injectable shortcut hooks (`registerShortcutFn`, `unregisterShortcutFn`, `unregisterAllShortFn`).

## 7. Release Process

1. Ensure all checks in Section 3 & Section 6 pass locally on a clean working tree.

2. Bump the version in all three synced files (and add release notes):

   * `internal/app/version.go`

   * `mygo.json`

   * `packaging/flatpak/io.github.scriptk1d.myl4uncher.metainfo.xml`

   * `docs/features/RELEASE_HIGHLIGHTS.md`

3. If `go.mod` / `go.sum` changed, regenerate Flatpak sources using `scripts/gen_flatpak_sources.go` so the Flatpak build stays offline-compatible.

4. Commit, create an annotated tag `vX.Y.Z`, and push both branch and tag (using your own `GH_TOKEN` / SSH credentials or `gh` CLI).

5. Monitor `.github/workflows/ci.yml` and `.github/workflows/release.yml` until all jobs are green.

**Reference `v0.6.2` runs:**

* Release page: https://github.com/scriptk1d/myL4uncher/releases/tag/v0.6.2

* CI run: https://github.com/scriptk1d/myL4uncher/actions/runs/53125593829

* Release run: https://github.com/scriptk1d/myL4uncher/actions/runs/53125595184

**Published asset matrix (25 assets in `v0.6.2`):**

* `SHA256SUMS.txt`

* Linux `amd64` / `arm64`: `PKGBUILD`, `portable.tar.gz`, `.deb`, `.rpm`, `.tar.gz`

* Linux `amd64`: `.flatpak`

* Linux `loong64`: `.tar.gz`

* macOS `amd64` / `arm64` / `universal`: `.app.zip`, `.dmg` (plus `amd64`/`arm64` `.tar.gz`)

* Windows `amd64` / `arm64`: `-portable.zip`, `-setup.exe`

## 8. Key Gotchas & Lessons Learned

* **`v0.6.1` startup stack overflow (`toolShortcutDescription`):** `(a *Application) toolShortcutDescription(featureCode)` accidentally called itself recursively, blowing the `1 GB` goroutine stack immediately on launch. It now queries `a.registry.LookupFeature(featureCode)` with a safe fallback (`"Open myL4uncher tool: " + featureCode`). Guarded by `internal/app/startup_regression_test.go`.

* **Linux `virtio_gpu` Cairo vs. Vulkan SIGSEGV:** When running on VMs or environments with `GSK_RENDERER=cairo`, `GDK_DISABLE=vulkan`, or `GDK_DEBUG=vulkan-disable`, loading `libvulkan_virtio.so` can crash with `SIGSEGV`. `cmd/myl4uncher/main.go` now calls `app.SyncLinuxRendererEnv()` right after `desktop.PrepareLinuxRuntime(...)` to force `MYGO_GPU=0` unless `MYGO_GPU` is already explicitly set by the user.

* **Second-instance CLI arg indexing (`OnSecondInstance`):** `OnSecondInstance` forwards `os.Args[1:]` (without the binary name). `HandleCommandArgs` was fixed from `i := 1` to `i := 0`; never change it back or the first forwarded flag will be silently dropped.

* **Stderr flushing on fatal startup errors:** `cmd/myl4uncher/main.go` sleeps briefly (`25ms`) after printing an `App.Run()` error before calling `os.Exit(1)` so buffered stderr actually reaches the terminal.

* **X11 unmapped window ghost hits during `F1` hover:** `pkg/screencap/windows_linux.go` parses hex IDs via `ParseXWinInfoCandidates`, filters to `Map State: IsViewable`, and excludes `"myL4uncher"` and `"myL4uncher Super Panel"` so hidden windows and the overlay itself do not steal hover focus.

* **Active snip overlay vs. `F2` pin:** Both `internal/app/hotkeys.go` and `internal/app/panel_wm.go` short-circuit `screenshot.pin_clipboard` / `readLiveClipboardPayload()` while `a.snipHost.IsActive()` to prevent unintended pin creation or clipboard reads mid-capture.

* **Wayland pin window drift & lifecycle:** `internal/app/pin_window.go` deduplicates position updates using `lastPosX`/`lastPosY`/`lastW`/`lastH`/`hasLastPos`, checks `fp.win.IsDestroyed()`, and routes `OnWaylandPanelDragged` mutations through `fp.win.Update(...)`.

* **Wayland screenshot fallback without `python3-gi`:** `pkg/screencap/capture_linux.go` includes a `libgio-2.0.so.0` `ctypes` fallback in `xdgPortalPyScript` for `org.freedesktop.portal.Screenshot` when `python3-gi` is missing, plus `captureWithFFmpegX11` (`ffmpeg -f x11grab`) on X11.

* **Disk space in small CI/sandbox `/tmp`:** Running `-race` plus multi-OS `go vet` fills small `/tmp` partitions quickly. Clear `GOCACHE`/`GOTMPDIR` if you hit `no space left on device`.

## 9. Recommended Next Steps / Backlog

1. **Refresh `AGENTS.md`:** Update dependency versions (`nothing v0.9.1`, `v0.6.2`), document the `screenshot`/`screenrec`/`screencap` packages, and remove outdated references.

2. **Real-hardware Wayland matrix smoke tests:** Before major releases, manually verify `F1` mask snip, direct annotation, `F2` pin drag, IME focus, and clipboard paste on GNOME, KDE Plasma, and Hyprland (virtual `Xvfb` only covers the X11/GTK4 path).

3. **Keep Flatpak offline sources current:** Whenever dependencies change in `go.mod`, rerun `scripts/gen_flatpak_sources.go` and verify the Flatpak job in CI.

4. **Harden `pkg/screencap` & `pkg/screenrec` edge cases:** Continue expanding automated tests for multi-monitor DPI scaling, permission-denied portal responses, and rapid repeated `F1`/`F2` toggling.

5. **Check Dependabot PRs:** Review `.github/dependabot.yml` updates alongside `nothing` upstream bumps, paying special attention to GTK4/purego compatibility in `mygo`.