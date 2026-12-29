# Troubleshooting

> **Language**: English | [简体中文](../zh-CN/troubleshooting.md) · [Manual Home](./README.md)

## `Alt+Space` Does Not Open the Search Bar on Linux (Wayland)

Some Wayland desktops block apps from listening to global shortcuts directly or reserve `Alt+Space` for the window menu:

1. Open your desktop's **System Settings -> Keyboard -> Custom Shortcuts** (KDE Plasma, GNOME, Hyprland, Sway, etc.).
2. Bind your preferred shortcut key to run:
   ```bash
   myl4uncher --toggle
   ```
   (If you use the portable archive, use the full path `/path/to/myl4uncher --toggle`.)
3. Pressing that shortcut will immediately open and close the running `myL4uncher` search bar. You can also bind `myl4uncher --super` for the cursor Super Panel.

## Moving the Search Bar on Linux Wayland

Open **Settings -> General & Appearance**, click **Show & Preview**, and drag the lightning bolt icon on the search bar—or choose **Custom Coordinates**, type exact `X` and `Y` screen values, and click **Apply X/Y**.

## Online Update Asks for a `sudo` Password on Linux

Upgrading a `.deb` or `.rpm` package—or updating an installation inside `/opt/` or `/usr/local/bin/`—requires administrator rights. If your Linux desktop does not pop up a graphical password prompt, enter your login password in the `sudo password` box inside **Settings -> Index & About -> Online Updates** and click **Install with sudo**. The downloaded update package is already verified and cached, so it will not download twice.

## Cannot Unlock a KeePass `.kdbx` Vault

- Double-check whether the vault was created with **both** a master password and a keyfile—if so, select the keyfile in addition to entering your password.
- Verify there are no trailing spaces if you pasted the password.
