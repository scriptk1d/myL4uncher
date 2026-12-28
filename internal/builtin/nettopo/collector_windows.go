//go:build windows

package nettopo

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/nettopo"
)

func collectPlatformSnapshot(ctx context.Context, prev *nettopo.HostTopologySnapshot) nettopo.HostTopologySnapshot {
	now := time.Now()
	nics := collectPureGoNICs()
	enrichWindowsInterfaceStats(ctx, nics)

	pidMap := collectWindowsPIDMap(ctx)
	routes := collectWindowsRoutes(ctx, nics)
	neighbors := collectWindowsNeighbors(ctx, nics)
	conns, listeners := collectWindowsNetstat(ctx, nics, pidMap)

	snap := nettopo.HostTopologySnapshot{
		OSFamily:    "windows",
		CollectedAt: now,
		NICs:        nics,
		Routes:      routes,
		Neighbors:   neighbors,
		Connections: conns,
		Listeners:   listeners,
		HostAddr:    primaryHostIPFromNICs(nics),
	}
	nettopo.ResolveSnapshotRoutes(&snap, prev)
	return snap
}

func runHiddenCmd(ctx context.Context, timeout time.Duration, name string, args ...string) string {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var out bytes.Buffer
	cmd.Stdout = &out
	_ = cmd.Run()
	return out.String()
}

func enrichWindowsInterfaceStats(ctx context.Context, nics []nettopo.NICInfo) {
	// netstat -e reports aggregate Ethernet RX/TX bytes when per-adapter counters are unavailable without cgo.
	raw := runHiddenCmd(ctx, 900*time.Millisecond, "netstat", "-e")
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 {
			rx, err1 := strconv.ParseUint(fields[1], 10, 64)
			tx, err2 := strconv.ParseUint(fields[2], 10, 64)
			if err1 == nil && err2 == nil && (rx > 0 || tx > 0) {
				for i := range nics {
					if nics[i].Type != nettopo.NICTypeLoopback && nics[i].State == "UP" {
						nics[i].RxBytes = rx
						nics[i].TxBytes = tx
						break
					}
				}
				break
			}
		}
	}
}

func collectWindowsPIDMap(ctx context.Context) map[int]string {
	out := map[int]string{}
	raw := runHiddenCmd(ctx, 1200*time.Millisecond, "tasklist", "/FO", "CSV", "/NH")
	r := csv.NewReader(strings.NewReader(raw))
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil {
		return out
	}
	for _, rec := range records {
		if len(rec) >= 2 {
			if pid, pErr := strconv.Atoi(strings.TrimSpace(rec[1])); pErr == nil && pid > 0 {
				out[pid] = strings.TrimSpace(rec[0])
			}
		}
	}
	return out
}

func matchNICByIP(ipStr string, nics []nettopo.NICInfo) string {
	ipStr = strings.TrimSpace(ipStr)
	for _, n := range nics {
		for _, cidr := range append(append([]string(nil), n.IPv4s...), n.IPv6s...) {
			addr, _, _ := strings.Cut(cidr, "/")
			if addr == ipStr {
				return n.Name
			}
		}
	}
	for _, n := range nics {
		if n.Type != nettopo.NICTypeLoopback && n.State == "UP" {
			return n.Name
		}
	}
	if len(nics) > 0 {
		return nics[0].Name
	}
	return "eth0"
}

func collectWindowsRoutes(ctx context.Context, nics []nettopo.NICInfo) []nettopo.RouteEntry {
	raw := runHiddenCmd(ctx, 1200*time.Millisecond, "route", "print", "-4")
	var routes []nettopo.RouteEntry
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 5 {
			continue
		}
		dstIP := net.ParseIP(fields[0])
		maskIP := net.ParseIP(fields[1])
		if dstIP == nil || maskIP == nil || dstIP.To4() == nil || maskIP.To4() == nil {
			continue
		}
		ones, _ := net.IPMask(maskIP.To4()).Size()
		dstCIDR := fmt.Sprintf("%s/%d", dstIP.To4().String(), ones)
		gw := fields[2]
		if net.ParseIP(gw) == nil {
			gw = ""
		}
		ifaceIP := fields[3]
		metric, _ := strconv.Atoi(fields[4])
		dev := matchNICByIP(ifaceIP, nics)
		routes = append(routes, nettopo.RouteEntry{
			Dst:     dstCIDR,
			Gateway: gw,
			Dev:     dev,
			Metric:  metric,
			RawLine: strings.TrimSpace(line),
		})
	}
	return routes
}

