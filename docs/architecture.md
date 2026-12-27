# myL4uncher Architecture and Design Specification

## 1. Executive Summary

`myL4uncher` is a cross-platform desktop productivity launcher and built-in efficiency suite inspired by uTools, built exclusively on **`github.com/egoist/mygo`**, **`github.com/egoist/mygo/ui`**, and the upstream component & OKLab theme toolkit **`github.com/scriptk1d/nothing`**.

### Core Architectural Principles

1. **100% Pure Go Native GPU UI (`mygo/ui`, `CGO_ENABLED=0`)**:
   - Every window, panel, list, code editor, diff viewer, markdown document, and settings control is rendered directly on the GPU via `mygo/ui`.
   - Zero WebView dependency, zero HTML/CSS/JavaScript runtime, and zero Node/Bun runtime dependency.
   - Cross-compiles cleanly with `CGO_ENABLED=0` across **macOS** (`darwin/arm64`, `darwin/amd64`), **Windows** (`windows/amd64`, `windows/arm64`), and **Linux** (`linux/amd64`, `linux/arm64` across X11 and Wayland).
2. **Built-in First, Extension-Ready Contract**:
   - Phase 1 ships all user-facing capabilities as compiled, in-process Go built-in modules for instant startup, zero IPC serialization latency, and tiny memory footprint.
   - Every built-in module conforms to a unified **`ToolManifest` + `TriggerRule` + `ToolSession` + `Declarative View`** contract modeled after uTools (`keyword`, `regex`, `files`, `image`, `over`) and Raycast (declarative views + action palette). Future out-of-process JSON-RPC/WASM extensions can plug into the same registry without refactoring the core engine or UI shell.
3. **uTools-Style Multi-Surface Workflow**:
   - **Omni-Bar & Inline Tool Workspace**: A single floating `Panel` window that morphs smoothly from a compact search bar into a candidate list or an inline interactive tool workspace with a top-bar **SubInput** and **Tool Chip**.
   - **Detachable Tool Windows**: Any active inline tool session can be detached (`Cmd+D` / `Ctrl+D`) into an independent, resizable OS window with preserved reactive state, freeing the main launcher bar immediately.
   - **Super Panel**: A cursor-anchored floating context menu that inspects current clipboard/selection payloads and surfaces instant context-matched actions.
   - **Visual Settings Center**: Native preferences window powered by `ui.ShortcutRecorder`, live hotkey rebinding, tool keyword customization, and appearance controls.

---

## 2. System Topology

```mermaid
flowchart TD
    subgraph OS["MyGo Cross-Platform Desktop Layer (CGO_ENABLED=0)"]
        GS["mygo.GlobalShortcut"]
        TR["mygo.Tray & App Lifecycle"]
        CB["mygo.Clipboard (OnChanged + transfer.Data)"]
        SH["mygo.Shell (InstalledApps, FileIcon, LaunchApp, RevealItem)"]
        SC["mygo.Screen & mygo.Theme"]
    end

    subgraph Core["Core Launcher Engine (internal/core)"]
        CI["ContextInspector & Payload Classifier"]
        PM["Pinyin & Fuzzy Search Ranker + Frecency"]
        REG["Unified Built-in Tool Registry"]
        SM["Session & Window Coordinator"]
    end

    subgraph Surfaces["Pure Go Native GPU Windows (internal/ui)"]
        MP["Main Floating Panel (Omni-Bar + SubInput + Inline View)"]
        DW["Detached Tool Windows (Independent Resizable StateKey Windows)"]
        SP["Super Panel (Cursor-Anchored Context Action Grid)"]
        SW["Settings & Tool Management Window (ui.ShortcutRecorder)"]
    end

    subgraph Builtins["Phase 1 Built-in Tool Suite (internal/builtin)"]
        B1["apps: App & System Command Launcher"]
        B2["calc: Smart Math, Bitwise & Unit Calculator"]
        B3["clipboard: Clipboard History Manager"]
        B4["codec: JSON, Diff, Base64, JWT, Hash, Timestamp, Regex"]
        B5["navigator: Path Browser, File Actions & Web Search Bangs"]
        B6["color_notes: Color Picker/Converter & Quick Scratchpad"]
    end

    subgraph Store["Pure-Go Persistence (internal/store)"]
        PF["Config & Keybindings (JSON in PathUserData)"]
        DB["Frecency, Clipboard Ring & Notes Store"]
    end

    GS --> SM
    TR --> SM
    CB --> CI
    CB --> B3
    SH --> B1
    SC --> Surfaces

    SM --> MP
    SM --> DW
    SM --> SP
    SM --> SW

    MP --> CI
    SP --> CI
    CI --> PM
    REG --> PM
    Builtins --> REG

    Core --> Store
    Builtins --> Store
```

