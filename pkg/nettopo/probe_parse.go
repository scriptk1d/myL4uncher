// SPDX-License-Identifier: MIT
// Copyright (c) 2026 scriptk1d

/**
 * @file probe_parse.go
 * @brief Read-only SSH telemetry & capture pre-flight probes, Linux/POSIX parsers
 *        (`ip -j addr`, `ip -j route`, `ip -j neigh`, `ss -tunap`, `ifconfig`/`netstat` fallback),
 *        longest-prefix-match route resolver, 4-level collapsible tree layout engine,
 *        and safe scoped BPF / tcpdump command builder with SSH self-loopback guard.
 * @ingroup nettopo
 */
package nettopo

import (
	"encoding/json"
	"fmt"
	"math/bits"
	"net"
	"net/netip"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

const (
	markerMeta      = "===MYL4UNCHER_NETTOPO_META==="
	markerAddr      = "===MYL4UNCHER_NETTOPO_ADDR==="
	markerIfStat    = "===MYL4UNCHER_NETTOPO_IFSTAT==="
	markerRoute4    = "===MYL4UNCHER_NETTOPO_ROUTE4==="
	markerRoute6    = "===MYL4UNCHER_NETTOPO_ROUTE6==="
	markerNeigh     = "===MYL4UNCHER_NETTOPO_NEIGH==="
	markerSS        = "===MYL4UNCHER_NETTOPO_SS==="
	markerPS        = "===MYL4UNCHER_NETTOPO_PS==="
	markerProcNet   = "===MYL4UNCHER_NETTOPO_PROCNET==="
	markerProcFD    = "===MYL4UNCHER_NETTOPO_PROCFD==="
	markerPreflight = "===MYL4UNCHER_NETTOPO_PREFLIGHT==="
	markerEnd       = "===MYL4UNCHER_NETTOPO_END==="
)

// BuildProbeCommand returns a single self-contained, strictly read-only POSIX shell command
// that gathers NICs, routes, neighbors, active sockets, and capture pre-flight telemetry
// across Linux, macOS (Darwin), FreeBSD, OpenBSD, and NetBSD.
func BuildProbeCommand() string {
	return strings.Join([]string{
		`export LC_ALL=C PATH="$PATH:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/opt/homebrew/sbin:/opt/homebrew/bin"`,
		`_MT_OS="$(uname -s 2>/dev/null || echo Linux)"`,
		`printf '%s\n' '` + markerMeta + `'`,
		`printf 'HOST=%s\n' "$(hostname 2>/dev/null || uname -n 2>/dev/null || echo remote)"`,
		`printf 'USER=%s\n' "$(id -un 2>/dev/null || whoami 2>/dev/null || echo user)"`,
		`printf 'UID=%s\n' "$(id -u 2>/dev/null || echo 1000)"`,
		`printf 'OS=%s\n' "$_MT_OS"`,
		`printf 'SSH_CONN=%s\n' "${SSH_CONNECTION:-}"`,
		`printf '%s\n' '` + markerAddr + `'`,
		`ip -j -s addr show 2>/dev/null || ifconfig -a 2>/dev/null || true`,
		`printf '\n%s\n' '` + markerIfStat + `'`,
		`if ! command -v ip >/dev/null 2>&1 && command -v netstat >/dev/null 2>&1; then netstat -ibn 2>/dev/null || true; fi`,
		`printf '\n%s\n' '` + markerRoute4 + `'`,
		`ip -j route show table all 2>/dev/null || ip -j route show 2>/dev/null || netstat -rn -f inet 2>/dev/null || netstat -rn 2>/dev/null || cat /proc/net/route 2>/dev/null || true`,
		`printf '\n%s\n' '` + markerRoute6 + `'`,
		`ip -6 -j route show 2>/dev/null || netstat -rn -f inet6 2>/dev/null || true`,
		`printf '\n%s\n' '` + markerNeigh + `'`,
		`ip -j neigh show 2>/dev/null || arp -an 2>/dev/null || cat /proc/net/arp 2>/dev/null || true`,
		`printf '\n%s\n' '` + markerSS + `'`,
		`if command -v ss >/dev/null 2>&1; then _MT_SS=$(ss -tunapH 2>/dev/null || ss -tunap 2>/dev/null || true); elif [ "$_MT_OS" = "Darwin" ]; then _MT_SS=$({ netstat -anv -p tcp 2>/dev/null; netstat -anv -p udp 2>/dev/null; }); else _MT_SS=$(netstat -tunap 2>/dev/null || sockstat -46 2>/dev/null || { netstat -an -p tcp 2>/dev/null; netstat -an -p udp 2>/dev/null; } || netstat -an 2>/dev/null || true); fi; printf '%s\n' "$_MT_SS"`,
		`printf '\n%s\n' '` + markerPS + `'`,
		`if [ ! -d /proc ] && command -v ps >/dev/null 2>&1; then ps -axo pid=,comm= 2>/dev/null || true; fi`,
		`_MT_NEED_PROC=0; case "$_MT_SS" in *users:\(\(*) ;; *) _MT_NEED_PROC=1 ;; esac; [ -z "$_MT_SS" ] && _MT_NEED_PROC=1`,
		`printf '\n%s\n' '` + markerProcNet + `'`,
		`if [ "$_MT_NEED_PROC" = "1" ]; then [ -r /proc/net/tcp ] && { printf '__TCP4__\n'; cat /proc/net/tcp 2>/dev/null; }; [ -r /proc/net/tcp6 ] && { printf '__TCP6__\n'; cat /proc/net/tcp6 2>/dev/null; }; [ -r /proc/net/udp ] && { printf '__UDP4__\n'; cat /proc/net/udp 2>/dev/null; }; [ -r /proc/net/udp6 ] && { printf '__UDP6__\n'; cat /proc/net/udp6 2>/dev/null; }; fi`,
		`printf '\n%s\n' '` + markerProcFD + `'`,
		`if [ "$_MT_NEED_PROC" = "1" ] && [ -d /proc ]; then ls -ln /proc/[0-9]*/fd 2>/dev/null | awk '/^\/proc\/[0-9]+\/fd:/{p=$0; sub(/^\/proc\//,"",p); sub(/\/fd:.*$/,"",p); next} /socket:\[[0-9]+\]/{if(p!="" && match($0,/socket:\[[0-9]+\]/)){ino=substr($0,RSTART+8,RLENGTH-9); if(!(p in cm)){f="/proc/"p"/comm"; c=""; if((getline c < f)>0){close(f)}else{c=""}; cm[p]=c}; print ino,p,cm[p]}}' || true; fi`,
		`printf '\n%s\n' '` + markerPreflight + `'`,
		`TD=$(command -v tcpdump 2>/dev/null || ([ -x /usr/sbin/tcpdump ] && echo /usr/sbin/tcpdump) || ([ -x /sbin/tcpdump ] && echo /sbin/tcpdump) || true)`,
		`printf 'TCPDUMP=%s\n' "$TD"`,
		`if [ -n "$TD" ]; then printf 'TDVER=%s\n' "$("$TD" --version 2>&1 | head -n 1)"; fi`,
		`printf 'GROUPS=%s\n' "$(id -nG 2>/dev/null || true)"`,
		`if [ -r /dev/bpf0 ]; then printf 'BPF_READ=1\n'; fi`,
		`if [ -n "$TD" ] && command -v getcap >/dev/null 2>&1; then printf 'GETCAP=%s\n' "$(getcap "$TD" 2>/dev/null || true)"; fi`,
		`if command -v sudo >/dev/null 2>&1; then printf 'HAS_SUDO=1\n'; else printf 'HAS_SUDO=0\n'; fi`,
		`if [ -n "$TD" ] && command -v sudo >/dev/null 2>&1 && sudo -n "$TD" --version >/dev/null 2>&1; then printf 'SUDO_NOPASS=1\n'; else printf 'SUDO_NOPASS=0\n'; fi`,
		`printf 'NNP=%s\n' "$(awk '/^NoNewPrivs:/{print $2}' /proc/self/status 2>/dev/null || echo 0)"`,
		`printf 'DISTRO=%s\n' "$(awk -F= '/^ID=/{gsub(/"/,"",$2); print $2; exit}' /etc/os-release 2>/dev/null || uname -s 2>/dev/null || echo unknown)"`,
		`printf '%s\n' '` + markerEnd + `'`,
	}, "; ")
}

// ParseProbeOutput parses the combined stdout produced by BuildProbeCommand into a HostTopologySnapshot.
// If prev is non-nil and collected earlier, per-NIC RX/TX byte deltas are converted into live rates.
func ParseProbeOutput(raw string, hostAddr string, prev *HostTopologySnapshot, now time.Time) HostTopologySnapshot {
	if now.IsZero() {
		now = time.Now()
	}
	snap := HostTopologySnapshot{
		HostAddr:    strings.TrimSpace(hostAddr),
		CollectedAt: now,
		OSFamily:    "linux",
	}

	sections := splitMarkerSections(raw)
	metaKV := parseKVLines(sections[markerMeta])
	snap.Hostname = firstNonEmpty(metaKV["HOST"], hostAddr, "remote-host")
	snap.Username = firstNonEmpty(metaKV["USER"], "user")
	uid, _ := strconv.Atoi(strings.TrimSpace(metaKV["UID"]))
	osRaw := strings.ToLower(strings.TrimSpace(metaKV["OS"]))
	switch {
	case strings.Contains(osRaw, "darwin"):
		snap.OSFamily = "darwin"
	case strings.Contains(osRaw, "freebsd"), strings.Contains(osRaw, "openbsd"), strings.Contains(osRaw, "netbsd"):
		snap.OSFamily = "bsd"
	case osRaw != "":
		snap.OSFamily = "linux"
	}

	// Parse SSH_CONNECTION="<client_ip> <client_port> <server_ip> <server_port>"
	if sshConn := strings.Fields(metaKV["SSH_CONN"]); len(sshConn) >= 4 {
		snap.SSHClientIP = sshConn[0]
		if p, err := strconv.Atoi(sshConn[3]); err == nil && p > 0 && p <= 65535 {
			snap.SSHPort = p
		}
	}
	if snap.SSHPort == 0 {
		snap.SSHPort = 22
	}

	// 1. Parse NICs
	nics, okAddrJSON := parseIPAddrJSON(sections[markerAddr])
	if !okAddrJSON {
		nics = parseIfconfigFallback(sections[markerAddr])
		applyNetstatIBNCounters(nics, sections[markerIfStat])
		if len(nics) > 0 && snap.OSFamily == "linux" {
			snap.PartialTelemetry = true
		}
	}
	// Compute live throughput rates against previous snapshot
	if prev != nil && !prev.CollectedAt.IsZero() {
		dt := now.Sub(prev.CollectedAt).Seconds()
		if dt > 0.2 {
			prevByName := make(map[string]NICInfo, len(prev.NICs))
			for _, pn := range prev.NICs {
				prevByName[pn.Name] = pn
			}
			for i := range nics {
				if pn, ok := prevByName[nics[i].Name]; ok {
					if nics[i].RxBytes >= pn.RxBytes {
						nics[i].RxRateBps = float64(nics[i].RxBytes-pn.RxBytes) / dt
					}
					if nics[i].TxBytes >= pn.TxBytes {
						nics[i].TxRateBps = float64(nics[i].TxBytes-pn.TxBytes) / dt
					}
				}
			}
		}
	}
	snap.NICs = nics

	// 2. Parse Routes (IPv4 + IPv6, with BSD/Linux netstat -rn and /proc/net/route fallback)
	r4, okR4 := parseIPRouteJSON(sections[markerRoute4], false)
	if !okR4 {
		r4 = parseProcRouteFallback(sections[markerRoute4])
		if len(r4) == 0 {
			r4 = parseNetstatRouteFallback(sections[markerRoute4], false)
		}
		if len(r4) > 0 && snap.OSFamily == "linux" {
			snap.PartialTelemetry = true
		}
	}
	r6, okR6 := parseIPRouteJSON(sections[markerRoute6], true)
	if !okR6 && sections[markerRoute6] != "" {
		r6 = parseNetstatRouteFallback(sections[markerRoute6], true)
	}
	snap.Routes = append(r4, r6...)

	// 3. Parse Neighbors (ARP / NDP, with arp -an and /proc/net/arp fallback)
	neigh, okN := parseIPNeighJSON(sections[markerNeigh])
	if !okN {
		neigh = parseArpFallback(sections[markerNeigh])
		if len(neigh) == 0 {
			neigh = parseProcArpFallback(sections[markerNeigh])
		}
	}
	snap.Neighbors = neigh

	// 4. Pre-index NICs, routes, and ARP/NDP neighbors once for the entire snapshot
	routeIdx := newSnapshotRouteIndex(snap.NICs, snap.Routes, snap.Neighbors)

	// 5. Parse Sockets (ss / Linux netstat / Darwin netstat -anv / BSD sockstat merged with /proc or ps)
	conns, listeners := parseSocketsWithProcAndPSIndexed(
		sections[markerSS], sections[markerProcNet], sections[markerProcFD], sections[markerPS], routeIdx,
	)
	for i := range conns {
		routeIdx.resolveConn(&conns[i])
	}
	snap.Connections = conns
	snap.Listeners = listeners

	// 6. Parse Capture Pre-Flight Capability Matrix
	snap.Capture = parseCapturePreflight(parseKVLines(sections[markerPreflight]), uid, snap.Username)
	return snap
}

var allProbeMarkers = [...]string{
	markerMeta, markerAddr, markerIfStat, markerRoute4, markerRoute6,
	markerNeigh, markerSS, markerPS, markerProcNet, markerProcFD,
	markerPreflight, markerEnd,
}

// splitMarkerSections slices raw into zero-copy substrings keyed by section marker
// without allocating strings.ReplaceAll, strings.Split, or per-section strings.Builder copies.
func splitMarkerSections(raw string) map[string]string {
	out := make(map[string]string, len(allProbeMarkers))
	cur := ""
	bodyStart := 0
	pos := 0
	n := len(raw)

	for pos < n {
		lineStart := pos
		nl := strings.IndexByte(raw[pos:], '\n')
		var line string
		if nl < 0 {
			line = raw[pos:]
			pos = n
		} else {
			line = raw[pos : pos+nl]
			pos += nl + 1
		}
		trimmed := strings.TrimSpace(line)
		if len(trimmed) >= 24 && strings.HasPrefix(trimmed, "===MYL4UNCHER_NETTOPO_") {
			matched := ""
			for _, m := range allProbeMarkers {
				if trimmed == m {
					matched = m
					break
				}
			}
			if matched != "" {
				if cur != "" && lineStart >= bodyStart {
					out[cur] = strings.TrimSpace(raw[bodyStart:lineStart])
				}
				if matched == markerEnd {
					cur = ""
				} else {
					cur = matched
					bodyStart = pos
				}
			}
		}
	}
	if cur != "" && bodyStart <= n {
		out[cur] = strings.TrimSpace(raw[bodyStart:n])
	}
	return out
}

func parseKVLines(block string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimSpace(line)
		if idx := strings.IndexByte(line, '='); idx > 0 {
			m[line[:idx]] = strings.TrimSpace(line[idx+1:])
		}
	}
	return m
}

// ============================================================================
// NIC, Route, Neighbor & Socket Parsers
// ============================================================================

type ipAddrJSONEntry struct {
	IfName    string `json:"ifname"`
	OperState string `json:"operstate"`
	MTU       int    `json:"mtu"`
	Address   string `json:"address"`
	AddrInfo  []struct {
		Family    string `json:"family"`
		Local     string `json:"local"`
		PrefixLen int    `json:"prefixlen"`
	} `json:"addr_info"`
	Stats64 *struct {
		RX struct {
			Bytes uint64 `json:"bytes"`
		} `json:"rx"`
		TX struct {
			Bytes uint64 `json:"bytes"`
		} `json:"tx"`
	} `json:"stats64"`
}

func parseIPAddrJSON(raw string) ([]NICInfo, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "[") {
		return nil, false
	}
	var entries []ipAddrJSONEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, false
	}
	out := make([]NICInfo, 0, len(entries))
	for _, e := range entries {
		name := strings.TrimSpace(e.IfName)
		if name == "" {
			continue
		}
		nic := NICInfo{
			Name:  name,
			State: strings.ToUpper(strings.TrimSpace(e.OperState)),
			MAC:   strings.TrimSpace(e.Address),
			MTU:   e.MTU,
		}
		if nic.State == "" || (nic.Name == "lo" && nic.State == "UNKNOWN") {
			nic.State = "UP"
		}
		for _, ai := range e.AddrInfo {
			if ai.Local == "" {
				continue
			}
			cidr := ai.Local + "/" + strconv.Itoa(ai.PrefixLen)
			switch ai.Family {
			case "inet":
				nic.IPv4s = append(nic.IPv4s, cidr)
			case "inet6":
				if !strings.HasPrefix(strings.ToLower(ai.Local), "fe80:") {
					nic.IPv6s = append(nic.IPv6s, cidr)
				}
			}
		}
		if e.Stats64 != nil {
			nic.RxBytes = e.Stats64.RX.Bytes
			nic.TxBytes = e.Stats64.TX.Bytes
		}
		nic.Type = classifyNIC(nic)
		out = append(out, nic)
	}
	return out, true
}

