# Product Overview

> **Language**: English | [简体中文](../zh-CN/overview.md) · [Docs Home](./README.md)

`myL4uncher` unifies an ultra-fast global desktop launcher with an offline, zero-dependency developer and operations toolkit in one `CGO_ENABLED=0` native GPU binary.

## Four Coordinated GPU Surfaces

1. **Main Floating Omni-Bar (`Alt+Space`)**:
   - Starts as a minimalist `720 x 56` single-line input bar with a leading lightning-bolt drag handle.
   - Pressing `Alt+Space` while open immediately dismisses the bar.
   - Expands dynamically to display ranked application, calculation, file, and tool candidates—or mounts an inline interactive tool workspace with a dedicated `SubInput`.
2. **Detached Resizable Tool Windows (`Cmd/Ctrl+D`)**:
   - Any inline tool can be popped out into a standalone resizable OS window with an Always-on-Top pin toggle (`Cmd/Ctrl+D`), freeing the main launcher immediately.
   - Heavy workbenches (`crypto.workbench`, `keepass.vault`, `fileshare.http`, `nettopo.local`) open directly as full standalone windows.
3. **Cursor-Anchored Super Panel (`Alt+Shift+C`)**:
   - Inspects your current clipboard payload (JSON, JWT, Base64, Unix Timestamp, UUID, Color, Math, URL, File List, or Image) and opens a compact action menu right next to your mouse pointer.
4. **Settings & Online Update Center (`Cmd/Ctrl+,`)**:
   - Manages bilingual UI (`en-US` / `zh-CN`), 400+ `nothing/theme` OKLab color schemes, UI zoom (`80%`–`150%`), live non-focus-stealing summon position preview, global shortcut recording with conflict detection (`nothing/keymap`), custom keyword aliases, Web Search Bangs, S3/OSS note sync, and SHA-256 verified GitHub Release updates.

## Visual & Engineering Design Principles

- **100% Solid Opaque OKLab Surfaces**: Every panel, card, badge, and custom `PopoverMenu` uses opaque `Alpha(1.0)` theme tokens derived by `nothing/theme` for crisp readability on every display and compositor.
- **Strict `0px` Sharp Industrial Geometry**: `Theme.Radius = -2` enforces `0px` 90-degree corners across all containers, inputs, switches, sliders, and popovers.
- **Embedded Mandarin Pinyin & Frecency**: A ~44 KB compiled Unihan reading table matches full Pinyin, Pinyin initials, polyphones, and fuzzy subsequences with sub-millisecond latency.