---

## 3. Window Surfaces and Interaction Model

### 3.1 Background Accessory Lifecycle

- Single-instance enforcement via `mygo.App.RequestSingleInstanceLock()` and `mygo.App.OnSecondInstance` (summons the main panel if invoked again).
- Background resident mode via `mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)` (and `LSUIElement: true` in `mygo.json` on macOS) plus `mygo.App.OnWindowAllClosed(func() {})` so closing detached windows never terminates the daemon.
- Persistent System Tray (`mygo.NewTray`) offering:
  - *Toggle Launcher*
  - *Open Super Panel*
  - *Clipboard History*
  - *Settings...*
  - *Start at Login* (`mygo.App.OpenAtLogin` / `SetOpenAtLogin`)
  - *Quit*

### 3.2 Main Floating Panel (Omni-Bar & Inline Workspace)

Created once at startup as a persistent, hidden floating panel:

- **Window Options**:
  - `Panel: true`, `Hidden: true`, `Frameless: true`, `Transparent: true`, `CornerRadius: 0` (strictly square 90-degree geometry across window borders and internal `nothing/components` controls to avoid compositor shadow mismatches).
  - Real-time translucent background alpha (`20%`–`100%`) over transparent Vulkan root surfaces (`c.Root().Style(s.Background(s.Transparent))`), clearing GTK4 `GtkGraphicsOffload` opaque backdrops and combining with cross-platform compositor Gaussian blur (`internal/platformfx`: GTK4 CSS `backdrop-filter: blur(24px)`, `org_kde_kwin_blur_manager`, full-window `_KDE_NET_WM_BLUR_BEHIND_REGION` on X11/XWayland, `VibrancyAcrylic` on Windows 11, and `VibrancyHUDWindow` on macOS).
  - Toggle summon/dismiss via `Alt+Space` (pressing `Alt+Space` summons the search bar; pressing `Alt+Space` again while open immediately dismisses it) plus drag-to-move position persistence (`.DragWindow()` + `OnMove` custom `(X, Y)` memory alongside `top-center`, `center`, and `cursor` presets).
- **Silent Startup & Dynamic Height Morphing (`panel.SetSize`)**:
  - Starts silently in the system tray by default (`ShowOnStartup: false`).
  - `CompactMode` (`720 x 56` DIPs): Single-line collapsed Omni-Bar when summoned with an empty query and no attached payload (dividers and footer hidden, matching uTools). Pressing `Down` arrow unfolds pinned/recent tools on demand.
  - `ResultsMode` (`720 x min(472, 100 + rows*52)` DIPs): Virtualized `ui.List` (`.RowHeight(52)`) of matched apps, smart instant answers, and context-matched built-in tools.
  - `ToolMode` (`720 x (tool.PreferredHeight + 88)` DIPs): Active built-in tool mounted inline directly beneath the omni-bar via `ui.DynamicOn`.