func classifyNIC(nic NICInfo) NICType {
	low := strings.ToLower(nic.Name)
	switch {
	case low == "lo" || strings.HasPrefix(low, "lo"):
		return NICTypeLoopback
	case strings.HasPrefix(low, "wg") || strings.Contains(low, "tailscale") || strings.Contains(low, "utun"):
		return NICTypeWireGuard
	case strings.HasPrefix(low, "docker") || strings.HasPrefix(low, "br-") || strings.HasPrefix(low, "virbr") || strings.HasPrefix(low, "cni") || strings.HasPrefix(low, "veth"):
		return NICTypeBridge
	case strings.HasPrefix(low, "tun") || strings.HasPrefix(low, "tap"):
		return NICTypeTunnel
	}
	for _, cidr := range nic.IPv4s {
		ipStr, _, _ := strings.Cut(cidr, "/")
		if addr, err := netip.ParseAddr(ipStr); err == nil {
			if isPublicIP(addr) {
				return NICTypeWAN
			}
		}
	}
	if len(nic.IPv4s) > 0 || len(nic.IPv6s) > 0 {
		return NICTypeLAN
	}
	return NICTypeOther
}

var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

func isPublicIP(addr netip.Addr) bool {
	if !addr.IsValid() || addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	return !cgnatPrefix.Contains(addr)
}

func parseIfconfigNetmaskBits(tok string) int {
	tok = strings.TrimSpace(strings.TrimPrefix(tok, "Mask:"))
	if strings.HasPrefix(tok, "0x") || strings.HasPrefix(tok, "0X") {
		if v, err := strconv.ParseUint(tok[2:], 16, 32); err == nil {
			return bits.OnesCount32(uint32(v))
		}
	}
	if ip := net.ParseIP(tok); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			ones, _ := net.IPMask(ip4).Size()
			return ones
		}
	}
	return 24
}

func parseIfconfigFallback(raw string) []NICInfo {
	var out []NICInfo
	var cur *NICInfo
	for _, line := range strings.Split(raw, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			if cur != nil {
				cur.Type = classifyNIC(*cur)
				out = append(out, *cur)
			}
			fields := strings.Fields(line)
			if len(fields) == 0 {
				cur = nil
				continue
			}
			name := strings.TrimSuffix(fields[0], ":")
			state := "UP"
			if !strings.Contains(line, "<UP") && !strings.Contains(line, " UP ") && !strings.HasSuffix(strings.TrimSpace(line), "UP") {
				state = "DOWN"
			}
			mtu := 0
			for i := 0; i < len(fields); i++ {
				if strings.EqualFold(fields[i], "mtu") && i+1 < len(fields) {
					mtu, _ = strconv.Atoi(fields[i+1])
				} else if strings.HasPrefix(strings.ToLower(fields[i]), "mtu:") {
					mtu, _ = strconv.Atoi(fields[i][4:])
				}
			}
			cur = &NICInfo{Name: name, State: state, MTU: mtu}
		} else if cur != nil {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "status:" && fields[1] == "inactive" {
				cur.State = "DOWN"
			}
			for i := 0; i < len(fields); i++ {
				switch fields[i] {
				case "inet":
					if i+1 >= len(fields) {
						continue
					}
					ipToken := strings.TrimPrefix(fields[i+1], "addr:")
					if strings.Contains(ipToken, "/") {
						if pfx, err := netip.ParsePrefix(ipToken); err == nil && pfx.Addr().Is4() {
							cur.IPv4s = append(cur.IPv4s, pfx.String())
						}
						continue
					}
					addr, err := netip.ParseAddr(ipToken)
					if err != nil || !addr.Is4() {
						continue
					}
					maskBits := 24
					if addr.IsLoopback() {
						maskBits = 8
					}
					for j := i + 2; j < len(fields); j++ {
						if fields[j] == "netmask" && j+1 < len(fields) {
							maskBits = parseIfconfigNetmaskBits(fields[j+1])
							break
						} else if strings.HasPrefix(fields[j], "Mask:") {
							maskBits = parseIfconfigNetmaskBits(fields[j])
							break
						}
					}
					cur.IPv4s = append(cur.IPv4s, fmt.Sprintf("%s/%d", addr.String(), maskBits))
				case "inet6":
					if i+1 >= len(fields) {
						continue
					}
					ipToken := fields[i+1]
					if ipToken == "addr:" && i+2 < len(fields) {
						ipToken = fields[i+2]
					}
					ipStr, pfxPart, hasSlash := strings.Cut(ipToken, "/")
					if pct := strings.IndexByte(ipStr, '%'); pct >= 0 {
						ipStr = ipStr[:pct]
					}
					addr, err := netip.ParseAddr(ipStr)
					if err != nil || !addr.Is6() {
						continue
					}
					maskBits := 64
					if hasSlash {
						if b, bErr := strconv.Atoi(pfxPart); bErr == nil && b >= 0 && b <= 128 {
							maskBits = b
						}
					} else {
						for j := i + 2; j < len(fields)-1; j++ {
							if fields[j] == "prefixlen" {
								if b, bErr := strconv.Atoi(fields[j+1]); bErr == nil && b >= 0 && b <= 128 {
									maskBits = b
								}
								break
							}
						}
					}
					cur.IPv6s = append(cur.IPv6s, fmt.Sprintf("%s/%d", addr.String(), maskBits))
				case "ether", "HWaddr", "lladdr":
					if i+1 < len(fields) {
						if normMAC := normalizeMACString(fields[i+1]); normMAC != "" {
							cur.MAC = normMAC
						}
					}
				}
			}
		}
	}
	if cur != nil {
		cur.Type = classifyNIC(*cur)
		out = append(out, *cur)
	}
	return out
}

// applyNetstatIBNCounters merges cumulative per-interface RX/TX byte counters from
// macOS/BSD `netstat -ibn` (`<Link#N>` rows) into nics so live throughput deltas work.
func applyNetstatIBNCounters(nics []NICInfo, raw string) {
	if len(nics) == 0 || strings.TrimSpace(raw) == "" {
		return
	}
	ibIdx, obIdx := -1, -1
	rxByNIC := map[string]uint64{}
	txByNIC := map[string]uint64{}

	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 7 {
			continue
		}
		if strings.EqualFold(fields[0], "Name") {
			// Measure Ibytes and Obytes offsets from the right of the header because
			// interfaces without a MAC address omit the Address column token.
			for idx, h := range fields {
				if strings.EqualFold(h, "Ibytes") {
					ibIdx = len(fields) - idx
				} else if strings.EqualFold(h, "Obytes") {
					obIdx = len(fields) - idx
				}
			}
			continue
		}
		if !strings.HasPrefix(fields[2], "<Link#") {
			continue
		}
		name := strings.TrimSuffix(fields[0], "*")
		rOffI, rOffO := 5, 2
		if ibIdx > 0 && obIdx > 0 && len(fields) > ibIdx && len(fields) > obIdx {
			rOffI, rOffO = ibIdx, obIdx
		}
		if len(fields) <= rOffI || len(fields) <= rOffO {
			continue
		}
		rx, err1 := strconv.ParseUint(fields[len(fields)-rOffI], 10, 64)
		tx, err2 := strconv.ParseUint(fields[len(fields)-rOffO], 10, 64)
		if err1 == nil && err2 == nil {
			if rx > rxByNIC[name] {
				rxByNIC[name] = rx
			}
			if tx > txByNIC[name] {
				txByNIC[name] = tx
			}
		}
	}
	for i := range nics {
		if rx, ok := rxByNIC[nics[i].Name]; ok && nics[i].RxBytes == 0 {
			nics[i].RxBytes = rx
		}
		if tx, ok := txByNIC[nics[i].Name]; ok && nics[i].TxBytes == 0 {
			nics[i].TxBytes = tx
		}
	}
}

type ipRouteJSONEntry struct {
	Dst      string `json:"dst"`
	Gateway  string `json:"gateway"`
	Dev      string `json:"dev"`
	Protocol string `json:"protocol"`
	Scope    string `json:"scope"`
	Metric   int    `json:"metric"`
	Table    string `json:"table"`
	PrefSrc  string `json:"prefsrc"`
	Type     string `json:"type"`
}

func parseIPRouteJSON(raw string, isV6 bool) ([]RouteEntry, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "[") {
		return nil, false
	}
	var entries []ipRouteJSONEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, false
	}
	out := make([]RouteEntry, 0, len(entries))
	for _, e := range entries {
		if e.Type == "local" || e.Type == "broadcast" || e.Type == "unreachable" || e.Type == "blackhole" {
			continue
		}
		if e.Table == "local" {
			continue
		}
		dst := strings.TrimSpace(e.Dst)
		if dst == "" {
			continue
		}
		if dst == "default" {
			if isV6 {
				dst = "::/0"
			} else {
				dst = "0.0.0.0/0"
			}
		} else if !strings.Contains(dst, "/") {
			if isV6 {
				dst += "/128"
			} else {
				dst += "/32"
			}
		}
		rawLine := dst
		if e.Gateway != "" {
			rawLine += " via " + e.Gateway
		}
		if e.Dev != "" {
			rawLine += " dev " + e.Dev
		}
		if e.Metric > 0 {
			rawLine += " metric " + strconv.Itoa(e.Metric)
		}
		out = append(out, RouteEntry{
			Dst:      dst,
			Gateway:  strings.TrimSpace(e.Gateway),
			Dev:      strings.TrimSpace(e.Dev),
			Protocol: strings.TrimSpace(e.Protocol),
			Scope:    strings.TrimSpace(e.Scope),
			Metric:   e.Metric,
			Table:    firstNonEmpty(e.Table, "main"),
			PrefSrc:  strings.TrimSpace(e.PrefSrc),
			IsIPv6:   isV6,
			RawLine:  rawLine,
		})
	}
	return out, true
}

func normalizeBSDRouteDest(dst string, flags string, genmask string, isV6 bool) (string, bool) {
	dst = strings.TrimSpace(dst)
	if dst == "" {
		return "", false
	}
	// Strip IPv6 scope zone inside prefix (e.g. "fe80::%en0/64" -> "fe80::/64", "fe80::1%en0" -> "fe80::1")
	if pct := strings.IndexByte(dst, '%'); pct >= 0 {
		if slash := strings.IndexByte(dst[pct:], '/'); slash >= 0 {
			dst = dst[:pct] + dst[pct+slash:]
		} else {
			dst = dst[:pct]
		}
	}
	if dst == "default" {
		if isV6 {
			return "::/0", true
		}
		return "0.0.0.0/0", true
	}
	if genmask != "" {
		if addr, err := netip.ParseAddr(dst); err == nil && addr.Is4() {
			if dst == "0.0.0.0" && genmask == "0.0.0.0" {
				return "0.0.0.0/0", true
			}
			bits := parseIfconfigNetmaskBits(genmask)
			return fmt.Sprintf("%s/%d", addr.String(), bits), true
		}
	}
	if strings.Contains(dst, "/") {
		base, bitsStr, _ := strings.Cut(dst, "/")
		if !isV6 && !strings.Contains(base, ":") {
			parts := strings.Split(base, ".")
			if len(parts) >= 1 && len(parts) <= 4 {
				allNum := true
				for _, pt := range parts {
					if !isAllDigits(pt) {
						allNum = false
						break
					}
				}
				if allNum {
					for len(parts) < 4 {
						parts = append(parts, "0")
					}
					base = strings.Join(parts, ".")
				}
			}
		}
		if pfx, err := netip.ParsePrefix(base + "/" + bitsStr); err == nil {
			if pfx.Addr().Is6() == isV6 {
				return pfx.Masked().String(), true
			}
		}
		return "", false
	}
	if addr, err := netip.ParseAddr(dst); err == nil {
		if addr.Is6() != isV6 {
			return "", false
		}
		if isV6 {
			if addr.IsUnspecified() {
				return "::/0", true
			}
			return addr.String() + "/128", true
		}
		if dst == "0.0.0.0" {
			return "0.0.0.0/0", true
		}
		if strings.Contains(flags, "H") {
			return addr.String() + "/32", true
		}
		if strings.HasSuffix(dst, ".0") {
			return addr.String() + "/24", true
		}
		return addr.String() + "/32", true
	}
	// BSD abbreviated IPv4 network destinations ("127", "169.254", "192.168.10")
	if !isV6 && !strings.Contains(dst, ":") {
		parts := strings.Split(dst, ".")
		if len(parts) >= 1 && len(parts) <= 3 {
			for _, pt := range parts {
				v, err := strconv.Atoi(pt)
				if err != nil || v < 0 || v > 255 {
					return "", false
				}
			}
			bits := len(parts) * 8
			for len(parts) < 4 {
				parts = append(parts, "0")
			}
			if pfx, err := netip.ParsePrefix(fmt.Sprintf("%s/%d", strings.Join(parts, "."), bits)); err == nil {
				return pfx.String(), true
			}
		}
	}
	return "", false
}

func looksLikeMACToken(s string) bool {
	if strings.Count(s, ":") != 5 {
		return false
	}
	for _, part := range strings.Split(s, ":") {
		if len(part) == 0 || len(part) > 2 {
			return false
		}
		if _, err := strconv.ParseUint(part, 16, 8); err != nil {
			return false
		}
	}
	return true
}

func normalizeMACString(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	if !looksLikeMACToken(s) {
		return ""
	}
	parts := strings.Split(s, ":")
	for i, pt := range parts {
		if len(pt) == 1 {
			parts[i] = "0" + pt
		}
	}
	return strings.Join(parts, ":")
}

func parseNetstatRouteFallback(raw string, isV6 bool) []RouteEntry {
	var out []RouteEntry
	isLinuxGenmask := false
	netifCol := -1
	inOtherFamily := false

	for _, line := range strings.Split(raw, "\n") {
		tr := strings.TrimSpace(line)
		if tr == "" {
			continue
		}
		if tr == "Internet:" {
			inOtherFamily = isV6
			continue
		}
		if tr == "Internet6:" {
			inOtherFamily = !isV6
			continue
		}
		if inOtherFamily {
			continue
		}
		fields := strings.Fields(tr)
		if len(fields) < 4 {
			continue
		}
		if fields[0] == "Destination" {
			isLinuxGenmask = false
			netifCol = -1
			for idx, h := range fields {
				if h == "Genmask" {
					isLinuxGenmask = true
				} else if h == "Netif" || h == "Iface" || h == "Interface" {
					netifCol = idx
				}
			}
			continue
		}
		if fields[0] == "Kernel" || fields[0] == "Routing" || fields[0] == "Internet:" || fields[0] == "Internet6:" {
			continue
		}

		var dstRaw, gwRaw, genmask, flags, dev string
		if isLinuxGenmask || (netifCol < 0 && len(fields) >= 8 && net.ParseIP(fields[2]) != nil) {
			if len(fields) < 8 {
				continue
			}
			dstRaw = fields[0]
			gwRaw = fields[1]
			genmask = fields[2]
			flags = fields[3]
			dev = fields[len(fields)-1]
		} else {
			// BSD / macOS `netstat -rn`: Destination Gateway Flags [Refs Use] Netif [Expire]
			dstRaw = fields[0]
			gwRaw = fields[1]
			flags = fields[2]
			if netifCol >= 3 && netifCol < len(fields) {
				dev = fields[netifCol]
			} else if len(fields) == 4 {
				dev = fields[3]
			} else if len(fields) == 5 {
				if fields[4] == "!" || isAllDigits(fields[4]) {
					dev = fields[3]
				} else {
					dev = fields[4]
				}
			} else if len(fields) >= 6 {
				last := fields[len(fields)-1]
				if last == "!" || isAllDigits(last) {
					dev = fields[len(fields)-2]
				} else {
					dev = last
				}
			}
		}

		if !strings.Contains(flags, "U") || strings.ContainsAny(flags, "BRW") {
			continue
		}
		// Skip BSD ARP/NDP L2 neighbor clone rows embedded inside `netstat -rn`
		if looksLikeMACToken(gwRaw) {
			continue
		}

		dst, ok := normalizeBSDRouteDest(dstRaw, flags, genmask, isV6)
		if !ok {
			continue
		}

		gw := gwRaw
		if pct := strings.IndexByte(gw, '%'); pct >= 0 {
			gw = gw[:pct]
		}
		if gw == "0.0.0.0" || gw == "::" || gw == "*" || strings.HasPrefix(gw, "link#") || !strings.Contains(flags, "G") {
			gw = ""
		} else if gwAddr, err := netip.ParseAddr(gw); err != nil || gwAddr.IsLoopback() {
			gw = ""
		}

		out = append(out, RouteEntry{
			Dst:     dst,
			Gateway: gw,
			Dev:     dev,
			Table:   "main",
			IsIPv6:  isV6,
			RawLine: strings.Join(fields, " "),
		})
	}
	return out
}

