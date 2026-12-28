package nettopo

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/nettopo"
)

// Provider exposes the Local Network Information & Interactive 4-Column Topology Graph workbench.
type Provider struct{}

// NewProvider initializes the Local Network Topology built-in provider.
func NewProvider() *Provider {
	return &Provider{}
}

// Manifest declares the Local Network Information & Topology Graph feature.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:            "nettopo",
		Name:          "Local Network Topology",
		NameZH:        "本地网络信息与拓扑图",
		Description:   "Interactive 4-column local NIC, route gateway, listening port, and active socket topology graph",
		DescriptionZH: "交互式本机网卡、路由网关、ARP 邻居、监听端口与活跃连接四级拓扑图及网络详情工作台",
		Icon:          uikit.IconNetwork,
		Features: []core.FeatureSpec{
			{
				Code:       "nettopo.local",
				Title:      "Local Network Info & Topology Graph",
				TitleZH:    "本地网络信息与拓扑图",
				Subtitle:   "Visualize local NICs, IPv4/IPv6 routes, gateways, ARP neighbors, listening ports, and active sockets",
				SubtitleZH: "可视化查看本机网卡、IP/MAC/MTU、路由下一跳网关、监听端口与活跃进程网络连接拓扑",
				Keywords: []string{
					"network", "nettopo", "topology", "topo", "nic", "interface", "ip", "ifconfig", "ipconfig",
					"route", "gateway", "arp", "port", "ports", "listen", "socket", "netstat", "ss",
					"网络", "本地网络", "拓扑", "拓扑图", "网络拓扑", "网卡", "路由", "网关", "端口", "监听端口", "网络连接",
				},
				Mode:       core.ModeWindow,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "nettopo"},
					{Kind: core.TriggerKeyword, Keyword: "topo"},
					{Kind: core.TriggerKeyword, Keyword: "ports"},
					{Kind: core.TriggerKeyword, Keyword: "ifconfig"},
				},
			},
		},
	}
}

// DynamicCandidates is unused for Local Network Topology.
func (p *Provider) DynamicCandidates(string, core.Payload) []core.Candidate { return nil }

// ExecuteInstant is unused for Local Network Topology.
func (p *Provider) ExecuteInstant(string, string, core.Payload, core.HostContext) bool { return false }

// OpenSession creates a new Local Network Information & Topology Graph window session.
func (p *Provider) OpenSession(ctx core.SessionContext) core.ToolSession {
	return newNetTopoSession(ctx)
}

type topoOffset struct {
	DX float32
	DY float32
}

type netTopoSession struct {
	ctx core.SessionContext

	viewTab        *ui.Signal[int] // 0 = Topology Graph, 1 = NIC / Route / Port Tables
	snapshotSig    *ui.Signal[*nettopo.HostTopologySnapshot]
	loadingSig     *ui.Signal[bool]
	autoPollSig    *ui.Signal[bool]
	dirFilterSig   *ui.Signal[string] // "all" | "outbound" | "inbound" | "listening"
	protoFilterSig *ui.Signal[string] // "all" or protocol label
	searchSig      *ui.Signal[string]
	collapsedSig   *ui.Signal[map[string]bool]
	focusNICSig    *ui.Signal[string]
	focusPeerSig   *ui.Signal[string]
	focusListenSig *ui.Signal[bool]
	zoomPctSig     *ui.Signal[int]
	panXSig        *ui.Signal[float32]
	panYSig        *ui.Signal[float32]
	offsetsSig     *ui.Signal[map[string]topoOffset]
	selectedIDSig  *ui.Signal[string]
	revisionSig    *ui.Signal[int]

	mu                 sync.Mutex
	uiCtx              *ui.Context
	closed             bool
	refreshing         atomic.Bool
	prevSnap           *nettopo.HostTopologySnapshot
	initialCollapseSet bool
	userPannedOrZoomed bool
	viewportW          float32
	viewportH          float32
	lastFittedW        float32
	lastFittedH        float32
	stopPoll           chan struct{}
	stopOnce           sync.Once
}

func newNetTopoSession(ctx core.SessionContext) *netTopoSession {
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("过滤网卡、IP、网关、端口、进程名或协议…", "Filter NIC, IP, gateway, port, process, or protocol…"))
	}

	// Seed an ultra-fast pure-Go NIC snapshot synchronously so initial frame renders immediately with zero blank flash.
	seedNICs := collectPureGoNICs()
	seedSnap := &nettopo.HostTopologySnapshot{
		Hostname:    "localhost",
		HostAddr:    primaryHostIPFromNICs(seedNICs),
		NICs:        seedNICs,
		CollectedAt: time.Now(),
	}

	nt := &netTopoSession{
		ctx:            ctx,
		viewTab:        ui.NewSignal(0),
		snapshotSig:    ui.NewSignalFunc[*nettopo.HostTopologySnapshot](seedSnap, nil),
		loadingSig:     ui.NewSignal(false),
		autoPollSig:    ui.NewSignal(true),
		dirFilterSig:   ui.NewSignal("all"),
		protoFilterSig: ui.NewSignal("all"),
		searchSig:      ui.NewSignal(strings.TrimSpace(ctx.Query)),
		collapsedSig:   ui.NewSignalFunc(map[string]bool{}, nil),
		focusNICSig:    ui.NewSignal(""),
		focusPeerSig:   ui.NewSignal(""),
		focusListenSig: ui.NewSignal(false),
		zoomPctSig:     ui.NewSignal(92),
		panXSig:        ui.NewSignal[float32](32),
		panYSig:        ui.NewSignal[float32](36),
		offsetsSig:     ui.NewSignalFunc(map[string]topoOffset{}, nil),
		selectedIDSig:  ui.NewSignal(""),
		revisionSig:    ui.NewSignal(0),
		viewportW:      860,
		viewportH:      560,
		stopPoll:       make(chan struct{}),
	}
	return nt
}

func (nt *netTopoSession) ManifestID() string   { return "nettopo" }
func (nt *netTopoSession) FeatureCode() string  { return "nettopo.local" }
func (nt *netTopoSession) Title() string        { return i18n.T("本地网络信息与拓扑图", "Local Network Topology") }
func (nt *netTopoSession) Icon() *ui.SVG        { return uikit.IconNetwork }
func (nt *netTopoSession) PreferredWidth() int  { return 1180 }
func (nt *netTopoSession) PreferredHeight() int { return 680 }

func (nt *netTopoSession) Close() {
	nt.stopOnce.Do(func() {
		nt.mu.Lock()
		nt.closed = true
		nt.uiCtx = nil
		nt.mu.Unlock()
		close(nt.stopPoll)
	})
}

func (nt *netTopoSession) postUI(fn func()) {
	nt.mu.Lock()
	c := nt.uiCtx
	closed := nt.closed
	nt.mu.Unlock()
	if closed || c == nil || fn == nil {
		return
	}
	c.Post(func() {
		nt.mu.Lock()
		stillOpen := !nt.closed
		nt.mu.Unlock()
		if stillOpen {
			fn()
		}
	})
}

func (nt *netTopoSession) bump() {
	nt.revisionSig.Set(nt.revisionSig.Peek() + 1)
}

func (nt *netTopoSession) triggerRefreshAsync() {
	if !nt.refreshing.CompareAndSwap(false, true) {
		return
	}
	nt.postUI(func() { nt.loadingSig.Set(true) })

	go func() {
		defer nt.refreshing.Store(false)
		nt.mu.Lock()
		prev := nt.prevSnap
		closed := nt.closed
		nt.mu.Unlock()
		if closed {
			return
		}

		cctx, cancel := context.WithTimeout(context.Background(), 2800*time.Millisecond)
		snap := CollectLocalSnapshot(cctx, prev)
		cancel()

		snapCopy := snap
		nt.mu.Lock()
		nt.prevSnap = &snapCopy
		firstCollapse := !nt.initialCollapseSet
		if firstCollapse {
			nt.initialCollapseSet = true
		}
		nt.mu.Unlock()

		nt.postUI(func() {
			nt.loadingSig.Set(false)
			if firstCollapse {
				nt.collapsedSig.Set(nettopo.DefaultCollapsedNodes(snapCopy))
			}
			nt.snapshotSig.Set(&snapCopy)
			nt.bump()
		})
	}()
}

