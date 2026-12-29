# Troubleshooting

> **Language**: English | [简体中文](../zh-CN/troubleshooting.md) · [Docs Home](./README.md)

## Global Hotkey (`Alt+Space`) Does Not Summon on Linux Wayland

- **Cause**: Wayland compositors isolate global key grabs behind `xdg-desktop-portal` (`GlobalShortcuts`) or compositor-level keybinding settings.
- **Fix**:
  1. `myL4uncher` automatically writes `~/.local/share/applications/myL4uncher.desktop` (`Exec="<exe>" --toggle`) and requests the XDG `GlobalShortcuts` portal.
  2. If your compositor does not implement `GlobalShortcuts` (or conflicts with an existing `Alt+Space` window menu shortcut), bind a custom desktop shortcut in KDE System Settings / GNOME Settings / Hyprland / Sway directly to:
     ```bash
     /path/to/myl4uncher --toggle
     ```
     Because `myL4uncher` uses a single-instance IPC lock, invoking `--toggle` signals the running background instance in milliseconds.

## Positioning the Main Search Bar on Wayland

- `myL4uncher` includes native compositor helpers (`internal/platformfx`) for **KDE Plasma (KWin 5/6)**, **Hyprland**, and **Sway**.
- Open **Settings -> General & Appearance**, click **Show & Preview**, and either drag the lightning bolt handle or enter exact `X` / `Y` pixel coordinates and click **Apply X/Y**.

## Online Update Prompts for `sudo` Password on Linux

- Installing `.deb` / `.rpm` packages or replacing a binary under `/opt/` or `/usr/local/bin/` requires root privileges.
- If `pkexec` is unavailable or dismissed, enter your user `sudo` password in the inline masked prompt inside **Settings -> Index & About -> Online Updates** and click **Install with sudo**—the verified downloaded package is cached locally so it will not re-download.

## KeePass `.kdbx` Unlock Fails with Keyfile

- Ensure you selected the exact keyfile used when the database was created (supports KDBX XML v1, XML v2 with 32-byte SHA-256 hash verification, 64-char hex keyfiles, and raw binary keyfiles) and verify whether the vault requires **both** a master password and a keyfile.
