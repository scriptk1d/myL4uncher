//go:build linux

package nettopo

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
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
	snap.OSFamily = "linux"
	snap.SSHClientIP = ""
	if len(snap.NICs) == 0 {
		snap.NICs = collectPureGoNICs()
	}
	enrichSysfsTrafficCounters(snap.NICs)
	if snap.HostAddr == "" {
		snap.HostAddr = primaryHostIPFromNICs(snap.NICs)
	}
	nettopo.ResolveSnapshotRoutes(&snap, prev)
	return snap
}

func enrichSysfsTrafficCounters(nics []nettopo.NICInfo) {
	for i := range nics {
		name := nics[i].Name
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || filepath.Base(name) != name {
			continue
		}
		if nics[i].RxBytes == 0 {
			if raw, err := os.ReadFile(filepath.Join("/sys/class/net", nics[i].Name, "statistics/rx_bytes")); err == nil {
				if v, pErr := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64); pErr == nil {
					nics[i].RxBytes = v
				}
			}
		}
		if nics[i].TxBytes == 0 {
			if raw, err := os.ReadFile(filepath.Join("/sys/class/net", nics[i].Name, "statistics/tx_bytes")); err == nil {
				if v, pErr := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64); pErr == nil {
					nics[i].TxBytes = v
				}
			}
		}
	}
}
