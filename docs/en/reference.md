# Keyboard Shortcuts & Command-Line Reference

> **Language**: English | [简体中文](../zh-CN/reference.md) · [Manual Home](./README.md)

## Default Keyboard Shortcuts

| Shortcut | Where It Works | Action |
| :--- | :--- | :--- |
| `Alt + Space` | Everywhere | Show the main search bar; press again while open to hide |
| `Alt + Shift + C` | Everywhere | Show or hide the cursor-anchored Super Panel |
| `Down Arrow` | Main Search Bar *(empty)* | Unfold pinned and most-used built-in tools |
| `Enter` | Search Bar / Super Panel | Run the highlighted item |
| `Cmd/Ctrl + 1..9` *(or `1..9` in Super Panel)* | Search Bar / Super Panel | Run item `1` through `9` directly |
| `Cmd/Ctrl + D` | Main Search Bar | Pop the active inline tool into a standalone window |
| `Cmd/Ctrl + K` | Search Bar / Tool Window | Open quick actions & live color theme switcher |
| `Cmd/Ctrl + Shift + V` | Main Search Bar | Attach current clipboard content to the search bar |
| `Cmd/Ctrl + ,` | Main Search Bar | Open Settings |
| `Alt + Up` | File Browser | Go to parent folder |
| `Escape` | Search Bar / Tool Window | Step back: close menu -> clear filter -> exit inline tool -> clear search -> hide bar |

All global hotkeys (plus 12 direct single-tool shortcuts) can be customized under **Settings -> Global Shortcuts**.

## Command-Line Launch Flags

Running `myl4uncher` with any flag below controls the already-running background instance immediately—useful for custom system shortcuts, stream decks, or shell scripts:

| Command | What It Does |
| :--- | :--- |
| `myl4uncher` | Start `myL4uncher` |
| `myl4uncher --silent` | Start hidden in the system tray without showing the search bar |
| `myl4uncher --toggle` | Toggle the main search bar open or closed |
| `myl4uncher --show` | Show and focus the main search bar |
| `myl4uncher --hide` | Hide the main search bar |
| `myl4uncher --super` | Open or close the cursor Super Panel |
| `myl4uncher --settings` | Open the Settings window |
| `myl4uncher --feature <code>` | Open a specific tool directly (see codes below) |

### Feature Codes for `--feature <code>`

| Feature Code | Tool Opened |
| :--- | :--- |
| `clipboard.history` | Clipboard History Manager |
| `notes.scratchpad` | Markdown Notes |
| `calc.pad` | Calculator & Unit Converter |
| `navigator.files` | Local File Browser |
| `color.convert` | Color Picker & Converter |
| `color.image_info` | Image Info & Palette Extractor |
| `crypto.workbench` | Encoding & Encryption Workbench |
| `crypto.json` | JSON Formatter & Query |
| `crypto.diff` | Text & File Diff Viewer |
| `keepass.vault` | KeePass Password Vault (`.kdbx`) |
| `fileshare.http` | LAN HTTP File Share |
| `nettopo.local` | Local Network Viewer |
