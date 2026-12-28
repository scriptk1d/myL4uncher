package nettopo

import (
	"context"
	"net"
	"os"
	"os/user"
	"runtime"
	"strings"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/nettopo"
)

// CollectLocalSnapshot gathers a read-only local host network topology snapshot (NICs, routes,
// ARP/NDP neighbors, listening ports, and active TCP/UDP connections) without blocking the UI thread.
func CollectLocalSnapshot(ctx context.Context, prev *nettopo.HostTopologySnapshot) nettopo.HostTopologySnapshot {
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
	}
	snap := collectPlatformSnapshot(ctx, prev)
	if strings.TrimSpace(snap.Hostname) == "" || snap.Hostname == "remote-host" {
		if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
			snap.Hostname = strings.TrimSpace(h)
		} else {
			snap.Hostname = "localhost"
		}
	}
	if strings.TrimSpace(snap.Username) == "" || snap.Username == "user" {
		if u, err := user.Current(); err == nil && u != nil && strings.TrimSpace(u.Username) != "" {
			name := strings.TrimSpace(u.Username)
			if idx := strings.LastIndexByte(name, '\\'); idx >= 0 {
				name = name[idx+1:]
			}
			snap.Username = name
		}
	}
	if snap.OSFamily == "" {
		snap.OSFamily = runtime.GOOS
	}
	if len(snap.NICs) == 0 {
		snap.NICs = collectPureGoNICs()
	}
	if snap.HostAddr == "" {
		snap.HostAddr = primaryHostIPFromNICs(snap.NICs)
	}
	nettopo.ResolveSnapshotRoutes(&snap, prev)
	return snap
}

func collectPureGoNICs() []nettopo.NICInfo {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	out := make([]nettopo.NICInfo, 0, len(ifaces))
	for _, iface := range ifaces {
		state := "DOWN"
		if iface.Flags&net.FlagUp != 0 {
			state = "UP"
		}
		nic := nettopo.NICInfo{
			Name:  iface.Name,
			State: state,
			MAC:   iface.HardwareAddr.String(),
			MTU:   iface.MTU,
		}
		if addrs, aErr := iface.Addrs(); aErr == nil {
			for _, addr := range addrs {
				s := addr.String()
				ipStr, _, _ := strings.Cut(s, "/")
				ip := net.ParseIP(ipStr)
				if ip == nil {
					continue
				}
				if ip.To4() != nil {
					nic.IPv4s = append(nic.IPv4s, s)
				} else if !ip.IsLinkLocalUnicast() {
					nic.IPv6s = append(nic.IPv6s, s)
				}
			}
		}
		nic.Type = nettopo.ClassifyNICInfo(nic)
		out = append(out, nic)
	}
	return out
}

func primaryHostIPFromNICs(nics []nettopo.NICInfo) string {
	for _, n := range nics {
		if n.Type == nettopo.NICTypeLoopback || len(n.IPv4s) == 0 {
			continue
		}
		ip, _, _ := strings.Cut(n.IPv4s[0], "/")
		if ip != "" {
			return ip
		}
	}
	return "127.0.0.1"
}
