# myL4uncher Documentation

> **Language**: English | [简体中文](../zh-CN/README.md) · [AI & Developer Guide (`AGENTS.md`)](../../AGENTS.md) · [System Architecture](../architecture.md)

Welcome to the official **myL4uncher** documentation. `myL4uncher` is a single-binary, zero-CGO (`CGO_ENABLED=0`) **native GPU desktop productivity launcher and built-in developer workbench suite** built with Go, `mygo/ui`, and `github.com/scriptk1d/nothing` (`v0.6.0`).

## Choose Your Path

| Section | Best For | Start Here |
| :--- | :--- | :--- |
| **Overview** | Understanding myL4uncher's 4 window surfaces, solid `nothing` OKLab UI, and 9 built-in providers | [Product Overview](./overview.md) |
| **Getting Started** | Installing on Linux/macOS/Windows, configuring `Alt+Space`, and running your first workflow in 3 minutes | [Getting Started](./getting-started.md) |
| **Manual** | Detailed module-by-module configuration, triggers, and workbench controls | See the 5 manual chapters below |
| **Security & Permissions** | KDBX Argon2 encryption, `.md.enc` AES-256-GCM notes, HTTP File Share confinement, and `sudo`/`pkexec` updates | [Security & Permissions](./security-and-permissions.md) |
| **Troubleshooting & FAQ** | Wayland global hotkeys, compositor positioning, KDBX keyfiles, and common questions | [Troubleshooting](./troubleshooting.md) · [FAQ](./faq.md) |
| **Reference & Architecture** | CLI IPC flags, keyboard shortcuts, storage paths, build commands, and CI gates | [Technical Reference](./reference.md) |
| **Changelog** | Version release history and engineering milestones | [Release Highlights](../features/RELEASE_HIGHLIGHTS.md) |

## Manual (Modular Feature Reference)

1. [Omni-Bar Launcher, Super Panel & Visual Settings](./manual/launcher-and-settings.md)
2. [Smart Calculator, Clipboard History, File Navigator & Web Bangs](./manual/utilities-and-files.md)
3. [83-Operation Crypto Workbench, JSON/Diff Studio & KeePass KDBX Vault](./manual/crypto-and-keepass.md)
4. [Color & Image Inspector, Encrypted Markdown Notes & S3/OSS Cloud Sync](./manual/notes-and-sharing.md)
5. [Multi-NIC HTTP File Share & Live Local Network Topology](./manual/network-topology.md)