- **Omni-Bar State Machine**:
  - **Root Search State**: `[Search Icon] [Optional Clipboard Payload Chip] [Main ui.TextInput] [Pin Button]`.
  - **Active Tool State (uTools SubInput Pattern)**: `[Tool Icon + Name Chip] [Tool SubInput ui.TextInput] [Pin Toggle] [Detach Window Button (Cmd/Ctrl+D)] [Actions Button (Cmd/Ctrl+K)]`.
  - **Keyboard Navigation Contract**:
    - `Up` / `Down` / `Tab`: Navigate candidate rows or tool list items.
    - `Enter`: Launch selected app, copy instant answer, or enter selected built-in tool.
    - `Cmd+K` / `Ctrl+K`: Toggle contextual secondary action palette (`ui/command`) for the highlighted item (e.g., *Reveal in Folder*, *Copy Path*, *Run as New Instance*, *Open Detached*, *Pin to Super Panel*).
    - `Cmd+D` / `Ctrl+D`: Detach the currently active inline tool session into a standalone OS window.
    - `Backspace` on empty `SubInput`: Exit active tool session back to root search state.
    - `Escape`: Clear `SubInput` -> Exit active tool -> Clear attached payload/query -> Hide panel.
- **Recent Clipboard Auto-Sensing**:
  - When the panel is summoned within a configurable window (default `5s`) after a system clipboard change, the omni-bar optionally attaches (or offers via `Cmd+V` / single-key accept) a **Payload Chip** (`[Text: 42 chars]`, `[JSON]`, `[Image 1280x720]`, `[3 Files]`) and immediately ranks built-in tools matching that payload at the top of the candidate list.

### 3.3 Detached Tool Windows

When a user triggers **Detach** (`Cmd+D` / `Ctrl+D` or header button) on an active inline tool:

1. `SessionManager` unmounts the live `ToolSession` from the main floating panel without destroying its reactive `ui.Signal` state.
2. A standard OS window is opened via `mygo.NewWindow(mygo.WindowOptions{ Title: session.Title(), Width: 860, Height: 620, MinWidth: 520, MinHeight: 380, StateKey: "tool:" + session.ManifestID(), Content: ui.View(...) })`.
3. The detached window renders a compact toolbar containing the tool's `SubInput`, custom toolbar actions, and an *Always on Top* pin toggle (`win.SetAlwaysOnTop`), followed by the exact same `ToolSession.Render()` view tree.
4. Multiple detached windows (even multiple instances of the same tool, such as two JSON editors or two scratchpads) can run concurrently while the main floating panel resets to an empty root query.

### 3.4 Super Panel (Cursor-Anchored Quick Actions)

Summoned via a dedicated global shortcut (default `Ctrl+Space` or `Alt+Shift+C`, user-configurable):

1. Captures `cursor := mygo.Screen.CursorScreenPoint()` and inspects the latest clipboard `transfer.Data` snapshot (text, file list, URI list, or image bitmap) without blocking the UI thread.
2. Classifies the snapshot via `ContextInspector` and queries the `Registry` for matching `FeatureSpec` triggers plus user-pinned universal actions.
3. Positions a compact frameless floating panel (`340 x 380` DIPs, clamped to `DisplayNearestPoint(cursor).WorkArea`) directly beside the cursor.
4. Displays a payload summary header (e.g., recognized Timestamp, URL, JSON, File, or Image dimensions) and a keyboard/pointer-navigable grid/list of actions. Selecting an action either executes immediately (e.g., *Copy Formatted Timestamp*, *Open URL*, *SHA-256 Hash*) or opens the target built-in tool pre-populated with the payload in the main or detached window.

### 3.5 Visual Settings & Management Center

Opened via the `settings` built-in command, `Cmd+,` / `Ctrl+,`, or the System Tray menu (`StateKey: "settings"`, `820 x 560` DIPs):

