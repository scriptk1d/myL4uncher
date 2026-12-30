# Encoding, JSON/Diff Studio & KeePass Password Vault

> **Language**: English | [简体中文](../../zh-CN/manual/crypto-and-keepass.md) · [Manual Home](../README.md)

## Crypto & Encoding Workbench (`crypto`)

![Crypto & Encoding Workbench](../../assets/screenshots/crypto-workbench.png)

Type `crypto` (or `json`, `diff`, `base64`, `jwt`, `hash`, `ts`, `uuid`, `regex`) to open the multi-tab developer workbench:

- **Recipe Pipeline**: Chain any combination of 80+ operations—Base64/Hex/URL/HTML/Unicode encoding, AES/ChaCha20 encryption, RSA/ECDSA/Ed25519 signing & verification, X.509 certificate & SSH public-key inspection, Gzip/Zlib/Zstd compression, password/key derivation, CIDR subnet calculation, and random UUID/NanoID/password generation. Save your favorite multi-step pipelines as reusable presets or click **Invert** to reverse an encoding chain.
- **Quick Tabs**: Dedicated views for **File & Text Checksums** (MD5, SHA-1, SHA-256, SHA-512), **JWT Inspection**, **Unix Timestamp Conversion** (type `now` in the main search bar anytime to copy the current timestamp), **UUID / Password Generation**, and **Live Regex Testing**.

### JSON Formatter & Query (`json`)

![JSON Studio](../../assets/screenshots/json-studio.png)

- Beautify, minify, or sort JSON keys, extract nested values with dot/bracket paths (such as `items[0].name`), load local JSON files, and generate structured definitions from sample JSON.

### Text & File Diff (`diff`)

![Text & File Diff](../../assets/screenshots/text-diff.png)

- Compare two text snippets or two local files in **Side-by-Side** or **Unified** view, with an option to ignore whitespace differences and a **Sample** button to test diff highlighting immediately.

## KeePass Password Vault (`kdbx` / `keepass`)

![KeePass Password Vault](../../assets/screenshots/keepass-vault.png)

Type `kdbx` or `keepass` (or open any `.kdbx` file) to manage your passwords offline:

- **Open or Create Standard `.kdbx` Vaults**: Compatible with existing KeePass `3.1` and `4.x` databases—unlock using a **Master Password**, a **Key File**, or both.
- **Organize & Search**: Browse your folder hierarchy on the left, search across titles, usernames, and URLs instantaneously, and right-click any entry to copy its username, password, 2FA code, or open its login URL.
- **Safe Editing**: Add, edit, or delete groups and entries, generate strong random passwords, and save changes without altering your vault's existing encryption settings or custom fields from other KeePass apps.
- **Live Two-Factor Codes (TOTP)**: Entries configured with a 2FA secret display a live 6–8 digit verification code with a countdown timer and one-click copy.
