# myL4uncher

`myL4uncher` is a cross-platform desktop productivity launcher and built-in efficiency suite inspired by uTools, built in 100% pure Go (`CGO_ENABLED=0`, zero WebView runtime) on [`github.com/egoist/mygo`](https://mygo.run), `mygo/ui`, and the upstream [`github.com/scriptk1d/nothing`](https://github.com/scriptk1d/nothing) GPU component and OKLab theme system.

See [docs/architecture.md](docs/architecture.md) for the complete system architecture and built-in module specification.

## Highlights

- **Pure Go Native GPU UI (`mygo/ui` + `scriptk1d/nothing`)**: Sub-10ms summon latency, razor-sharp 90-degree square corners (`CornerRadius: 0`, `Radius: 0`), 400+ OKLab color schemes via `nothing/theme` (`Catppuccin Mocha`, `Tokyo Night`, `Dracula`, `Nord`, `Catppuccin Latte`, etc.), standardized `nothing/components` & `nothing/palette`, live UI zoom (`50%`–`250%`), bilingual UI (`zh-CN` / `en-US`), and single-binary builds across macOS, Windows, and Linux.
- **`Alt+Space` Summon & Press-Again-to-Close**: Pressing `Alt+Space` summons the collapsed `720 x 56` single-line Omni-Bar; pressing `Alt+Space` again while open immediately dismisses it. Auto-provisions a user XDG `.desktop` entry on Linux so `xdg-desktop-portal` GlobalShortcuts registration works out of the box.
- **Draggable & Configurable Summon Position**: Drag the leading lightning-bolt handle (or any non-input area of the Omni-Bar) to freely move the launcher bar with automatic `(X, Y)` coordinate persistence, or choose presets (`Top Center` with live `5%`–`75%` vertical offset slider, `Screen Center`, `Near Cursor`, or `Custom Dragged`) in Settings.
- **True Per-Pixel Transparency & Compositor Gaussian Blur**: Live adjustable background opacity (`20%`–`100%`) clearing GTK4 `GtkGraphicsOffload` opaque black backdrops and Vulkan targets to transparent alpha, paired with native OS compositor Gaussian blur (`_KDE_NET_WM_BLUR_BEHIND_REGION` on KWin X11/XWayland, GTK4 CSS `backdrop-filter` / `ext_background_effect_manager_v1` & `org_kde_kwin_blur_manager` on Wayland, DWM Acrylic on Windows 11, and HUD/Glass vibrancy on macOS, plus GPU `glass.Blur` headers).
- **Detachable Tool Windows (`Cmd/Ctrl+D`)**: Detach any live inline tool session (carrying its active `SubInput` state) into an independent, resizable, Always-on-Top OS window.
- **Super Panel**: Summon a cursor-anchored quick-action menu (`Alt+Shift+C` / `Ctrl+Space`) that classifies the current clipboard payload (Text, Math, JSON, JWT, Base64, Timestamp, Color, URL, Path, Files, Images) and runs matched actions via `1-9` or `Enter`.
- **Mandarin Pinyin & Frecency Search**: Embedded ~44 KB Unihan reading table supporting full Pinyin, Pinyin initials, polyphones, Linux `.desktop` localized names, fuzzy subsequence, and exponential frecency ranking.
- **Built-in Efficiency Suite**:
  - **Application & System Command Launcher** (`apps`)
  - **Smart Math, Percentage, Programmer Bitwise & Unit Calculator** (`calc`)
  - **Clipboard History Manager with Cross-Tool Piping** (`clipboard`)
  - **9-in-1 Developer Codec Workbench** (`codec` — JSON Formatter/Path Query, Side-by-Side/Unified Text Diff, Base64, URL Query Inspector, JWT Decoder, Streaming Text/File Hashes, Unix Timestamp Converter, UUID/NanoID/Password Generator, Regex Live Match & Replacement Tester)
  - **Filesystem Path Navigator (`Tab` Autocomplete), File Quick Actions & Web Search Bangs** (`navigator`)
  - **60fps Color Picker/Converter (WCAG Contrast) & Multi-Tab Scratchpad Notes** (`color_notes`)
  - **Visual Settings, Theme & Keybinding Center** (`settings`)

## Build & Run

```sh
# Run directly during development (press Alt+Space to summon, press Alt+Space again to hide)
CGO_ENABLED=0 go run ./cmd/myl4uncher

# Run unit and headless UI tests (verifies switch clicks, drag handles, Alt+Space close, and 0 untracked reads)
CGO_ENABLED=0 go test -v ./...

# Cross-compile standalone binaries
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o build/myl4uncher-linux-amd64 ./cmd/myl4uncher
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o build/myl4uncher-windows-amd64.exe ./cmd/myl4uncher
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o build/myl4uncher-darwin-arm64 ./cmd/myl4uncher
```
