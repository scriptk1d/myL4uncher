# myL4uncher

`myL4uncher` is a cross-platform desktop productivity launcher and built-in efficiency suite inspired by uTools, built in 100% pure Go using [`github.com/egoist/mygo`](https://mygo.run) and `mygo/ui` (`CGO_ENABLED=0`, zero WebView runtime).

See [docs/architecture.md](docs/architecture.md) for the complete system architecture and built-in module specification.

## Highlights

- **Pure Go Native GPU UI (`mygo/ui`)**: Sub-10ms summon latency, system glass/acrylic vibrancy, automatic dark/light theme synchronization, and single-binary cross-platform builds across macOS, Windows, and Linux (X11 & Wayland).
- **uTools-Inspired Omni-Bar & SubInput**: Smoothly expands from a floating search bar into inline built-in tool workspaces with top-bar tool chips, sub-inputs, recent clipboard payload detection, and `Cmd/Ctrl+K` contextual action palettes.
- **Detachable Tool Windows (`Cmd/Ctrl+D`)**: Detach any live inline tool session into an independent, resizable, state-persisted OS window with Always-on-Top support.
- **Super Panel**: Summon a cursor-anchored quick-action menu (`Ctrl+Space` / `Alt+Shift+C`) that classifies the current clipboard payload (Text, Math, JSON, JWT, Base64, Timestamp, Color, URL, Path, Files, Images) and offers one-click actions.
- **Mandarin Pinyin & Frecency Search**: Embedded ~44 KB Unihan reading table supporting full Pinyin, Pinyin initials, word-boundary prefix, fuzzy subsequence, and exponential frecency ranking.
- **Built-in Efficiency Suite**:
  - **Application & System Command Launcher** (`apps`)
  - **Smart Math, Programmer Bitwise & Unit Calculator** (`calc`)
  - **Clipboard History Manager** (`clipboard` — Text, Images, File Lists; honors concealed password flags)
  - **Developer Codec Workbench** (`codec` — JSON Formatter/Minifier, Side-by-Side/Unified Text Diff, Base64, URL, JWT Inspector, Streaming Text/File Hashes, Unix Timestamp Converter, UUID Generator, Regex Live Tester)
  - **Filesystem Path Navigator, File Quick Actions & Web Search Bangs** (`navigator`)
  - **Color Converter/Picker & Multi-Tab Scratchpad Notes** (`color_notes`)
  - **Visual Settings & Keybinding Center** (`settings` — powered by `ui.ShortcutRecorder`)

## Build & Run

```sh
# Run directly during development
CGO_ENABLED=0 go run ./cmd/myl4uncher

# Run unit and headless UI tests
CGO_ENABLED=0 go test ./...

# Cross-compile standalone binaries
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o build/myl4uncher-linux-amd64 ./cmd/myl4uncher
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o build/myl4uncher-windows-amd64.exe ./cmd/myl4uncher
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o build/myl4uncher-darwin-arm64 ./cmd/myl4uncher
```