func (nt *netTopoSession) startPollLoopOnce() {
	nt.mu.Lock()
	alreadyHasCtx := nt.uiCtx != nil
	nt.uiCtx = ui.Current()
	nt.mu.Unlock()
	if alreadyHasCtx {
		return
	}
	nt.triggerRefreshAsync()
	go func() {
		tk := time.NewTicker(3 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-nt.stopPoll:
				return
			case <-tk.C:
				if nt.autoPollSig.Peek() {
					nt.triggerRefreshAsync()
				}
			}
		}
	}()
}

func (nt *netTopoSession) Actions() []core.ActionItem {
	zh := i18n.PeekZH()
	lblRefresh, lblFit, lblCopyJSON, lblToggleView := "Refresh Network Snapshot", "Fit Topology to Viewport", "Copy Full JSON Telemetry", "Switch Graph / Table View"
	if zh {
		lblRefresh, lblFit, lblCopyJSON, lblToggleView = "立即刷新本地网络快照", "自适应缩放拓扑视图", "复制完整网络 JSON 快照", "切换 拓扑图 / 网卡端口详情表"
	}
	return []core.ActionItem{
		{ID: "refresh", Title: lblRefresh, Shortcut: "Ctrl+R", Run: nt.triggerRefreshAsync},
		{ID: "fit", Title: lblFit, Run: func() {
			if snap := nt.snapshotSig.Peek(); snap != nil {
				tree := nt.buildCurrentTreePeek(*snap)
				nt.fitToTree(tree)
			}
		}},
		{ID: "toggle_view", Title: lblToggleView, Run: func() {
			if nt.viewTab.Peek() == 0 {
				nt.viewTab.Set(1)
			} else {
				nt.viewTab.Set(0)
			}
		}},
		{ID: "copy_json", Title: lblCopyJSON, Run: nt.copySnapshotJSON},
	}
}

func (nt *netTopoSession) copyText(val, toastMsg string) {
	if strings.TrimSpace(val) == "" {
		return
	}
	if nt.ctx.CopyText != nil {
		nt.ctx.CopyText(val)
	}
	if nt.ctx.Toast != nil && toastMsg != "" {
		nt.ctx.Toast(toastMsg)
	}
}

func (nt *netTopoSession) copySnapshotJSON() {
	snap := nt.snapshotSig.Peek()
	if snap == nil {
		return
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return
	}
	nt.copyText(string(raw), i18n.T("已复制本机网络拓扑 JSON 快照", "Copied local network topology JSON"))
}

func (nt *netTopoSession) buildCurrentTreePeek(snap nettopo.HostTopologySnapshot) nettopo.TreeGraph {
	return nettopo.BuildHostTopologyTree(snap, nettopo.TreeFilterOptions{
		Direction:       nt.dirFilterSig.Peek(),
		Protocol:        nt.protoFilterSig.Peek(),
		SearchQuery:     nt.searchSig.Peek(),
		Collapsed:       nt.collapsedSig.Peek(),
		FocusNIC:        nt.focusNICSig.Peek(),
		FocusListenOnly: nt.focusListenSig.Peek(),
		FocusRemoteIP:   nt.focusPeerSig.Peek(),
	})
}

func (nt *netTopoSession) fitToTree(tree nettopo.TreeGraph) {
	if len(tree.Nodes) == 0 {
		return
	}
	viewW := nt.viewportW
	viewH := nt.viewportH
	if viewW < 240 {
		viewW = 860
	}
	if viewH < 200 {
		viewH = 540
	}
	offs := nt.offsetsSig.Peek()
	var minX, minY float32 = 1e9, 1e9
	var maxX, maxY float32 = -1e9, -1e9
	for _, n := range tree.Nodes {
		if n == nil {
			continue
		}
		o := offs[n.ID]
		x1 := n.X + o.DX
		y1 := n.Y + o.DY
		x2 := x1 + n.W
		y2 := y1 + n.H
		if x1 < minX {
			minX = x1
		}
		if y1 < minY {
			minY = y1
		}
		if x2 > maxX {
			maxX = x2
		}
		if y2 > maxY {
			maxY = y2
		}
	}
	graphW := maxX - minX
	graphH := maxY - minY
	if graphW <= 0 || graphH <= 0 {
		return
	}
	padX := float32(34)
	padTop := float32(46)
	padBot := float32(48)
	usableW := viewW - padX*2
	usableH := viewH - padTop - padBot
	if usableW < 120 {
		usableW = 120
	}
	if usableH < 120 {
		usableH = 120
	}
	sx := usableW / graphW
	sy := usableH / graphH
	scale := sx
	if sy < scale {
		scale = sy
	}
	z := int(scale * 100.0)
	if z < 35 {
		z = 35
	} else if z > 110 {
		z = 110
	}
	scale = float32(z) / 100.0
	panX := padX + (usableW-graphW*scale)*0.5 - minX*scale
	panY := padTop + (usableH-graphH*scale)*0.5 - minY*scale
	nt.lastFittedW = viewW
	nt.lastFittedH = viewH
	nt.userPannedOrZoomed = false
	nt.zoomPctSig.Set(z)
	nt.panXSig.Set(panX)
	nt.panYSig.Set(panY)
}

func (nt *netTopoSession) zoomCanvasAt(deltaPct int, anchorX, anchorY float32) {
	if deltaPct == 0 {
		return
	}
	oldPct := nt.zoomPctSig.Peek()
	newPct := oldPct + deltaPct
	if newPct < 35 {
		newPct = 35
	} else if newPct > 180 {
		newPct = 180
	}
	if newPct == oldPct {
		return
	}
	oldScale := float32(oldPct) / 100.0
	newScale := float32(newPct) / 100.0
	if oldScale <= 0 {
		oldScale = 1.0
	}
	panX := nt.panXSig.Peek()
	panY := nt.panYSig.Peek()
	graphX := (anchorX - panX) / oldScale
	graphY := (anchorY - panY) / oldScale
	nt.zoomPctSig.Set(newPct)
	nt.panXSig.Set(anchorX - graphX*newScale)
	nt.panYSig.Set(anchorY - graphY*newScale)
}

func (nt *netTopoSession) resetGraphFiltersAndLayout() {
	nt.offsetsSig.Set(map[string]topoOffset{})
	nt.focusNICSig.Set("")
	nt.focusPeerSig.Set("")
	nt.focusListenSig.Set(false)
	nt.dirFilterSig.Set("all")
	nt.protoFilterSig.Set("all")
	nt.searchSig.Set("")
	if nt.ctx.SubInput != nil {
		nt.ctx.SubInput.Set("")
	}
	if snap := nt.snapshotSig.Peek(); snap != nil {
		defCol := nettopo.DefaultCollapsedNodes(*snap)
		nt.collapsedSig.Set(defCol)
		fresh := nettopo.BuildHostTopologyTree(*snap, nettopo.TreeFilterOptions{Direction: "all", Collapsed: defCol})
		nt.fitToTree(fresh)
	}
	nt.bump()
}

