# Security Policy

## Supported Versions

| Version | Supported |
| :--- | :--- |
| `0.4.x` | Yes |
| `< 0.4.0` | No (please upgrade to the latest release) |

## Security Scope

We take security seriously across all `myL4uncher` packages and desktop integration layers, including:

- Cryptographic primitives, CSPRNG generators, and recipe pipelines (`pkg/cryptolab`)
- KeePass KDBX 3.1 / 4.0 / 4.1 Argon2id/Argon2d/AES-KDF key derivation, XML v1/v2 keyfiles, ChaCha20/AES-256 encryption, and RFC 6238 TOTP (`pkg/keepass`, `pkg/totp`)
- Per-note `PBKDF2-HMAC-SHA256 + AES-256-GCM` `.md.enc` note encryption and S3/OSS cloud synchronization (`internal/store`)
- Temporary LAN HTTP File Share PIN HMAC authentication, brute-force rate limiting, upload size caps, and symlink-safe directory confinement (`pkg/httpfileshare`, `pkg/sysfallback`)
- Online GitHub Release SHA-256 manifest verification, archive extraction size caps, and least-privilege OS package elevation (`pkg/updater`)
- Clipboard history privacy filtering (`Concealed` / password-manager hint exclusion in `internal/app` & `internal/store`)

## Reporting a Vulnerability

**Please do not report security vulnerabilities through public GitHub issues.**

Instead, please report them privately via GitHub Security Advisories:

- **[Open a Private Security Advisory](https://github.com/scriptk1d/myL4uncher/security/advisories/new)**

Include as much detail as possible:

1. Affected package/workbench and `myL4uncher` version.
2. Reproduction steps or proof-of-concept.
3. Impact assessment and suggested remediation (if any).

We will acknowledge receipt promptly and coordinate a fix and release advisory before public disclosure.