type ipNeighJSONEntry struct {
	Dst    string   `json:"dst"`
	Dev    string   `json:"dev"`
	LLAddr string   `json:"lladdr"`
	State  []string `json:"state"`
}

func parseIPNeighJSON(raw string) ([]NeighborEntry, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "[") {
		return nil, false
	}
	var entries []ipNeighJSONEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, false
	}
	out := make([]NeighborEntry, 0, len(entries))
	for _, e := range entries {
		if e.Dst == "" || e.LLAddr == "" {
			continue
		}
		out = append(out, NeighborEntry{
			Dst:    strings.TrimSpace(e.Dst),
			Dev:    strings.TrimSpace(e.Dev),
			LLAddr: strings.ToLower(strings.TrimSpace(e.LLAddr)),
			State:  strings.Join(e.State, ","),
		})
	}
	return out, true
}

func parseArpFallback(raw string) []NeighborEntry {
	var out []NeighborEntry
	for _, line := range strings.Split(raw, "\n") {
		// Linux & macOS/BSD: ? (10.10.0.254) at ac:1f:6b:99:0:fe on en0 ifscope [ethernet]
		s1 := strings.IndexByte(line, '(')
		s2 := strings.IndexByte(line, ')')
		if s1 < 0 || s2 <= s1 {
			continue
		}
		ip := strings.TrimSpace(line[s1+1 : s2])
		if _, err := netip.ParseAddr(ip); err != nil {
			continue
		}
		fields := strings.Fields(line[s2+1:])
		var mac, dev string
		for i := 0; i < len(fields); i++ {
			if fields[i] == "at" && i+1 < len(fields) {
				mac = normalizeMACString(fields[i+1])
			} else if fields[i] == "on" && i+1 < len(fields) {
				dev = fields[i+1]
			}
		}
		if ip != "" && mac != "" {
			out = append(out, NeighborEntry{Dst: ip, Dev: dev, LLAddr: mac})
		}
	}
	return out
}

// parseProcRouteFallback parses Linux /proc/net/route hex entries when ip and netstat are unavailable.
func parseProcRouteFallback(raw string) []RouteEntry {
	lines := strings.Split(raw, "\n")
	if len(lines) < 2 || !strings.Contains(lines[0], "Iface") || !strings.Contains(lines[0], "Destination") {
		return nil
	}
	var out []RouteEntry
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		dev := fields[0]
		dstIP, okDst := parseProcHexIPv4(fields[1])
		gwIP, okGW := parseProcHexIPv4(fields[2])
		flags, errF := strconv.ParseUint(fields[3], 16, 32)
		metric, _ := strconv.Atoi(fields[6])
		maskIP, okMask := parseProcHexIPv4(fields[7])
		if !okDst || !okGW || !okMask || errF != nil || (flags&0x1) == 0 {
			continue
		}
		maskBytes := net.IPMask(net.ParseIP(maskIP).To4())
		ones, _ := maskBytes.Size()
		dst := fmt.Sprintf("%s/%d", dstIP, ones)
		gw := gwIP
		if gw == "0.0.0.0" || (flags&0x2) == 0 {
			gw = ""
		}
		rawLine := dst
		if gw != "" {
			rawLine += " via " + gw
		}
		rawLine += " dev " + dev
		if metric > 0 {
			rawLine += fmt.Sprintf(" metric %d", metric)
		}
		out = append(out, RouteEntry{
			Dst:     dst,
			Gateway: gw,
			Dev:     dev,
			Metric:  metric,
			Table:   "main",
			RawLine: rawLine,
		})
	}
	return out
}

// parseProcArpFallback parses Linux /proc/net/arp when ip neigh and arp -an are unavailable.
func parseProcArpFallback(raw string) []NeighborEntry {
	lines := strings.Split(raw, "\n")
	if len(lines) < 2 || !strings.Contains(lines[0], "HW address") {
		return nil
	}
	var out []NeighborEntry
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		ip := fields[0]
		mac := strings.ToLower(fields[3])
		dev := fields[5]
		if ip != "" && mac != "" && mac != "00:00:00:00:00:00" {
			out = append(out, NeighborEntry{Dst: ip, Dev: dev, LLAddr: mac, State: "REACHABLE"})
		}
	}
	return out
}

type procFDInfo struct {
	PID     int
	Process string
}

type rawSocketRow struct {
	Proto      string
	State      string
	LocalIP    string
	LocalPort  int
	RemoteIP   string
	RemotePort int
	PID        int
	Process    string
	IsListen   bool
}

func parseProcFDMap(raw string) map[string]procFDInfo {
	out := map[string]procFDInfo{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, " ", 3)
		if len(parts) < 2 {
			continue
		}
		ino := strings.TrimSpace(parts[0])
		pid, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if ino == "" || err != nil || pid <= 0 {
			continue
		}
		comm := ""
		if len(parts) >= 3 {
			comm = strings.TrimSpace(parts[2])
		}
		out[ino] = procFDInfo{PID: pid, Process: comm}
	}
	return out
}

func parseProcHexIPv4(hexStr string) (string, bool) {
	if len(hexStr) != 8 {
		return "", false
	}
	v, err := strconv.ParseUint(hexStr, 16, 32)
	if err != nil {
		return "", false
	}
	return fmt.Sprintf("%d.%d.%d.%d", byte(v), byte(v>>8), byte(v>>16), byte(v>>24)), true
}

func parseProcHexIPv6(hexStr string) (string, bool) {
	if len(hexStr) != 32 {
		return "", false
	}
	var b [16]byte
	for w := 0; w < 4; w++ {
		v, err := strconv.ParseUint(hexStr[w*8:(w+1)*8], 16, 32)
		if err != nil {
			return "", false
		}
		b[w*4+0] = byte(v)
		b[w*4+1] = byte(v >> 8)
		b[w*4+2] = byte(v >> 16)
		b[w*4+3] = byte(v >> 24)
	}
	ip := net.IP(b[:])
	if v4 := ip.To4(); v4 != nil {
		return v4.String(), true
	}
	return ip.String(), true
}

func parseProcHexAddrPort(tok string, isV6 bool) (string, int, bool) {
	ipHex, portHex, ok := strings.Cut(strings.TrimSpace(tok), ":")
	if !ok {
		return "", 0, false
	}
	portVal, err := strconv.ParseUint(portHex, 16, 16)
	if err != nil {
		return "", 0, false
	}
	if isV6 {
		ip, okIP := parseProcHexIPv6(ipHex)
		return ip, int(portVal), okIP
	}
	ip, okIP := parseProcHexIPv4(ipHex)
	return ip, int(portVal), okIP
}

func decodeProcTCPState(hexState string) string {
	switch strings.ToUpper(strings.TrimSpace(hexState)) {
	case "01":
		return "ESTAB"
	case "02":
		return "SYN-SENT"
	case "03":
		return "SYN-RECV"
	case "04":
		return "FIN-WAIT-1"
	case "05":
		return "FIN-WAIT-2"
	case "06":
		return "TIME-WAIT"
	case "07":
		return "CLOSE"
	case "08":
		return "CLOSE-WAIT"
	case "09":
		return "LAST-ACK"
	case "0A":
		return "LISTEN"
	case "0B":
		return "CLOSING"
	default:
		return "UNKNOWN"
	}
}

func parseProcNetSockets(raw string, fdMap map[string]procFDInfo) []rawSocketRow {
	var rows []rawSocketRow
	curProto := ""
	curV6 := false
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		switch trimmed {
		case "__TCP4__":
			curProto, curV6 = "tcp", false
			continue
		case "__TCP6__":
			curProto, curV6 = "tcp", true
			continue
		case "__UDP4__":
			curProto, curV6 = "udp", false
			continue
		case "__UDP6__":
			curProto, curV6 = "udp", true
			continue
		}
		if curProto == "" || strings.HasPrefix(trimmed, "sl ") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 10 {
			continue
		}
		localIP, localPort, okL := parseProcHexAddrPort(fields[1], curV6)
		remoteIP, remotePort, okR := parseProcHexAddrPort(fields[2], curV6)
		if !okL || !okR {
			continue
		}
		state := decodeProcTCPState(fields[3])
		if curProto == "udp" && state == "CLOSE" {
			state = "UNCONN"
		}
		ino := fields[9]
		var pid int
		var proc string
		if info, ok := fdMap[ino]; ok {
			pid = info.PID
			proc = info.Process
		}
		isListen := state == "LISTEN" || (curProto == "udp" && (remotePort == 0 || remoteIP == "0.0.0.0" || remoteIP == "::"))
		rows = append(rows, rawSocketRow{
			Proto:      curProto,
			State:      state,
			LocalIP:    localIP,
			LocalPort:  localPort,
			RemoteIP:   remoteIP,
			RemotePort: remotePort,
			PID:        pid,
			Process:    proc,
			IsListen:   isListen,
		})
	}
	return rows
}

func normalizeSocketState(st string) string {
	switch st {
	case "ESTAB", "ESTABLISHED":
		return "ESTAB"
	case "LISTEN", "LISTENING":
		return "LISTEN"
	case "UNCONN":
		return "UNCONN"
	case "TIME-WAIT", "TIME_WAIT":
		return "TIME-WAIT"
	case "CLOSE-WAIT", "CLOSE_WAIT":
		return "CLOSE-WAIT"
	case "CLOSE", "CLOSED":
		return "CLOSE"
	}
	switch strings.ToUpper(strings.TrimSpace(st)) {
	case "ESTABLISHED", "ESTAB":
		return "ESTAB"
	case "LISTEN", "LISTENING":
		return "LISTEN"
	case "TIME_WAIT", "TIME-WAIT":
		return "TIME-WAIT"
	case "CLOSE_WAIT", "CLOSE-WAIT":
		return "CLOSE-WAIT"
	case "SYN_SENT", "SYN-SENT":
		return "SYN-SENT"
	case "SYN_RECV", "SYN-RECV", "SYN_RCVD":
		return "SYN-RECV"
	case "FIN_WAIT1", "FIN_WAIT_1", "FIN-WAIT-1":
		return "FIN-WAIT-1"
	case "FIN_WAIT2", "FIN_WAIT_2", "FIN-WAIT-2":
		return "FIN-WAIT-2"
	case "LAST_ACK", "LAST-ACK":
		return "LAST-ACK"
	case "CLOSE", "CLOSED":
		return "CLOSE"
	default:
		return strings.ToUpper(strings.TrimSpace(st))
	}
}

func parseNetstatProcess(tok string) (string, int) {
	tok = strings.TrimSpace(tok)
	if tok == "" || tok == "-" {
		return "", 0
	}
	pidStr, proc, ok := strings.Cut(tok, "/")
	if !ok {
		return "", 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(pidStr))
	if err != nil || pid <= 0 {
		return "", 0
	}
	proc = strings.TrimSpace(proc)
	if colon := strings.IndexByte(proc, ':'); colon > 0 {
		proc = strings.TrimSpace(proc[:colon])
	}
	return proc, pid
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// parseDarwinNetstatVerboseProc extracts (processName, pid) from the tail tokens after
// `rhiwat shiwat` in macOS `netstat -anv` output. Handles both modern macOS `procname:pid`
// (including multi-word process names with spaces like `Google Chrome He:4821`) and older
// macOS bare numeric `pid` columns.
func parseDarwinNetstatVerboseProc(tail []string) (string, int) {
	if len(tail) == 0 {
		return "", 0
	}
	maxScan := len(tail)
	if maxScan > 6 {
		maxScan = 6
	}
	for k := 0; k < maxScan; k++ {
		tok := tail[k]
		if colon := strings.LastIndexByte(tok, ':'); colon >= 0 {
			pidPart := tok[colon+1:]
			if isAllDigits(pidPart) {
				pid, _ := strconv.Atoi(pidPart)
				var nameParts []string
				for j := 0; j < k; j++ {
					nameParts = append(nameParts, tail[j])
				}
				if colon > 0 {
					nameParts = append(nameParts, tok[:colon])
				}
				return strings.TrimSpace(strings.Join(nameParts, " ")), pid
			}
		}
	}
	if isAllDigits(tail[0]) {
		pid, _ := strconv.Atoi(tail[0])
		return "", pid
	}
	return "", 0
}

func parsePSCommMap(raw string) map[int]string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	out := make(map[int]string)
	for _, line := range strings.Split(raw, "\n") {
		tr := strings.TrimSpace(line)
		if tr == "" {
			continue
		}
		sp := strings.IndexAny(tr, " \t")
		if sp <= 0 {
			continue
		}
		pid, err := strconv.Atoi(tr[:sp])
		if err != nil || pid <= 0 {
			continue
		}
		comm := strings.TrimSpace(tr[sp+1:])
		if comm == "" {
			continue
		}
		base := path.Base(comm)
		if base != "" && base != "." && base != "/" {
			out[pid] = base
		}
	}
	return out
}

// splitFieldsStack tokenizes whitespace-delimited fields into a stack-backed array (spilling only if >16 fields)
// and returns the byte offset where field[6] starts so Linux ss process tails need no strings.Join allocation.
func splitFieldsStack(line string, buf *[16]string) ([]string, int) {
	fields := buf[:0]
	tail6Offset := -1
	i := 0
	n := len(line)
	for i < n {
		for i < n && (line[i] == ' ' || line[i] == '\t' || line[i] == '\r') {
			i++
		}
		if i >= n {
			break
		}
		if len(fields) == 6 && tail6Offset < 0 {
			tail6Offset = i
		}
		start := i
		for i < n && line[i] != ' ' && line[i] != '\t' && line[i] != '\r' {
			i++
		}
		fields = append(fields, line[start:i])
	}
	return fields, tail6Offset
}

func classifySocketProtoPrefix(tok string) (protoNorm string, isDualStack bool, ok bool) {
	if len(tok) < 3 {
		return "", false, false
	}
	c0, c1, c2 := tok[0]|0x20, tok[1]|0x20, tok[2]|0x20
	if c0 == 't' && c1 == 'c' && c2 == 'p' {
		return "tcp", len(tok) == 5 && tok[3] == '4' && tok[4] == '6', true
	}
	if c0 == 'u' && c1 == 'd' && c2 == 'p' {
		return "udp", len(tok) == 5 && tok[3] == '4' && tok[4] == '6', true
	}
	return "", false, false
}

func parseSSOrNetstatLines(raw string) []rawSocketRow {
	if raw == "" {
		return nil
	}
	estRows := strings.Count(raw, "\n") + 1
	rows := make([]rawSocketRow, 0, min(estRows, 4096))
	var fieldBuf [16]string

	pos := 0
	n := len(raw)
	for pos < n {
		nl := strings.IndexByte(raw[pos:], '\n')
		var line string
		if nl < 0 {
			line = raw[pos:]
			pos = n
		} else {
			line = raw[pos : pos+nl]
			pos += nl + 1
		}
		fields, tail6 := splitFieldsStack(line, &fieldBuf)
		if len(fields) < 5 {
			continue
		}
		// FreeBSD `sockstat -46`: USER COMMAND PID FD PROTO LOCAL_ADDRESS FOREIGN_ADDRESS
		if len(fields) >= 7 && isAllDigits(fields[2]) && isAllDigits(fields[3]) {
			if protoNorm, _, ok := classifySocketProtoPrefix(fields[4]); ok {
				pid, _ := strconv.Atoi(fields[2])
				procName := fields[1]
				localAddr, localPort := splitHostPortFlexible(fields[5])
				remoteAddr, remotePort := splitHostPortFlexible(fields[6])
				isWildRem := remotePort == 0 || remoteAddr == "*" || remoteAddr == "0.0.0.0" || remoteAddr == "::"
				state := "ESTAB"
				if isWildRem {
					if protoNorm == "tcp" {
						state = "LISTEN"
					} else {
						state = "UNCONN"
					}
				}
				rows = append(rows, rawSocketRow{
					Proto:      protoNorm,
					State:      state,
					LocalIP:    localAddr,
					LocalPort:  localPort,
					RemoteIP:   remoteAddr,
					RemotePort: remotePort,
					PID:        pid,
					Process:    procName,
					IsListen:   state == "LISTEN" || (protoNorm == "udp" && isWildRem),
				})
				continue
			}
		}

		protoNorm, isDualStackWildcard, okProto := classifySocketProtoPrefix(fields[0])
		if !okProto {
			continue
		}

		var state, localAddr, remoteAddr, procName string
		var localPort, remotePort, pid int

		if isAllDigits(fields[1]) && isAllDigits(fields[2]) {
			// Linux `netstat -tunap` OR macOS/BSD `netstat -anv` / `netstat -an`
			localAddr, localPort = splitHostPortFlexible(fields[3])
			remoteAddr, remotePort = splitHostPortFlexible(fields[4])
			if len(fields) >= 6 {
				if protoNorm == "udp" && len(fields) >= 8 && isAllDigits(fields[5]) && isAllDigits(fields[6]) {
					state = "UNCONN"
					if remotePort > 0 && remoteAddr != "*" && remoteAddr != "0.0.0.0" && remoteAddr != "::" {
						state = "ESTAB"
					}
					procName, pid = parseDarwinNetstatVerboseProc(fields[7:])
				} else if strings.Contains(fields[5], "/") || fields[5] == "-" {
					procName, pid = parseNetstatProcess(fields[5])
					state = "UNCONN"
				} else {
					state = normalizeSocketState(fields[5])
					if len(fields) >= 9 && isAllDigits(fields[6]) && isAllDigits(fields[7]) {
						procName, pid = parseDarwinNetstatVerboseProc(fields[8:])
					} else if len(fields) >= 7 {
						procName, pid = parseNetstatProcess(fields[6])
					}
				}
			} else if protoNorm == "udp" {
				state = "UNCONN"
				if remotePort > 0 && remoteAddr != "*" && remoteAddr != "0.0.0.0" && remoteAddr != "::" {
					state = "ESTAB"
				}
			}
		} else {
			// Linux `ss -tunapH`: Netid State Recv-Q Send-Q Local Peer [Process]
			if len(fields) < 6 {
				continue
			}
			state = normalizeSocketState(fields[1])
			localAddr, localPort = splitHostPortFlexible(fields[4])
			remoteAddr, remotePort = splitHostPortFlexible(fields[5])
			if tail6 >= 0 {
				procName, pid = parseSSProcess(line[tail6:])
			}
		}

		isListen := state == "LISTEN" || (protoNorm == "udp" && (remotePort == 0 || remoteAddr == "*" || remoteAddr == "0.0.0.0" || remoteAddr == "::"))
		if isDualStackWildcard && isListen && (localAddr == "*" || localAddr == "0.0.0.0" || localAddr == "::") {
			rows = append(rows,
				rawSocketRow{
					Proto: protoNorm, State: state, LocalIP: "0.0.0.0", LocalPort: localPort,
					RemoteIP: remoteAddr, RemotePort: remotePort, PID: pid, Process: procName, IsListen: true,
				},
				rawSocketRow{
					Proto: protoNorm, State: state, LocalIP: "::", LocalPort: localPort,
					RemoteIP: remoteAddr, RemotePort: remotePort, PID: pid, Process: procName, IsListen: true,
				},
			)
			continue
		}
		rows = append(rows, rawSocketRow{
			Proto:      protoNorm,
			State:      state,
			LocalIP:    localAddr,
			LocalPort:  localPort,
			RemoteIP:   remoteAddr,
			RemotePort: remotePort,
			PID:        pid,
			Process:    procName,
			IsListen:   isListen,
		})
	}
	return rows
}