func (nt *netTopoSession) Render() {
	nt.startPollLoopOnce()
	ui.Shortcut(ui.Cmd, ui.KeyR, nt.triggerRefreshAsync)

	if nt.ctx.SubInput != nil {
		uikit.WatchChange(nt.ctx.SubInput, func(q string) {
			trimmed := strings.TrimSpace(q)
			if nt.searchSig.Peek() != trimmed {
				nt.searchSig.Set(trimmed)
				nt.bump()
			}
		})
	}

	ui.Column().Style(uikit.PageFill).Children(func() {
		nt.renderToolbar()
		ui.Divider()

		ui.Dynamic(func() {
			tab := nt.viewTab.Get()
			_ = nt.revisionSig.Get()
			snap := nt.snapshotSig.Get()
			if snap == nil {
				ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(i18n.TFunc("正在读取本机网卡与网络拓扑…", "Collecting local network topology…")).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
				})
				return
			}
			if tab == 1 {
				nt.renderDetailTables(*snap)
				return
			}
			tree := nettopo.BuildHostTopologyTree(*snap, nettopo.TreeFilterOptions{
				Direction:       nt.dirFilterSig.Get(),
				Protocol:        nt.protoFilterSig.Get(),
				SearchQuery:     nt.searchSig.Get(),
				Collapsed:       nt.collapsedSig.Get(),
				FocusNIC:        nt.focusNICSig.Get(),
				FocusListenOnly: nt.focusListenSig.Get(),
				FocusRemoteIP:   nt.focusPeerSig.Get(),
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
				nt.renderTopologyCanvas(*snap, tree)
				nt.renderNodeInspector(*snap, tree)
			})
		})
	})
}

func (nt *netTopoSession) renderToolbar() {
	ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Padding(8, 12),
		s.Gap(8),
		s.Align(s.Center),
		s.Wrap(true),
		s.Background(s.Palette.Surface),
	).Children(func() {
		// View mode switch
		ui.Dynamic(func() {
			tab := nt.viewTab.Get()
			zh := i18n.IsZH()
			lblGraph, lblTable := "Topology Graph", "NICs, Routes & Sockets"
			if zh {
				lblGraph, lblTable = "拓扑关系图", "网卡、路由与端口表"
			}
			uikit.ChipButton(lblGraph, "", tab == 0, func() { nt.viewTab.Set(0) })
			uikit.ChipButton(lblTable, "", tab == 1, func() { nt.viewTab.Set(1) })
		})

		uikit.VDivider()

		// Direction filter chips
		ui.Dynamic(func() {
			curDir := nt.dirFilterSig.Get()
			zh := i18n.IsZH()
			dirs := []struct {
				val string
				zh  string
				en  string
			}{
				{"all", "全部", "All"},
				{"outbound", "出站", "Outbound"},
				{"inbound", "入站", "Inbound"},
				{"listening", "监听端口", "Listening"},
			}
			for _, d := range dirs {
				dCopy := d
				lbl := dCopy.en
				if zh {
					lbl = dCopy.zh
				}
				uikit.ChipButton(lbl, "", curDir == dCopy.val, func() {
					nt.dirFilterSig.Set(dCopy.val)
					nt.bump()
				})
			}
		})

		// Active focus chip when isolated
		ui.Dynamic(func() {
			fNIC := nt.focusNICSig.Get()
			fPeer := nt.focusPeerSig.Get()
			fListen := nt.focusListenSig.Get()
			if fNIC == "" && fPeer == "" && !fListen {
				return
			}
			uikit.VDivider()
			lbl := "Focus"
			switch {
			case fNIC != "":
				lbl = "NIC: " + fNIC + " ×"
			case fPeer != "":
				lbl = "Peer: " + fPeer + " ×"
			case fListen:
				lbl = i18n.T("仅监听端口 ×", "Listeners Only ×")
			}
			uikit.ChipButton(lbl, i18n.T("点击清除隔离聚焦", "Clear focus isolation"), true, func() {
				nt.focusNICSig.Set("")
				nt.focusPeerSig.Set("")
				nt.focusListenSig.Set(false)
				nt.bump()
			})
		})

		ui.Spacer()

		// Auto-refresh switch & manual refresh
		uikit.ToggleSwitch(nt.autoPollSig, "Auto Refresh Topology", i18n.T("自动刷新 (3s)", "Auto (3s)"), nil)

		uikit.SecondaryButtonSM(func() string {
			if nt.loadingSig.Get() {
				return i18n.T("采集中…", "Probing…")
			}
			return i18n.T("刷新", "Refresh")
		}, nt.triggerRefreshAsync)

		uikit.SecondaryButtonSM(i18n.TFunc("复制 JSON", "Copy JSON"), nt.copySnapshotJSON)
	})
}

func topoAccentColor(kind string) s.Color {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "host":
		return s.Hex("#38bdf8")
	case "wan":
		return s.Hex("#f97316")
	case "lan":
		return s.Hex("#10b981")
	case "wireguard":
		return s.Hex("#a855f7")
	case "bridge":
		return s.Hex("#14b8a6")
	case "loopback":
		return s.Hex("#94a3b8")
	case "gateway":
		return s.Hex("#60a5fa")
	case "onlink":
		return s.Hex("#34d399")
	case "listener":
		return s.Hex("#f59e0b")
	case "inbound":
		return s.Hex("#a78bfa")
	case "outbound":
		return s.Hex("#22d3ee")
	default:
		return s.Hex("#64748b")
	}
}

