# Omni-Bar Launcher, Super Panel & Visual Settings

> **Language**: English | [简体中文](../../zh-CN/manual/launcher-and-settings.md) · [Docs Home](../README.md)

## Omni-Bar Workflow

- **Collapsed Summon**: Opens as a distraction-free single-line search bar (`720 x 56`). Press `Down` on an empty bar to unfold pinned and high-frecency tools.
- **Attached Context Payloads**: Press `Cmd/Ctrl+Shift+V` (or enable **Auto-Attach Recent Clipboard Context** within `3–30s` in Settings) to attach clipboard text, files, or images as a payload token in the Omni-Bar.
- **Action Palette & Live Theme Switcher**: Press `Cmd/Ctrl+K` inside the main panel or any detached tool window to search tool-specific actions or switch `nothing/theme` OKLab schemes live.
- **In-Window Custom Context Menus**: Right-click the bolt handle, any text input, or any candidate row to open a solid opaque `0px` `PopoverMenu`.

## Cursor-Anchored Super Panel (`Alt+Shift+C`)

Summons a compact `340 x 400` floating action list at the current pointer location:
- Automatically scores semantic triggers (`TriggerImage`, `TriggerFiles`, `TriggerRegex` for JSON/JWT/Base64/UUID/Timestamp/Color/URL/Math) above pinned defaults.
- Press `1`–`9` or `Enter` to execute immediately; right-click any candidate in the main launcher to pin or unpin it from the Super Panel.

## Visual Settings Center (`Cmd/Ctrl+,`)

Organized into six sections on the left navigation rail:
1. **General & Appearance**: Interface language (`en-US` / `zh-CN`), theme mode (`System` / `Light` / `Dark` / `Preset Scheme`), 400+ `nothing` OKLab schemes, UI Zoom (`80%`–`150%`), live summon position preview & `X/Y` inputs, Silent Startup, Hide on Blur, Open at Login, and clipboard retention limits.
2. **Global Shortcuts**: Click-to-record `ui.ShortcutRecorder` bindings for Main Summon, Super Panel, and 12 direct tool hotkeys with live duplicate-chord conflict detection (`nothing/keymap.DetectConflicts`).
3. **Built-in Tools**: Searchable list to toggle Super Panel pinning, enable/disable individual features, and bind comma-separated custom trigger aliases.
4. **Web Search Bangs**: Add, edit, or reset `<prefix> <query>` search shortcuts (`g`, `gh`, `ddg`, `wiki`, `pkg`, etc.).
5. **Notes & OSS Sync**: Choose the local Markdown notes directory and configure S3-compatible cloud synchronization.
6. **Index & About**: Configure extra application scan directories and glob exclusion patterns, rebuild the app index, clear clipboard/frecency data, and run **Online Updates (GitHub Releases)**.