func collectWindowsNeighbors(ctx context.Context, nics []nettopo.NICInfo) []nettopo.NeighborEntry {
	raw := runHiddenCmd(ctx, 1000*time.Millisecond, "arp", "-a")
	var out []nettopo.NeighborEntry
	curDev := ""
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.Contains(trimmed, "---") && strings.Contains(trimmed, ".") {
			fields := strings.Fields(trimmed)
			for _, f := range fields {
				if net.ParseIP(f) != nil {
					curDev = matchNICByIP(f, nics)
					break
				}
			}
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) >= 2 && net.ParseIP(fields[0]) != nil && strings.Count(fields[1], "-") == 5 {
			out = append(out, nettopo.NeighborEntry{
				Dst:    fields[0],
				Dev:    curDev,
				LLAddr: strings.ReplaceAll(fields[1], "-", ":"),
				State:  "REACHABLE",
			})
		}
	}
	return out
}

func splitWinAddrPort(tok string) (string, int) {
	tok = strings.TrimSpace(tok)
	idx := strings.LastIndexByte(tok, ':')
	if idx < 0 {
		return tok, 0
	}
	host := strings.TrimSuffix(strings.TrimPrefix(tok[:idx], "["), "]")
	if pct := strings.IndexByte(host, '%'); pct >= 0 {
		host = host[:pct]
	}
	port, _ := strconv.Atoi(tok[idx+1:])
	return host, port
}

func collectWindowsNetstat(ctx context.Context, nics []nettopo.NICInfo, pidMap map[int]string) ([]nettopo.SocketConn, []nettopo.SocketListener) {
	raw := runHiddenCmd(ctx, 1400*time.Millisecond, "netstat", "-ano")
	var conns []nettopo.SocketConn
	var listeners []nettopo.SocketListener
	listenSet := map[string]bool{}

	type rawSock struct {
		proto      string
		localIP    string
		localPort  int
		remoteIP   string
		remotePort int
		state      string
		pid        int
		isListen   bool
	}
	var rows []rawSock

	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		proto := strings.ToLower(fields[0])
		if proto != "tcp" && proto != "udp" {
			continue
		}
		lip, lport := splitWinAddrPort(fields[1])
		rip, rport := splitWinAddrPort(fields[2])
		var state string
		var pid int
		if proto == "tcp" && len(fields) >= 5 {
			state = strings.ToUpper(fields[3])
			pid, _ = strconv.Atoi(fields[4])
		} else {
			state = "UNCONN"
			pid, _ = strconv.Atoi(fields[len(fields)-1])
		}
		isListen := state == "LISTENING" || (proto == "udp" && (rport == 0 || rip == "*" || rip == "0.0.0.0" || rip == "::"))
		if isListen && lport > 0 {
			listenSet[fmt.Sprintf("%s|%d", proto, lport)] = true
		}
		rows = append(rows, rawSock{
			proto: proto, localIP: lip, localPort: lport,
			remoteIP: rip, remotePort: rport, state: state,
			pid: pid, isListen: isListen,
		})
	}

	seenListen := map[string]bool{}
	for _, r := range rows {
		proc := pidMap[r.pid]
		if r.isListen {
			if r.localPort <= 0 {
				continue
			}
			nicName, exp := nettopo.ResolveListenerBinding(r.localIP, nics)
			key := fmt.Sprintf("%s|%s|%d", nicName, r.proto, r.localPort)
			if seenListen[key] {
				continue
			}
			seenListen[key] = true
			listeners = append(listeners, nettopo.SocketListener{
				Proto:    r.proto,
				BindIP:   r.localIP,
				Port:     r.localPort,
				NIC:      nicName,
				Exposure: exp,
				PID:      r.pid,
				Process:  proc,
				L7Proto:  nettopo.InferL7Protocol(r.proto, r.localPort, proc),
			})
			continue
		}
		if r.state == "TIME_WAIT" || r.state == "CLOSE_WAIT" || r.remotePort <= 0 || r.remoteIP == "" || r.remoteIP == "*" || r.remoteIP == "0.0.0.0" || r.remoteIP == "::" {
			continue
		}
		dir := nettopo.DirOutbound
		if listenSet[fmt.Sprintf("%s|%d", r.proto, r.localPort)] {
			dir = nettopo.DirInbound
		}
		svcPort := r.remotePort
		if dir == nettopo.DirInbound {
			svcPort = r.localPort
		}
		conns = append(conns, nettopo.SocketConn{
			Proto:      r.proto,
			Direction:  dir,
			LocalIP:    r.localIP,
			LocalPort:  r.localPort,
			RemoteIP:   r.remoteIP,
			RemotePort: r.remotePort,
			State:      r.state,
			PID:        r.pid,
			Process:    proc,
			L7Proto:    nettopo.InferL7Protocol(r.proto, svcPort, proc),
		})
	}
	return conns, listeners
}