func (nt *netTopoSession) renderTopologyCanvas(snap nettopo.HostTopologySnapshot, tree nettopo.TreeGraph) {
	nodeByID := make(map[string]*nettopo.TreeNode, len(tree.Nodes))
	for _, n := range tree.Nodes {
		if n != nil {
			nodeByID[n.ID] = n
		}
	}

	outSlots := make(map[string][]int)
	inSlots := make(map[string][]int)
	for idx, e := range tree.Edges {
		if _, ok1 := nodeByID[e.FromID]; !ok1 {
			continue
		}
		if _, ok2 := nodeByID[e.ToID]; !ok2 {
			continue
		}
		outSlots[e.FromID] = append(outSlots[e.FromID], idx)
		inSlots[e.ToID] = append(inSlots[e.ToID], idx)
	}
	portYFrac := func(slots []int, edgeIdx int) float32 {
		n := len(slots)
		if n <= 1 {
			return 0.5
		}
		for pos, id := range slots {
			if id == edgeIdx {
				return 0.24 + 0.52*float32(pos)/float32(n-1)
			}
		}
		return 0.5
	}

	var panDragging bool
	var panMoved bool
	var panStartX, panStartY float32
	var panOrigX, panOrigY float32

	ui.Box().OnScroll(func(se ui.ScrollEvent) bool {
		if (se.Mods&ui.Ctrl != 0 || se.Mods&ui.Cmd != 0) && se.DY != 0 {
			step := 8
			if se.DY > 0 {
				step = -8
			}
			ax, ay := se.X, se.Y
			if ax <= 0 && ay <= 0 {
				ax = nt.viewportW * 0.5
				ay = nt.viewportH * 0.5
			}
			nt.userPannedOrZoomed = true
			nt.zoomCanvasAt(step, ax, ay)
			return true
		}
		if se.DX != 0 || se.DY != 0 {
			dx, dy := se.DX, se.DY
			if se.Mods&ui.Shift != 0 && dx == 0 {
				dx, dy = dy, 0
			}
			nt.panXSig.Set(nt.panXSig.Peek() - dx)
			nt.panYSig.Set(nt.panYSig.Peek() - dy)
			return true
		}
		return false
	}).Style(
		s.Grow(1),
		s.Height(s.Fill),
		s.MinWidth(0),
		s.MinHeight(0),
		s.Position(s.Relative),
		s.Background(s.Palette.Background),
		s.Overflow(s.Clip),
	).Children(func() {
		// Layer 1: Solid dot-grid + cubic Bezier edges + blank-area drag-to-pan canvas
		edgeCanvas := ui.Box().OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button == 0 || ev.Button == 2 {
					panDragging = true
					panMoved = false
					panStartX = ev.Window.X
					panStartY = ev.Window.Y
					panOrigX = nt.panXSig.Peek()
					panOrigY = nt.panYSig.Peek()
				}
			case ui.PointerMove:
				if panDragging {
					dx := ev.Window.X - panStartX
					dy := ev.Window.Y - panStartY
					if math.Abs(float64(dx)) > 3 || math.Abs(float64(dy)) > 3 {
						panMoved = true
						nt.userPannedOrZoomed = true
					}
					nt.panXSig.Set(panOrigX + dx)
					nt.panYSig.Set(panOrigY + dy)
				}
			case ui.PointerRelease, ui.PointerCancel:
				if panDragging && !panMoved && ev.Kind == ui.PointerRelease && ev.Button == 0 {
					nt.selectedIDSig.Set("")
				}
				panDragging = false
			}
		}).ContextMenu(func(m *ui.Menu) {
			zh := i18n.PeekZH()
			lblExpand, lblDefault, lblCollapseNIC, lblFit, lblReset :=
				"Expand All Nodes", "Collapse Dense Nodes", "Collapse All NICs", "Fit to Viewport", "Reset Layout & Filters"
			if zh {
				lblExpand, lblDefault, lblCollapseNIC, lblFit, lblReset =
					"展开全部节点", "恢复默认折叠", "折叠全部网卡子树", "自适应居中视图", "重置布局与过滤条件"
			}
			m.Item(lblExpand).OnClick(func() {
				nt.collapsedSig.Set(map[string]bool{})
				nt.bump()
			})
			m.Item(lblDefault).OnClick(func() {
				nt.collapsedSig.Set(nettopo.DefaultCollapsedNodes(snap))
				nt.bump()
			})
			m.Item(lblCollapseNIC).OnClick(func() {
				cm := map[string]bool{}
				for _, nic := range snap.NICs {
					cm["nic:"+nic.Name] = true
				}
				nt.collapsedSig.Set(cm)
				nt.bump()
			})
			m.Separator()
			m.Item(lblFit).OnClick(func() { nt.fitToTree(tree) })
			m.Item(lblReset).OnClick(nt.resetGraphFiltersAndLayout)
		}).Style(
			s.Position(s.Absolute),
			s.Left(0),
			s.Top(0),
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Cursor(s.CursorGrab),
		).Draw(func(p *ui.Painter, r ui.Rect) {
			prevW, prevH := nt.viewportW, nt.viewportH
			nt.viewportW = r.W
			nt.viewportH = r.H
			if r.W > 120 && r.H > 120 {
				dw := math.Abs(float64(r.W - nt.lastFittedW))
				dh := math.Abs(float64(r.H - nt.lastFittedH))
				if !nt.userPannedOrZoomed && len(tree.Nodes) > 0 && (prevW <= 0 || prevH <= 0 || dw > 40 || dh > 40) {
					nt.lastFittedW = r.W
					nt.lastFittedH = r.H
					treeCopy := tree
					nt.postUI(func() { nt.fitToTree(treeCopy) })
				}
			}

			zoomPct := nt.zoomPctSig.Peek()
			scale := float32(zoomPct) / 100.0
			if scale < 0.35 {
				scale = 0.35
			}
			panX := nt.panXSig.Peek()
			panY := nt.panYSig.Peek()
			offs := nt.offsetsSig.Peek()
			selectedID := nt.selectedIDSig.Peek()

			step := float32(26) * scale
			if step < 12 {
				step = 12
			}
			offX := float32(math.Mod(float64(panX), float64(step)))
			if offX < 0 {
				offX += step
			}
			offY := float32(math.Mod(float64(panY), float64(step)))
			if offY < 0 {
				offY += step
			}
			gridDot := s.Palette.BorderStrong
			for gx := r.X + offX; gx < r.X+r.W; gx += step {
				for gy := r.Y + offY; gy < r.Y+r.H; gy += step {
					p.Fill(ui.Rect{X: gx, Y: gy, W: 1.5, H: 1.5}, gridDot, 0)
				}
			}

			for idx, e := range tree.Edges {
				fn, ok1 := nodeByID[e.FromID]
				tn, ok2 := nodeByID[e.ToID]
				if !ok1 || !ok2 {
					continue
				}
				fo := offs[fn.ID]
				to := offs[tn.ID]
				x1 := r.X + (fn.X+fo.DX+fn.W)*scale + panX
				y1 := r.Y + (fn.Y+fo.DY+fn.H*portYFrac(outSlots[e.FromID], idx))*scale + panY
				x2 := r.X + (tn.X+to.DX)*scale + panX
				y2 := r.Y + (tn.Y+to.DY+tn.H*portYFrac(inSlots[e.ToID], idx))*scale + panY

				dx := float32(math.Abs(float64(x2 - x1)))
				ctrlOffset := dx * 0.48
				if ctrlOffset < 42*scale {
					ctrlOffset = 42 * scale
				}

				col := topoAccentColor(e.Accent)
				width := float32(1.8)
				if selectedID != "" {
					if e.FromID == selectedID || e.ToID == selectedID {
						width = 2.6
					} else {
						col = s.Palette.BorderStrong
					}
				}

				var path ui.Path
				path.MoveTo(x1, y1)
				path.CubeTo(x1+ctrlOffset, y1, x2-ctrlOffset, y2, x2, y2)
				if e.Dashed {
					path.Dash(0, 6*scale, 4*scale)
				}
				p.StrokePath(&path, width, col)

				dotD := float32(4.5) * scale
				if dotD < 3 {
					dotD = 3
				}
				p.Fill(ui.Rect{X: x1 - dotD*0.5, Y: y1 - dotD*0.5, W: dotD, H: dotD}, col, 0)

				aw := float32(6.5) * scale
				ah := float32(4.0) * scale
				var arrow ui.Path
				arrow.MoveTo(x2, y2)
				arrow.LineTo(x2-aw, y2-ah)
				arrow.LineTo(x2-aw, y2+ah)
				arrow.Close()
				p.FillPath(&arrow, col)
			}
		})

		// Explicitly repaint canvas when pan, zoom, node offsets, or selection changes.
		ui.Effect(func() {
			_ = nt.zoomPctSig.Get()
			_ = nt.panXSig.Get()
			_ = nt.panYSig.Get()
			_ = nt.offsetsSig.Get()
			_ = nt.selectedIDSig.Get()
			edgeCanvas.Repaint()
		})

		// Layer 2: Proportional mid-edge protocol/port badges (0px sharp corners, 100% solid opaque)
		for edgeIdx, edgeItem := range tree.Edges {
			e := edgeItem
			if e.Label == "" || len(outSlots[e.FromID]) > 6 {
				continue
			}
			fn, ok1 := nodeByID[e.FromID]
			tn, ok2 := nodeByID[e.ToID]
			if !ok1 || !ok2 {
				continue
			}
			col := topoAccentColor(e.Accent)
			fFrac := portYFrac(outSlots[e.FromID], edgeIdx)
			tFrac := portYFrac(inSlots[e.ToID], edgeIdx)

			ui.Row().PassThrough(true).Style(
				s.Position(s.Absolute),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Dynamic(func() s.Attr {
					scale := float32(nt.zoomPctSig.Get()) / 100.0
					if scale < 0.35 {
						scale = 0.35
					}
					panX := nt.panXSig.Get()
					panY := nt.panYSig.Get()
					offs := nt.offsetsSig.Get()
					fo := offs[fn.ID]
					to := offs[tn.ID]
					x1 := (fn.X+fo.DX+fn.W)*scale + panX
					y1 := (fn.Y+fo.DY+fn.H*fFrac)*scale + panY
					x2 := (tn.X+to.DX)*scale + panX
					y2 := (tn.Y+to.DY+tn.H*tFrac)*scale + panY
					midX := (x1 + x2) * 0.5
					midY := (y1 + y2) * 0.5
					boxW := float32(94) * scale
					boxH := float32(18) * scale
					return s.Of(
						s.Left(midX-boxW*0.5),
						s.Top(midY-boxH*0.5),
						s.Width(boxW),
						s.Height(boxH),
					)
				}),
			).Children(func() {
				ui.Box().Style(
					s.Radius(0),
					s.Background(s.Palette.Surface),
					s.BorderWidth(1),
					s.BorderColor(col),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Dynamic(func() s.Attr {
						scale := float32(nt.zoomPctSig.Get()) / 100.0
						if scale < 0.35 {
							scale = 0.35
						}
						return s.Of(s.Padding(0, 5*scale), s.Height(18*scale))
					}),
				).Children(func() {
					ui.Text(e.Label).Style(
						s.FontWeight(s.Semibold),
						s.TextColor(col),
						s.SingleLine(true),
						s.Overflow(s.Clip),
						s.Dynamic(func() s.Attr {
							scale := float32(nt.zoomPctSig.Get()) / 100.0
							if scale < 0.35 {
								scale = 0.35
							}
							return s.FontSize(9.0 * scale)
						}),
					)
				})
			})
		}

		// Layer 3: Proportional draggable sharp-cornered solid node cards
		for _, nodeItem := range tree.Nodes {
			if nodeItem == nil {
				continue
			}
			nt.renderTopoNodeCard(nodeItem)
		}

		// Layer 4: Top-Left Solid Summary Strip & Top-Right Solid Legend Strip
		nt.renderFloatingStats(tree)
		nt.renderFloatingLegend()

		// Layer 5: Bottom-Left Solid Zoom & Fit Bar
		nt.renderFloatingZoomBar(tree)
	})
}

