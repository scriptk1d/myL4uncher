# Smart Calculator, Clipboard History, File Navigator & Web Bangs

> **Language**: English | [简体中文](../../zh-CN/manual/utilities-and-files.md) · [Docs Home](../README.md)

## Smart Calculator (`calc.pad`)

 evaluates expressions directly in the Omni-Bar or inside the interactive calculator tape (`keyword: calc`):
- **Math & Functions**: `+`, `-`, `*`, `/`, `%`, `^`, parentheses, `sqrt`, `abs`, `sin`, `cos`, `tan`, `log`, `ln`, `exp`, `round`, `floor`, `ceil`, `hypot`, `deg`, `rad`, `pi`, `e`.
- **Percentages**: `20% of 450`, `200 + 15%`, `500 - 12%`.
- **Programmer Base & Bitwise**: `0xFF`, `0b1010`, `0o755`, `and`, `or`, `xor`, `<<`, `>>`, displaying simultaneous `DEC`, `HEX`, `OCT`, and `BIN` readouts.
- **Unit Conversions**: Data sizes (`b`, `kb`, `mb`, `gb`, `tb`, `kib`, `mib`, `gib`, `tib`), length (`mm`, `cm`, `m`, `km`, `in`, `ft`, `yd`, `mi`), mass (`mg`, `g`, `kg`, `oz`, `lb`), temperature (`c`, `f`, `k`), and time (`ms`, `s`, `min`, `h`, `d`).

## Clipboard History Manager (`clipboard.history`)

Trigger via keyword `cb` / `clip` or assign a global hotkey:
- **Privacy-First Capture**: Automatically ignores clipboard writes marked concealed by password managers (`org.nspasteboard.ConcealedType`, `ExcludeClipboardContentFromMonitorProcessing`, `x-kde-passwordManagerHint`).
- **Segmented Filtering & Split Preview**: Filter by `All`, `Text`, `Images`, `Files`, or `Pinned`, search text via `SubInput`, inspect syntax-highlighted text or decoded PNG previews (content-addressed by SHA-256), and pipe items directly to **JSON Studio** (`crypto.json`), **Markdown Notes** (`notes.scratchpad`), or **Image Palette** (`color.image_info`).

## Quick File Navigator & Web Search Bangs (`navigator`)

- **Async Directory Browser (`navigator.files`)**: Type any path starting with `~/`, `/`, or `C:\` in the Omni-Bar (press `Tab` to autocomplete directories) or open keyword `files`. Directory reads run asynchronously off the GPU UI thread, supporting live filename filtering, hidden-file toggle, `Alt+Up` parent navigation, macOS Quick Look, Reveal in File Manager, Move to Trash, and 1-click piping of selected files to **Hash Checksum** (`crypto.hash`) or **Two-File Diff** (`crypto.diff`).
- **Web Search Bangs (`navigator.open`)**: Type `<prefix> <query>` (for example `gh scriptk1d/nothing` or `g golang io.Reader`) or paste any URL to open directly in your default browser.
