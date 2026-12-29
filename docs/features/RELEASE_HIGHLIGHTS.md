# Release Highlights

Detailed changelog and architectural highlights across `myL4uncher` releases.

---

## v0.2.0 -- Solid Opaque `nothing` OKLab Workbench, Standard KDBX 3.1/4.x Interop, Global Custom Menus & Live Positioning

- **Solid Opaque `nothing` OKLab Architecture**: Pure-Go (`CGO_ENABLED=0`) native GPU UI on `mygo/ui` and `github.com/scriptk1d/nothing` with 100% solid opaque semantic theme surfaces, strict `0px` square corners, and global custom in-window right-click `PopoverMenus`.
- **Standard KDBX 3.1 / 4.0 / 4.1 Vault Interoperability**: High-iteration Argon2id/Argon2d SIMD fast path + `libargon2` non-divisible lane parity, UTF-8 BOM/namespaced XML keyfiles, async non-blocking unlock/save, live TOTP codes, and lossless KDF/version header preservation.
- **Cross-Platform Summon & Live Position Adjustment**: Reliable global hotkey summon with Wayland `GlobalShortcuts` fallback probing, `--toggle` single-instance CLI IPC, non-focus-stealing live Settings position preview (`ShowInactive`), editable custom `X/Y` coordinates, and Wayland compositor positioning & drag-coordinate readback across KWin, Hyprland, and Sway.
- **Built-in Developer Workbenches**: 83-op Crypto & Encoding Workbench (JSON, Diff, Multi-Hash, JWT, Base64/URL, Time/UUID/Regex), Folder-Tree AES-256-GCM Markdown Notes with S3/OSS sync, Multi-NIC HTTP File Share, and Auto-Fit Local Network Topology Analyzer.