func (nt *netTopoSession) renderTopoNodeCard(n *nettopo.TreeNode) {
	accent := topoAccentColor(n.AccentKind)
	centered := n.Kind == nettopo.NodeKindHost

	var dragging bool
	var dragMoved bool
	var startMouseX, startMouseY float32
	var origDX, origDY float32

	ui.Box().OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 0 {
				dragging = true
				dragMoved = false
				startMouseX = ev.Window.X
				startMouseY = ev.Window.Y
				off := nt.offsetsSig.Peek()[n.ID]
				origDX = off.DX
				origDY = off.DY
			}
		case ui.PointerMove:
			if dragging {
				dxPx := ev.Window.X - startMouseX
				dyPx := ev.Window.Y - startMouseY
				if math.Abs(float64(dxPx)) > 3 || math.Abs(float64(dyPx)) > 3 {
					dragMoved = true
				}
				if dragMoved {
					scale := float32(nt.zoomPctSig.Peek()) / 100.0
					if scale < 0.35 {
						scale = 0.35
					}
					cur := nt.offsetsSig.Peek()
					next := make(map[string]topoOffset, len(cur)+1)
					for k, v := range cur {
						next[k] = v
					}
					next[n.ID] = topoOffset{
						DX: origDX + dxPx/scale,
						DY: origDY + dyPx/scale,
					}
					nt.offsetsSig.Set(next)
				}
			}
		case ui.PointerRelease, ui.PointerCancel:
			if dragging && !dragMoved && ev.Kind == ui.PointerRelease && ev.Button == 0 {
				nt.selectedIDSig.Set(n.ID)
			}
			dragging = false
		}
	}).ContextMenu(func(m *ui.Menu) {
		zh := i18n.PeekZH()
		lblInspect := "Inspect Node Details"
		if zh {
			lblInspect = "查看节点详情"
		}
		m.Item(lblInspect).OnClick(func() { nt.selectedIDSig.Set(n.ID) })
		if n.Collapsible {
			lbl := "Collapse Subtree"
			if n.Collapsed {
				lbl = "Expand Subtree"
			}
			if zh {
				if n.Collapsed {
					lbl = "展开下级节点"
				} else {
					lbl = "折叠下级节点"
				}
			}
			m.Item(lbl).OnClick(func() { nt.toggleNodeCollapse(n.ID) })
		}
		if n.NICName != "" {
			lbl := "Isolate NIC: " + n.NICName
			if zh {
				lbl = "仅聚焦网卡: " + n.NICName
			}
			m.Item(lbl).OnClick(func() {
				nt.focusListenSig.Set(false)
				nt.focusPeerSig.Set("")
				nt.focusNICSig.Set(n.NICName)
				nt.bump()
			})
		}
		if n.PeerIP != "" {
			lbl := "Isolate Peer: " + n.PeerIP
			if zh {
				lbl = "仅聚焦对端 IP: " + n.PeerIP
			}
			m.Item(lbl).OnClick(func() {
				nt.focusListenSig.Set(false)
				nt.focusNICSig.Set("")
				nt.focusPeerSig.Set(n.PeerIP)
				nt.bump()
			})
		}
		m.Separator()
		copyTarget := n.Title
		if n.PeerIP != "" {
			copyTarget = n.PeerIP
		} else if n.GatewayIP != "" {
			copyTarget = n.GatewayIP
		} else if n.NICRef != nil && n.NICRef.PrimaryCIDR() != "" {
			copyTarget = n.NICRef.PrimaryCIDR()
		}
		lblCopy := "Copy: " + copyTarget
		if zh {
			lblCopy = "复制地址: " + copyTarget
		}
		m.Item(lblCopy).OnClick(func() {
			nt.copyText(copyTarget, i18n.T("已复制 ", "Copied ")+copyTarget)
		})
	}).Style(
		s.Position(s.Absolute),
		s.Radius(0),
		s.Cursor(s.CursorGrab),
		s.Dynamic(func() s.Attr {
			scale := float32(nt.zoomPctSig.Get()) / 100.0
			if scale < 0.35 {
				scale = 0.35
			}
			panX := nt.panXSig.Get()
			panY := nt.panYSig.Get()
			off := nt.offsetsSig.Get()[n.ID]
			selected := nt.selectedIDSig.Get() == n.ID

			bg := s.Palette.Surface
			borderCol := accent
			borderW := float32(1)
			if n.Kind == nettopo.NodeKindPeer {
				borderCol = s.Palette.BorderStrong
			}
			if selected {
				bg = s.Palette.SurfaceHover
				borderCol = accent
				borderW = 2
			}
			x := (n.X+off.DX)*scale + panX
			y := (n.Y+off.DY)*scale + panY
			w := n.W * scale
			h := n.H * scale
			return s.Of(
				s.Left(x),
				s.Top(y),
				s.Width(w),
				s.Height(h),
				s.Background(bg),
				s.BorderWidth(borderW),
				s.BorderColor(borderCol),
			)
		}),
	).Children(func() {
		if n.Kind == nettopo.NodeKindNIC {
			ui.Box().Style(
				s.Position(s.Absolute),
				s.Left(0),
				s.Top(0),
				s.Bottom(0),
				s.Radius(0),
				s.Background(accent),
				s.Dynamic(func() s.Attr {
					scale := float32(nt.zoomPctSig.Get()) / 100.0
					if scale < 0.35 {
						scale = 0.35
					}
					w := float32(4) * scale
					if w < 2 {
						w = 2
					}
					return s.Width(w)
				}),
			)
		}

		alignItems := s.Start
		basePadL := float32(11)
		if centered {
			alignItems = s.Center
			basePadL = 9
		} else if n.Kind == nettopo.NodeKindNIC {
			basePadL = 13
		}
		basePadR := float32(10)
		if n.Collapsible {
			basePadR = 17
		}

		ui.Column().Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Align(alignItems),
			s.Justify(s.Center),
			s.Overflow(s.Clip),
			s.Dynamic(func() s.Attr {
				scale := float32(nt.zoomPctSig.Get()) / 100.0
				if scale < 0.35 {
					scale = 0.35
				}
				return s.Of(
					s.Padding(5*scale, basePadR*scale, 5*scale, basePadL*scale),
					s.Gap(2*scale),
				)
			}),
		).Children(func() {
			titleCol := s.Palette.Text
			if n.Dashed {
				titleCol = s.Hex("#f59e0b")
			}
			ui.Text(n.Title).Style(
				s.FontWeight(s.Semibold),
				s.TextColor(titleCol),
				s.SingleLine(true),
				s.Overflow(s.Clip),
				s.Dynamic(func() s.Attr {
					scale := float32(nt.zoomPctSig.Get()) / 100.0
					if scale < 0.35 {
						scale = 0.35
					}
					return s.FontSize(11.8 * scale)
				}),
			)

			if n.Subtitle != "" {
				subCol := s.Palette.TextMuted
				if n.Kind == nettopo.NodeKindHost {
					subCol = accent
				}
				ui.Text(n.Subtitle).Style(
					s.TextColor(subCol),
					s.SingleLine(true),
					s.Overflow(s.Clip),
					s.Dynamic(func() s.Attr {
						scale := float32(nt.zoomPctSig.Get()) / 100.0
						if scale < 0.35 {
							scale = 0.35
						}
						return s.FontSize(9.8 * scale)
					}),
				)
			}

			if n.MetaLine != "" {
				ui.Text(func() string {
					if n.Kind == nettopo.NodeKindHost {
						if curSnap := nt.snapshotSig.Get(); curSnap != nil {
							return fmt.Sprintf("LOCAL · %s · %d NICs", strings.ToUpper(curSnap.OSFamily), len(curSnap.NICs))
						}
					}
					if n.Kind == nettopo.NodeKindNIC && n.NICName != "" {
						if curSnap := nt.snapshotSig.Get(); curSnap != nil {
							for _, nic := range curSnap.NICs {
								if nic.Name == n.NICName {
									if nic.RxRateBps+nic.TxRateBps <= 0 {
										return fmt.Sprintf("RX %s · TX %s", formatBytesCompact(nic.RxBytes), formatBytesCompact(nic.TxBytes))
									}
									return fmt.Sprintf("↓ %s/s · ↑ %s/s", formatBytesCompact(uint64(nic.RxRateBps)), formatBytesCompact(uint64(nic.TxRateBps)))
								}
							}
						}
					}
					return n.MetaLine
				}).Style(
					s.TextColor(s.Palette.TextMuted),
					s.SingleLine(true),
					s.Overflow(s.Clip),
					s.Dynamic(func() s.Attr {
						scale := float32(nt.zoomPctSig.Get()) / 100.0
						if scale < 0.35 {
							scale = 0.35
						}
						return s.FontSize(9.0 * scale)
					}),
				)
			}
		})

		if n.Collapsible {
			handleLabel := "-"
			baseHandleW := float32(18)
			handleBg := s.Palette.SurfaceHover
			handleText := s.Palette.Text
			if n.Collapsed {
				handleBg = s.Palette.Accent
				handleText = s.Hex("#ffffff")
				if n.HiddenChildren > 0 {
					handleLabel = fmt.Sprintf("+%d", n.HiddenChildren)
					baseHandleW = 26
				} else {
					handleLabel = "+"
				}
			}
			ui.Box().OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerRelease && ev.Button == 0 {
					nt.toggleNodeCollapse(n.ID)
				}
			}).Style(
				s.Position(s.Absolute),
				s.Radius(0),
				s.Background(handleBg),
				s.BorderWidth(1),
				s.BorderColor(accent),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
				s.Dynamic(func() s.Attr {
					scale := float32(nt.zoomPctSig.Get()) / 100.0
					if scale < 0.35 {
						scale = 0.35
					}
					hw := baseHandleW * scale
					hh := float32(18) * scale
					return s.Of(
						s.Right(-hw*0.5),
						s.Top(n.H*scale*0.5-hh*0.5),
						s.Width(hw),
						s.Height(hh),
					)
				}),
			).Children(func() {
				ui.Text(handleLabel).Style(
					s.FontWeight(s.Bold),
					s.TextColor(handleText),
					s.SingleLine(true),
					s.Dynamic(func() s.Attr {
						scale := float32(nt.zoomPctSig.Get()) / 100.0
						if scale < 0.35 {
							scale = 0.35
						}
						return s.FontSize(9.2 * scale)
					}),
				)
			})
		}
	})
}

