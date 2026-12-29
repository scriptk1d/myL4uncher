# Security & Permissions

> **Language**: English | [简体中文](../zh-CN/security-and-permissions.md) · [Docs Home](./README.md)

## Cryptographic & Storage Protections

- **KeePass Vaults (`pkg/keepass`)**: Full KDBX `3.1`, `4.0`, and `4.1` cryptographic verification (HMAC-SHA256 header MAC + block-stream HMAC on KDBX 4.x; constant-time stream-start verification on KDBX 3.1), supporting Argon2id, Argon2d, AES-KDF, ChaCha20, and AES-256-CBC. Saves write atomically via temporary file + rename so an interrupted write never corrupts an existing `.kdbx` vault.
- **Encrypted Markdown Notes (`.md.enc`)**: Uses `crypto/rand` salt and nonce with `PBKDF2-HMAC-SHA256` and `AES-256-GCM` authenticated encryption. Decrypted plaintext resides in memory only while the note is unlocked.
- **CSPRNG Strictness (`pkg/cryptolab`)**: Password, UUID, key, and IV generators read exclusively from `crypto/rand` without modulo bias and propagate entropy errors explicitly.
- **Clipboard Concealment**: Clipboard entries tagged as secret/concealed by password managers are skipped before touching memory history or disk.

## HTTP File Share Confinement

- **Symlink & Traversal Defense**: Every HTTP request path is validated through `sysfallback.ConfineLocalPathWithSymlinkCheck`, rejecting `..` escapes, null bytes, Windows reserved device names (`CON`, `NUL`, `COM1`, etc.), and symlinks pointing outside the shared root directory.
- **PIN & Rate Limiting**: PIN verification uses HMAC-SHA256 tokens and constant-time comparisons with per-IP failure throttling and `http.MaxBytesReader` request body limits.

## Least-Privilege Online Update Elevation (`pkg/updater`)

`myL4uncher` runs unprivileged during normal operation. Elevation is requested **only** when applying an update to a system package (`.deb` / `.rpm`) or a non-writable installation directory (such as `/opt/` or `/Applications/`):
1. **Linux**: Checks `euid == 0` -> inline masked `sudo -S` (or `doas`) password prompt -> passwordless `sudo -n` / `doas -n` -> desktop Polkit `pkexec` dialog. Entered `sudo` passwords are piped directly over `stdin` (never passed on argv) and cleared immediately after execution.
2. **macOS**: Uses `ditto` atomic `.app` bundle replacement when `/Applications` is writable, escalating via native `osascript` administrator prompt only when required. Identifier-pinned bundle signing (`scripts/sign_macos_bundle.sh`) preserves Accessibility permissions across updates.
3. **Windows**: Uses a detached PowerShell orchestrator that pre-renames `myl4uncher.exe` to `myl4uncher.exe.old`, runs NSIS `/S /D=<TargetDir>`, escalates via UAC (`-Verb RunAs`) only when `ProgramFiles` requires administrator rights, and rolls back `.exe.old` if canceled.
