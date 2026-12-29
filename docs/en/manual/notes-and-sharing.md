# Color & Image Inspector, Encrypted Markdown Notes & S3/OSS Cloud Sync

> **Language**: English | [简体中文](../../zh-CN/manual/notes-and-sharing.md) · [Docs Home](../README.md)

## Color Picker & Image Inspector (`color.convert`, `color.image_info`)

- **Color Converter (`color.convert`)**: Triggered automatically on `#HEX`, `rgb(...)`, or `hsl(...)` strings (or keyword `color`). Synchronizes HSV picker sliders with `HEX`, `RGB`, `HSL`, perceptual `OKLCH`, and WCAG foreground/background contrast ratios.
- **Image Inspector & Dominant Palette (`color.image_info`)**: Triggered when an image is in the clipboard or selected as a file (or keyword `imginfo`). Displays pixel dimensions, aspect ratio, format, byte size, and extracted dominant color swatches (`HEX`, `RGB`, `OKLCH`, coverage `%`) with 1-click copy or handoff to the Color Converter.

## Tree Markdown Notes & Per-Note Encryption (`notes.scratchpad`)

Open inline via keyword `note` / `pad` (or detach with `Cmd/Ctrl+D` as an Always-on-Top scratchpad):
- **Nested Folder Tree & View Modes**: Organize notes into nested folders, filter by title/path, and switch seamlessly between **Edit**, **Split**, and **Markdown Preview** modes.
- **Per-Note `AES-256-GCM` Encryption (`.md.enc`)**: Lock individual sensitive notes with an independent passphrase (`PBKDF2-HMAC-SHA256` key derivation + authenticated `AES-256-GCM` payload). Plain `.md` notes remain directly readable by external editors.
- **Multi-Vendor S3 / OSS Cloud Sync**: Configure **Aliyun OSS**, **Tencent COS**, **AWS S3**, **Cloudflare R2**, or **MinIO / Custom S3** in **Settings -> Notes & OSS Sync** (supports both virtual-hosted and path-style addressing, background periodic sync, and edit-triggered queue flushing).