func (nt *netTopoSession) toggleNodeCollapse(nodeID string) {
	cur := nt.collapsedSig.Peek()
	next := make(map[string]bool, len(cur)+1)
	for k, v := range cur {
		next[k] = v
	}
	if next[nodeID] {
		delete(next, nodeID)
	} else {
		next[nodeID] = true
	}
	nt.collapsedSig.Set(next)
	nt.bump()
}

func (nt *netTopoSession) renderFloatingStats(tree nettopo.TreeGraph) {
	ui.Row().Style(
		s.Position(s.Absolute),
		s.Left(10),
		s.Top(8),
		s.Height(26),
		s.Padding(0, 10),
		s.Radius(0),
		s.Align(s.Center),
		s.Gap(8),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.BorderStrong),
	).Children(func() {
		zh := i18n.IsZH()
		stat := func(zhLbl, enLbl string, val int) {
			lbl := enLbl
			if zh {
				lbl = zhLbl
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text(lbl).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				ui.Text(strconv.Itoa(val)).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.SingleLine(true))
			})
		}
		stat("网卡", "NICs", tree.NICCount)
		ui.Text("·").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		stat("网关/路由跳", "Hops", tree.GatewayCount)
		ui.Text("·").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		stat("活跃连接", "Active", tree.ActiveConnCnt)
		ui.Text("·").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		stat("监听端口", "Listen", tree.ListenerCount)
	})
}

func (nt *netTopoSession) renderFloatingLegend() {
	ui.Row().Style(
		s.Position(s.Absolute),
		s.Right(10),
		s.Top(8),
		s.Height(26),
		s.Padding(0, 10),
		s.Radius(0),
		s.Align(s.Center),
		s.Gap(10),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.BorderStrong),
	).Children(func() {
		zh := i18n.IsZH()
		leg := func(col s.Color, zhLbl, enLbl string) {
			lbl := enLbl
			if zh {
				lbl = zhLbl
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Box().Style(s.Width(10), s.Height(3), s.Radius(0), s.Background(col))
				ui.Text(lbl).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
		}
		leg(s.Hex("#60a5fa"), "网关", "Gateway")
		leg(s.Hex("#22d3ee"), "出站", "Outbound")
		leg(s.Hex("#a78bfa"), "入站", "Inbound")
		leg(s.Hex("#f59e0b"), "监听", "Listen")
	})
}

