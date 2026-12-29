<div align="center">

<img src="./assets/icon.png" alt="myL4uncher logo" width="96" height="96" />

# myL4uncher

**Native GPU Desktop Productivity Launcher & Developer Workbench Suite — Application & Pinyin Omni-Search, 83-Operation Crypto Workbench, KeePass KDBX 3.1/4.x Vault, Encrypted Markdown Notes with S3/OSS Sync, Multi-NIC HTTP File Share & Live Network Topology in Pure Go (`CGO_ENABLED=0`)**

[![CI](https://github.com/scriptk1d/myL4uncher/actions/workflows/ci.yml/badge.svg)](https://github.com/scriptk1d/myL4uncher/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/scriptk1d/myL4uncher?include_prereleases&sort=semver&label=Release&color=10b981)](https://github.com/scriptk1d/myL4uncher/releases)
[![License](https://img.shields.io/badge/License-MIT-blue)](./LICENSE)

**English** | [简体中文](./README.zh-CN.md)

[Docs (EN)](./docs/en/README.md) · [中文文档](./docs/zh-CN/README.md) · [Architecture](./docs/architecture.md) · [AI & Developer Guide (`AGENTS.md`)](./AGENTS.md) · [Releases](https://github.com/scriptk1d/myL4uncher/releases)

</div>

---

`myL4uncher` is both:
1. **An instant, single-binary native GPU desktop launcher** summoned via `Alt+Space` across **Windows**, **macOS**, and **Linux** (X11 & Wayland), featuring embedded Unihan Mandarin Pinyin + frecency ranking, a cursor-anchored **Super Panel** (`Alt+Shift+C`), detachable Always-on-Top tool windows (`Cmd/Ctrl+D`), 100% solid opaque [`scriptk1d/nothing`](https://github.com/scriptk1d/nothing) OKLab themes, strict `0px` sharp industrial corners, and global custom in-window `PopoverMenus` (`100%` pure Go, `CGO_ENABLED=0`, zero Electron/WebView).
2. **A built-in developer & operations workbench suite** bundling an 83-operation cryptographic pipeline baker, standard KeePass `.kdbx` (`3.1` / `4.0` / `4.1` high-iteration Argon2id/Argon2d + RFC 6238 TOTP) credential manager, folder-tree AES-256-GCM Markdown scratchpad with S3/OSS sync, PIN-protected LAN HTTP file sharing, and an interactive local network topology & socket analyzer—all inside one portable executable.

## What You Can Do (`9` Built-in Providers & Workbenches)

| Area | Modules (`internal/builtin/*`) | Highlights | Guide |
| :--- | :--- | :--- | :--- |
| **Omni-Bar, Pinyin Search & App Index** | `apps`, `search`, `core` | Sub-10ms `Alt+Space` summon & press-again-to-close, embedded ~44 KB Unihan Pinyin/initials/polyphone ranker, exponential frecency, Wayland/X11 live summon-position drag memory, and CLI IPC (`--toggle`, `--super`, `--feature`) | [Launcher & Shortcuts](./docs/en/manual/launcher-and-settings.md) |
| **Smart Math, Bitwise & Unit Calculator** | `calc` | Pure-Go AST expression evaluator (`+ - * / % ^`, `sin`/`cos`/`sqrt`/`hypot`), programmer `HEX`/`DEC`/`OCT`/`BIN` & bitwise operators, percentage expressions, physical/data-size unit conversions, and persistent calculation tape | [Launcher & Utilities](./docs/en/manual/utilities-and-files.md) |
| **Clipboard History & Super Panel** | `clipboard`, `ui` | Background clipboard daemon skipping concealed password entries, SHA-256 image blob deduplication, split-pane text/image/file preview, cross-tool piping (`-> JSON`, `-> Note`, `-> Palette`), and cursor-anchored `Alt+Shift+C` Super Panel | [Launcher & Utilities](./docs/en/manual/utilities-and-files.md) |
| **Crypto & Encoding Workbench (`83+` Ops)** | `codec`, `pkg/cryptolab` | Multi-stage recipe baker (AES-GCM/CBC/CTR, ChaCha20-Poly1305, RSA/ECDSA/Ed25519, Argon2/PBKDF2/Bcrypt, X.509/JWT, Gzip/Zlib/Zstd, Base64/58/Hex), dedicated JSON Studio (JSONPath + Go Struct generator), and Split/Unified Diff Viewer | [Crypto & KeePass](./docs/en/manual/crypto-and-keepass.md) |
| **KeePass `.kdbx` Vault & Live TOTP** | `keepass`, `pkg/keepass`, `pkg/totp` | Native KDBX `3.1`, `4.0`, and `4.1` read/write interop (Argon2id/Argon2d SIMD + `libargon2` lane parity, AES-KDF, ChaCha20/AES-256, XML v1/v2 & raw keyfiles), lossless header/KDF preservation on save, and live 1s RFC 6238 TOTP codes | [Crypto & KeePass](./docs/en/manual/crypto-and-keepass.md) |
| **Encrypted Markdown Notes & S3/OSS Sync** | `colornotes`, `store` | Multi-folder Markdown workspace supporting plain `.md` and per-note `PBKDF2-HMAC-SHA256 + AES-256-GCM` encrypted `.md.enc` notes, Edit/Split/Preview studio, plus background S3/Aliyun OSS/Tencent COS/Cloudflare R2/MinIO sync | [Notes & Sharing](./docs/en/manual/notes-and-sharing.md) |
| **HTTP File Share, Navigator & NetTopo** | `fileshare`, `navigator`, `nettopo` | Multi-NIC temporary HTTP file server (drag-and-drop upload, streaming `.zip`, `Range`/`PUT` CLI curl/wget, PIN HMAC cookie auth, symlink confinement), async filesystem navigator & web bangs, and auto-fit local NIC/route/ARP/socket topology | [Network Topology](./docs/en/manual/network-topology.md) |

---

## Declarative Built-in Provider Architecture (`CGO_ENABLED=0`)

Every built-in tool implements the unified `core.ToolProvider` + `core.ToolSession` contract and renders directly through `mygo/ui` and [`github.com/scriptk1d/nothing`](https://github.com/scriptk1d/nothing) (`v0.6.0`) atomic GPU primitives (`nothing/card`, `nothing/button`, `nothing/input`, `nothing/keymap`, `nothing/explorer`, `nothing/theme`, `nothing/palette`, `nothing/updater`):

```go
package mytool

import (
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:   "mytool",
		Name: "My Native GPU Tool",
		Icon: uikit.IconBolt,
		Features: []core.FeatureSpec{{
			Code:       "mytool.open",
			Title:      "Open My Tool",
			Mode:       core.ModeInlineView, // Detachable via Cmd/Ctrl+D into an Always-on-Top OS window
			SuperPanel: true,
			Triggers:   []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "mytool"}},
		}},
	}
}
```

### Supported Build & Packaging Targets

| Target Platform | Command / Artifact (`CGO_ENABLED=0`) | Formats |
| :--- | :--- | :--- |
| **Linux (`amd64`, `arm64`, `loong64`)** | `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath ./cmd/myl4uncher` | `.deb`, `.rpm`, `PKGBUILD`, `.flatpak` (`x86_64`), `.tar.gz` |
| **Windows (`amd64`, `arm64`)** | `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-H=windowsgui" ./cmd/myl4uncher` | NSIS Setup `.exe`, Portable `.zip` |
| **macOS (`arm64`, `amd64`, `universal`)** | `CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath ./cmd/myl4uncher` | Identifier-pinned `.dmg`, `.app.zip` |

---

## Quick Start

### 1. Download & Run

Download the latest installer or portable archive for **Windows**, **macOS**, or **Linux** from **[GitHub Releases](https://github.com/scriptk1d/myL4uncher/releases)** — launch directly with zero external runtime dependencies. In-app **Online Updates** (`Settings -> Index & About`) support Stable/Pre-release channels, SHA-256 verification, and automatic privilege elevation (`sudo` / `pkexec` / `osascript` / UAC).

### 2. Summon & Launch

Press **`Alt+Space`** anywhere to summon the Omni-Bar (press **`Alt+Space`** again to dismiss), type an app name in English or Mandarin Pinyin, evaluate math (`20% of 450`, `0xFF00 | 0xAA`), or trigger a workbench directly from the CLI:

```bash
myl4uncher --toggle
myl4uncher --feature crypto.workbench
```

### 3. Build from Source (Optional)

```bash
git clone https://github.com/scriptk1d/myL4uncher.git && cd myL4uncher
./build.sh   # Windows PowerShell: .\build.ps1   |   CMD: build.bat
```

For full CLI flags, Wayland compositor shortcuts, data paths, and test suites, see **[Technical Reference & Build Guide](./docs/en/reference.md)**.

---

## Documentation

Browse the bilingual documentation directly in this repository:

- **[AI & Developer Playbook (`AGENTS.md`)](./AGENTS.md)** — Repository invariants, `nothing` v0.6.0 component rules, and adding new `core.ToolProvider` modules
- **[Product Overview](./docs/en/overview.md)** — Multi-surface workflow (Omni-Bar, Inline Workspace, Detached Windows, Super Panel, Settings)
- **[Getting Started](./docs/en/getting-started.md)** — Installation across Linux/macOS/Windows, Wayland shortcut binding, and first workflows
- **[Feature Manual](./docs/en/README.md#manual-modular-feature-reference)** — 5 modular chapters covering every built-in workbench and setting
- **[Security & Permissions](./docs/en/security-and-permissions.md)** — KDBX 3.1/4.x Argon2, `.md.enc` AES-256-GCM, HTTP File Share confinement, and least-privilege updater elevation
- **[Troubleshooting](./docs/en/troubleshooting.md)** & **[FAQ](./docs/en/faq.md)** — Wayland positioning/hotkeys, KDBX keyfiles, and common questions
- **[Technical Reference & Architecture](./docs/en/reference.md)** — Deep architecture ([`docs/architecture.md`](./docs/architecture.md)), CLI IPC flags, keyboard shortcuts, and CI gates
- **[Release History](./docs/features/RELEASE_HIGHLIGHTS.md)** · **[Contributing](./CONTRIBUTING.md)** · **[Security Policy](./SECURITY.md)**

---

## License & Copyright

Copyright (c) 2026 **scriptk1d** ([GitHub](https://github.com/scriptk1d)).

Released under the **[MIT License](./LICENSE)**.
