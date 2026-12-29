# 83-Operation Crypto Workbench, JSON/Diff Studio & KeePass KDBX Vault

> **Language**: English | [简体中文](../../zh-CN/manual/crypto-and-keepass.md) · [Docs Home](../README.md)

## Crypto & Encoding Workbench (`crypto.workbench`)

Powered by `pkg/cryptolab`, the workbench runs multi-step recipes asynchronously off the UI thread with generation cancellation:
- **83+ Built-in Operations**:
  - **Symmetric Ciphers**: AES-GCM, AES-CBC, AES-CTR, ChaCha20-Poly1305, XChaCha20-Poly1305, 3DES.
  - **Asymmetric & Signatures**: RSA-OAEP/PSS/PKCS1v15, ECDSA (P-256/P-384/P-521), Ed25519 keygen/sign/verify, X25519 ECDH, PEM/DER & X.509 certificate inspection, SSH public key fingerprint inspection, JWT decode/sign/verify.
  - **Hashes, MACs & KDFs**: MD5, SHA-1, SHA-224/256/384/512, SHA3-256/512, BLAKE2b/2s, CRC32/64, Adler32, HMAC, HKDF, PBKDF2, Argon2id/Argon2i, Scrypt, Bcrypt.
  - **Encodings, Compression & Generators**: Base64/Base64URL, Base32, Base58, Hex/Hexdump, URL, HTML entities, Unicode escape, Punycode, Gzip/Zlib/Deflate/Zstd, CSPRNG UUIDv4/v7, NanoID, entropy analysis, CIDR calculator, and custom saved recipes.
- **JSON Formatter & Query (`crypto.json`)**: Pretty-print, minify, sort keys, query via JSONPath expressions, and generate typed Go `struct` definitions.
- **Text & File Diff (`crypto.diff`)**: Side-by-side and unified diff comparison powered by `mygo/ui/editor.DiffView` with ignore-whitespace toggle and automatic 2-file payload loading.

## KeePass `.kdbx` Vault Manager (`keepass.vault`)

Powered by pure-Go `pkg/keepass` and `pkg/totp`:
- **Full KDBX `3.1` / `4.0` / `4.1` Interoperability**: Supports master password, XML v1/v2 (`Hex` & `Base64` 32-byte hash verified), and raw keyfiles across Argon2id, Argon2d (including non-divisible lane counts matching reference `libargon2`), and AES-KDF with AES-256-CBC or ChaCha20 inner encryption and Gzip compression.
- **Lossless Save Guarantee**: Creating, editing, or organizing groups and entries preserves the vault's original KDBX format version, cipher, KDF algorithm, memory/iteration parameters, and custom metadata fields.
- **Live RFC 6238 TOTP**: Parses `otpauth://totp/...` attributes (`SHA1` / `SHA256` / `SHA512`, 6–8 digits, custom periods) and refreshes 2FA codes every second with 1-click copy.