func (nt *netTopoSession) renderFloatingZoomBar(tree nettopo.TreeGraph) {
	ui.Row().Style(
		s.Position(s.Absolute),
		s.Left(10),
		s.Bottom(10),
		s.Height(30),
		s.Padding(0, 8),
		s.Radius(0),
		s.Align(s.Center),
		s.Gap(6),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.BorderStrong),
	).Children(func() {
		uikit.SecondaryButtonSM("-", func() {
			nt.userPannedOrZoomed = true
			nt.zoomCanvasAt(-10, nt.viewportW*0.5, nt.viewportH*0.5)
		})
		ui.Text(func() string {
			return fmt.Sprintf("%d%%", nt.zoomPctSig.Get())
		}).Style(s.Width(40), s.Font("monospace"), s.FontSize(11), s.FontWeight(s.Semibold), s.SingleLine(true))
		uikit.SecondaryButtonSM("+", func() {
			nt.userPannedOrZoomed = true
			nt.zoomCanvasAt(10, nt.viewportW*0.5, nt.viewportH*0.5)
		})
		uikit.VDivider()
		uikit.SecondaryButtonSM(i18n.TFunc("自适应", "Fit"), func() { nt.fitToTree(tree) })
		uikit.SecondaryButtonSM(i18n.TFunc("重置", "Reset"), nt.resetGraphFiltersAndLayout)
		uikit.VDivider()
		ui.Text(i18n.TFunc("拖拽平移/移动节点 · Ctrl+滚轮等比缩放", "Drag to pan/move · Ctrl+Wheel zoom")).
			Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
}

func (nt *netTopoSession) renderNodeInspector(snap nettopo.HostTopologySnapshot, tree nettopo.TreeGraph) {
	selID := nt.selectedIDSig.Get()
	var selectedNode *nettopo.TreeNode
	if selID != "" {
		for _, n := range tree.Nodes {
			if n != nil && n.ID == selID {
				selectedNode = n
				break
			}
		}
	}

	ui.Column().Style(
		s.Width(286),
		s.Shrink(0),
		s.Height(s.Fill),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 0, 1),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Height(38),
			s.Padding(0, 12),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			if selectedNode != nil {
				ui.Text(selectedNode.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.SingleLine(true), s.Overflow(s.Clip))
				uikit.IconButton(uikit.IconClose, i18n.T("关闭详情", "Deselect"), nil, func() { nt.selectedIDSig.Set("") })
			} else {
				ui.Text(i18n.TFunc("本机网络概览与节点详情", "Host Summary & Node Inspector")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
			}
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(10)).Children(func() {
				kvRow := func(k, v string) {
					if strings.TrimSpace(v) == "" {
						return
					}
					vCopy := v
					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
						ui.Text(k).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						ui.Row().OnClick(func() {
							nt.copyText(vCopy, i18n.T("已复制: ", "Copied: ")+vCopy)
						}).Style(s.Align(s.Center), s.Gap(4), s.Cursor(s.CursorPointer)).Children(func() {
							ui.Text(vCopy).Style(s.Font("monospace"), s.FontSize(11), s.FontWeight(s.Medium), s.SingleLine(true), s.Overflow(s.Clip))
						})
					})
				}

				if selectedNode == nil {
					ui.Column().Style(uikit.CardBox, s.Gap(6)).Children(func() {
						kvRow(i18n.T("主机名", "Hostname"), snap.Hostname)
						kvRow(i18n.T("主 IPv4", "Primary IP"), snap.HostAddr)
						kvRow(i18n.T("操作系统", "OS"), strings.ToUpper(snap.OSFamily))
						kvRow(i18n.T("网卡总数", "Interfaces"), strconv.Itoa(len(snap.NICs)))
						kvRow(i18n.T("路由条目", "Routes"), strconv.Itoa(len(snap.Routes)))
						kvRow(i18n.T("ARP 邻居", "ARP Neighbors"), strconv.Itoa(len(snap.Neighbors)))
						kvRow(i18n.T("监听端口", "Listening Ports"), strconv.Itoa(len(snap.Listeners)))
						kvRow(i18n.T("活跃连接", "Active Conns"), strconv.Itoa(len(snap.Connections)))
					})
					ui.Text(i18n.TFunc("提示：点击左侧拓扑画布中的任意主机、网卡、网关、监听端口或对端 IP 卡片，可查看完整接口参数、路由条目与进程套接字明细（点击任意字段值即可复制）。", "Tip: Click any node card on the topology canvas to inspect interface IPs/MAC/MTU, route next-hop, listening process, or socket 5-tuple (click any value to copy).")).
						Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.45))
					return
				}

				ui.Column().Style(uikit.CardBox, s.Gap(6)).Children(func() {
					kvRow(i18n.T("节点类型", "Kind"), strings.ToUpper(string(selectedNode.Kind)))
					switch selectedNode.Kind {
					case nettopo.NodeKindHost:
						kvRow(i18n.T("主机名", "Hostname"), snap.Hostname)
						kvRow(i18n.T("当前用户", "User"), snap.Username)
						kvRow(i18n.T("主地址", "Primary IP"), snap.HostAddr)
						kvRow(i18n.T("网卡数", "NIC Count"), strconv.Itoa(len(snap.NICs)))
					case nettopo.NodeKindNIC:
						kvRow(i18n.T("接口名", "Interface"), selectedNode.NICName)
						kvRow(i18n.T("网络类型", "Category"), selectedNode.Badge)
						if selectedNode.NICRef != nil {
							kvRow(i18n.T("链路状态", "State"), selectedNode.NICRef.State)
							kvRow("MAC", selectedNode.NICRef.MAC)
							if selectedNode.NICRef.MTU > 0 {
								kvRow("MTU", strconv.Itoa(selectedNode.NICRef.MTU))
							}
							for i, v4 := range selectedNode.NICRef.IPv4s {
								kvRow(fmt.Sprintf("IPv4 #%d", i+1), v4)
							}
							for i, v6 := range selectedNode.NICRef.IPv6s {
								kvRow(fmt.Sprintf("IPv6 #%d", i+1), v6)
							}
							kvRow("RX Total", formatBytesCompact(selectedNode.NICRef.RxBytes))
							kvRow("TX Total", formatBytesCompact(selectedNode.NICRef.TxBytes))
						}
					case nettopo.NodeKindGateway:
						kvRow(i18n.T("出站网卡", "Out NIC"), selectedNode.NICName)
						kvRow(i18n.T("下一跳网关", "Gateway IP"), selectedNode.GatewayIP)
						kvRow(i18n.T("网关 MAC", "Gateway MAC"), selectedNode.GatewayMAC)
						kvRow(i18n.T("匹配路由", "Route CIDR"), selectedNode.RouteCIDR)
						kvRow(i18n.T("关联连接", "Connections"), strconv.Itoa(len(selectedNode.Conns)))
					case nettopo.NodeKindListener:
						kvRow(i18n.T("绑定网卡", "NIC"), selectedNode.NICName)
						if selectedNode.Listener != nil {
							kvRow(i18n.T("监听地址", "Bind"), fmt.Sprintf("%s:%d/%s", selectedNode.Listener.BindIP, selectedNode.Listener.Port, selectedNode.Listener.Proto))
						}
						kvRow(i18n.T("暴露范围", "Scope"), strings.ToUpper(string(selectedNode.Exposure)))
						kvRow(i18n.T("应用协议", "L7 Proto"), selectedNode.L7Proto)
						if selectedNode.Process != "" || selectedNode.PID > 0 {
							kvRow(i18n.T("所属进程", "Process"), fmt.Sprintf("%s (PID %d)", selectedNode.Process, selectedNode.PID))
						}
					case nettopo.NodeKindPeer:
						kvRow(i18n.T("对端 IP", "Peer IP"), selectedNode.PeerIP)
						kvRow(i18n.T("出站网卡", "Out NIC"), selectedNode.NICName)
						kvRow(i18n.T("经由网关", "Via Gateway"), selectedNode.GatewayIP)
						kvRow(i18n.T("匹配路由", "Route CIDR"), selectedNode.RouteCIDR)
						kvRow(i18n.T("主协议", "L7 Proto"), selectedNode.L7Proto)
					}
				})

				if len(selectedNode.Conns) > 0 {
					ui.Text(fmt.Sprintf(i18n.T("关联活跃套接字 (%d)", "Associated Sockets (%d)"), len(selectedNode.Conns))).
						Style(uikit.SectionHeading)
					limit := min(len(selectedNode.Conns), 24)
					for i := 0; i < limit; i++ {
						c := selectedNode.Conns[i]
						tuple := fmt.Sprintf("%s %s:%d -> %s:%d", strings.ToUpper(c.Proto), c.LocalIP, c.LocalPort, c.RemoteIP, c.RemotePort)
						procInfo := c.L7Proto
						if c.Process != "" {
							procInfo = fmt.Sprintf("%s · %s (PID %d)", c.L7Proto, c.Process, c.PID)
						}
						ui.Column().OnClick(func() {
							nt.copyText(tuple, i18n.T("已复制连接五元组", "Copied socket tuple"))
						}).Style(uikit.CardBox, s.Padding(7, 9), s.Gap(2), s.Cursor(s.CursorPointer)).Children(func() {
							ui.Text(tuple).Style(s.Font("monospace"), s.FontSize(10.5), s.SingleLine(true), s.Overflow(s.Clip))
							ui.Text(procInfo).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Overflow(s.Clip))
						})
					}
				}
			})
		})
	})
}

