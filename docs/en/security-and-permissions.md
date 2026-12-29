# Privacy & Permissions

> **Language**: English | [简体中文](../zh-CN/security-and-permissions.md) · [Manual Home](./README.md)

`myL4uncher` is designed to work offline by default. It makes network connections **only** when you explicitly open a web search shortcut, start a LAN file share, enable cloud note sync, or check for app updates.

## How Your Data Is Protected

- **Copied Passwords Stay Off Clipboard History**: Entries copied from password managers that mark clipboard data as confidential are ignored automatically and never written to history.
- **KeePass Vaults Remain Standard `.kdbx` Files**: Your vault stays on your own disk, encrypted with your master password and/or keyfile, and only remains unlocked in memory until you click **Lock** or close the vault window.
- **Individual Note Locking**: Locking a note in Markdown Notes encrypts that file on disk with the password you choose—even if cloud sync is enabled, locked notes are uploaded in encrypted form.
- **Sandboxed LAN File Sharing**: When sharing a folder over HTTP, visitors are strictly confined to that chosen folder (symbolic links pointing outside the shared folder and `..` path jumps are blocked), and failed PIN attempts are rate-limited automatically.

## When System Permissions Are Requested

`myL4uncher` runs as a regular user application during everyday use. Operating-system permissions are requested only in two situations:

1. **macOS Accessibility (Global Shortcuts)**: Required by macOS so `Alt+Space` and `Alt+Shift+C` can summon `myL4uncher` while another app is in front.
2. **Administrator Prompt During App Updates**:
   - If `myL4uncher` was installed into a system location—such as a `.deb` or `.rpm` package on Linux, `/opt/`, `/Applications/` on macOS, or `Program Files` on Windows—installing a new version requires administrator permission.
   - On Linux, `myL4uncher` uses your desktop's standard authentication dialog (or prompts inline for your `sudo` password if no graphical prompt is available, discarding the password immediately after installation). On macOS and Windows, standard system authorization / UAC prompts are used.
