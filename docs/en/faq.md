# Frequently Asked Questions (FAQ)

> **Language**: English | [简体中文](../zh-CN/faq.md) · [Docs Home](./README.md)

### Does `myL4uncher` use Electron, Chromium, Tauri, or a system WebView?

No. `myL4uncher` is compiled in 100% pure Go with `CGO_ENABLED=0` on `mygo/ui` and `github.com/scriptk1d/nothing`, rendering directly via native GPU APIs with zero WebView runtime.

### Where does `myL4uncher` store configuration, notes, and clipboard history?

All local data lives in your OS user-data directory (click **Open Data Folder** under **Settings -> Index & About**):
- **Linux**: `~/.config/myL4uncher/` (or `$XDG_CONFIG_HOME/myL4uncher/`)
- **macOS**: `~/Library/Application Support/myL4uncher/`
- **Windows**: `%APPDATA%\myL4uncher\`

You can relocate the Markdown Notes folder to any custom path under **Settings -> Notes & OSS Sync**.

### Will saving an existing KeePass `.kdbx` database downgrade its Argon2 parameters?

No. `pkg/keepass` inspects the opened header (`SaveOptionsFromHeader`) and preserves the vault's format version (`3.1`, `4.0`, or `4.1`), outer cipher (`AES-256` or `ChaCha20`), KDF (`Argon2id`, `Argon2d`, or `AES-KDF`), iteration/memory/parallelism parameters, and custom data dictionary on save.

### How do Flatpak updates work?

Inside a Flatpak sandbox (`io.github.scriptk1d.myl4uncher`), self-replacement of the immutable `/app` runtime is disabled by design; run `flatpak update io.github.scriptk1d.myl4uncher` on the host.