func (nt *netTopoSession) renderDetailTables(snap nettopo.HostTopologySnapshot) {
	query := strings.ToLower(strings.TrimSpace(nt.searchSig.Get()))
	matchFilter := func(parts ...string) bool {
		if query == "" {
			return true
		}
		return strings.Contains(strings.ToLower(strings.Join(parts, " ")), query)
	}

	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(14)).Children(func() {
			// 1. Network Interfaces Table
			ui.Text(fmt.Sprintf(i18n.T("本机网络接口 (%d)", "Network Interfaces (%d)"), len(snap.NICs))).Style(uikit.SectionHeading)
			for _, nic := range snap.NICs {
				nicCopy := nic
				ips := strings.Join(append(append([]string(nil), nicCopy.IPv4s...), nicCopy.IPv6s...), ", ")
				if !matchFilter(nicCopy.Name, string(nicCopy.Type), nicCopy.MAC, ips) {
					continue
				}
				if ips == "" {
					ips = "—"
				}
				ui.Row().OnClick(func() {
					nt.copyText(firstOr(nicCopy.PrimaryCIDR(), nicCopy.MAC, nicCopy.Name), i18n.T("已复制网卡地址", "Copied NIC address"))
				}).Style(
					uikit.CardBox,
					s.Direction(s.Horizontal),
					s.Align(s.Center),
					s.Gap(10),
					s.Cursor(s.CursorPointer),
				).Children(func() {
					ui.Box().Style(s.Width(4), s.Height(32), s.Radius(0), s.Background(topoAccentColor(string(nicCopy.Type))))
					ui.Column().Style(s.Width(130), s.Gap(2)).Children(func() {
						ui.Text(nicCopy.Name).Style(s.Font("monospace"), s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true))
						ui.Text(fmt.Sprintf("%s · %s · MTU %d", strings.ToUpper(string(nicCopy.Type)), nicCopy.State, nicCopy.MTU)).
							Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})
					ui.Column().Style(s.Grow(1), s.Gap(2), s.MinWidth(0)).Children(func() {
						ui.Text(ips).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Overflow(s.Clip))
						macLine := "MAC: " + firstOr(nicCopy.MAC, "—")
						ui.Text(macLine).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})
					ui.Column().Style(s.Align(s.End), s.Gap(2)).Children(func() {
						ui.Text(fmt.Sprintf("RX %s / TX %s", formatBytesCompact(nicCopy.RxBytes), formatBytesCompact(nicCopy.TxBytes))).
							Style(s.Font("monospace"), s.FontSize(11), s.SingleLine(true))
						ui.Text(fmt.Sprintf("↓ %s/s · ↑ %s/s", formatBytesCompact(uint64(nicCopy.RxRateBps)), formatBytesCompact(uint64(nicCopy.TxRateBps)))).
							Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.Accent), s.SingleLine(true))
					})
				})
			}

			// 2. Routing Table & ARP Neighbors
			ui.Text(fmt.Sprintf(i18n.T("内核路由表 (%d) 与 ARP 邻居 (%d)", "Routing Table (%d) & ARP Neighbors (%d)"), len(snap.Routes), len(snap.Neighbors))).
				Style(uikit.SectionHeading)
			ui.Column().Style(uikit.CardBox, s.Gap(5)).Children(func() {
				shown := 0
				for _, rt := range snap.Routes {
					if !matchFilter(rt.Dst, rt.Gateway, rt.Dev, rt.RawLine) {
						continue
					}
					if shown >= 30 {
						break
					}
					shown++
					gw := firstOr(rt.Gateway, "on-link")
					line := fmt.Sprintf("%-22s  via %-18s  dev %-10s  metric %d", rt.Dst, gw, rt.Dev, rt.Metric)
					lineCopy := strings.TrimSpace(firstOr(rt.RawLine, line))
					ui.Row().OnClick(func() {
						nt.copyText(lineCopy, i18n.T("已复制路由条目", "Copied route entry"))
					}).Style(s.Width(s.Fill), s.Padding(3, 4), s.Cursor(s.CursorPointer)).Children(func() {
						ui.Text(line).Style(s.Font("monospace"), s.FontSize(11), s.SingleLine(true), s.Overflow(s.Clip))
					})
				}
				if shown == 0 {
					ui.Text(i18n.TFunc("暂无匹配路由条目", "No matching routes")).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
				}
			})

			// 3. Listening Ports
			ui.Text(fmt.Sprintf(i18n.T("本机监听端口 (%d)", "Listening Ports (%d)"), len(snap.Listeners))).Style(uikit.SectionHeading)
			ui.Column().Style(uikit.CardBox, s.Gap(5)).Children(func() {
				shown := 0
				for _, ls := range snap.Listeners {
					if !matchFilter(ls.Proto, ls.BindIP, strconv.Itoa(ls.Port), ls.Process, ls.L7Proto, ls.NIC) {
						continue
					}
					shown++
					addr := fmt.Sprintf("%s:%d", ls.BindIP, ls.Port)
					line := fmt.Sprintf("%-5s %-22s %-12s %-10s %s (PID %d)",
						strings.ToUpper(ls.Proto), addr, ls.L7Proto, ls.NIC, firstOr(ls.Process, "kernel/system"), ls.PID)
					ui.Row().OnClick(func() {
						nt.copyText(addr, i18n.T("已复制监听地址 ", "Copied listen address ")+addr)
					}).Style(s.Width(s.Fill), s.Padding(3, 4), s.Cursor(s.CursorPointer)).Children(func() {
						ui.Text(line).Style(s.Font("monospace"), s.FontSize(11), s.SingleLine(true), s.Overflow(s.Clip))
					})
				}
				if shown == 0 {
					ui.Text(i18n.TFunc("暂无匹配监听端口", "No matching listening ports")).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
				}
			})

			// 4. Active Connections
			ui.Text(fmt.Sprintf(i18n.T("活跃套接字连接 (%d)", "Active Socket Connections (%d)"), len(snap.Connections))).Style(uikit.SectionHeading)
			ui.Column().Style(uikit.CardBox, s.Gap(5)).Children(func() {
				shown := 0
				for _, c := range snap.Connections {
					if !matchFilter(c.Proto, c.LocalIP, strconv.Itoa(c.LocalPort), c.RemoteIP, strconv.Itoa(c.RemotePort), c.Process, c.L7Proto, c.OutNIC, c.GatewayIP) {
						continue
					}
					if shown >= 60 {
						break
					}
					shown++
					tuple := fmt.Sprintf("%s:%d -> %s:%d", c.LocalIP, c.LocalPort, c.RemoteIP, c.RemotePort)
					line := fmt.Sprintf("%-4s %-38s %-10s dev %-8s %s",
						strings.ToUpper(c.Proto), tuple, c.L7Proto, c.OutNIC, firstOr(c.Process, c.State))
					ui.Row().OnClick(func() {
						nt.copyText(tuple, i18n.T("已复制连接: ", "Copied socket: ")+tuple)
					}).Style(s.Width(s.Fill), s.Padding(3, 4), s.Cursor(s.CursorPointer)).Children(func() {
						ui.Text(line).Style(s.Font("monospace"), s.FontSize(11), s.SingleLine(true), s.Overflow(s.Clip))
					})
				}
				if shown == 0 {
					ui.Text(i18n.TFunc("暂无匹配活跃连接", "No matching active connections")).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
				}
			})
		})
	})
}

func firstOr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func formatBytesCompact(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}
