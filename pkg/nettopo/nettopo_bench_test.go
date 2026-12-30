package nettopo

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func buildLargeHostProbeSample() string {
	var b strings.Builder
	b.WriteString(markerMeta + "\nHOST=prod-edge-01\nUSER=ops\nUID=1000\nOS=Linux\nSSH_CONN=10.20.0.5 54321 10.20.0.10 22\n")
	b.WriteString(markerAddr + "\n[")
	for i := 0; i < 8; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"ifindex":%d,"ifname":"eth%d","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"mtu":1500,"operstate":"UP","address":"02:42:ac:11:00:%02x","stats64":{"rx":{"bytes":%d,"packets":%d},"tx":{"bytes":%d,"packets":%d}},"addr_info":[{"family":"inet","local":"10.%d.0.10","prefixlen":24,"scope":"global"},{"family":"inet6","local":"fe80::%x","prefixlen":64,"scope":"link"}]}`,
			i+1, i, i+1, (i+1)*10485760, (i+1)*9000, (i+1)*5242880, (i+1)*6000, 20+i, i+10)
	}
	b.WriteString("]\n")

	b.WriteString(markerRoute4 + "\n[")
	b.WriteString(`{"dst":"default","gateway":"10.20.0.1","dev":"eth0","protocol":"dhcp","metric":100}`)
	for i := 0; i < 24; i++ {
		fmt.Fprintf(&b, `,{"dst":"10.%d.0.0/24","dev":"eth%d","protocol":"kernel","scope":"link","prefsrc":"10.%d.0.10","metric":%d}`,
			20+(i%8), i%8, 20+(i%8), 100+i)
	}
	b.WriteString("]\n")
	b.WriteString(markerRoute6 + "\n[]\n")

	b.WriteString(markerNeigh + "\n[")
	for i := 0; i < 64; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"dst":"10.%d.0.%d","dev":"eth%d","lladdr":"02:42:ac:12:%02x:%02x","state":["REACHABLE"]}`,
			20+(i%8), 2+(i%200), i%8, i/16, i%256)
	}
	b.WriteString("]\n")

	b.WriteString(markerSS + "\n")
	for i := 0; i < 300; i++ {
		proto := "tcp"
		state := "ESTAB"
		if i%5 == 0 {
			state = "LISTEN"
		}
		if i%7 == 0 {
			proto = "udp"
			state = "UNCONN"
		}
		fmt.Fprintf(&b, "%s %s 0 0 10.%d.0.10:%d 10.%d.0.%d:%d users:((\"svc-%d\",pid=%d,fd=%d))\n",
			proto, state, 20+(i%8), 8000+(i%50), 20+(i%8), 2+(i%200), 30000+i, i%18, 1000+(i%18), 3+(i%20))
	}
	b.WriteString(markerPreflight + "\nTCPDUMP=/usr/sbin/tcpdump\nTDVER=tcpdump version 4.99.4\nGROUPS=ops adm\nHAS_SUDO=1\nSUDO_NOPASS=0\nNNP=0\nDISTRO=debian\n")
	b.WriteString(markerEnd + "\n")
	return b.String()
}

func BenchmarkParseProbeOutputLargeHost(b *testing.B) {
	sample := buildLargeHostProbeSample()
	now := time.Unix(1735488000, 0)
	prev := ParseProbeOutput(sample, "10.20.0.10:22", nil, now.Add(-2*time.Second))
	if len(prev.NICs) != 8 || len(prev.Connections)+len(prev.Listeners) < 250 {
		b.Fatalf("unexpected parsed counts: nics=%d conns=%d listeners=%d", len(prev.NICs), len(prev.Connections), len(prev.Listeners))
	}
	b.SetBytes(int64(len(sample)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snap := ParseProbeOutput(sample, "10.20.0.10:22", &prev, now)
		g := BuildHostTopologyTree(snap, TreeFilterOptions{})
		if len(g.Nodes) == 0 {
			b.Fatal("empty tree nodes")
		}
	}
}
