//go:build !linux && !windows

package nettopo

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/nettopo"
)

func collectPlatformSnapshot(ctx context.Context, prev *nettopo.HostTopologySnapshot) nettopo.HostTopologySnapshot {
	cctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	now := time.Now()
	cmd := exec.CommandContext(cctx, "sh", "-c", nettopo.BuildLocalProbeCommand())
	var out bytes.Buffer
	cmd.Stdout = &out
	_ = cmd.Run()

	snap := nettopo.ParseProbeOutput(out.String(), "", prev, now)
	snap.OSFamily = runtime.GOOS
	snap.SSHClientIP = ""
	if len(snap.NICs) == 0 {
		snap.NICs = collectPureGoNICs()
	}
	if len(snap.Connections) == 0 && len(snap.Listeners) == 0 {
		conns, listeners := collectLsofSockets(ctx, snap.NICs)
		snap.Connections = conns
		snap.Listeners = listeners
	}
	if snap.HostAddr == "" {
		snap.HostAddr = primaryHostIPFromNICs(snap.NICs)
	}
	nettopo.ResolveSnapshotRoutes(&snap, prev)
	return snap
}

func collectLsofSockets(ctx context.Context, nics []nettopo.NICInfo) ([]nettopo.SocketConn, []nettopo.SocketListener) {
	cctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(cctx, "lsof", "-nP", "-iTCP", "-iUDP")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, nil
	}

	var conns []nettopo.SocketConn
	var listeners []nettopo.SocketListener
	seenListen := map[string]bool{}
	seenConn := map[string]bool{}

	for i, line := range strings.Split(out.String(), "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 9 {
			continue
		}
		proc := fields[0]
		pid, _ := strconv.Atoi(fields[1])
		proto := strings.ToLower(fields[7])
		if proto != "tcp" && proto != "udp" {
			continue
		}
		addrSpec := fields[8]
		state := ""
		if len(fields) >= 10 {
			state = strings.Trim(fields[9], "()")
		}
		if strings.Contains(addrSpec, "->") {
			localPart, remotePart, _ := strings.Cut(addrSpec, "->")
			lip, lport := splitDarwinHostPort(localPart)
			rip, rport := splitDarwinHostPort(remotePart)
			if rport <= 0 || rip == "" {
				continue
			}
			ck := fmt.Sprintf("%s|%s|%d|%s|%d", proto, lip, lport, rip, rport)
			if seenConn[ck] {
				continue
			}
			seenConn[ck] = true
			dir := nettopo.DirOutbound
			if seenListen[fmt.Sprintf("%s|%d", proto, lport)] {
				dir = nettopo.DirInbound
			}
			svcPort := rport
			if dir == nettopo.DirInbound {
				svcPort = lport
			}
			conns = append(conns, nettopo.SocketConn{
				Proto:      proto,
				Direction:  dir,
				LocalIP:    lip,
				LocalPort:  lport,
				RemoteIP:   rip,
				RemotePort: rport,
				State:      state,
				PID:        pid,
				Process:    proc,
				L7Proto:    nettopo.InferL7Protocol(proto, svcPort, proc),
			})
		} else if state == "LISTEN" || proto == "udp" {
			lip, lport := splitDarwinHostPort(addrSpec)
			if lport <= 0 {
				continue
			}
			seenListen[fmt.Sprintf("%s|%d", proto, lport)] = true
			nicName, exp := nettopo.ResolveListenerBinding(lip, nics)
			lk := fmt.Sprintf("%s|%s|%d", nicName, proto, lport)
			if seenListen[lk] {
				continue
			}
			seenListen[lk] = true
			listeners = append(listeners, nettopo.SocketListener{
				Proto:    proto,
				BindIP:   lip,
				Port:     lport,
				NIC:      nicName,
				Exposure: exp,
				PID:      pid,
				Process:  proc,
				L7Proto:  nettopo.InferL7Protocol(proto, lport, proc),
			})
		}
	}
	return conns, listeners
}

func splitDarwinHostPort(tok string) (string, int) {
	tok = strings.TrimSpace(tok)
	idx := strings.LastIndexByte(tok, ':')
	if idx < 0 {
		return tok, 0
	}
	host := strings.TrimSuffix(strings.TrimPrefix(tok[:idx], "["), "]")
	if host == "*" {
		host = "0.0.0.0"
	}
	port, _ := strconv.Atoi(tok[idx+1:])
	return host, port
}