- **General & Appearance**: Theme selector (`System` / `Light` / `Dark` via `mygo.Theme.SetSource`), vibrancy toggle, start-at-login checkbox, hide-on-blur toggle, recent clipboard auto-attach timeout (`Off` / `3s` / `5s` / `10s`).
- **Global Shortcuts**: Built with `ui.ShortcutRecorder` (automatically unregisters the active `mygo.GlobalShortcut` while recording and re-registers on commit, reporting OS registration conflicts inline):
  - *Summon Main Launcher*
  - *Summon Super Panel*
  - *Direct Tool Hotkeys* (bind a global shortcut directly to Clipboard History, Scratchpad, Calculator, or any built-in feature).
- **Built-in Tools & Keyword Aliases**: Enable/disable individual built-in features, add custom trigger aliases, toggle *Show in Super Panel*, and reset frecency weights.
- **Application Index**: Configure extra scan directories, path exclusion patterns, and manual *Rebuild Application Index* action with live indexed count.

---

## 4. Unified Built-in Tool Contract and Declarative UI Kit

Even though Phase 1 intentionally excludes external plugin loading to maximize reliability and native integration, all built-in tools register against a strict, self-contained domain contract in `internal/core`.

### 4.1 Manifest and Trigger Specification

```go
package core

import "regexp"

type TriggerKind string

const (
	TriggerKeyword TriggerKind = "keyword" // Exact, prefix, fuzzy, and Mandarin Pinyin / initials
	TriggerRegex   TriggerKind = "regex"   // Matched against query text or attached text payload
	TriggerFiles   TriggerKind = "files"   // Matched against file/folder payloads
	TriggerImage   TriggerKind = "image"   // Matched against bitmap payloads
	TriggerOver    TriggerKind = "over"    // Universal fallback for arbitrary text payloads
)

type TriggerRule struct {
	Kind       TriggerKind
	Keyword    string         // For TriggerKeyword (aliases & localized labels supported)
	Pattern    string         // Raw regex string (serializable for future plugin.json)
	Compiled   *regexp.Regexp // Pre-compiled for built-ins
	Extensions []string       // Optional file extension filter for TriggerFiles (e.g. ".json", ".png")
	Directory  *bool          // nil = both, true = directories only, false = files only
	MinLen     int
	MaxLen     int
	Priority   int            // Base priority boost when matched
}

type FeatureMode string

const (
	ModeInlineView    FeatureMode = "inline"  // Enters inline workspace below omni-bar (detachable)
	ModeInstantAction FeatureMode = "instant" // Executes immediately or shows inline instant-answer row
	ModeWindow        FeatureMode = "window"  // Opens directly in a standalone window (e.g. Settings)
)

type FeatureSpec struct {
	Code        string        // Globally unique feature code, e.g. "codec.json"
	Title       string        // Display title
	Subtitle    string        // Short description shown in search results
	Keywords    []string      // Additional search/pinyin tokens
	Mode        FeatureMode
	SuperPanel  bool          // Eligible for cursor-anchored Super Panel
	Triggers    []TriggerRule
}

type ToolManifest struct {
	ID          string
	Name        string
	Description string
	IconSVG     []byte
	Features    []FeatureSpec
}
```

### 4.2 Payload Classification (`ContextInspector`)

`ContextInspector` inspects either typed text or a `transfer.Data` clipboard/drop snapshot and tags it with zero or more semantic kinds in under `0.2 ms`:

