# AGENTS.md — AI Agent & Developer Playbook for `myL4uncher`

This repository (`scriptk1d/myL4uncher`) is a **100% pure-Go (`CGO_ENABLED=0`), native GPU cross-platform desktop productivity launcher and developer workbench suite** built on **Go 1.27+**, **MyGo Native GPU UI** (`github.com/egoist/mygo`), and the atomic component & OKLab theme toolkit **[`github.com/scriptk1d/nothing`](https://github.com/scriptk1d/nothing) (`v0.8.0`)**.

---

## 1. Repository Layout & Layer Responsibilities

```text
myL4uncher/
├── cmd/myl4uncher/          # Single-instance accessory entrypoint, GTK4 transparent-canvas override, CLI IPC
├── internal/
│   ├── app/                 # Tray, GlobalShortcut (X11/Wayland portal/.desktop), window coordinator, version.go
│   ├── appicon/             # Embedded vector & PNG application icons
│   ├── core/                # ToolProvider, ToolManifest, FeatureSpec, TriggerRule, Payload classifier, Registry
│   ├── i18n/                # Reactive bilingual localization (zh-CN / en-US)
│   ├── platformfx/          # Wayland/X11 compositor window positioning, cursor query & KWin keepAbove helpers
│   ├── search/              # Embedded ~44 KB Unihan Mandarin Pinyin + fuzzy subsequence + exponential frecency
│   ├── store/               # Crash-safe atomic JSON config, SHA-256 clipboard ring store, .md/.md.enc notes & OSS sync
│   ├── ui/                  # Main Omni-Bar Panel, Detached Always-on-Top Host, Cursor Super Panel, Settings Center
│   ├── uikit/               # Solid opaque 0px-radius wrappers over github.com/scriptk1d/nothing v0.6.0
│   └── builtin/             # Built-in ToolProviders mounted into core.Registry:
│       ├── apps/            # Installed desktop app indexer, icon cache, system power/theme commands
│       ├── calc/            # Pure-Go AST math, programmer hex/bin/oct/bitwise, percentage & unit converter
│       ├── clipboard/       # Clipboard history manager with split preview & cross-tool piping
│       ├── codec/           # 83-op Crypto Workbench, JSON Formatter/JSONPath/Go-Struct, Split/Unified Diff
│       ├── colornotes/      # Color Picker/Converter (OKLCH/WCAG), Image Palette Inspector & Encrypted Markdown Notes
│       ├── fileshare/       # Multi-NIC LAN HTTP File Share control workbench
│       ├── keepass/         # Native KeePass KDBX 3.1 / 4.0 / 4.1 Vault Manager & live TOTP
│       ├── navigator/       # Async filesystem navigator, file quick actions & Web Search Bangs
│       └── nettopo/         # Auto-fit Local Network, Route-Gateway, ARP Neighbor & Socket Topology Analyzer
└── pkg/                     # Reusable Headless Pure-Go Domain Engines (zero internal/* imports):
    ├── cryptolab/           # 83+ cryptographic, KDF, asymmetric, compression & encoding pipeline operators
    ├── httpfileshare/       # Hardened HTTP Web/CLI file server (Range, PUT, streaming ZIP, PIN HMAC cookie)
    ├── keepass/             # Pure-Go KDBX 3.1/4.0/4.1 parser/writer + SIMD/libargon2-compatible Argon2id/Argon2d
    ├── nettopo/             # Cross-platform Linux/macOS/BSD/Windows NIC, route, ARP & socket probe parsers
    ├── sysfallback/         # Host shell/binary discovery, path confinement, Windows UTF-8/codepage & privilege wrappers
    ├── totp/                # RFC 6238 / RFC 4226 TOTP & otpauth:// URI engine
    └── updater/             # Bridge to nothing/updater + Linux/macOS/Windows privilege elevation & atomic relaunch
```

---

## 2. Hard Invariants Enforced by CI (`.github/workflows/ci.yml`)

1. **Zero CGO (`CGO_ENABLED=0`)**: Must pass `go vet ./...` and `go build` across `linux/{amd64,arm64,loong64}`, `windows/{amd64,arm64}`, and `darwin/{arm64,amd64}` with `CGO_ENABLED=0`.
2. **100% Solid Opaque Surfaces & `0px` Industrial Sharp Corners**:
   - Every window calls `uikit.ApplyRootSurface(c, isFramelessPanel)` which sets `c.SetMenuPresentation(ui.PopoverMenus)`, `th.Radius = -2` (clamping all `nothing` `radPx(...)` tokens and built-in MyGo controls/popovers to `0px`), and `Alpha(1.0)` on all theme surface colors.
   - Never introduce `.Alpha(<1)` translucent background tints or `s.Radius(>0)` rounded corners in `internal/`.
3. **Reuse `scriptk1d/nothing` (`v0.8.0`) & `pkg/sysfallback`**:
   - Use `uikit.Card` (`nothing/card`), `uikit.PrimaryButtonSM`/`SecondaryButtonSM`/`DangerButtonSM`/`LoadingButtonSM`/`ChipButton` (`nothing/button`), `uikit.ToggleSwitch` (`nothing/input.SwitchWithOptions`), `uikit.PasswordInput` (`nothing/input.Password`), `keymap.DetectConflicts`, `explorer.FormatSize`, and `nothing/updater` instead of writing ad-hoc controls.
   - Preserve scroll positions across auto-refresh ticks (avoid rebuilding `ui.ScrollView` trees inside `ui.Dynamic` on timer ticks) and avoid recreating `ui.TextInput` inside `ui.Dynamic` while typing.
4. **Version Sync & Hygiene**:
   - `var AppVersion = "..."` in `internal/app/version.go` must match `"version"` in `mygo.json`.
   - Zero CJK characters in any Go comment (`//` or `/* */`) or `.yml`/`.yaml` file.
   - Never mention third-party competitor product brand names in UI text, code comments, identifiers, or docs.
   - Maintain 1-to-1 relative link validity across `README.md`, `README.zh-CN.md`, and `docs/{en,zh-CN}/**/*.md`.

---

## 3. Adding a New Built-in `core.ToolProvider`

1. Create `internal/builtin/<name>/<name>.go` implementing `core.ToolProvider` (`Manifest()`, `DynamicCandidates()`, `ExecuteInstant()`, `OpenSession()`).
2. Declare one or more `core.FeatureSpec` entries (`ModeInlineView`, `ModeWindow`, or `ModeInstantAction`) with `Triggers` (`TriggerKeyword`, `TriggerRegex`, `TriggerFiles`, `TriggerImage`, `TriggerOver`).
3. Register the provider in `internal/app/app.go` (`registry.Register(<name>.NewProvider(...))`).
4. Add unit and headless UI tests (`ui.NewTester`) verifying keyboard navigation, `PopoverMenus`, and zero untracked reactive signal reads.
