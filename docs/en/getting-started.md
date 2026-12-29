# Getting Started

> **Language**: English | [简体中文](../zh-CN/getting-started.md) · [Docs Home](./README.md)

## 1. Installation

Download the package matching your OS and architecture from **[GitHub Releases](https://github.com/scriptk1d/myL4uncher/releases)**:

- **Linux**:
  - **Debian / Ubuntu**: `sudo apt install ./myL4uncher_*_linux_amd64.deb` (or `arm64`)
  - **Fedora / RHEL / openSUSE**: `sudo dnf install ./myL4uncher-*.x86_64.rpm` (or `zypper install`)
  - **Arch Linux**: Build with the attached `PKGBUILD` (`makepkg -si`)
  - **Flatpak (`x86_64`)**: `flatpak install --user ./myL4uncher-linux-x86_64.flatpak`
  - **Portable**: Extract `myl4uncher-linux-<arch>.tar.gz` and run `./myl4uncher`
- **Windows (`amd64` / `arm64`)**:
  - Run the NSIS Setup installer (`myL4uncher-*-windows-amd64-setup.exe`) or unzip the portable `.zip` archive.
- **macOS (`arm64` / `amd64` / `universal`)**:
  - Open `myL4uncher-*-darwin-universal.dmg` and drag `myL4uncher.app` into `/Applications`.

## 2. First Summon & Positioning

1. Launch `myL4uncher`. By default it displays the collapsed single-line Omni-Bar and registers a system tray icon (enable **Silent Tray Startup** in Settings if you prefer starting hidden).
2. Press **`Alt+Space`** to summon the Omni-Bar, and press **`Alt+Space`** again to close it.
3. Drag the left **lightning bolt icon** anywhere on screen to reposition the bar—your custom `(X, Y)` coordinates are saved automatically, or open **Settings -> General & Appearance** to switch between **Top Center**, **Screen Center**, **Near Cursor**, and **Custom Coordinates**.

## 3. Five Everyday Workflows to Try

- **Launch Apps by Name or Pinyin**: Type `term`, `code`, or Mandarin Pinyin initials to launch installed applications.
- **Instant Calculator**: Type `(1920*1080)/1e6`, `0xFF00 | 0xAA`, or `4096 mib to gib` and press `Enter` to copy.
- **Context Super Panel**: Copy any JSON string, JWT token, or Hex color, then press **`Alt+Shift+C`** to open matched actions at your cursor.
- **Detach Any Inline Tool**: Open `note` (Markdown Notes) or `cb` (Clipboard History) and press **`Cmd/Ctrl+D`** to float it as an independent Always-on-Top window.
- **Open Developer Workbenches**: Type `crypto`, `kdbx`, `share`, or `topo` to launch the Crypto Workbench, KeePass Vault, HTTP File Share, or Local Network Topology studio.