| Payload Kind | Detection Rule | Primary Matched Built-ins |
| :--- | :--- | :--- |
| `PayloadMath` | Balanced arithmetic / bitwise / unit expression (`sin`, `0xff`, `+ - * / ^ %`, unit suffixes) | `calc.evaluate` (Instant top answer row) |
| `PayloadURL` | `http://`, `https://`, `mailto:`, or domain + path heuristic | `navigator.open_url`, `codec.url` |
| `PayloadPath` | Starts with `~/`, `/`, `./`, `C:\`, `\\` and parent path exists on disk | `navigator.browse_path` |
| `PayloadJSON` | Trimmed text starts with `{` or `[` and `json.Valid` (or recoverable lenient JSON) | `codec.json` |
| `PayloadJWT` | Three base64url segments separated by `.` with valid JSON header | `codec.jwt` |
| `PayloadTimestamp` | 10-digit seconds or 13-digit milliseconds Unix epoch within `[1970..2150]`, or ISO-8601 | `codec.timestamp` |
| `PayloadColor` | `#RGB`, `#RRGGBB`, `#RRGGBBAA`, `rgb(...)`, `hsl(...)` | `color_notes.color` |
| `PayloadBase64` | Valid padded/URL-safe Base64 decoding to UTF-8 text or known binary magic header | `codec.base64` |
| `PayloadFiles` | `transfer.FileList` / `transfer.URIList` with 1..N local paths | `navigator.file_actions`, `codec.hash_file`, `codec.diff` |
| `PayloadImage` | Clipboard PNG/image bytes | `clipboard.preview`, `color_notes.image_info` |
| `PayloadText` | Any non-empty text | `codec.hash`, `codec.diff`, `color_notes.scratchpad`, `navigator.web_search` |

### 4.3 Search Ranking & Embedded Pinyin Engine

To provide a genuine uTools search feel across English and CJK environments while preserving `CGO_ENABLED=0` and minimal binary size:

1. **Embedded Unihan Pinyin Table (`internal/search/pinyin`)**:
   - Uses a compact ~44 KB embedded binary table covering `U+4E00..U+9FFF` (`O(1)` 16-bit syllable index lookup per rune) augmented with a curated polyphone phrase table for common desktop application terms.
   - Pre-computes both **full toneless syllable sequences** and **first-letter acronym sequences** when indexing installed applications and built-in features.
2. **Composite Ranking Score**:
   - Tier 0: Instant direct evaluations (`calc` valid expression, exact filesystem path match, active web search bang like `gh query`).
   - Tier 1: Context-matched `TriggerRegex` / `TriggerFiles` / `TriggerImage` against an attached payload.
   - Tier 2: Exact keyword / alias match.
   - Tier 3: Prefix match on Name, English word boundary, Full Pinyin, or Pinyin Initials.
   - Tier 4: Contiguous substring & camelCase / acronym subsequence match.
   - **Frecency Tie-Breaker**: Exponential time-decayed usage score (`score * exp(-age / halfLife)`) persisted per `featureCode` / `appID`.

### 4.4 Tool Session and Standard Native UI Kit (`internal/uikit`)

When a feature with `ModeInlineView` or `ModeWindow` is activated, `Tool.OpenSession(ctx SessionContext) ToolSession` returns a stateful controller:

```go
type SessionContext struct {
	FeatureCode string
	InitialText string
	Payload     Payload
	SubInput    *ui.Signal[string] // Bound directly to the Omni-Bar or Detached Window toolbar!
	SubHint     *ui.Signal[string] // Placeholder for SubInput
	RequestHide func()
	NotifyToast func(msg string)
}

type ToolSession interface {
	Title() string
	ManifestID() string
	PreferredHeight() int          // Desired inline panel height in DIPs (e.g. 480..580)
	Actions() []ActionItem         // Exposed to Enter, footer hints, and Cmd/Ctrl+K palette
	Render()                       // Renders pure mygo/ui element tree
	Close()                        // Optional cleanup hook when window/session closes
}
```

To ensure visual consistency and rapid development across all built-in tools, `internal/uikit` provides five reusable pure-`mygo/ui` view templates:

1. **`uikit.ListDetailSplit`**: Virtualized `ui.List` on the left + `ui.Split` resizable preview pane on the right (used by Clipboard History, File Browser, Timestamp/Hash results).
2. **`uikit.CodeWorkbench`**: Single or dual-pane `ui/editor` with syntax highlighting, line numbers, read-only/editable toggle, diff mode, and status bar (used by JSON Workbench, Text Diff, Base64/JWT Inspector, Regex Tester, Quick Scratchpad).
3. **`uikit.ActionGrid`**: Keyboard-navigable tile grid with icons, shortcut badges, and hover states (used by Super Panel and Color Swatch Grid).
4. **`uikit.PropertyForm`**: Clean labeled `mygo/ui` form layout supporting `TextInput`, `Select`, `Switch`, `Slider`, `ColorPicker`, and `ShortcutRecorder` (used by Settings, Generator tools, Unit/Color converters).
5. **`uikit.KeyValueDetail`**: Structured key-value table with one-click row copy + `ui/markdown` rich notes area (used by JWT claims, File metadata/hashes, System Info).

---

## 5. Phase 1 Built-in Efficiency Suite Catalog

| Module ID | Feature Codes | Triggers | Native `mygo` / `mygo/ui` Implementation Details |
| :--- | :--- | :--- | :--- |
| **`apps`** | `apps.launch`, `apps.system` | App names, fuzzy/pinyin, `lock`, `sleep`, `trash`, `dark`, `reload` | Async `mygo.Shell.InstalledApps()` + background watcher refresh; lazy high-DPI `mygo.Shell.FileIcon` bitmap cache; `LaunchApp`; secondary actions (`RevealItem`, `Copy Path`); system actions (`Theme.SetSource`, etc.). |
| **`calc`** | `calc.eval`, `calc.convert` | Math/bitwise expressions, `= ...`, `0x...`, unit patterns (`16gb to mb`, `72f to c`) | Pure-Go AST evaluator (no `eval` injection, supports `+ - * / % ^ & | << >>`, `sin/cos/log/sqrt`, hex/bin/oct/dec simultaneous readout, data size & common physical units). `Enter` copies result & records history. |
| **`clipboard`** | `clipboard.history` | `cb`, `clip`, global hotkey, Super Panel | `mygo.Clipboard.OnChanged` daemon; skips `Concealed` password entries; captures `transfer.Text`, `transfer.FileList`, and `ReadImage` PNGs with SHA-256 deduplication; `uikit.ListDetailSplit` with filter tabs (`All`, `Text`, `Images`, `Files`, `Pinned`), search via `SubInput`, pin/delete, and one-key restore to clipboard. |
| **`codec`** | `codec.json`, `codec.diff`, `codec.base64`, `codec.url`, `codec.jwt`, `codec.hash`, `codec.time`, `codec.uuid`, `codec.regex` | Keywords (`json`, `diff`, `b64`, `url`, `jwt`, `md5`, `sha256`, `ts`, `time`, `uuid`, `regex`) + Regex/File auto-match | `codec.json`: `ui/editor` syntax-highlighted formatter, minifier, sort-keys, Go-struct/escaped-string converter. `codec.diff`: `ui/editor` diff viewer comparing two panes. `codec.hash`: streaming MD5/SHA1/SHA256/SHA512 for text or dropped files. `codec.time`: live epoch s/ms/ns <-> local/UTC/ISO8601 converter. `codec.regex`: live match groups & replacement preview. |
| **`navigator`** | `navigator.path`, `navigator.files`, `navigator.search` | Paths (`~/`, `/`, `C:\`), File payloads, URLs, Web Bangs (`g `, `gh `, `ddg `, `wiki `, `go `) | Interactive folder traversal via `SubInput` (`Tab` drills into directory, `Backspace` ascends); `Shell.OpenPath`, `Shell.RevealItem`, `Shell.PreviewItem` (macOS Quick Look), `Shell.TrashItem`; configurable web search templates via `Shell.OpenExternal`. |
| **`color_notes`** | `color.convert`, `notes.scratchpad` | Hex/RGB/HSL regex, `color`, `note`, `pad` | `color.convert`: `ui.ColorPicker` + synchronized HEX / RGB / HSL / OKLCH / CSS snippet cards with contrast ratio check. `notes.scratchpad`: multi-tab persistent scratchpad powered by `ui/editor` / `ui/markdown` preview, optimized for Detach + Always-on-Top sticky workflows. |
| **`settings`** | `settings.open` | `settings`, `prefs`, `Cmd+,` / `Ctrl+,`, Tray menu | Full native Settings & Built-in Manager window using `ui.Sidebar` + `ui.ShortcutRecorder`. |

---

## 6. Project Layout and Pure-Go Storage

### 6.1 Repository Structure

```text
myL4uncher/
├── cmd/
│   └── myl4uncher/
│       └── main.go                 # Single-instance lock, accessory policy, App.Run entrypoint
├── docs/
│   └── architecture.md             # Formal English architecture specification
├── internal/
│   ├── app/
│   │   ├── app.go                  # Lifecycle wiring: tray, global shortcuts, clipboard daemon
│   │   ├── windows.go              # Main Panel, Detached Windows, Super Panel, Settings coordinator
│   │   └── keymap.go               # Dynamic GlobalShortcut registration & conflict tracking
│   ├── core/
│   │   ├── manifest.go             # ToolManifest, FeatureSpec, TriggerRule, ActionItem contracts
│   │   ├── payload.go              # ContextInspector & semantic payload classifiers
│   │   ├── registry.go             # Built-in tool registry, alias overrides, enable/disable state
│   │   └── session.go              # Active ToolSession lifecycle & inline-to-detached handoff
│   ├── search/
│   │   ├── matcher.go              # Prefix, word-boundary, subsequence, and composite ranker
│   │   ├── pinyin.go               # O(1) embedded Unihan Mandarin syllable & initial matcher
│   │   ├── pinyin.bin              # Compact ~44 KB embedded Unihan reading table
│   │   └── frecency.go             # Time-decayed usage scoring
│   ├── store/
│   │   ├── config.go               # Atomic JSON user settings (hotkeys, theme, aliases, bangs)
│   │   ├── clipboard_store.go      # Ring-buffered JSONL + content-addressed blob cache for images
│   │   └── notes_store.go          # Atomic scratchpad & frecency persistence
│   ├── ui/
│   │   ├── theme.go                # Shared style tokens, platform vibrancy helpers, SVG icons
│   │   ├── omnibar.go              # Top search / tool chip / payload token / SubInput bar
│   │   ├── panel_view.go           # Main floating panel root view & dynamic height sync
│   │   ├── detached_view.go        # Detached tool window chrome & Always-on-Top header
│   │   ├── super_panel.go          # Cursor-anchored context quick-action view
│   │   └── settings_view.go        # Settings Center with ui.ShortcutRecorder
│   ├── uikit/
│   │   ├── list_split.go           # Reusable virtualized list + split preview template
│   │   ├── workbench.go            # Reusable ui/editor code & diff workbench template
│   │   └── kv_detail.go            # Reusable key-value copy cards & markdown detail template
│   └── builtin/
│       ├── apps/                   # Installed application indexer, icon cache, system commands
│       ├── calc/                   # Pure-Go AST math, programmer base/bitwise, unit converter
│       ├── clipboard/              # Clipboard history manager & daemon integration
│       ├── codec/                  # JSON, Diff, Base64, URL, JWT, Hash, Timestamp, UUID, Regex
│       ├── navigator/              # Filesystem browser, file quick actions, URL & web bangs
│       └── colornotes/             # Color converter/picker & detachable scratchpad notes
├── mygo.json                       # Bundle ID, app metadata, LSUIElement=true for macOS packaging
└── go.mod
```

### 6.2 Persistence Strategy (`CGO_ENABLED=0`)

All persistent state lives under `mygo.App.Path(mygo.PathUserData)` using crash-safe atomic temp-file-and-rename writes in pure Go (no C/SQLite native library required):

- `config.json`: Global shortcuts, theme, vibrancy, blur behavior, recent clipboard window, web search bangs, custom feature aliases, disabled features, extra app scan paths.
- `frecency.json`: Compact map of `itemID -> {count, lastUsedUnix}` flushed debounced off the main thread.
- `clipboard/index.json` + `clipboard/blobs/<sha256>.png`: Bounded ring buffer (default 200 items, configurable; images stored by SHA-256 hash and garbage-collected on eviction).
- `notes/`: Individual `.md` / `.txt` files per scratchpad tab for human-readable backup safety.

---

## 7. Cross-Platform Considerations

| Capability | macOS | Windows | Linux |
| :--- | :--- | :--- | :--- |
| **Background Mode** | `ActivationPolicyAccessory` + `LSUIElement: true` (no Dock icon, preserves active app menu bar) | Frameless topmost panel (`SkipTaskbar: true`) + Notification Area tray | Utility window (X11) / `gtk-layer-shell` surface (Wayland) + StatusNotifier tray |
| **Panel Material** | `VibrancyGlass` (Liquid Glass / `NSVisualEffectView`) | `VibrancyGlass` (Windows 11 Acrylic / Mica fallback) | Theme-aware translucent / solid bordered surface |
| **Global Shortcuts** | Carbon hotkeys (`Alt+Space` or `Alt+Shift+Space`) | Win32 `RegisterHotKey` | X11 passive key grab; XDG GlobalShortcuts portal on Wayland (Escape always hides on Wayland layer surfaces) |
| **App Discovery** | `/Applications`, `/System/Applications`, `~/Applications`, CoreServices | Start Menu `shell:AppsFolder` (Win32 & MSIX/UWP) | XDG `.desktop` entries (`XDG_DATA_DIRS`) |
| **Clipboard Privacy** | Honors `org.nspasteboard.ConcealedType` | Honors `ExcludeClipboardContentFromMonitorProcessing` | Honors `x-kde-passwordManagerHint` |

---

## 8. Verification and Phased Implementation Plan

### Automated Verification Strategy

1. **Cross-Compilation Gate**: Every milestone must pass `CGO_ENABLED=0 go vet ./...` and `CGO_ENABLED=0 go build ./...` across `GOOS=linux`, `GOOS=windows`, and `GOOS=darwin`.
2. **Deterministic Headless UI Tests (`ui.NewTester`)**: Test Omni-Bar typing, candidate arrow navigation, tool entry (`SubInput` focus transfer), two-step `Escape`/`Backspace` exit, detach callback invocation, Super Panel action dispatch, and Settings `ShortcutRecorder` validation without needing a physical display server.
3. **Engine Unit Tests**: Exhaustive table-driven tests for Pinyin/fuzzy ranking, `ContextInspector` payload classification, `calc` AST & unit math, and `codec` transformations.

### Implementation Milestones

- **Milestone 1 — Core Skeleton, Omni-Bar & Window Surfaces**:
  Initialize `go.mod` (`github.com/egoist/mygo v1.0.0-beta.17`) and `mygo.json`; implement single-instance accessory app, System Tray, `GlobalShortcut` manager, Main Floating Panel with dynamic height resizing, Omni-Bar (`SubInput` + Payload Chip + `Cmd/Ctrl+K` action palette), and Detached Window handoff.
- **Milestone 2 — Search Engine, Embedded Pinyin, Context Inspector & App Launcher**:
  Build `ContextInspector`, Frecency store, embedded Unihan Pinyin + fuzzy ranker, and the `apps` + `navigator` (path browser, file actions, URL & web search bangs) built-in modules.
- **Milestone 3 — Built-in Efficiency Suite (`calc`, `codec`, `color_notes`)**:
  Implement inline smart `calc`, `codec` (`ui/editor`-powered JSON workbench, Text Diff viewer, Base64/URL/JWT/Hash/Timestamp/UUID/Regex tools), and `color_notes` (`ui.ColorPicker` converter + multi-tab detachable scratchpad).
- **Milestone 4 — Clipboard History Daemon, Super Panel & Visual Settings Center**:
  Wire `mygo.Clipboard.OnChanged` history ring store + `clipboard` split-preview tool, cursor-anchored **Super Panel**, and the visual **Settings Center** (`ui.ShortcutRecorder`, tool alias manager, appearance & startup preferences), followed by full cross-OS build and `ui.Tester` verification.