func normalizeWildcardIP(ip string) string {
	ip = strings.TrimSpace(ip)
	if ip == "*" || ip == "" {
		return "0.0.0.0"
	}
	return ip
}

type socketDedupKey struct {
	proto    string
	lip      string
	rip      string
	lport    int
	rport    int
	isListen bool
}

type protoPortKey struct {
	proto string
	port  int
}

type wildcardListenKey struct {
	nic   string
	proto string
	port  int
}

func makeSocketDedupKey(r rawSocketRow) socketDedupKey {
	lip := normalizeWildcardIP(r.LocalIP)
	if r.IsListen {
		return socketDedupKey{proto: r.Proto, lip: lip, lport: r.LocalPort, isListen: true}
	}
	return socketDedupKey{
		proto: r.Proto,
		lip:   lip,
		rip:   normalizeWildcardIP(r.RemoteIP),
		lport: r.LocalPort,
		rport: r.RemotePort,
	}
}

func parseSockets(raw string, nics []NICInfo) ([]SocketConn, []SocketListener) {
	return parseSocketsWithProc(raw, "", "", nics)
}

func parseSocketsWithProc(ssRaw, procNetRaw, procFDRaw string, nics []NICInfo) ([]SocketConn, []SocketListener) {
	return parseSocketsWithProcAndPS(ssRaw, procNetRaw, procFDRaw, "", nics)
}

func parseSocketsWithProcAndPS(ssRaw, procNetRaw, procFDRaw, psRaw string, nics []NICInfo) ([]SocketConn, []SocketListener) {
	idx := newSnapshotRouteIndex(nics, nil, nil)
	return parseSocketsWithProcAndPSIndexed(ssRaw, procNetRaw, procFDRaw, psRaw, idx)
}

func parseSocketsWithProcAndPSIndexed(ssRaw, procNetRaw, procFDRaw, psRaw string, routeIdx *snapshotRouteIndex) ([]SocketConn, []SocketListener) {
	ssRows := parseSSOrNetstatLines(ssRaw)
	if psRaw != "" {
		psMap := parsePSCommMap(psRaw)
		if len(psMap) > 0 {
			for i := range ssRows {
				if ssRows[i].PID > 0 {
					if fullComm, ok := psMap[ssRows[i].PID]; ok && fullComm != "" {
						if ssRows[i].Process == "" || len(ssRows[i].Process) >= 15 {
							ssRows[i].Process = fullComm
						}
					}
				}
			}
		}
	}

	var procRows []rawSocketRow
	if procNetRaw != "" {
		fdMap := parseProcFDMap(procFDRaw)
		procRows = parseProcNetSockets(procNetRaw, fdMap)
	}

	// Merge ss/netstat rows with /proc/net/* rows using a zero-allocation struct map key.
	totalRaw := len(ssRows) + len(procRows)
	merged := make([]rawSocketRow, 0, totalRaw)
	byKey := make(map[socketDedupKey]int, totalRaw)
	for _, r := range ssRows {
		k := makeSocketDedupKey(r)
		if idx, ok := byKey[k]; ok {
			if merged[idx].Process == "" && r.Process != "" {
				merged[idx].Process = r.Process
				merged[idx].PID = r.PID
			}
			continue
		}
		byKey[k] = len(merged)
		merged = append(merged, r)
	}
	for _, r := range procRows {
		k := makeSocketDedupKey(r)
		if idx, ok := byKey[k]; ok {
			if merged[idx].Process == "" && r.Process != "" {
				merged[idx].Process = r.Process
				merged[idx].PID = r.PID
			} else if merged[idx].PID == 0 && r.PID > 0 {
				merged[idx].PID = r.PID
			}
			continue
		}
		byKey[k] = len(merged)
		merged = append(merged, r)
	}

	// Pass 1: collect all listeners, merge dual-stack wildcards (0.0.0.0 + ::), and index listening ports.
	listeners := make([]SocketListener, 0, min(len(merged), 64))
	listeningPorts := make(map[protoPortKey]bool, 32)
	listeningProc := make(map[protoPortKey]procFDInfo, 32)
	wildcardListenerIdx := make(map[wildcardListenKey]int, 32)

	for _, r := range merged {
		if !r.IsListen || r.LocalPort <= 0 {
			continue
		}
		pk := protoPortKey{proto: r.Proto, port: r.LocalPort}
		listeningPorts[pk] = true
		if r.Process != "" && listeningProc[pk].Process == "" {
			listeningProc[pk] = procFDInfo{PID: r.PID, Process: r.Process}
		}
		nicName, exp := routeIdx.resolveListenerBinding(r.LocalIP)
		isWildcard := r.LocalIP == "0.0.0.0" || r.LocalIP == "::" || r.LocalIP == "*" || r.LocalIP == ""
		if isWildcard {
			wk := wildcardListenKey{nic: nicName, proto: r.Proto, port: r.LocalPort}
			if idx, exists := wildcardListenerIdx[wk]; exists {
				if listeners[idx].BindIP != r.LocalIP && !strings.Contains(listeners[idx].BindIP, "/") {
					listeners[idx].BindIP = "0.0.0.0 / ::"
				}
				if listeners[idx].Process == "" && r.Process != "" {
					listeners[idx].Process = r.Process
					listeners[idx].PID = r.PID
					listeners[idx].L7Proto = InferL7Protocol(r.Proto, r.LocalPort, r.Process)
				}
				continue
			}
			wildcardListenerIdx[wk] = len(listeners)
		}
		listeners = append(listeners, SocketListener{
			Proto:    r.Proto,
			BindIP:   r.LocalIP,
			Port:     r.LocalPort,
			NIC:      nicName,
			Exposure: exp,
			PID:      r.PID,
			Process:  r.Process,
			L7Proto:  InferL7Protocol(r.Proto, r.LocalPort, r.Process),
		})
	}

	// Pass 2: classify all active connections with full knowledge of listening ports & processes.
	conns := make([]SocketConn, 0, len(merged))
	for _, r := range merged {
		if r.IsListen {
			continue
		}
		if r.State == "TIME-WAIT" || r.State == "CLOSE" {
			continue
		}
		if r.RemoteIP == "" || r.RemoteIP == "*" || r.RemoteIP == "0.0.0.0" || r.RemoteIP == "::" || r.RemotePort <= 0 {
			continue
		}
		pk := protoPortKey{proto: r.Proto, port: r.LocalPort}
		dir := DirOutbound
		if listeningPorts[pk] || (r.LocalPort < 1024 && r.RemotePort >= 1024) {
			dir = DirInbound
		}
		procName := r.Process
		pid := r.PID
		if dir == DirInbound && procName == "" {
			if lp, ok := listeningProc[pk]; ok {
				procName = lp.Process
				if pid == 0 {
					pid = lp.PID
				}
			}
		}
		svcPort := r.RemotePort
		if dir == DirInbound {
			svcPort = r.LocalPort
		}
		conns = append(conns, SocketConn{
			Proto:      r.Proto,
			Direction:  dir,
			LocalIP:    r.LocalIP,
			LocalPort:  r.LocalPort,
			RemoteIP:   r.RemoteIP,
			RemotePort: r.RemotePort,
			State:      r.State,
			PID:        pid,
			Process:    procName,
			L7Proto:    InferL7Protocol(r.Proto, svcPort, procName),
		})
	}
	return conns, listeners
}

func cleanSocketHostToken(host string) string {
	host = strings.TrimSpace(host)
	if len(host) > 0 && host[0] == '[' {
		host = host[1:]
	}
	if len(host) > 0 && host[len(host)-1] == ']' {
		host = host[:len(host)-1]
	}
	if len(host) > 7 && strings.HasPrefix(host, "::ffff:") {
		host = host[7:]
	}
	if pct := strings.IndexByte(host, '%'); pct >= 0 {
		host = host[:pct]
	}
	return host
}

func parsePortToken(portStr string) (int, bool) {
	if portStr == "*" {
		return 0, true
	}
	if len(portStr) == 0 || len(portStr) > 5 {
		return 0, false
	}
	v := 0
	for i := 0; i < len(portStr); i++ {
		c := portStr[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	if v > 65535 {
		return 0, false
	}
	return v, true
}

func splitHostPortFlexible(tok string) (string, int) {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return "", 0
	}
	// Fast path for standard IPv4:port or *:port (single ':', no '['): avoids netip.ParseAddr failure overhead.
	if tok[0] != '[' {
		firstColon := strings.IndexByte(tok, ':')
		if firstColon > 0 {
			lastColon := strings.LastIndexByte(tok, ':')
			if firstColon == lastColon {
				if p, ok := parsePortToken(tok[firstColon+1:]); ok {
					host := tok[:firstColon]
					if pct := strings.IndexByte(host, '%'); pct >= 0 {
						host = host[:pct]
					}
					return host, p
				}
			}
		}
	}

	// 1. Bracketed IPv6: [::1]:8080 or [fe80::1%en0]:53
	if tok[0] == '[' {
		if closeIdx := strings.IndexByte(tok, ']'); closeIdx > 0 {
			host := cleanSocketHostToken(tok[1:closeIdx])
			rest := tok[closeIdx+1:]
			if strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, ".") {
				if p, ok := parsePortToken(rest[1:]); ok {
					return host, p
				}
			}
			return host, 0
		}
	}

	// 2. Bare valid IP without port (e.g. "192.168.10.6" or "::1")
	cleanedWhole := cleanSocketHostToken(tok)
	if _, err := netip.ParseAddr(cleanedWhole); err == nil {
		return cleanedWhole, 0
	}

	lastColon := strings.LastIndexByte(tok, ':')
	lastDot := strings.LastIndexByte(tok, '.')

	// 3. BSD/macOS dot-separated host.port
	if lastDot >= 0 && lastDot > lastColon {
		if p, ok := parsePortToken(tok[lastDot+1:]); ok {
			candHost := cleanSocketHostToken(tok[:lastDot])
			if candHost == "*" || candHost == "" {
				return "*", p
			}
			if _, err := netip.ParseAddr(candHost); err == nil {
				return candHost, p
			}
		}
	}

	// 4. Linux / Windows colon-separated host:port ("10.0.0.1:22", "0.0.0.0:*", ":::22", "::ffff:10.0.0.1:443")
	if lastColon >= 0 {
		host := cleanSocketHostToken(tok[:lastColon])
		portStr := tok[lastColon+1:]
		if p, ok := parsePortToken(portStr); ok {
			return host, p
		}
		p, _ := strconv.Atoi(portStr)
		return host, p
	}

	// 5. Fallback for non-numeric service name suffix in BSD `netstat -a`
	if lastDot > 0 {
		candHost := cleanSocketHostToken(tok[:lastDot])
		svc := strings.ToLower(tok[lastDot+1:])
		svcPort := wellKnownServicePort(svc)
		if candHost == "localhost" {
			return "127.0.0.1", svcPort
		}
		if candHost == "*" || candHost == "" {
			return "*", svcPort
		}
		if _, err := netip.ParseAddr(candHost); err == nil {
			return candHost, svcPort
		}
	}
	return tok, 0
}

func wellKnownServicePort(svc string) int {
	switch svc {
	case "ssh":
		return 22
	case "domain", "dns":
		return 53
	case "http":
		return 80
	case "https":
		return 443
	case "mdns":
		return 5353
	case "ipp":
		return 631
	case "microsoft-ds", "smb":
		return 445
	case "rfb", "vnc":
		return 5900
	default:
		return 0
	}
}

func parseSSProcess(tail string) (string, int) {
	var proc string
	var pid int
	if q1 := strings.IndexByte(tail, '"'); q1 >= 0 {
		if q2 := strings.IndexByte(tail[q1+1:], '"'); q2 > 0 {
			proc = tail[q1+1 : q1+1+q2]
		}
	}
	if pIdx := strings.Index(tail, "pid="); pIdx >= 0 {
		rest := tail[pIdx+4:]
		i := 0
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			pid = pid*10 + int(rest[i]-'0')
			i++
		}
	}
	return proc, pid
}

func loopbackNICName(nics []NICInfo) string {
	for _, n := range nics {
		if n.Type == NICTypeLoopback {
			return n.Name
		}
	}
	return "lo"
}

func firstNonLoopbackNIC(nics []NICInfo) string {
	for _, n := range nics {
		if n.State == "UP" && (n.Type == NICTypeWAN || n.Type == NICTypeLAN) {
			return n.Name
		}
	}
	for _, n := range nics {
		if n.Type == NICTypeWAN || n.Type == NICTypeLAN {
			return n.Name
		}
	}
	for _, n := range nics {
		if n.Type != NICTypeLoopback && n.State == "UP" && (len(n.IPv4s) > 0 || len(n.IPv6s) > 0) {
			return n.Name
		}
	}
	for _, n := range nics {
		if n.Type != NICTypeLoopback {
			return n.Name
		}
	}
	if len(nics) > 0 {
		return nics[0].Name
	}
	return "eth0"
}

// InferL7Protocol maps well-known port numbers and process names to clean L7 protocol labels.
func InferL7Protocol(l4 string, port int, proc string) string {
	switch port {
	case 22:
		return "SSH"
	case 53:
		return "DNS"
	case 80, 8081:
		return "HTTP"
	case 443, 8443:
		return "HTTPS"
	case 5432:
		return "PostgreSQL"
	case 6379:
		return "Redis"
	case 3306:
		return "MySQL"
	case 9090, 9100:
		return "Metrics"
	case 51820:
		return "WireGuard"
	case 3389:
		return "RDP"
	case 5900:
		return "VNC"
	case 445:
		return "SMB"
	case 21118:
		return "MyDesk"
	case 8080, 50051:
		if proc != "" {
			lowProc := strings.ToLower(proc)
			if strings.Contains(lowProc, "grpc") || strings.Contains(lowProc, "gateway") || strings.Contains(lowProc, "worker") {
				return "gRPC"
			}
		}
		return "HTTP"
	}
	if proc != "" {
		lowProc := strings.ToLower(proc)
		switch {
		case strings.Contains(lowProc, "sshd"):
			return "SSH"
		case strings.Contains(lowProc, "postgres"):
			return "PostgreSQL"
		case strings.Contains(lowProc, "redis"):
			return "Redis"
		case strings.Contains(lowProc, "nginx"), strings.Contains(lowProc, "caddy"), strings.Contains(lowProc, "envoy"):
			return "HTTPS"
		case strings.Contains(lowProc, "prometheus"):
			return "Metrics"
		}
	}
	if l4 == "tcp" || l4 == "" {
		return "TCP"
	}
	if l4 == "udp" {
		return "UDP"
	}
	return strings.ToUpper(firstNonEmpty(l4, "TCP"))
}

