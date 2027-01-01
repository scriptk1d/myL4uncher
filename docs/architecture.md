# myL4uncher Architecture and Design Specification

## 1. Executive Summary

`myL4uncher` is a cross-platform desktop productivity launcher and built-in developer workbench suite built exclusively on **`github.com/egoist/mygo`**, **`mygo/ui`**, and the upstream atomic GPU component & OKLab theme toolkit **[`github.com/scriptk1d/nothing`](https://github.com/scriptk1d/nothing) (`v0.9.1`)**.

### Core Architectural Principles

1. **100% Pure Go Native GPU UI (`mygo/ui`, `CGO_ENABLED=0`)**:
   - Every floating launcher bar, candidate list, code editor, diff viewer, Markdown studio, KeePass vault, network topology canvas, and settings control is rendered directly on the GPU via `mygo/ui`.
   - Zero WebView dependency, zero HTML/CSS/JavaScript UI runtime, and zero external `.so`/`.dll`/`.dylib` runtime dependencies.
   - Cross-compiles cleanly with `CGO_ENABLED=0` across **Linux** (`amd64`, `arm64`, `loong64` on X11 & Wayland), **Windows** (`amd64`, `arm64`), and **macOS** (`arm64`, `amd64`, `universal`).
2. **100% Solid Opaque `nothing` OKLab Surfaces & `0px` Industrial Geometry**:
   - All surfaces resolve through `nothing/theme` (400+ OKLab schemes + System/Light/Dark modes) with `Alpha(1.0)` solid opaque backgrounds and WCAG 2.1 `nothing/style.ContrastText` legibility—zero translucent backdrop blur or alpha-blended tint bleed.
   - Global `Theme.Radius = -2` clamps all `nothing` component radius tokens (`radPx`) and built-in MyGo controls, popovers, selects, dialogs, and code blocks to exact `0px` 90-degree square corners.
   - Every window activates `c.SetMenuPresentation(ui.PopoverMenus)` so right-click menus render consistently inside the GPU scene across X11, Wayland, Windows, and macOS.
3. **HCI `UI1`–`UI6` Interaction Architecture (`nothing v0.9.1`)**:
   - **UI1 Target & State Clarity**: Disabled controls explain why they are disabled (`DisabledReason`), busy operations surface `Loading`/`LoadingLabel`/`LoadingTooltip`, and filtered lists render `FilterSummaryBar` with hidden-item counts and 1-click `Clear Filter`.
   - **UI2 Safe & Reversible Consequences**: Destructive or state-resetting operations route through `nothing/dialog.Confirm` (`Severity`, `Impact`, safe-default `Cancel` focus on `Danger`), and privilege escalation prompts use modal `dialog.CredentialPrompt` (`Remember` defaulting to `false`) without layout shifts.
   - **UI3 Non-Lossy Feedback & Interruptibility**: Every window mounts `nothing/feedback.ToastManager` via `RenderToastOverlay` (4s hover-pausable normal toasts, sticky `ToneDanger` errors and actionable `Undo` toasts, 3-tier priority eviction, rune-safe truncation), paired with inline `Cancel` controls on async downloads, OSS probes, file checksums, and cryptographic pipelines.
   - **UI4 Modality Parity & Ergonomics**: All compact icon triggers, steppers, palette controls, and collapse handles enforce `>= 24px` hit targets and `.Focusable()` keyboard activation, paired with `palette.MountWithOptions` (`336px` 7-row exact viewport).
   - **UI5 Input as Commitment & Unsaved Protection**: Blur/submit validation preserves failed user input without wiping text, and stateful editors (`core.DirtySession` in KeePass) guard entry switches, vault locks, and window close (`Cmd/Ctrl+W`).
   - **UI6 Direct Manipulation Parity, Undo & Clean Abort**: Sliders pair with `-`/`+` steppers and synchronized numeric inputs (`uikit.SliderWithInput`), destructive edits push sticky `Undo` toasts, and canvas pan/node drag gestures support `PointerCancel` and `Escape` clean rollback.
4. **Multi-Surface Workflow**:
   - **Omni-Bar & Inline Tool Workspace**: A single floating `Panel` window (`720px` wide) that morphs from a `56px` single-line search bar into a virtualized candidate list or an inline interactive tool workspace with a live `SubInput` and exit chip.
   - **Detachable Always-on-Top Tool Windows (`Cmd/Ctrl+D`)**: Any active inline session (or heavy workbench such as Crypto Workbench, KeePass Vault, HTTP File Share, or Network Topology) opens in an independent, resizable OS window preserving reactive state.
   - **Cursor-Anchored Super Panel (`Alt+Shift+C`)**: Classifies the active clipboard payload (`JSON`, `JWT`, `Base64`, `Timestamp`, `UUID`, `Color`, `Math`, `URL`, `Path`, `Files`, `Image`) and surfaces context-matched + user-pinned actions at the cursor.
   - **Visual Settings & Online Update Center**: Live summon-position preview (`ShowInactive`), `ui.ShortcutRecorder` with `nothing/keymap.DetectConflicts`, feature alias customization, S3/OSS sync configuration, and SHA-256 verified in-app updates via `nothing/updater`.

---

## 2. System Topology

```mermaid
flowchart TD
    subgraph OS["MyGo Cross-Platform Desktop Layer (CGO_ENABLED=0)"]
        GS["mygo.GlobalShortcut + XDG Portal / .desktop"]
        TR["mygo.Tray & Single-Instance IPC"]
        CB["mygo.Clipboard (Concealed-Safe Daemon)"]
        SH["mygo.Shell (InstalledApps, FileIcon, OpenPath, TrashItem)"]
        FX["internal/platformfx (Wayland KWin/Hyprland/Sway Positioning)"]
    end

    subgraph Core["Core Launcher Engine (internal/core & internal/search)"]
        CI["Payload Classifier (JSON/JWT/Base64/Time/Color/Files/Image)"]
        PM["Embedded ~44 KB Unihan Pinyin + Fuzzy + Frecency Ranker"]
        REG["Unified ToolProvider Registry & Alias Resolver"]
    end

    subgraph UI["Solid Opaque nothing v0.9.1 GPU Surfaces (internal/ui & internal/uikit)"]
        MP["Main Floating Omni-Bar Panel (Fixed-Canvas Wayland Clip)"]
        DW["Detached Resizable Always-on-Top Window Host (DirtySession Guard)"]
        SP["Cursor-Anchored Super Panel"]
        SW["Settings, Keymap Conflict, Modal CredentialPrompt & Update Center"]
    end

    subgraph Builtins["Built-in Providers (internal/builtin/*)"]
        B1["apps: App Indexer & System Commands"]
        B2["calc: Pure-Go AST Math, Bitwise, Units & Undoable Tape"]
        B3["clipboard: History Ring, Split Preview, Undo & Piping"]
        B4["codec: 83-Op Crypto Workbench, Cancellable File Hash, JSON & Diff"]
        B5["colornotes: Color/OKLCH/WCAG, Image Palette & .md/.md.enc Notes"]
        B6["keepass: KDBX 3.1/4.0/4.1 Vault, DirtySession Guard & Live TOTP"]
        B7["fileshare: Multi-NIC LAN HTTP File Share"]
        B8["navigator: Async File Browser & Web Search Bangs"]
        B9["nettopo: Auto-Fit Local NIC/Route/ARP/Socket Topology (Clean Abort)"]
        B10["screenshot: Pro Capture, 15-Tool Vector Annotations & Floating Pin Windows"]
        B11["screenrec: Pure-Go GIF & Cross-Platform MP4/WebM Screen Recorder"]
    end

    subgraph Engines["Headless Domain Engines (pkg/*)"]
        P1["pkg/cryptolab"]
        P2["pkg/keepass & pkg/totp"]
        P3["pkg/httpfileshare"]
        P4["pkg/nettopo"]
        P5["pkg/sysfallback & pkg/updater"]
        P6["pkg/screencap & pkg/screenrec"]
    end

    OS --> Core
    Core --> UI
    UI --> Builtins
    Builtins --> Engines
```

---

## 3. Built-in Provider & Engine Catalog

| Provider (`internal/builtin/*`) | Feature Codes | Backing Engine (`pkg/*` / `store`) | Highlights |
| :--- | :--- | :--- | :--- |
| **`apps`** | `apps.launch`, `apps.system`, `apps.reload` | `mygo.Shell` | Async cross-OS app scanner with extra scan directories, glob exclusions, lazy icon cache, and system actions. |
| **`calc`** | `calc.pad` | Pure-Go AST evaluator | Arithmetic, trig/log, percentages, 64-bit bitwise/hex/oct/bin readouts, data/physical unit conversions, and undoable calculation tape. |
| **`clipboard`** | `clipboard.history` | `store.ClipboardStore` | Concealed-password filtering, SHA-256 PNG blob deduplication, split text/image/file preview, filter summary, sticky Undo recovery, and 1-click piping. |
| **`codec`** | `crypto.workbench`, `crypto.json`, `crypto.diff` (plus `codec.*` aliases) | `pkg/cryptolab`, `nothing/code` | Cancellable generation-isolated 83-operation recipe baker with undoable step edits, cancellable large-file multi-hash, JSON formatter/JSONPath/Go-struct generator, and split/unified diff viewer. |
| **`colornotes`** | `color.convert`, `color.image_info`, `notes.scratchpad` | `store.NotesStore`, `store.OSSSync` | HSV/HEX/RGB/HSL/OKLCH converter with WCAG contrast check, dominant image palette extractor, and folder-tree `.md` / `.md.enc` (`AES-256-GCM`) Markdown studio with confirm/undo safety and S3/OSS sync. |
| **`keepass`** | `keepass.vault` | `pkg/keepass`, `pkg/totp` | KDBX `3.1`, `4.0`, and `4.1` read/write support, SIMD + `libargon2`-compatible Argon2id/Argon2d, XML v1/v2 keyfiles, lossless KDF header preservation, `DirtySession` unsaved guards, entry undo, and 1s TOTP codes. |
| **`fileshare`** | `fileshare.http` | `pkg/httpfileshare`, `pkg/sysfallback` | Multi-NIC HTTP server with responsive browser UI, drag-and-drop uploads, streaming `.zip`, `Range`/`PUT` CLI commands, PIN HMAC auth, blur-gated bind validation, and symlink-safe confinement. |
| **`navigator`** | `navigator.files`, `navigator.open` | `nothing/explorer`, `mygo.Shell` | Non-blocking async directory reader, path tab-jump, filter summary bar, macOS Quick Look, guarded Trash moves, and customizable Web Search Bangs. |
| **`nettopo`** | `nettopo.local` | `pkg/nettopo` | Unprivileged Linux `/proc`+netlink, macOS/BSD `ifconfig`/`netstat`/`lsof`, and Windows `netstat`/`route`/`arp` collector with `PointerCancel`/`Escape` rollback graph & keyboard-accessible detail tables. |
| **`screenshot`** | `screenshot.studio`, `screenshot.pin_clipboard`, `screenshot.colorcard` | `pkg/screencap`, `internal/app/pin_window.go` | Cross-OS capture (Win32 GDI, macOS `screencapture`, Linux Wayland/X11), 15-tool software-rasterized vector annotations, OCR/QR helpers, history replay, and native frameless always-on-top Pin windows with groups, Solo, click-through, and color cards. |
| **`screenrec`** | `screenrec.studio` | `pkg/screenrec` | Zero-dependency Pure-Go animated GIF recorder (`image/gif` + Floyd-Steinberg) plus cross-platform MP4/WebM encoder auto-detection (`wl-screenrec`, `wf-recorder`, `ffmpeg`, `screencapture -v`), pause/resume/cancel state machine, and persistent history. |

---

## 4. Persistence & Security Boundary (`CGO_ENABLED=0`)

All user state is stored under `mygo.App.Path(mygo.PathUserData)` via crash-safe atomic write-temp-and-rename (`store.WriteFileAtomic`):

- `config.json`: Language, `nothing/theme` mode & scheme, UI zoom, summon position mode & `(X, Y)` coordinates, global shortcuts, feature aliases, disabled/pinned features, Web Search Bangs, OSS sync profile, and `update_channel`.
- `frecency.json`: Exponential time-decayed launch counters flushed off the UI thread.
- `clipboard/index.json` + `clipboard/blobs/<sha256>.png`: Bounded ring buffer (50–500 entries) skipping password-manager concealed payloads.
- `notes/`: Human-readable `.md` files and authenticated `.md.enc` (`PBKDF2-HMAC-SHA256` + random salt/nonce `AES-256-GCM`) encrypted notes organized in nested folders.
- `screenshots/history.json` & `screenrec/history.json`: Persistent capture replay and recording history stores.
