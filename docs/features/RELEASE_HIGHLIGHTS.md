# Release Highlights

Detailed changelog and architectural highlights across `myL4uncher` releases.

---

## v0.3.0 -- In-App Online Updates (GitHub Releases)

- **Pure-Go Online Updater (`pkg/updater`)**: Non-blocking GitHub Releases checker supporting bidirectional **Stable / Pre-release** channel switching, SemVer 2.0.0 comparison, runtime install-method detection (Flatpak / DEB / RPM / macOS `.app` / Windows NSIS / Portable), and automatic OS+architecture asset matching.
- **SHA-256 Verified Downloads & Cross-Platform Installer**: Streaming download progress reporting, constant-time `SHA256SUMS.txt` verification, 512 MiB extraction safety cap, Linux `pkexec` `.deb`/`.rpm` installation, atomic portable `.tar.gz`/`.zip`/binary replacement with detached relaunch, Windows NSIS installer handoff, macOS `.dmg` launch, and Flatpak update guidance.
- **Settings UI Integration**: Added an **Online Updates (GitHub Releases)** card to **Data & About** with version badge, persistent channel selector (`update_channel`), **Check for Updates**, **Download & Install**, live progress/checksum status, and **Open Releases**.

## v0.2.1 -- Code Review Fixes, Scroll Preservation, ARP Neighbors & Dependency Updates

- **Concurrency & Data Integrity**: Eliminated data races across `clipboard_store`, `notes_store`, `app`, `clipboard`, `keepass`, and `nettopo`; restored `dirty` flag on failed `ConfigStore.Flush`; prevented stale async writes after note rename/delete/encrypt.
- **Security Hardening**: Propagated CSPRNG errors in `cryptolab` generators and removed modulo bias in password generation; hardened `httpfileshare` with `MaxBytesReader`, symlink-safe `mkdir`, bounded `pinFails` pruning, and `IdleTimeout`; enforced 32-byte XML v2 KeePass keyfiles, RFC-compliant `otpauth://` URI encoding, constant-time KDBX 3.1 check, and safe atomic `SaveFile`; shell-quoted generated `curl` commands; validated `http`/`https` schemes for web bangs and OSS endpoints.
- **UI Responsiveness & Scroll Preservation**: Preserved `ScrollView` position across auto-refresh ticks in Network Topology tables (including the routing table) and HTTP File Share directory previews; added ARP Neighbors table under Section 4; moved `cryptolab.Bake` and OSS validation off the UI thread.
- **Platform, Scripts & Dependencies**: Fixed `GlobalShortcut` lock ordering/rollback, KWin `keepAbove` override, freedesktop `.desktop` `Exec` escaping, and `codesign` loop error propagation; bumped `softprops/action-gh-release` to `3.1.1`, `github.com/ebitengine/purego` to `0.11.3`, and `github.com/godbus/dbus/v5` to `5.2.4`.

## v0.2.0 -- Solid Opaque `nothing` OKLab Workbench, Standard KDBX 3.1/4.x Interop, Global Custom Menus & Live Positioning

- **Solid Opaque `nothing` OKLab Architecture**: Pure-Go (`CGO_ENABLED=0`) native GPU UI on `mygo/ui` and `github.com/scriptk1d/nothing` with 100% solid opaque semantic theme surfaces, strict `0px` square corners, and global custom in-window right-click `PopoverMenus`.
- **Standard KDBX 3.1 / 4.0 / 4.1 Vault Interoperability**: High-iteration Argon2id/Argon2d SIMD fast path + `libargon2` non-divisible lane parity, UTF-8 BOM/namespaced XML keyfiles, async non-blocking unlock/save, live TOTP codes, and lossless KDF/version header preservation.
- **Cross-Platform Summon & Live Position Adjustment**: Reliable global hotkey summon with Wayland `GlobalShortcuts` fallback probing, `--toggle` single-instance CLI IPC, non-focus-stealing live Settings position preview (`ShowInactive`), editable custom `X/Y` coordinates, and Wayland compositor positioning & drag-coordinate readback across KWin, Hyprland, and Sway.
- **Built-in Developer Workbenches**: 83-op Crypto & Encoding Workbench (JSON, Diff, Multi-Hash, JWT, Base64/URL, Time/UUID/Regex), Folder-Tree AES-256-GCM Markdown Notes with S3/OSS sync, Multi-NIC HTTP File Share, and Auto-Fit Local Network Topology Analyzer.
