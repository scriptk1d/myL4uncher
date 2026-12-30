# LAN File Sharing & Local Network Viewer

> **Language**: English | [简体中文](../../zh-CN/manual/network-topology.md) · [Manual Home](../README.md)

## HTTP Local File Share (`share`)

![HTTP Local File Share](../../assets/screenshots/lan-fileshare.png)

Type `share` to turn any folder on your computer into a temporary web file server for colleagues, phones, or virtual machines on the same network:

1. **Pick a Folder & Network Address**: Choose the directory to share, bind to **All Interfaces (`0.0.0.0`)** (which lists clickable LAN URLs for every active Wi-Fi/Ethernet/VPN adapter) or **Localhost**, and choose a port.
2. **Set Permissions & PIN**:
   - Keep **Read-Only** mode for safe downloads, or switch on **Allow Uploads** so visitors can drag-and-drop files or create folders from their browser.
   - Set an optional **Access PIN** so anyone opening the link must enter your passcode first, and configure a maximum upload size limit.
3. **Share via Browser or Command Line**:
   - Visitors opening the URL in any phone or desktop browser can browse folders, search filenames, upload multiple files with a live progress bar, or download an entire folder as a `.zip`.
   - Prefer the terminal? Copy ready-made `curl` and `wget` download/upload commands directly from the panel, and monitor live access logs in real time.

## Local Network Viewer (`topo`)

![Local Network Viewer](../../assets/screenshots/network-topology.png)

Type `topo` to see how your computer is connected and which apps are using the network—no administrator privileges required:

- **Visual Connection Map**: Displays an auto-fitted diagram linking your machine's network adapters (Wi-Fi, Ethernet, VPN/WireGuard, bridges, loopback) with live upload/download speeds, default gateways, listening local ports, and active outbound/inbound connections. Click any node to inspect its details.
- **Live Detail Tables**: Switch to the table view to inspect five live-updating sections—**Network Interfaces**, **Listening Ports**, **Active Connections** (with process names and PIDs), **Routing Table**, and **ARP / Neighbor Cache**. Pause or resume the 3-second auto-refresh anytime without losing your scroll position.
