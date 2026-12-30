package nettopo

import (
	"strings"
	"time"
)

// BuildLocalProbeCommand returns an unprivileged, strictly read-only POSIX shell command
// that collects local NICs, routes, neighbor cache, and active sockets without invoking sudo.
func BuildLocalProbeCommand() string {
	return strings.Join([]string{
		`printf '%s\n' '` + markerMeta + `'`,
		`printf 'HOST=%s\n' "$(hostname 2>/dev/null || uname -n 2>/dev/null || echo localhost)"`,
		`printf 'USER=%s\n' "$(id -un 2>/dev/null || whoami 2>/dev/null || echo user)"`,
		`printf 'UID=%s\n' "$(id -u 2>/dev/null || echo 1000)"`,
		`printf 'OS=%s\n' "$(uname -s 2>/dev/null || echo Linux)"`,
		`printf '%s\n' '` + markerAddr + `'`,
		`ip -j -s addr show 2>/dev/null || ifconfig -a 2>/dev/null || true`,
		`printf '\n%s\n' '` + markerRoute4 + `'`,
		`ip -j route show table all 2>/dev/null || ip -j route show 2>/dev/null || netstat -rn 2>/dev/null || cat /proc/net/route 2>/dev/null || true`,
		`printf '\n%s\n' '` + markerRoute6 + `'`,
		`ip -6 -j route show 2>/dev/null || true`,
		`printf '\n%s\n' '` + markerNeigh + `'`,
		`ip -j neigh show 2>/dev/null || arp -an 2>/dev/null || cat /proc/net/arp 2>/dev/null || true`,
		`printf '\n%s\n' '` + markerSS + `'`,
		`ss -tunapH 2>/dev/null || ss -tunap 2>/dev/null || netstat -tunap 2>/dev/null || netstat -anv 2>/dev/null || true`,
		`printf '\n%s\n' '` + markerProcNet + `'`,
		`if [ -r /proc/net/tcp ]; then printf '__TCP4__\n'; cat /proc/net/tcp 2>/dev/null; fi`,
		`if [ -r /proc/net/tcp6 ]; then printf '__TCP6__\n'; cat /proc/net/tcp6 2>/dev/null; fi`,
		`if [ -r /proc/net/udp ]; then printf '__UDP4__\n'; cat /proc/net/udp 2>/dev/null; fi`,
		`if [ -r /proc/net/udp6 ]; then printf '__UDP6__\n'; cat /proc/net/udp6 2>/dev/null; fi`,
		`printf '\n%s\n' '` + markerProcFD + `'`,
		`if [ -d /proc ]; then ls -ln /proc/[0-9]*/fd 2>/dev/null | awk '/^\/proc\/[0-9]+\/fd:/{pid=$0;sub(/^\/proc\//,"",pid);sub(/\/fd:$/,"",pid);next}/socket:\[[0-9]+\]/{if(match($0,/socket:\[[0-9]+\]/)){ino=substr($0,RSTART+8,RLENGTH-9);if(!(ino in s)){s[ino]=1;c="";f="/proc/" pid "/comm";if((getline c < f)>0)close(f);print ino,pid,c}}}' 2>/dev/null || true; fi`,
		`printf '%s\n' '` + markerEnd + `'`,
	}, "; ")
}

// ClassifyNICInfo exposes semantic NIC classification (WAN, LAN, WireGuard, Bridge, Tunnel, Loopback) for native collectors.
func ClassifyNICInfo(nic NICInfo) NICType {
	return classifyNIC(nic)
}

// ResolveListenerBinding maps a listener bind address to its host NIC name and exposure scope.
func ResolveListenerBinding(bindIP string, nics []NICInfo) (string, ExposureScope) {
	return resolveListenerNICAndExposure(bindIP, nics)
}

// ResolveSnapshotRoutes computes throughput deltas against prev and resolves outbound NICs, next-hop gateways,
// ARP MACs, and L7 protocol hints for every connection and listener in snap using a pre-indexed route table.
func ResolveSnapshotRoutes(snap *HostTopologySnapshot, prev *HostTopologySnapshot) {
	if snap == nil {
		return
	}
	if snap.CollectedAt.IsZero() {
		snap.CollectedAt = time.Now()
	}
	for i := range snap.NICs {
		if snap.NICs[i].Type == "" {
			snap.NICs[i].Type = classifyNIC(snap.NICs[i])
		}
	}
	if prev != nil && !prev.CollectedAt.IsZero() {
		dt := snap.CollectedAt.Sub(prev.CollectedAt).Seconds()
		if dt > 0.2 {
			prevByName := make(map[string]NICInfo, len(prev.NICs))
			for _, pn := range prev.NICs {
				prevByName[pn.Name] = pn
			}
			for i := range snap.NICs {
				if pn, ok := prevByName[snap.NICs[i].Name]; ok {
					if snap.NICs[i].RxBytes >= pn.RxBytes {
						snap.NICs[i].RxRateBps = float64(snap.NICs[i].RxBytes-pn.RxBytes) / dt
					}
					if snap.NICs[i].TxBytes >= pn.TxBytes {
						snap.NICs[i].TxRateBps = float64(snap.NICs[i].TxBytes-pn.TxBytes) / dt
					}
				}
			}
		}
	}
	routeIdx := newSnapshotRouteIndex(snap.NICs, snap.Routes, snap.Neighbors)
	for i := range snap.Listeners {
		if snap.Listeners[i].NIC == "" {
			nicName, exp := routeIdx.resolveListenerBinding(snap.Listeners[i].BindIP)
			snap.Listeners[i].NIC = nicName
			snap.Listeners[i].Exposure = exp
		}
		if snap.Listeners[i].L7Proto == "" {
			snap.Listeners[i].L7Proto = InferL7Protocol(snap.Listeners[i].Proto, snap.Listeners[i].Port, snap.Listeners[i].Process)
		}
	}
	for i := range snap.Connections {
		svcPort := snap.Connections[i].RemotePort
		if snap.Connections[i].Direction == DirInbound {
			svcPort = snap.Connections[i].LocalPort
		}
		if snap.Connections[i].L7Proto == "" {
			snap.Connections[i].L7Proto = InferL7Protocol(snap.Connections[i].Proto, svcPort, snap.Connections[i].Process)
		}
		routeIdx.resolveConn(&snap.Connections[i])
	}
}
