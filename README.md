<div align="center">

<img src="./assets/icon.png" alt="myL4uncher logo" width="96" height="96" />

# myL4uncher

**All-in-One Desktop Launcher & Everyday Productivity Suite — Instant App & Pinyin Search, Smart Calculator, Clipboard Manager, Cursor Super Panel, KeePass Password Vault, Locked Markdown Notes, LAN File Sharing & Network Viewer**

[![CI](https://github.com/scriptk1d/myL4uncher/actions/workflows/ci.yml/badge.svg)](https://github.com/scriptk1d/myL4uncher/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/scriptk1d/myL4uncher?include_prereleases&sort=semver&label=Release&color=10b981)](https://github.com/scriptk1d/myL4uncher/releases)
[![License](https://img.shields.io/badge/License-MIT-blue)](./LICENSE)

**English** | [简体中文](./README.zh-CN.md)

[User Manual (EN)](./docs/en/README.md) · [中文用户手册](./docs/zh-CN/README.md) · [Shortcuts & CLI](./docs/en/reference.md) · [FAQ](./docs/en/faq.md) · [Releases](https://github.com/scriptk1d/myL4uncher/releases)

</div>

---

`myL4uncher` brings your most common desktop tasks under a single **`Alt+Space`** shortcut across **Windows**, **macOS**, and **Linux**:
1. **A lightning-fast desktop command bar & context Super Panel**: Launch local apps by English name or Chinese Pinyin initials, evaluate math and unit conversions as you type, jump into folders, search the web with short prefixes, or press **`Alt+Shift+C`** to pop up smart actions right next to your mouse cursor for whatever you just copied.
2. **A ready-to-use local productivity & utility suite**: Manage recent clipboard text, screenshots, and files; open and edit standard **KeePass `.kdbx` password vaults** with live 2FA codes; write **Markdown notes** with per-note password locking and cloud sync; format JSON, compare files, and run 80+ encoding/encryption steps; share local folders over your LAN with a browser upload page and PIN passcode; and inspect your computer's network adapters, routes, and active connections—all offline and ready out of the box.

## What You Can Do

| Scenario | Included Tools | Highlights | Guide |
| :--- | :--- | :--- | :--- |
| **Launch Apps & Search the Web** | App Launcher, Web Shortcuts | Instant app search by English, Chinese, or Pinyin initials; custom trigger keywords; draggable search bar that remembers where you placed it; short prefixes (`g `, `gh `, `wiki `) to search any website | [Launcher & Settings](./docs/en/manual/launcher-and-settings.md) |
| **Act on Copied Content & Clipboard History** | Super Panel, Clipboard Manager | Press `Alt+Shift+C` after copying JSON, links, timestamps, colors, files, or screenshots to run matched tools at your cursor; browse and search clipboard history (automatically skipping copied passwords) and send items to other tools in one click | [Utilities & File Browser](./docs/en/manual/utilities-and-files.md) |
| **Calculate, Convert & Browse Files** | Smart Calculator, File Browser | Instant math, percentages, hex/binary/octal readouts, and data/length/weight/temperature conversions; fast folder navigation with `Tab`, filename filtering, macOS Quick Look, and two-file comparison | [Utilities & File Browser](./docs/en/manual/utilities-and-files.md) |
| **Passwords & Two-Factor Codes** | KeePass Vault (`.kdbx`) | Open or create standard KeePass `.kdbx` vaults using a master password and/or keyfile; organize account groups; generate strong passwords; copy live 6–8 digit 2FA codes with a 1-second countdown | [Encoding & Password Vault](./docs/en/manual/crypto-and-keepass.md) |
| **Format, Compare & Encode Data** | JSON Studio, Diff Viewer, Encoding Workbench | Beautify, minify, and query JSON fields; compare text or two local files side-by-side; verify file checksums (MD5/SHA-256/SHA-512); decode JWTs & timestamps; chain 80+ encoding, compression, and encryption steps | [Encoding & Password Vault](./docs/en/manual/crypto-and-keepass.md) |
| **Take Notes, Lock Secrets & Pick Colors** | Markdown Notes, Color Picker, Image Palette | Organize notes in nested folders as plain `.md` files, lock private notes individually with a password, float notes as Always-on-Top sticky windows (`Cmd/Ctrl+D`), sync across devices via cloud storage, pick colors with contrast checks, and extract dominant colors from screenshots | [Notes & Color Tools](./docs/en/manual/notes-and-sharing.md) |
| **Share Folders on LAN & Inspect Network** | LAN HTTP File Share, Local Network Viewer | Turn any local folder into a temporary LAN web page supporting multi-file drag-and-drop uploads, `.zip` folder downloads, `curl`/`wget` commands, and PIN protection; view local network adapters, upload/download speeds, gateways, listening ports, and active app connections | [File Sharing & Network](./docs/en/manual/network-topology.md) |

---

## Everyday Workflow Highlights

| Interaction | Shortcut / Trigger | How It Helps |
| :--- | :--- | :--- |
| **Summon & Dismiss Search Bar** | `Alt + Space` | Opens the clean single-line search bar from anywhere; press `Alt + Space` again to close it immediately |
| **Cursor-Anchored Super Panel** | `Alt + Shift + C` | Inspects what you just copied and pops up the most relevant actions right at your mouse pointer |
| **Float & Pin Any Tool Window** | `Cmd/Ctrl + D` | Pops the current tool out into its own resizable window with an **Always-on-Top** pin button, freeing the search bar |
| **Unfold Pinned & Frequent Tools** | `Down Arrow` *(when empty)* | Expands your favorite and most-used built-in tools without typing a character |
| **Quick Actions & Color Themes** | `Cmd/Ctrl + K` | Runs tool actions or switches between Light, Dark, System, and dozens of built-in color schemes live |
| **Instant Calculations & Timestamps** | Type expression or `now` | Evaluates `20% of 450`, `4096 mib to gib`, `0xFF00 \| 0xAA`, or `now` right in the bar—press `Enter` to copy |
| **Preferences & One-Click Updates** | `Cmd/Ctrl + ,` | Customize language, zoom (`80%`–`150%`), hotkeys, trigger aliases, cloud note sync, and install new releases in-app |

---

## Quick Start

### 1. Download & Install

Download the installer or portable package for your system from **[GitHub Releases](https://github.com/scriptk1d/myL4uncher/releases)** — ready to run immediately with no extra setup:

- **Windows (`x64` / `ARM64`)**: Run the Setup installer (`.exe`) or extract the portable `.zip`.
- **macOS (Apple Silicon & Intel Universal)**: Open the `.dmg`, drag **myL4uncher** to **Applications**, and allow **Accessibility** access when prompted so global shortcuts work everywhere.
- **Linux (`x64` / `ARM64` / `LoongArch64`)**: Install the `.deb`, `.rpm`, `PKGBUILD`, or `.flatpak` package, or extract the portable `.tar.gz`.

### 2. Try Your First Action

Press **`Alt+Space`** to open the search bar (drag the left lightning icon anytime to move it to your favorite spot on screen):
- Type an app name (or Chinese Pinyin initials) and press **`Enter`** to launch it.
- Type `128 * 24` or `100 c to f` and press **`Enter`** to copy the result.
- Type `note`, `cb`, `kdbx`, `crypto`, `share`, or `topo` to open a built-in workspace.

*(On Linux Wayland desktops that manage global shortcuts centrally, bind your preferred key in system keyboard settings to `myl4uncher --toggle` — see [Getting Started](./docs/en/getting-started.md).)*

### 3. Keep Up to Date

Open **Settings (`Cmd/Ctrl+,`) -> Index & About -> Online Updates** anytime to check for new **Stable** or **Pre-release** versions and upgrade in place.

---

## Documentation

Read the full bilingual user manual directly in this repository:

- **[Product Overview](./docs/en/overview.md)** — How the search bar, floating windows, cursor Super Panel, and Settings work together
- **[Getting Started](./docs/en/getting-started.md)** — Step-by-step installation on Windows, macOS, and Linux, positioning tips, and five first workflows
- **[Feature Manual](./docs/en/README.md#feature-manual)** — 5 chapters covering every built-in tool in detail:
  1. [Search Bar, Super Panel & Settings](./docs/en/manual/launcher-and-settings.md)
  2. [Calculator, Clipboard History, File Browser & Web Shortcuts](./docs/en/manual/utilities-and-files.md)
  3. [Encoding, JSON/Diff Studio & KeePass Password Vault](./docs/en/manual/crypto-and-keepass.md)
  4. [Color & Image Tools, Markdown Notes & Cloud Sync](./docs/en/manual/notes-and-sharing.md)
  5. [LAN File Sharing & Local Network Viewer](./docs/en/manual/network-topology.md)
- **[Privacy & Permissions](./docs/en/security-and-permissions.md)** — Offline-by-default privacy, password protection, folder sharing limits, and system permission prompts
- **[Troubleshooting](./docs/en/troubleshooting.md)** & **[FAQ](./docs/en/faq.md)** — Quick fixes for Linux Wayland shortcuts, vault unlock tips, and storage locations
- **[Shortcuts & Command-Line Reference](./docs/en/reference.md)** — Full keyboard shortcut cheat sheet and `--toggle` / `--super` / `--feature` flags
- **[Release Highlights](./docs/features/RELEASE_HIGHLIGHTS.md)** · **[Security Policy](./SECURITY.md)**

---

## License & Copyright

Copyright © 2026 **scriptk1d** ([GitHub](https://github.com/scriptk1d)).

Released under the **[MIT License](./LICENSE)**.