// ResolveRouteForIP performs longest-prefix-match routing lookup (breaking ties by lowest metric).
func ResolveRouteForIP(ipStr string, routes []RouteEntry) (RouteEntry, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return RouteEntry{}, false
	}
	var best RouteEntry
	bestBits := -1
	bestMetric := int(^uint(0) >> 1)
	found := false

	for _, r := range routes {
		pfx, err := netip.ParsePrefix(r.Dst)
		if err != nil {
			continue
		}
		if pfx.Addr().Is4() != addr.Is4() {
			continue
		}
		if !pfx.Contains(addr) {
			continue
		}
		bits := pfx.Bits()
		if !found || bits > bestBits || (bits == bestBits && r.Metric < bestMetric) {
			best = r
			bestBits = bits
			bestMetric = r.Metric
			found = true
		}
	}
	return best, found
}

type localNICBinding struct {
	nicName string
	cidr    string
	nicType NICType
}

type neighDevDstKey struct {
	dev string
	dst string
}

type compiledRoute struct {
	pfx   netip.Prefix
	bits  int
	entry RouteEntry
}

// snapshotRouteIndex pre-compiles NIC bindings, pre-sorted longest-prefix-match IPv4/IPv6 FIB tables,
// and struct-keyed ARP/NDP neighbor maps once per snapshot so resolving hundreds of sockets allocates zero memory.
type snapshotRouteIndex struct {
	nicByName      map[string]NICInfo
	localByIP      map[string]localNICBinding
	neighByDevDst  map[neighDevDstKey]string
	neighByDst     map[string]string
	v4Routes       []compiledRoute
	v6Routes       []compiledRoute
	loopbackNIC    string
	hasLoopbackNIC bool
	firstNonLoNIC  string
	wildcardNIC    string
	wildcardExp    ExposureScope
}

func newSnapshotRouteIndex(nics []NICInfo, routes []RouteEntry, neighbors []NeighborEntry) *snapshotRouteIndex {
	idx := &snapshotRouteIndex{
		nicByName:     make(map[string]NICInfo, len(nics)),
		localByIP:     make(map[string]localNICBinding, len(nics)*2),
		neighByDevDst: make(map[neighDevDstKey]string, len(neighbors)),
		neighByDst:    make(map[string]string, len(neighbors)),
		loopbackNIC:   loopbackNICName(nics),
		firstNonLoNIC: firstNonLoopbackNIC(nics),
	}

	var wanUpNIC, wanAnyNIC string
	for _, n := range nics {
		idx.nicByName[n.Name] = n
		if n.Type == NICTypeWAN {
			if wanAnyNIC == "" {
				wanAnyNIC = n.Name
			}
			if n.State == "UP" && wanUpNIC == "" {
				wanUpNIC = n.Name
			}
		}
		for _, cidr := range n.IPv4s {
			nIP, _, _ := strings.Cut(cidr, "/")
			if _, exists := idx.localByIP[nIP]; !exists {
				idx.localByIP[nIP] = localNICBinding{nicName: n.Name, cidr: cidr, nicType: n.Type}
			}
		}
		for _, cidr := range n.IPv6s {
			nIP, _, _ := strings.Cut(cidr, "/")
			if _, exists := idx.localByIP[nIP]; !exists {
				idx.localByIP[nIP] = localNICBinding{nicName: n.Name, cidr: cidr, nicType: n.Type}
			}
		}
	}
	_, idx.hasLoopbackNIC = idx.nicByName[idx.loopbackNIC]

	switch {
	case wanUpNIC != "":
		idx.wildcardNIC, idx.wildcardExp = wanUpNIC, ExposurePublic
	case wanAnyNIC != "":
		idx.wildcardNIC, idx.wildcardExp = wanAnyNIC, ExposurePublic
	case idx.firstNonLoNIC != "" && idx.firstNonLoNIC != idx.loopbackNIC:
		idx.wildcardNIC, idx.wildcardExp = idx.firstNonLoNIC, ExposureLAN
	default:
		idx.wildcardNIC, idx.wildcardExp = idx.loopbackNIC, ExposureLoopback
	}

	for _, nb := range neighbors {
		idx.neighByDevDst[neighDevDstKey{dev: nb.Dev, dst: nb.Dst}] = nb.LLAddr
		if _, exists := idx.neighByDst[nb.Dst]; !exists {
			idx.neighByDst[nb.Dst] = nb.LLAddr
		}
	}

	if len(routes) > 0 {
		idx.v4Routes = make([]compiledRoute, 0, len(routes))
		idx.v6Routes = make([]compiledRoute, 0, 8)
		for _, r := range routes {
			pfx, err := netip.ParsePrefix(r.Dst)
			if err != nil {
				continue
			}
			cr := compiledRoute{pfx: pfx, bits: pfx.Bits(), entry: r}
			if pfx.Addr().Is4() {
				idx.v4Routes = append(idx.v4Routes, cr)
			} else {
				idx.v6Routes = append(idx.v6Routes, cr)
			}
		}
		sort.SliceStable(idx.v4Routes, func(i, j int) bool {
			if idx.v4Routes[i].bits != idx.v4Routes[j].bits {
				return idx.v4Routes[i].bits > idx.v4Routes[j].bits
			}
			return idx.v4Routes[i].entry.Metric < idx.v4Routes[j].entry.Metric
		})
		sort.SliceStable(idx.v6Routes, func(i, j int) bool {
			if idx.v6Routes[i].bits != idx.v6Routes[j].bits {
				return idx.v6Routes[i].bits > idx.v6Routes[j].bits
			}
			return idx.v6Routes[i].entry.Metric < idx.v6Routes[j].entry.Metric
		})
	}
	return idx
}

func (idx *snapshotRouteIndex) resolveListenerBinding(bindIP string) (string, ExposureScope) {
	ip := strings.TrimSpace(bindIP)
	if ip == "127.0.0.1" || ip == "::1" || strings.HasPrefix(ip, "127.") {
		return idx.loopbackNIC, ExposureLoopback
	}
	if ip == "0.0.0.0" || ip == "::" || ip == "*" || ip == "" {
		return idx.wildcardNIC, idx.wildcardExp
	}
	if b, ok := idx.localByIP[ip]; ok {
		switch b.nicType {
		case NICTypeWAN:
			return b.nicName, ExposurePublic
		case NICTypeLoopback:
			return b.nicName, ExposureLoopback
		default:
			return b.nicName, ExposureLAN
		}
	}
	if addr, err := netip.ParseAddr(ip); err == nil && isPublicIP(addr) {
		return idx.firstNonLoNIC, ExposurePublic
	}
	return idx.firstNonLoNIC, ExposureLAN
}

func (idx *snapshotRouteIndex) lookupAddrRoute(addr netip.Addr) (RouteEntry, bool) {
	table := idx.v4Routes
	if addr.Is6() {
		table = idx.v6Routes
	}
	for i := range table {
		if table[i].pfx.Contains(addr) {
			return table[i].entry, true
		}
	}
	return RouteEntry{}, false
}

func (idx *snapshotRouteIndex) resolveConn(c *SocketConn) {
	var localNIC, localCIDR string
	if lb, ok := idx.localByIP[c.LocalIP]; ok {
		localNIC = lb.nicName
		localCIDR = lb.cidr
	}

	remAddr, remErr := netip.ParseAddr(strings.TrimSpace(c.RemoteIP))
	if remErr == nil && remAddr.IsLoopback() && idx.hasLoopbackNIC {
		c.OutNIC = idx.loopbackNIC
		c.GatewayIP = ""
		if remAddr.Is6() {
			c.RouteCIDR = "::1/128"
		} else {
			c.RouteCIDR = "127.0.0.0/8"
		}
	}
	if c.OutNIC == "" && remErr == nil {
		if r, ok := idx.lookupAddrRoute(remAddr); ok {
			c.OutNIC = r.Dev
			c.GatewayIP = r.Gateway
			c.RouteCIDR = r.Dst
			c.RouteRaw = r.RawLine
			c.RouteMetric = r.Metric
		}
	}
	if c.Direction == DirInbound && localNIC != "" {
		c.OutNIC = localNIC
		if c.RouteCIDR == "" {
			c.RouteCIDR = localCIDR
		}
	} else if c.OutNIC == "" && localNIC != "" {
		c.OutNIC = localNIC
		c.RouteCIDR = localCIDR
	}
	if c.OutNIC == "" {
		c.OutNIC = idx.firstNonLoNIC
	}

	nic := idx.nicByName[c.OutNIC]
	switch {
	case c.GatewayIP != "":
		c.HopKind = HopKindGateway
		if mac := idx.neighByDevDst[neighDevDstKey{dev: c.OutNIC, dst: c.GatewayIP}]; mac != "" {
			c.GatewayMAC = mac
		} else {
			c.GatewayMAC = idx.neighByDst[c.GatewayIP]
		}
	case nic.Type == NICTypeWireGuard:
		c.HopKind = HopKindWGTunnel
	case nic.Type == NICTypeBridge:
		c.HopKind = HopKindBridge
	default:
		c.HopKind = HopKindOnLink
	}
}

func resolveListenerNICAndExposure(bindIP string, nics []NICInfo) (string, ExposureScope) {
	return newSnapshotRouteIndex(nics, nil, nil).resolveListenerBinding(bindIP)
}

func resolveConnectionRoute(c *SocketConn, nics []NICInfo, routes []RouteEntry, neighbors []NeighborEntry) {
	newSnapshotRouteIndex(nics, routes, neighbors).resolveConn(c)
}

// ============================================================================
// 8-Case Remote Packet Capture Privilege & Capability Matrix
// ============================================================================

func parseCapturePreflight(kv map[string]string, uid int, username string) CaptureCapability {
	capInfo := CaptureCapability{
		TcpdumpPath:    strings.TrimSpace(kv["TCPDUMP"]),
		TcpdumpVersion: parseTcpdumpVersionShort(kv["TDVER"]),
		UID:            uid,
		Username:       username,
		HasSudo:        kv["HAS_SUDO"] == "1",
		SudoNOPASSWD:   kv["SUDO_NOPASS"] == "1",
		NoNewPrivs:     kv["NNP"] == "1",
		DistroID:       strings.ToLower(strings.TrimSpace(kv["DISTRO"])),
	}
	capInfo.InstallHint = distroTcpdumpInstallCommand(capInfo.DistroID)

	getcapOut := strings.ToLower(kv["GETCAP"])
	capInfo.HasCapNetRaw = strings.Contains(getcapOut, "cap_net_raw") || kv["BPF_READ"] == "1"

	for _, g := range strings.Fields(kv["GROUPS"]) {
		lg := strings.ToLower(g)
		if lg == "pcap" || lg == "wireshark" || lg == "tcpdump" || (lg == "access_bpf" && kv["BPF_READ"] == "1") {
			capInfo.InCaptureGroup = true
			break
		}
	}

	// Evaluate the exact 8-case decision matrix
	switch {
	case capInfo.TcpdumpPath == "":
		capInfo.Mode = CaptureModeUnsupportedNoTool
		capInfo.Reason = "tcpdump is not installed on the remote host"
	case uid == 0:
		capInfo.Mode = CaptureModeDirectRoot
		capInfo.Reason = "Running as root (uid 0)"
	case capInfo.HasCapNetRaw || capInfo.InCaptureGroup:
		capInfo.Mode = CaptureModeDirectCap
		capInfo.Reason = "cap_net_raw / capture group ready (rootless)"
	case capInfo.HasSudo && capInfo.SudoNOPASSWD:
		capInfo.Mode = CaptureModeDirectSudoNOPASSWD
		capInfo.Reason = "Passwordless sudo available"
	case !capInfo.HasSudo:
		capInfo.Mode = CaptureModeUnsupportedNoSudo
		capInfo.Reason = "Non-root, no cap_net_raw, and sudo is not installed"
	case capInfo.NoNewPrivs:
		capInfo.Mode = CaptureModeUnsupportedNoPrivs
		capInfo.Reason = "Kernel NoNewPrivs=1 blocks privilege elevation"
	default:
		capInfo.Mode = CaptureModeNeedsSudoPassword
		capInfo.Reason = "Requires sudo elevation or least-privilege setcap"
	}
	return capInfo
}

func parseTcpdumpVersionShort(line string) string {
	line = strings.TrimSpace(line)
	if line == "" {
		return ""
	}
	fields := strings.Fields(line)
	for i := 0; i < len(fields)-1; i++ {
		if strings.EqualFold(fields[i], "version") {
			return fields[i+1]
		}
	}
	if len(fields) >= 2 {
		return fields[1]
	}
	return line
}

func distroTcpdumpInstallCommand(distro string) string {
	switch distro {
	case "ubuntu", "debian", "kali", "raspbian", "linuxmint", "pop":
		return "sudo apt-get update && sudo apt-get install -y tcpdump"
	case "fedora", "rhel", "centos", "rocky", "almalinux", "ol":
		return "sudo dnf install -y tcpdump"
	case "alpine":
		return "apk add --no-cache tcpdump"
	case "arch", "manjaro", "endeavouros":
		return "sudo pacman -S --noconfirm tcpdump"
	case "opensuse", "opensuse-leap", "opensuse-tumbleweed", "sles":
		return "sudo zypper install -y tcpdump"
	default:
		return "sudo apt-get install -y tcpdump  # or: sudo dnf install -y tcpdump / apk add tcpdump"
	}
}

// ============================================================================
// Scoped BPF & Safe Command Builder (Zero Shell Injection + SSH Loopback Guard)
// ============================================================================

// BuildScopedCaptureSpec builds a validated BPF expression and command previews for any topology node.
func BuildScopedCaptureSpec(snap HostTopologySnapshot, node *TreeNode, excludeSSH bool) CaptureSpec {
	spec := CaptureSpec{
		Interface:       "any",
		ExcludeSSHGuard: excludeSSH,
		SSHClientIP:     strings.TrimSpace(snap.SSHClientIP),
		SSHPort:         snap.SSHPort,
	}
	if spec.SSHPort <= 0 || spec.SSHPort > 65535 {
		spec.SSHPort = 22
	}

	var coreBPF string
	if node != nil {
		if isSafeIface(node.NICName) {
			spec.Interface = node.NICName
		}
		switch node.Kind {
		case NodeKindHost:
			spec.Interface = "any"
			spec.TargetDescription = snap.Hostname
		case NodeKindNIC:
			spec.TargetDescription = node.NICName
		case NodeKindGateway:
			spec.TargetDescription = node.Title
			if isSafeMAC(node.GatewayMAC) {
				coreBPF = fmt.Sprintf("ether host %s", node.GatewayMAC)
			} else if isSafeCIDR(node.RouteCIDR) && node.RouteCIDR != "0.0.0.0/0" && node.RouteCIDR != "::/0" {
				coreBPF = fmt.Sprintf("net %s", node.RouteCIDR)
			}
		case NodeKindPeer:
			spec.TargetDescription = node.PeerIP
			if isSafeIP(node.PeerIP) {
				coreBPF = fmt.Sprintf("host %s", node.PeerIP)
				if node.Port > 0 && node.Port <= 65535 && (node.Proto == "tcp" || node.Proto == "udp") {
					coreBPF = fmt.Sprintf("host %s and %s port %d", node.PeerIP, node.Proto, node.Port)
				}
			}
		case NodeKindListener:
			spec.TargetDescription = fmt.Sprintf("LISTEN :%d", node.Port)
			if node.Port > 0 && node.Port <= 65535 {
				p := "tcp"
				if node.Proto == "udp" {
					p = "udp"
				}
				coreBPF = fmt.Sprintf("%s port %d", p, node.Port)
			}
		}
	}

	// Mandatory SSH Self-Loopback Guard (Default ON)
	var guardExpr string
	if excludeSSH && isSafeIP(spec.SSHClientIP) {
		guardExpr = fmt.Sprintf("not (host %s and port %d)", spec.SSHClientIP, spec.SSHPort)
	} else if excludeSSH {
		guardExpr = fmt.Sprintf("not port %d", spec.SSHPort)
	}

	switch {
	case coreBPF != "" && guardExpr != "":
		spec.BPF = fmt.Sprintf("(%s) and %s", coreBPF, guardExpr)
	case coreBPF != "":
		spec.BPF = coreBPF
	case guardExpr != "":
		spec.BPF = guardExpr
	}

	tdPath := firstNonEmpty(snap.Capture.TcpdumpPath, "tcpdump")
	if !isSafePathToken(tdPath) {
		tdPath = "tcpdump"
	}

	baseArgs := fmt.Sprintf("%s -i %s -nn -U -s 0 -w -", tdPath, spec.Interface)
	if spec.BPF != "" {
		baseArgs += fmt.Sprintf(" '%s'", spec.BPF)
	}
	spec.DirectCmd = baseArgs
	spec.SudoOneShotCmd = "sudo -S -p '' " + baseArgs
	if snap.OSFamily != "darwin" && snap.OSFamily != "bsd" {
		spec.SetcapCmd = fmt.Sprintf("sudo -S -p '' setcap cap_net_raw,cap_net_admin=eip %s", tdPath)
	}
	return spec
}

func isSafeIface(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' || r == ':') {
			return false
		}
	}
	return true
}

