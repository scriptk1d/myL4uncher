# Frequently Asked Questions (FAQ)

> **Language**: English | [简体中文](../zh-CN/faq.md) · [Manual Home](./README.md)

### Where are my settings, notes, and clipboard history stored?

Everything is stored locally in your user profile folder (you can open it anytime via **Settings -> Index & About -> Open Data Folder**):
- **Windows**: `%APPDATA%\myL4uncher\`
- **macOS**: `~/Library/Application Support/myL4uncher/`
- **Linux**: `~/.config/myL4uncher/`

You can move your Markdown notes folder to any custom directory (such as a synced Drive/Dropbox folder) under **Settings -> Notes & OSS Sync**.

### Can I open my KeePass vault in other KeePass apps on my phone or computer?

Yes. `myL4uncher` reads and writes standard `.kdbx` (`3.1` and `4.x`) files and preserves your vault's existing encryption settings and custom fields when saving.

### Does `myL4uncher` upload anything to the cloud automatically?

No. Nothing leaves your machine unless you turn on **OSS Notes Cloud Sync** with your own bucket credentials, open a web search shortcut, or click **Check for Updates**.

### How do I update if I installed via Flatpak?

Flatpak manages application updates through your Linux software center or terminal: run `flatpak update io.github.scriptk1d.myl4uncher`.
