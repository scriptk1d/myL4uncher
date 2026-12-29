# Multi-NIC HTTP File Share & Live Local Network Topology

> **Language**: English | [简体中文](../../zh-CN/manual/network-topology.md) · [Docs Home](../README.md)

## HTTP Local File Share (`fileshare.http`)

Powered by `pkg/httpfileshare` and `pkg/sysfallback`:
- **Multi-NIC Binding & Instant LAN URLs**: Bind to `0.0.0.0` (enumerating all active LAN/VPN IPv4 addresses) or a specific interface and port with automatic port-fallback option.
- **Browser & CLI Dual Workflow**:
  - **Web UI**: Responsive dark directory browser with breadcrumb navigation, live filename search, `mkdir`, multi-file drag-and-drop uploads with progress bar, and streaming `.zip` folder downloads.
  - **CLI Commands**: Generates ready-to-copy, shell-quoted `curl` and `wget` commands supporting HTTP `Range` resume and `PUT` uploads.
- **Hardened Access Controls**: Optional PIN protection (constant-time HMAC-SHA256 cookie + HTTP Basic Auth + per-IP brute-force rate limiting with bounded map pruning), read-only vs upload toggle, upload size limit, and strict `ConfineLocalPathWithSymlinkCheck` traversal protection.

## Local Network Topology (`nettopo.local`)

Powered by `pkg/nettopo` across Linux, macOS, and Windows without requiring root privileges:
- **Interactive Proportional Topology Graph**: Visualizes the local host, physical/virtual NICs (`WAN`, `LAN`, `WireGuard`, `Bridge`, `Tunnel`, `Loopback`) with live RX/TX throughput rates, route gateways, listening ports (with exposure scope badges), and active inbound/outbound remote peers.
- **Scroll-Preserving Live Tables**: Switch to the **Detail Tables** view (or inspect nodes side-by-side) across five live-refreshing tables—**Network Interfaces**, **Listening Ports**, **Active Connections**, **Routing Table**, and **ARP / Neighbor Cache**—with `ScrollView` position preserved across 3-second auto-refresh ticks.