func isSafeIP(s string) bool {
	_, err := netip.ParseAddr(strings.TrimSpace(s))
	return err == nil
}

func isSafeCIDR(s string) bool {
	_, err := netip.ParsePrefix(strings.TrimSpace(s))
	return err == nil
}

func isSafeMAC(s string) bool {
	_, err := net.ParseMAC(strings.TrimSpace(s))
	return err == nil
}

func isSafePathToken(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '/' || r == '_' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

// ============================================================================
// 4-Level Collapsible Tree Graph Builder & Layout Engine
// ============================================================================

// BuildHostTopologyTree constructs the filtered, collapsed, and laid-out 4-column visual tree.
func BuildHostTopologyTree(snap HostTopologySnapshot, opts TreeFilterOptions) TreeGraph {
	graph := TreeGraph{
		NICCount:      len(snap.NICs),
		ActiveConnCnt: len(snap.Connections),
		ListenerCount: len(snap.Listeners),
	}

	protoSet := map[string]bool{}
	for _, c := range snap.Connections {
		graph.CountAll++
		if c.Direction == DirInbound {
			graph.CountInbound++
		} else {
			graph.CountOutbound++
		}
		if c.L7Proto != "" {
			protoSet[c.L7Proto] = true
		}
	}
	for _, l := range snap.Listeners {
		graph.CountAll++
		graph.CountListening++
		if l.L7Proto != "" {
			protoSet[l.L7Proto] = true
		}
	}
	for p := range protoSet {
		graph.Protocols = append(graph.Protocols, p)
	}
	sort.Strings(graph.Protocols)

	dirFilter := strings.ToLower(strings.TrimSpace(opts.Direction))
	if dirFilter == "" {
		dirFilter = "all"
	}
	protoFilter := strings.ToLower(strings.TrimSpace(opts.Protocol))
	if protoFilter == "" {
		protoFilter = "all"
	}
	query := strings.ToLower(strings.TrimSpace(opts.SearchQuery))

	matchesConn := func(c SocketConn) bool {
		if opts.FocusListenOnly {
			return false
		}
		if opts.FocusNIC != "" && c.OutNIC != opts.FocusNIC {
			return false
		}
		if opts.FocusRemoteIP != "" && c.RemoteIP != opts.FocusRemoteIP {
			return false
		}
		if dirFilter == "listening" {
			return false
		}
		if dirFilter == "outbound" && c.Direction != DirOutbound {
			return false
		}
		if dirFilter == "inbound" && c.Direction != DirInbound {
			return false
		}
		if protoFilter != "all" && !strings.EqualFold(c.L7Proto, protoFilter) && !strings.EqualFold(c.Proto, protoFilter) {
			return false
		}
		if query != "" {
			hay := strings.ToLower(fmt.Sprintf("%s %s %s %s %d %d %s %s %s",
				c.OutNIC, c.GatewayIP, c.RemoteIP, c.RouteCIDR, c.LocalPort, c.RemotePort, c.Process, c.L7Proto, c.PeerHint))
			if !strings.Contains(hay, query) {
				return false
			}
		}
		return true
	}

	matchesListener := func(l SocketListener) bool {
		if opts.FocusRemoteIP != "" {
			return false
		}
		if opts.FocusNIC != "" && l.NIC != opts.FocusNIC {
			return false
		}
		if dirFilter == "outbound" || dirFilter == "inbound" {
			return false
		}
		if protoFilter != "all" && !strings.EqualFold(l.L7Proto, protoFilter) && !strings.EqualFold(l.Proto, protoFilter) {
			return false
		}
		if query != "" {
			hay := strings.ToLower(fmt.Sprintf("%s %s %d %s %s listen", l.NIC, l.BindIP, l.Port, l.Process, l.L7Proto))
			if !strings.Contains(hay, query) {
				return false
			}
		}
		return true
	}

	// Group filtered connections and listeners by NIC with pre-sized maps
	nicCap := max(len(snap.NICs), 4)
	connsByNIC := make(map[string][]SocketConn, nicCap)
	for _, c := range snap.Connections {
		if matchesConn(c) {
			connsByNIC[c.OutNIC] = append(connsByNIC[c.OutNIC], c)
		}
	}
	listByNIC := make(map[string][]SocketListener, nicCap)
	allListByNIC := make(map[string][]SocketListener, nicCap)
	for _, l := range snap.Listeners {
		if opts.FocusNIC == "" || l.NIC == opts.FocusNIC {
			allListByNIC[l.NIC] = append(allListByNIC[l.NIC], l)
		}
		if matchesListener(l) {
			listByNIC[l.NIC] = append(listByNIC[l.NIC], l)
		}
	}

	// Count distinct gateways across snapshot using a zero-alloc struct key
	type gwCountKey struct {
		nic    string
		kind   HopKind
		target string
	}
	gwSet := make(map[gwCountKey]struct{}, nicCap*2)
	for _, c := range snap.Connections {
		gwSet[gwCountKey{nic: c.OutNIC, kind: c.HopKind, target: firstNonEmpty(c.GatewayIP, c.RouteCIDR)}] = struct{}{}
	}
	graph.GatewayCount = len(gwSet)

	// Pre-allocate contiguous TreeNode and immutable string slabs so hundreds of nodes, IDs,
	// labels, and subtitles require only O(1) slab allocations instead of thousands of small heap objects.
	estNodes := 4 + len(snap.NICs)*3 + len(snap.Connections) + len(snap.Listeners)
	nodeArena := make([]TreeNode, 0, estNodes)
	allocNode := func(n TreeNode) *TreeNode {
		if len(nodeArena) == cap(nodeArena) {
			nodeArena = make([]TreeNode, 0, max(estNodes/2, 64))
		}
		nodeArena = append(nodeArena, n)
		return &nodeArena[len(nodeArena)-1]
	}

	strSlab := make([]byte, 0, max(estNodes*88, 1024))
	reserveStr := func(need int) int {
		if len(strSlab)+need > cap(strSlab) {
			// Leave previous slab untouched forever so existing string headers remain immutable.
			strSlab = make([]byte, 0, max(need*2, 8192))
		}
		return len(strSlab)
	}
	finishStr := func(start int) string {
		n := len(strSlab) - start
		if n == 0 {
			return ""
		}
		return unsafe.String(&strSlab[start], n)
	}
	concat2 := func(a, b string) string {
		st := reserveStr(len(a) + len(b))
		strSlab = append(strSlab, a...)
		strSlab = append(strSlab, b...)
		return finishStr(st)
	}
	concat3 := func(a, b, c string) string {
		st := reserveStr(len(a) + len(b) + len(c))
		strSlab = append(strSlab, a...)
		strSlab = append(strSlab, b...)
		strSlab = append(strSlab, c...)
		return finishStr(st)
	}
	concat5 := func(a, b, c, d, e string) string {
		st := reserveStr(len(a) + len(b) + len(c) + len(d) + len(e))
		strSlab = append(strSlab, a...)
		strSlab = append(strSlab, b...)
		strSlab = append(strSlab, c...)
		strSlab = append(strSlab, d...)
		strSlab = append(strSlab, e...)
		return finishStr(st)
	}
	fmtPortTitle := func(prefix string, port int) string {
		st := reserveStr(len(prefix) + 8)
		strSlab = append(strSlab, prefix...)
		strSlab = strconv.AppendInt(strSlab, int64(port), 10)
		return finishStr(st)
	}
	fmtEdgePortLabel := func(proto string, port int, extra int) string {
		st := reserveStr(len(proto) + 20)
		strSlab = append(strSlab, proto...)
		strSlab = append(strSlab, ' ', ':')
		strSlab = strconv.AppendInt(strSlab, int64(port), 10)
		if extra > 0 {
			strSlab = append(strSlab, ' ', '+')
			strSlab = strconv.AppendInt(strSlab, int64(extra), 10)
		}
		return finishStr(st)
	}
	fmtProcPID := func(proc, sep string, pid int, suffix string) string {
		st := reserveStr(len(proc) + len(sep) + 12 + len(suffix))
		strSlab = append(strSlab, proc...)
		strSlab = append(strSlab, sep...)
		strSlab = strconv.AppendInt(strSlab, int64(pid), 10)
		strSlab = append(strSlab, suffix...)
		return finishStr(st)
	}
	fmtPeerMeta := func(protoUpper string, lp int, arrow string, rp int) string {
		st := reserveStr(len(protoUpper) + len(arrow) + 20)
		strSlab = append(strSlab, protoUpper...)
		strSlab = append(strSlab, ' ', ':')
		strSlab = strconv.AppendInt(strSlab, int64(lp), 10)
		strSlab = append(strSlab, arrow...)
		strSlab = strconv.AppendInt(strSlab, int64(rp), 10)
		return finishStr(st)
	}

	// Root Host Node (Level 0)
	hostID := "host:root"
	hostCollapsed := opts.Collapsed[hostID]
	hostMetaPrefix := "SSH · "
	if snap.HostAddr == "127.0.0.1" || snap.HostAddr == "localhost" {
		hostMetaPrefix = "Local · "
	}
	hostMetaStart := reserveStr(len(hostMetaPrefix) + 16)
	strSlab = append(strSlab, hostMetaPrefix...)
	strSlab = strconv.AppendInt(strSlab, int64(len(snap.NICs)), 10)
	strSlab = append(strSlab, " NICs"...)
	hostMeta := finishStr(hostMetaStart)

	hostNode := allocNode(TreeNode{
		ID:          hostID,
		Level:       0,
		Kind:        NodeKindHost,
		Title:       snap.Hostname,
		Subtitle:    concat3(snap.Username, "@", firstNonEmpty(snap.HostAddr, snap.Hostname)),
		MetaLine:    hostMeta,
		Badge:       "HOST",
		AccentKind:  "host",
		Collapsible: len(snap.NICs) > 0,
		Collapsed:   hostCollapsed,
		W:           224,
		H:           84,
	})

	// Build hierarchical child lists for tidy tree layout
	childrenOf := make(map[string][]*TreeNode, len(snap.NICs)*3+4)
	allNodes := make([]*TreeNode, 0, estNodes)
	allNodes = append(allNodes, hostNode)
	edges := make([]TreeEdge, 0, estNodes)

	// Hoist wildcard listener index once across all NICs
	wildcardByKey := make(map[protoPortKey]SocketListener, len(snap.Listeners))
	for _, ls := range snap.Listeners {
		bi := strings.TrimSpace(ls.BindIP)
		if bi == "" || bi == "*" || bi == "0.0.0.0" || bi == "::" || bi == "0.0.0.0 / ::" {
			lk := protoPortKey{proto: ls.Proto, port: ls.Port}
			if _, exists := wildcardByKey[lk]; !exists {
				wildcardByKey[lk] = ls
			}
		}
	}

	visibleNICs := make([]NICInfo, 0, len(snap.NICs))
	for _, nic := range snap.NICs {
		if opts.FocusNIC != "" && nic.Name != opts.FocusNIC {
			continue
		}
		if query != "" || dirFilter != "all" || protoFilter != "all" || opts.FocusListenOnly || opts.FocusRemoteIP != "" {
			nicMatch := query != "" && strings.Contains(strings.ToLower(nic.Name+" "+nic.PrimaryCIDR()), query)
			if !nicMatch && len(connsByNIC[nic.Name]) == 0 && len(listByNIC[nic.Name]) == 0 {
				continue
			}
		}
		visibleNICs = append(visibleNICs, nic)
	}
	// On high-density hosts (>8 NICs), group completely idle non-primary NICs (0 conns & 0 listeners)
	// into a single collapsible "Idle NICs" node so container/veth interfaces do not flood the canvas.
	var idleNICs []NICInfo
	if !hostCollapsed && len(visibleNICs) > 8 && opts.FocusNIC == "" && query == "" {
		activeNICs := make([]NICInfo, 0, len(visibleNICs))
		for _, nic := range visibleNICs {
			hasTraffic := len(connsByNIC[nic.Name]) > 0 || len(listByNIC[nic.Name]) > 0
			if !hasTraffic && nic.Type != NICTypeWAN && nic.Type != NICTypeLAN {
				idleNICs = append(idleNICs, nic)
				continue
			}
			activeNICs = append(activeNICs, nic)
		}
		if len(idleNICs) >= 3 {
			visibleNICs = activeNICs
		} else {
			idleNICs = nil
		}
	}

	if hostCollapsed {
		hostNode.HiddenChildren = len(visibleNICs) + len(idleNICs)
	} else {
		for idx := range visibleNICs {
			nic := visibleNICs[idx]
			nicPtr := &visibleNICs[idx]
			nicID := concat2("nic:", nic.Name)
			nicConns := connsByNIC[nic.Name]
			nicLists := listByNIC[nic.Name]

			// Match inbound connections to their corresponding listening port on this NIC
			// so active listeners sit at Level 2 with inbound client peers attached at Level 3.
			nicAllLists := allListByNIC[nic.Name]
			nicListenerByKey := make(map[protoPortKey]SocketListener, len(nicAllLists)+4)
			nicListenerOrder := make([]protoPortKey, 0, len(nicAllLists)+4)
			for _, ls := range nicAllLists {
				lk := protoPortKey{proto: ls.Proto, port: ls.Port}
				if _, exists := nicListenerByKey[lk]; !exists {
					nicListenerByKey[lk] = ls
					nicListenerOrder = append(nicListenerOrder, lk)
				}
			}

			inboundByListener := make(map[protoPortKey][]SocketConn)
			hopConns := make([]SocketConn, 0, len(nicConns))
			for _, c := range nicConns {
				if c.Direction == DirInbound {
					lk := protoPortKey{proto: c.Proto, port: c.LocalPort}
					if _, hasListener := nicListenerByKey[lk]; !hasListener {
						if wls, ok := wildcardByKey[lk]; ok {
							wls.NIC = nic.Name
							nicListenerByKey[lk] = wls
							nicListenerOrder = append(nicListenerOrder, lk)
						}
					}
					if _, hasListener := nicListenerByKey[lk]; hasListener {
						inboundByListener[lk] = append(inboundByListener[lk], c)
						continue
					}
				}
				hopConns = append(hopConns, c)
			}

			var activeListeners []SocketListener
			var activeListenerKeys map[protoPortKey]bool
			if !opts.FocusListenOnly && dirFilter != "listening" && len(inboundByListener) > 0 {
				activeListenerKeys = make(map[protoPortKey]bool, len(inboundByListener))
				activeListeners = make([]SocketListener, 0, len(inboundByListener))
				for _, lk := range nicListenerOrder {
					if len(inboundByListener[lk]) > 0 {
						activeListeners = append(activeListeners, nicListenerByKey[lk])
						activeListenerKeys[lk] = true
					}
				}
			}
			idleListeners := make([]SocketListener, 0, len(nicLists))
			for _, ls := range nicLists {
				if activeListenerKeys != nil && activeListenerKeys[protoPortKey{proto: ls.Proto, port: ls.Port}] {
					continue
				}
				idleListeners = append(idleListeners, ls)
			}

			// Group remaining connections under this NIC into Level-2 hop buckets using a zero-alloc struct key
			type hopBucketKey struct {
				kind   HopKind
				target string
			}
			type hopBucket struct {
				kind      HopKind
				target    string
				gwIP      string
				gwMAC     string
				routeCIDR string
				routeRaw  string
				metric    int
				conns     []SocketConn
			}
			bucketSlice := make([]hopBucket, 0, 4)
			bucketIdxByKey := make(map[hopBucketKey]int, 4)
			for _, c := range hopConns {
				tgt := firstNonEmpty(c.GatewayIP, c.RouteCIDR)
				bk := hopBucketKey{kind: c.HopKind, target: tgt}
				bIdx, ok := bucketIdxByKey[bk]
				if !ok {
					bIdx = len(bucketSlice)
					bucketIdxByKey[bk] = bIdx
					bucketSlice = append(bucketSlice, hopBucket{
						kind:      c.HopKind,
						target:    tgt,
						gwIP:      c.GatewayIP,
						gwMAC:     c.GatewayMAC,
						routeCIDR: c.RouteCIDR,
						routeRaw:  c.RouteRaw,
						metric:    c.RouteMetric,
						conns:     make([]SocketConn, 0, max(len(hopConns)/2, 4)),
					})
				}
				bucketSlice[bIdx].conns = append(bucketSlice[bIdx].conns, c)
			}

			childCount := len(bucketSlice) + len(activeListeners) + len(idleListeners)
			nicCollapsed := opts.Collapsed[nicID]
			rateStr := formatRateCompact(nic.RxRateBps, nic.TxRateBps)
			nicNode := allocNode(TreeNode{
				ID:          nicID,
				ParentID:    hostID,
				Level:       1,
				Kind:        NodeKindNIC,
				Title:       nic.Name,
				Subtitle:    firstNonEmpty(nic.PrimaryCIDR(), nic.MAC),
				MetaLine:    rateStr,
				Badge:       nicTypeBadgeUpper(nic.Type),
				AccentKind:  string(nic.Type),
				Collapsible: childCount > 0,
				Collapsed:   nicCollapsed,
				NICName:     nic.Name,
				NICRef:      nicPtr,
				Conns:       nicConns,
				W:           214,
				H:           68,
			})
			allNodes = append(allNodes, nicNode)
			childrenOf[hostID] = append(childrenOf[hostID], nicNode)
			edges = append(edges, TreeEdge{
				ID:     concat3(hostID, "->", nicID),
				FromID: hostID,
				ToID:   nicID,
				Accent: string(nic.Type),
			})

			if nicCollapsed {
				nicNode.HiddenChildren = childCount
				continue
			}

			type peerGroup struct {
				ip    string
				conns []SocketConn
			}
			groupPeers := func(conns []SocketConn) []peerGroup {
				groups := make([]peerGroup, 0, len(conns))
				idxByIP := make(map[string]int, len(conns))
				for ci := range conns {
					rip := conns[ci].RemoteIP
					if gIdx, ok := idxByIP[rip]; ok {
						if cap(groups[gIdx].conns) == 1 {
							multi := make([]SocketConn, 2, 4)
							multi[0] = groups[gIdx].conns[0]
							multi[1] = conns[ci]
							groups[gIdx].conns = multi
						} else {
							groups[gIdx].conns = append(groups[gIdx].conns, conns[ci])
						}
						continue
					}
					idxByIP[rip] = len(groups)
					// Zero-allocation single-element subslice directly into conns!
					groups = append(groups, peerGroup{ip: rip, conns: conns[ci : ci+1 : ci+1]})
				}
				return groups
			}

			// Level-2 Hop/Gateway nodes (outbound & unmatched-listener connections)
			for bi := range bucketSlice {
				b := &bucketSlice[bi]
				hopID := concat5("hop:", nic.Name, ":", string(b.kind), "|"+b.target)
				hopTitle, hopSub, hopBadge, hopAccent := formatHopPresentation(b.kind, b.gwIP, b.routeCIDR, b.metric)

				peers := groupPeers(b.conns)
				hopCollapsed := opts.Collapsed[hopID]
				hopNode := allocNode(TreeNode{
					ID:          hopID,
					ParentID:    nicID,
					Level:       2,
					Kind:        NodeKindGateway,
					Title:       hopTitle,
					Subtitle:    hopSub,
					MetaLine:    b.gwMAC,
					Badge:       hopBadge,
					AccentKind:  hopAccent,
					Collapsible: len(peers) > 0,
					Collapsed:   hopCollapsed,
					NICName:     nic.Name,
					GatewayIP:   b.gwIP,
					GatewayMAC:  b.gwMAC,
					RouteCIDR:   b.routeCIDR,
					RouteRaw:    b.routeRaw,
					HopKind:     b.kind,
					NICRef:      nicPtr,
					Conns:       b.conns,
					W:           216,
					H:           64,
				})
				allNodes = append(allNodes, hopNode)
				childrenOf[nicID] = append(childrenOf[nicID], hopNode)
				edges = append(edges, TreeEdge{
					ID:     concat3(nicID, "->", hopID),
					FromID: nicID,
					ToID:   hopID,
					Accent: hopAccent,
				})

				if hopCollapsed {
					hopNode.HiddenChildren = len(peers)
					continue
				}

				hopChildren := make([]*TreeNode, 0, len(peers))
				for pi := range peers {
					peerIP := peers[pi].ip
					pConns := peers[pi].conns
					first := pConns[0]
					peerID := concat5("peer:", hopID, ":", peerIP, "")
					svcPort := first.RemotePort
					if first.Direction == DirInbound {
						svcPort = first.LocalPort
					}
					edgeLbl := fmtEdgePortLabel(abbreviateEdgeProto(first.L7Proto), svcPort, len(pConns)-1)
					peerSub := firstNonEmpty(first.PeerHint, first.Process)
					if first.PID > 0 && first.Process != "" {
						peerSub = fmtProcPID(first.Process, " [PID ", first.PID, "]")
					}
					accent := "outbound"
					if first.Direction == DirInbound {
						accent = "inbound"
					}
					protoUpper := "TCP"
					if first.Proto == "udp" {
						protoUpper = "UDP"
					} else if first.Proto != "tcp" && first.Proto != "" {
						protoUpper = strings.ToUpper(first.Proto)
					}
					peerNode := allocNode(TreeNode{
						ID:         peerID,
						ParentID:   hopID,
						Level:      3,
						Kind:       NodeKindPeer,
						Title:      peerIP,
						Subtitle:   peerSub,
						MetaLine:   fmtPeerMeta(protoUpper, first.LocalPort, " -> :", first.RemotePort),
						Badge:      first.L7Proto,
						AccentKind: accent,
						NICName:    nic.Name,
						GatewayIP:  b.gwIP,
						GatewayMAC: b.gwMAC,
						RouteCIDR:  b.routeCIDR,
						RouteRaw:   b.routeRaw,
						HopKind:    b.kind,
						PeerIP:     peerIP,
						Direction:  first.Direction,
						Proto:      first.Proto,
						Port:       svcPort,
						PID:        first.PID,
						Process:    first.Process,
						L7Proto:    first.L7Proto,
						NICRef:     nicPtr,
						Conns:      pConns,
						W:          220,
						H:          62,
					})
					allNodes = append(allNodes, peerNode)
					hopChildren = append(hopChildren, peerNode)
					edges = append(edges, TreeEdge{
						ID:        concat3(hopID, "->", peerID),
						FromID:    hopID,
						ToID:      peerID,
						Label:     edgeLbl,
						Direction: first.Direction,
						Accent:    accent,
					})
				}
				childrenOf[hopID] = hopChildren
			}

			// Level-2 Active Listening Socket nodes with their Level-3 Inbound Client Peers attached directly
			for ai := range activeListeners {
				ls := activeListeners[ai]
				lsPtr := &activeListeners[ai]
				lk := protoPortKey{proto: ls.Proto, port: ls.Port}
				inConns := inboundByListener[lk]
				peers := groupPeers(inConns)

				lidStart := reserveStr(len(nic.Name) + len(ls.Proto) + 24)
				strSlab = append(strSlab, "listen:"...)
				strSlab = append(strSlab, nic.Name...)
				strSlab = append(strSlab, ':')
				strSlab = append(strSlab, ls.Proto...)
				strSlab = append(strSlab, ':')
				strSlab = strconv.AppendInt(strSlab, int64(ls.Port), 10)
				lid := finishStr(lidStart)

				lCollapsed := opts.Collapsed[lid]
				procSub := ls.Process
				if ls.PID > 0 && ls.Process != "" {
					procSub = fmtProcPID(ls.Process, " · PID ", ls.PID, "")
				}
				metaStart := reserveStr(len(ls.BindIP) + 24)
				strSlab = strconv.AppendInt(strSlab, int64(len(inConns)), 10)
				strSlab = append(strSlab, " inbound · "...)
				strSlab = append(strSlab, ls.BindIP...)
				lMeta := finishStr(metaStart)

				listenNode := allocNode(TreeNode{
					ID:          lid,
					ParentID:    nicID,
					Level:       2,
					Kind:        NodeKindListener,
					Title:       fmtPortTitle("LISTEN :", ls.Port),
					Subtitle:    firstNonEmpty(procSub, ls.BindIP),
					MetaLine:    lMeta,
					Badge:       ls.L7Proto,
					AccentKind:  "listener",
					Dashed:      true,
					Collapsible: len(peers) > 0,
					Collapsed:   lCollapsed,
					NICName:     nic.Name,
					Direction:   DirListening,
					Proto:       ls.Proto,
					Port:        ls.Port,
					PID:         ls.PID,
					Process:     ls.Process,
					L7Proto:     ls.L7Proto,
					Exposure:    ls.Exposure,
					NICRef:      nicPtr,
					Conns:       inConns,
					Listener:    lsPtr,
					W:           204,
					H:           64,
				})
				allNodes = append(allNodes, listenNode)
				childrenOf[nicID] = append(childrenOf[nicID], listenNode)
				edges = append(edges, TreeEdge{
					ID:        concat3(nicID, "->", lid),
					FromID:    nicID,
					ToID:      lid,
					Direction: DirListening,
					Dashed:    true,
					Accent:    "listener",
				})
				if lCollapsed {
					listenNode.HiddenChildren = len(peers)
					continue
				}
				listenChildren := make([]*TreeNode, 0, len(peers))
				for pi := range peers {
					peerIP := peers[pi].ip
					pConns := peers[pi].conns
					first := pConns[0]
					peerID := concat5("peer:", lid, ":", peerIP, "")
					edgeLbl := fmtEdgePortLabel(abbreviateEdgeProto(first.L7Proto), first.LocalPort, len(pConns)-1)
					peerSub := firstNonEmpty(first.PeerHint, first.Process)
					if first.GatewayIP != "" {
						if peerSub != "" {
							peerSub = concat3(peerSub, " · via ", first.GatewayIP)
						} else {
							peerSub = concat2("via ", first.GatewayIP)
						}
					} else if first.PID > 0 && first.Process != "" {
						peerSub = fmtProcPID(first.Process, " [PID ", first.PID, "]")
					}
					protoUpper := "TCP"
					if first.Proto == "udp" {
						protoUpper = "UDP"
					} else if first.Proto != "tcp" && first.Proto != "" {
						protoUpper = strings.ToUpper(first.Proto)
					}
					peerNode := allocNode(TreeNode{
						ID:         peerID,
						ParentID:   lid,
						Level:      3,
						Kind:       NodeKindPeer,
						Title:      peerIP,
						Subtitle:   peerSub,
						MetaLine:   fmtPeerMeta(protoUpper, first.LocalPort, " <- :", first.RemotePort),
						Badge:      first.L7Proto,
						AccentKind: "inbound",
						NICName:    nic.Name,
						GatewayIP:  first.GatewayIP,
						GatewayMAC: first.GatewayMAC,
						RouteCIDR:  first.RouteCIDR,
						RouteRaw:   first.RouteRaw,
						HopKind:    first.HopKind,
						PeerIP:     peerIP,
						Direction:  DirInbound,
						Proto:      first.Proto,
						Port:       first.LocalPort,
						PID:        first.PID,
						Process:    first.Process,
						L7Proto:    first.L7Proto,
						NICRef:     nicPtr,
						Conns:      pConns,
						W:          220,
						H:          62,
					})
					allNodes = append(allNodes, peerNode)
					listenChildren = append(listenChildren, peerNode)
					edges = append(edges, TreeEdge{
						ID:        concat3(lid, "->", peerID),
						FromID:    lid,
						ToID:      peerID,
						Label:     edgeLbl,
						Direction: DirInbound,
						Accent:    "inbound",
					})
				}
				childrenOf[lid] = listenChildren
			}

			// Level-2 Idle Listening Socket nodes (group dense >4 idle listeners into a collapsible node)
			groupListeners := len(idleListeners) > 4 && !opts.FocusListenOnly && query == "" && dirFilter != "listening"
			listenParentID := nicID
			listenLevel := 2
			skipIndividualListeners := false
			if groupListeners {
				grpID := "listengrp:" + nic.Name
				grpCollapsed := opts.Collapsed[grpID]
				previewPorts := make([]string, 0, 4)
				for li := 0; li < len(idleListeners) && li < 4; li++ {
					previewPorts = append(previewPorts, fmt.Sprintf(":%d", idleListeners[li].Port))
				}
				sub := strings.Join(previewPorts, ", ")
				if len(idleListeners) > 4 {
					sub += fmt.Sprintf(" +%d", len(idleListeners)-4)
				}
				grpTitle := fmt.Sprintf("LISTEN · %d Ports", len(idleListeners))
				if len(activeListeners) > 0 {
					grpTitle = fmt.Sprintf("Idle LISTEN · %d Ports", len(idleListeners))
				}
				grpNode := allocNode(TreeNode{
					ID:               grpID,
					ParentID:         nicID,
					Level:            2,
					Kind:             NodeKindListener,
					Title:            grpTitle,
					Subtitle:         sub,
					MetaLine:         concat2(nic.Name, " · TCP/UDP"),
					Badge:            "LISTEN",
					AccentKind:       "listener",
					Dashed:           true,
					Collapsible:      true,
					Collapsed:        grpCollapsed,
					HiddenChildren:   len(idleListeners),
					NICName:          nic.Name,
					Direction:        DirListening,
					NICRef:           nicPtr,
					GroupedListeners: idleListeners,
					W:                202,
					H:                60,
				})
				allNodes = append(allNodes, grpNode)
				childrenOf[nicID] = append(childrenOf[nicID], grpNode)
				edges = append(edges, TreeEdge{
					ID:        concat3(nicID, "->", grpID),
					FromID:    nicID,
					ToID:      grpID,
					Label:     fmtProcPID("", "", len(idleListeners), " LISTEN"),
					Direction: DirListening,
					Dashed:    true,
					Accent:    "listener",
				})
				if grpCollapsed {
					skipIndividualListeners = true
				} else {
					grpNode.HiddenChildren = 0
					listenParentID = grpID
					listenLevel = 3
				}
			}
			if !skipIndividualListeners {
				for li := range idleListeners {
					ls := idleListeners[li]
					lsPtr := &idleListeners[li]
					lidStart := reserveStr(len(nic.Name) + len(ls.Proto) + len(ls.BindIP) + 24)
					strSlab = append(strSlab, "listen:"...)
					strSlab = append(strSlab, nic.Name...)
					strSlab = append(strSlab, ':')
					strSlab = append(strSlab, ls.Proto...)
					strSlab = append(strSlab, ':')
					strSlab = append(strSlab, ls.BindIP...)
					strSlab = append(strSlab, ':')
					strSlab = strconv.AppendInt(strSlab, int64(ls.Port), 10)
					strSlab = append(strSlab, ':')
					strSlab = strconv.AppendInt(strSlab, int64(li), 10)
					lid := finishStr(lidStart)

					procSub := ls.Process
					if ls.PID > 0 && ls.Process != "" {
						procSub = fmtProcPID(ls.Process, " · PID ", ls.PID, "")
					}
					protoUpper := "TCP"
					if ls.Proto == "udp" {
						protoUpper = "UDP"
					} else if ls.Proto != "tcp" && ls.Proto != "" {
						protoUpper = strings.ToUpper(ls.Proto)
					}
					listenNode := allocNode(TreeNode{
						ID:         lid,
						ParentID:   listenParentID,
						Level:      listenLevel,
						Kind:       NodeKindListener,
						Title:      fmtPortTitle("LISTEN :", ls.Port),
						Subtitle:   firstNonEmpty(procSub, ls.BindIP),
						MetaLine:   concat3(ls.BindIP, " · ", protoUpper),
						Badge:      ls.L7Proto,
						AccentKind: "listener",
						Dashed:     true,
						NICName:    nic.Name,
						Direction:  DirListening,
						Proto:      ls.Proto,
						Port:       ls.Port,
						PID:        ls.PID,
						Process:    ls.Process,
						L7Proto:    ls.L7Proto,
						Exposure:   ls.Exposure,
						NICRef:     nicPtr,
						Listener:   lsPtr,
						W:          202,
						H:          60,
					})
					allNodes = append(allNodes, listenNode)
					childrenOf[listenParentID] = append(childrenOf[listenParentID], listenNode)
					edgeLbl := ""
					if listenParentID == nicID {
						edgeLbl = fmtEdgePortLabel(abbreviateEdgeProto(ls.L7Proto), ls.Port, 0)
					}
					edges = append(edges, TreeEdge{
						ID:        concat3(listenParentID, "->", lid),
						FromID:    listenParentID,
						ToID:      lid,
						Label:     edgeLbl,
						Direction: DirListening,
						Dashed:    true,
						Accent:    "listener",
					})
				}
			}
		}

		if len(idleNICs) > 0 {
			grpID := "nicgrp:idle"
			grpCollapsed := opts.Collapsed[grpID]
			names := make([]string, 0, 3)
			for i := 0; i < len(idleNICs) && i < 3; i++ {
				names = append(names, idleNICs[i].Name)
			}
			sub := strings.Join(names, ", ")
			if len(idleNICs) > 3 {
				sub += fmt.Sprintf(" +%d", len(idleNICs)-3)
			}
			grpNode := &TreeNode{
				ID:             grpID,
				ParentID:       hostID,
				Level:          1,
				Kind:           NodeKindNIC,
				Title:          fmt.Sprintf("Idle NICs (%d)", len(idleNICs)),
				Subtitle:       sub,
				MetaLine:       "0 active conns · 0 listeners",
				AccentKind:     string(NICTypeOther),
				Collapsible:    true,
				Collapsed:      grpCollapsed,
				HiddenChildren: len(idleNICs),
				W:              220,
				H:              76,
			}
			allNodes = append(allNodes, grpNode)
			childrenOf[hostID] = append(childrenOf[hostID], grpNode)
			edges = append(edges, TreeEdge{
				ID:     hostID + "->" + grpID,
				FromID: hostID,
				ToID:   grpID,
				Accent: string(NICTypeOther),
			})
			if !grpCollapsed {
				grpNode.HiddenChildren = 0
				for i := range idleNICs {
					nic := idleNICs[i]
					nicCopy := nic
					nid := "nic:" + nic.Name
					nNode := &TreeNode{
						ID:         nid,
						ParentID:   grpID,
						Level:      2,
						Kind:       NodeKindNIC,
						Title:      nic.Name,
						Subtitle:   firstNonEmpty(nic.PrimaryCIDR(), nic.MAC),
						MetaLine:   formatRateCompact(nic.RxRateBps, nic.TxRateBps),
						AccentKind: string(nic.Type),
						NICName:    nic.Name,
						NICRef:     &nicCopy,
						W:          210,
						H:          72,
					}
					allNodes = append(allNodes, nNode)
					childrenOf[grpID] = append(childrenOf[grpID], nNode)
					edges = append(edges, TreeEdge{
						ID:     grpID + "->" + nid,
						FromID: grpID,
						ToID:   nid,
						Accent: string(nic.Type),
					})
				}
			}
		}
	}

	// Collision-free hierarchical DAG horizontal tree layout:
	// per-column monotonic bottom tracking + true subtree bounding-box allocation
	// guarantees zero node overlaps across every level and on every expand/collapse.
	const (
		colStartX   float32 = 40
		colGapX     float32 = 136
		colStepX    float32 = 220 + colGapX
		rowGapY     float32 = 22
		subtreeGapY float32 = 24
		topPadY     float32 = 48
	)
	nextY := topPadY
	var levelBottom [16]float32
	var layoutSubtree func(n *TreeNode) (minY, maxY float32)
	layoutSubtree = func(n *TreeNode) (float32, float32) {
		n.X = colStartX + float32(n.Level)*colStepX
		kids := childrenOf[n.ID]
		if len(kids) == 0 {
			y := nextY
			if lb := levelBottom[n.Level]; lb > y {
				y = lb
			}
			n.Y = y
			bottom := n.Y + n.H + rowGapY
			levelBottom[n.Level] = bottom
			if bottom > nextY {
				nextY = bottom
			}
			return n.Y, n.Y + n.H
		}
		var firstMin, lastMax float32
		for i, k := range kids {
			if i > 0 && n.Level <= 1 {
				nextY += subtreeGapY
			}
			mn, mx := layoutSubtree(k)
			if i == 0 || mn < firstMin {
				firstMin = mn
			}
			if mx > lastMax {
				lastMax = mx
			}
		}
		mid := (firstMin + lastMax) * 0.5
		n.Y = mid - n.H*0.5
		if n.Y < topPadY {
			n.Y = topPadY
		}
		if lb := levelBottom[n.Level]; lb > n.Y {
			n.Y = lb
		}
		bottom := n.Y + n.H + rowGapY
		levelBottom[n.Level] = bottom
		if bottom > nextY {
			nextY = bottom
		}
		if n.Y < firstMin {
			firstMin = n.Y
		}
		if n.Y+n.H > lastMax {
			lastMax = n.Y + n.H
		}
		return firstMin, lastMax
	}
	_, maxY := layoutSubtree(hostNode)

	var maxX float32 = 960
	for _, n := range allNodes {
		if right := n.X + n.W + 80; right > maxX {
			maxX = right
		}
	}
	graph.Nodes = allNodes
	graph.Edges = edges
	graph.CanvasW = maxX
	graph.CanvasH = maxY + 90
	if graph.CanvasH < 520 {
		graph.CanvasH = 520
	}
	return graph
}

func formatHopPresentation(kind HopKind, gwIP, cidr string, metric int) (title, sub, badge, accent string) {
	switch kind {
	case HopKindGateway:
		title = "GW " + gwIP
		if cidr == "0.0.0.0/0" || cidr == "::/0" {
			sub = "Default Route · " + cidr
		} else {
			sub = "Route · " + cidr
		}
		if metric > 0 {
			sub += fmt.Sprintf(" · m%d", metric)
		}
		return title, sub, "GATEWAY", "gateway"
	case HopKindWGTunnel:
		return "WG Tunnel", firstNonEmpty(cidr, "WireGuard Mesh"), "WG", "wireguard"
	case HopKindBridge:
		return "Bridge Subnet", firstNonEmpty(cidr, "Container Bridge"), "BRIDGE", "bridge"
	default:
		return "Direct On-Link", firstNonEmpty(cidr, "Local Subnet"), "ON-LINK", "onlink"
	}
}

func formatRateCompact(rxBps, txBps float64) string {
	total := rxBps + txBps
	if total <= 0 {
		return "Idle · 0 B/s"
	}
	return fmt.Sprintf("RX %s/s · TX %s/s", humanBytesShort(rxBps), humanBytesShort(txBps))
}

func humanBytesShort(b float64) string {
	switch {
	case b >= 1024*1024*1024:
		return fmt.Sprintf("%.1f GB", b/(1024*1024*1024))
	case b >= 1024*1024:
		return fmt.Sprintf("%.1f MB", b/(1024*1024))
	case b >= 1024:
		return fmt.Sprintf("%.1f KB", b/1024)
	default:
		return fmt.Sprintf("%.0f B", b)
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// DefaultCollapsedNodes returns the default collapse map matching the prototype:
// keep up to 2 primary active NICs expanded, collapse secondary NICs, and collapse dense (>4) listener groups.
func DefaultCollapsedNodes(snap HostTopologySnapshot) map[string]bool {
	out := map[string]bool{}
	listenCount := map[string]int{}
	connCount := map[string]int{}
	for _, l := range snap.Listeners {
		listenCount[l.NIC]++
	}
	for _, c := range snap.Connections {
		connCount[c.OutNIC]++
	}
	for nicName, cnt := range listenCount {
		if cnt > 4 {
			out["listengrp:"+nicName] = true
		}
	}
	if len(snap.NICs) > 8 {
		out["nicgrp:idle"] = true
	}
	if len(snap.NICs) <= 2 {
		return out
	}
	expanded := 0
	for _, nic := range snap.NICs {
		active := connCount[nic.Name] > 0 || listenCount[nic.Name] > 0
		if (nic.Type == NICTypeWAN || nic.Type == NICTypeLAN) && active && expanded < 2 {
			expanded++
			continue
		}
		out["nic:"+nic.Name] = true
	}
	return out
}

// BuildSampleSnapshot creates a realistic prod-gateway-01 snapshot matching the Discussion #33 prototype
// for deterministic unit tests and real 1440x900 GUI verification.
func BuildSampleSnapshot() HostTopologySnapshot {
	return HostTopologySnapshot{
		Hostname:    "prod-gateway-01",
		Username:    "ops",
		HostAddr:    "10.10.0.12",
		SSHClientIP: "198.51.100.77",
		SSHPort:     22,
		OSFamily:    "linux",
		CollectedAt: time.Now(),
		NICs: []NICInfo{
			{Name: "eth0", Type: NICTypeWAN, State: "UP", MAC: "52:54:00:1a:2b:3c", MTU: 1500, IPv4s: []string{"203.0.113.18/24"}, RxRateBps: 42.6 * 1024 * 1024, TxRateBps: 18.2 * 1024 * 1024},
			{Name: "eth1", Type: NICTypeLAN, State: "UP", MAC: "52:54:00:1a:2b:3d", MTU: 1500, IPv4s: []string{"10.10.0.12/24"}, RxRateBps: 118.4 * 1024 * 1024, TxRateBps: 94.1 * 1024 * 1024},
			{Name: "wg0", Type: NICTypeWireGuard, State: "UP", MTU: 1420, IPv4s: []string{"10.88.0.1/24"}, RxRateBps: 8.2 * 1024 * 1024, TxRateBps: 6.4 * 1024 * 1024},
			{Name: "docker0", Type: NICTypeBridge, State: "UP", MAC: "02:42:ac:11:00:01", MTU: 1500, IPv4s: []string{"172.17.0.1/16"}, RxRateBps: 24.5 * 1024 * 1024, TxRateBps: 12.1 * 1024 * 1024},
			{Name: "lo", Type: NICTypeLoopback, State: "UP", MTU: 65536, IPv4s: []string{"127.0.0.1/8"}, RxRateBps: 4.1 * 1024 * 1024, TxRateBps: 4.1 * 1024 * 1024},
		},
		Routes: []RouteEntry{
			{Dst: "0.0.0.0/0", Gateway: "203.0.113.1", Dev: "eth0", Metric: 100, Table: "main", RawLine: "default via 203.0.113.1 dev eth0 metric 100"},
			{Dst: "203.0.113.0/24", Dev: "eth0", Scope: "link", Table: "main", RawLine: "203.0.113.0/24 dev eth0 proto kernel scope link"},
			{Dst: "10.10.0.0/24", Dev: "eth1", Scope: "link", Table: "main", RawLine: "10.10.0.0/24 dev eth1 proto kernel scope link"},
			{Dst: "10.20.0.0/16", Gateway: "10.10.0.254", Dev: "eth1", Metric: 50, Table: "main", RawLine: "10.20.0.0/16 via 10.10.0.254 dev eth1 metric 50"},
			{Dst: "10.88.0.0/24", Dev: "wg0", Scope: "link", Table: "main", RawLine: "10.88.0.0/24 dev wg0 scope link"},
			{Dst: "172.17.0.0/16", Dev: "docker0", Scope: "link", Table: "main", RawLine: "172.17.0.0/16 dev docker0 scope link"},
		},
		Neighbors: []NeighborEntry{
			{Dst: "203.0.113.1", Dev: "eth0", LLAddr: "aa:bb:cc:11:22:33", State: "REACHABLE"},
			{Dst: "10.10.0.254", Dev: "eth1", LLAddr: "ac:1f:6b:99:00:fe", State: "REACHABLE"},
		},
		Connections: []SocketConn{
			{Proto: "tcp", Direction: DirOutbound, LocalIP: "203.0.113.18", LocalPort: 51422, RemoteIP: "140.82.121.4", RemotePort: 443, State: "ESTAB", PID: 3104, Process: "webhook-sync", L7Proto: "HTTPS", PeerHint: "GitHub API", OutNIC: "eth0", HopKind: HopKindGateway, GatewayIP: "203.0.113.1", GatewayMAC: "aa:bb:cc:11:22:33", RouteCIDR: "0.0.0.0/0", RouteRaw: "default via 203.0.113.1 dev eth0 metric 100", RouteMetric: 100},
			{Proto: "udp", Direction: DirOutbound, LocalIP: "203.0.113.18", LocalPort: 49210, RemoteIP: "1.1.1.1", RemotePort: 53, State: "ESTAB", PID: 612, Process: "systemd-resolved", L7Proto: "DNS", PeerHint: "Cloudflare DNS", OutNIC: "eth0", HopKind: HopKindGateway, GatewayIP: "203.0.113.1", GatewayMAC: "aa:bb:cc:11:22:33", RouteCIDR: "0.0.0.0/0", RouteRaw: "default via 203.0.113.1 dev eth0 metric 100", RouteMetric: 100},
			{Proto: "tcp", Direction: DirInbound, LocalIP: "203.0.113.18", LocalPort: 22, RemoteIP: "198.51.100.77", RemotePort: 58314, State: "ESTAB", PID: 4210, Process: "sshd", L7Proto: "SSH", PeerHint: "Current SSH Client", OutNIC: "eth0", HopKind: HopKindOnLink, RouteCIDR: "203.0.113.0/24", RouteRaw: "203.0.113.0/24 dev eth0 proto kernel scope link"},
			{Proto: "tcp", Direction: DirOutbound, LocalIP: "10.10.0.12", LocalPort: 44120, RemoteIP: "10.10.0.45", RemotePort: 5432, State: "ESTAB", PID: 2184, Process: "gateway-svc", L7Proto: "PostgreSQL", PeerHint: "db-primary", OutNIC: "eth1", HopKind: HopKindOnLink, RouteCIDR: "10.10.0.0/24", RouteRaw: "10.10.0.0/24 dev eth1 proto kernel scope link"},
			{Proto: "tcp", Direction: DirOutbound, LocalIP: "10.10.0.12", LocalPort: 44128, RemoteIP: "10.10.0.52", RemotePort: 6379, State: "ESTAB", PID: 2184, Process: "gateway-svc", L7Proto: "Redis", PeerHint: "redis-cluster-01", OutNIC: "eth1", HopKind: HopKindOnLink, RouteCIDR: "10.10.0.0/24", RouteRaw: "10.10.0.0/24 dev eth1 proto kernel scope link"},
			{Proto: "tcp", Direction: DirOutbound, LocalIP: "10.10.0.12", LocalPort: 52804, RemoteIP: "10.20.8.15", RemotePort: 8443, State: "ESTAB", PID: 2184, Process: "gateway-svc", L7Proto: "HTTPS", PeerHint: "payment-core", OutNIC: "eth1", HopKind: HopKindGateway, GatewayIP: "10.10.0.254", GatewayMAC: "ac:1f:6b:99:00:fe", RouteCIDR: "10.20.0.0/16", RouteRaw: "10.20.0.0/16 via 10.10.0.254 dev eth1 metric 50", RouteMetric: 50},
			{Proto: "tcp", Direction: DirOutbound, LocalIP: "10.88.0.1", LocalPort: 38210, RemoteIP: "10.88.0.9", RemotePort: 8080, State: "ESTAB", PID: 2184, Process: "gateway-svc", L7Proto: "gRPC", PeerHint: "edge-tokyo", OutNIC: "wg0", HopKind: HopKindWGTunnel, RouteCIDR: "10.88.0.0/24", RouteRaw: "10.88.0.0/24 dev wg0 scope link"},
			{Proto: "tcp", Direction: DirOutbound, LocalIP: "172.17.0.1", LocalPort: 39100, RemoteIP: "172.17.0.3", RemotePort: 8080, State: "ESTAB", PID: 2184, Process: "gateway-svc", L7Proto: "gRPC", PeerHint: "api-worker-01", OutNIC: "docker0", HopKind: HopKindBridge, RouteCIDR: "172.17.0.0/16", RouteRaw: "172.17.0.0/16 dev docker0 scope link"},
			{Proto: "tcp", Direction: DirInbound, LocalIP: "172.17.0.1", LocalPort: 9100, RemoteIP: "172.17.0.5", RemotePort: 46112, State: "ESTAB", PID: 1120, Process: "node_exporter", L7Proto: "Metrics", PeerHint: "prometheus", OutNIC: "docker0", HopKind: HopKindBridge, RouteCIDR: "172.17.0.0/16", RouteRaw: "172.17.0.0/16 dev docker0 scope link"},
		},
		Listeners: []SocketListener{
			{Proto: "tcp", BindIP: "0.0.0.0", Port: 443, NIC: "eth0", Exposure: ExposurePublic, PID: 1042, Process: "nginx", L7Proto: "HTTPS"},
			{Proto: "tcp", BindIP: "10.10.0.12", Port: 8080, NIC: "eth1", Exposure: ExposureLAN, PID: 2184, Process: "gateway-svc", L7Proto: "gRPC"},
			{Proto: "udp", BindIP: "0.0.0.0", Port: 51820, NIC: "wg0", Exposure: ExposurePublic, PID: 0, Process: "wireguard-kernel", L7Proto: "WireGuard"},
			{Proto: "tcp", BindIP: "127.0.0.1", Port: 22, NIC: "lo", Exposure: ExposureLoopback, PID: 892, Process: "sshd", L7Proto: "SSH"},
			{Proto: "tcp", BindIP: "127.0.0.1", Port: 6379, NIC: "lo", Exposure: ExposureLoopback, PID: 904, Process: "redis-server", L7Proto: "Redis"},
		},
		Capture: CaptureCapability{
			Mode:           CaptureModeNeedsSudoPassword,
			TcpdumpPath:    "/usr/bin/tcpdump",
			TcpdumpVersion: "4.99.4",
			UID:            1000,
			Username:       "ops",
			HasSudo:        true,
			DistroID:       "ubuntu",
			InstallHint:    "sudo apt-get update && sudo apt-get install -y tcpdump",
			Reason:         "Requires sudo elevation or least-privilege setcap",
		},
	}
}

// abbreviateEdgeProto shortens verbose L7 protocol names for compact mid-edge badges.
func abbreviateEdgeProto(proto string) string {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "wireguard":
		return "WG"
	case "postgresql":
		return "PG"
	case "metrics":
		return "Prom"
	case "elasticsearch":
		return "ES"
	default:
		return proto
	}
}

func abbreviateEdgeLabel(lbl string) string {
	parts := strings.SplitN(strings.TrimSpace(lbl), " ", 2)
	if len(parts) == 2 {
		return abbreviateEdgeProto(parts[0]) + " " + parts[1]
	}
	return abbreviateEdgeProto(lbl)
}

func nicTypeBadgeUpper(t NICType) string {
	switch t {
	case NICTypeWAN:
		return "WAN"
	case NICTypeLAN:
		return "LAN"
	case NICTypeWireGuard:
		return "WIREGUARD"
	case NICTypeBridge:
		return "BRIDGE"
	case NICTypeTunnel:
		return "TUNNEL"
	case NICTypeLoopback:
		return "LOOPBACK"
	default:
		return strings.ToUpper(string(t))
	}
}
