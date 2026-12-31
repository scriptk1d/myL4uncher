package nettopo

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/nettopo"
	"github.com/scriptk1d/nothing/button"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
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

	viewTab         *ui.Signal[int] // 0 = Topology Graph, 1 = Categorized NIC / Route / Port Tables
	snapshotSig     *ui.Signal[*nettopo.HostTopologySnapshot]
	loadingSig      *ui.Signal[bool]
	autoPollSig     *ui.Signal[bool]
	dirFilterSig    *ui.Signal[string] // "all" | "outbound" | "inbound" | "listening"
	protoFilterSig  *ui.Signal[string] // "all" or protocol label
	searchSig       *ui.Signal[string]
	collapsedSig    *ui.Signal[map[string]bool]
	tableSecFoldSig *ui.Signal[map[string]bool]
	focusNICSig     *ui.Signal[string]
	focusPeerSig    *ui.Signal[string]
	focusListenSig  *ui.Signal[bool]
	zoomPctSig      *ui.Signal[int]
	panXSig         *ui.Signal[float32]
	panYSig         *ui.Signal[float32]
	offsetsSig      *ui.Signal[map[string]topoOffset]
	selectedIDSig   *ui.Signal[string]
	revisionSig     *ui.Signal[int]

	activeDragAbort func()

	mu                 sync.Mutex
	uiCtx              *ui.Context
	closed             bool
	refreshing         atomic.Bool
	autoPollMirror     atomic.Bool
	prevSnap           *nettopo.HostTopologySnapshot
	initialCollapseSet bool
	userPannedOrZoomed bool
	viewportW          float32
	viewportH          float32
	lastFittedW        float32
	lastFittedH        float32
	lastFittedGraphW   float32
	lastFittedGraphH   float32
	stopPoll           chan struct{}
	stopOnce           sync.Once
}

func newNetTopoSession(ctx core.SessionContext) *netTopoSession {
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("过滤网卡、IP、网关、端口、进程名或协议…", "Filter NIC, IP, gateway, port, process, or protocol…"))
	}

	seedNICs := collectPureGoNICs()
	seedSnap := &nettopo.HostTopologySnapshot{
		Hostname:    "localhost",
		HostAddr:    primaryHostIPFromNICs(seedNICs),
		NICs:        seedNICs,
		CollectedAt: time.Now(),
	}

	return &netTopoSession{
		ctx:             ctx,
		viewTab:         ui.NewSignal(0),
		snapshotSig:     ui.NewSignalFunc[*nettopo.HostTopologySnapshot](seedSnap, nil),
		loadingSig:      ui.NewSignal(false),
		autoPollSig:     ui.NewSignal(true),
		dirFilterSig:    ui.NewSignal("all"),
		protoFilterSig:  ui.NewSignal("all"),
		searchSig:       ui.NewSignal(""),
		collapsedSig:    ui.NewSignalFunc(map[string]bool{}, nil),
		tableSecFoldSig: ui.NewSignalFunc(map[string]bool{}, nil),
		focusNICSig:     ui.NewSignal(""),
		focusPeerSig:    ui.NewSignal(""),
		focusListenSig:  ui.NewSignal(false),
		zoomPctSig:      ui.NewSignal(90),
		panXSig:         ui.NewSignal[float32](32),
		panYSig:         ui.NewSignal[float32](40),
		offsetsSig:      ui.NewSignalFunc(map[string]topoOffset{}, nil),
		selectedIDSig:   ui.NewSignal(""),
		revisionSig:     ui.NewSignal(0),
		viewportW:       0,
		viewportH:       0,
		stopPoll:        make(chan struct{}),
	}
}

func (nt *netTopoSession) ManifestID() string  { return "nettopo" }
func (nt *netTopoSession) FeatureCode() string { return "nettopo.local" }
func (nt *netTopoSession) Title() string {
	return i18n.T("本地网络信息与拓扑图", "Local Network Topology")
}
func (nt *netTopoSession) Icon() *ui.SVG        { return uikit.IconNetwork }
func (nt *netTopoSession) PreferredWidth() int  { return 1220 }
func (nt *netTopoSession) PreferredHeight() int { return 700 }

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

func (nt *netTopoSession) handleEscapeKey() {
	if nt.activeDragAbort != nil {
		abortFn := nt.activeDragAbort
		nt.activeDragAbort = nil
		abortFn()
		return
	}
	if nt.selectedIDSig.Peek() != "" {
		nt.selectedIDSig.Set("")
	}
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
				defCol := nettopo.DefaultCollapsedNodes(snapCopy)
				nt.collapsedSig.Set(defCol)
				nt.snapshotSig.Set(&snapCopy)
				if !nt.userPannedOrZoomed && nt.viewportW > 200 {
					nt.fitToTree(nt.buildCurrentTreePeek(snapCopy))
				}
			} else {
				nt.snapshotSig.Set(&snapCopy)
			}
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
	nt.autoPollMirror.Store(nt.autoPollSig.Peek())
	uikit.WatchChange(nt.autoPollSig, func(v bool) {
		nt.autoPollMirror.Store(v)
	})
	nt.triggerRefreshAsync()
	go func() {
		tk := time.NewTicker(3 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-nt.stopPoll:
				return
			case <-tk.C:
				if nt.autoPollMirror.Load() {
					nt.triggerRefreshAsync()
				}
			}
		}
	}()
}

func (nt *netTopoSession) Actions() []core.ActionItem {
	zh := i18n.PeekZH()
	lblRefresh, lblFit, lblExpand, lblCopyJSON, lblToggleView :=
		"Refresh Network Snapshot", "Fit Topology to Viewport", "Expand All Topology Nodes", "Copy Full JSON Telemetry", "Switch Graph / Table View"
	if zh {
		lblRefresh, lblFit, lblExpand, lblCopyJSON, lblToggleView =
			"立即刷新本地网络快照", "自适应居中拓扑视图", "展开全部拓扑节点", "复制完整网络 JSON 快照", "切换 拓扑图 / 网卡端口详情表"
	}
	return []core.ActionItem{
		{ID: "refresh", Title: lblRefresh, Shortcut: "CmdOrCtrl+R", Run: nt.triggerRefreshAsync},
		{ID: "fit", Title: lblFit, Shortcut: "CmdOrCtrl+0", Run: func() {
			if snap := nt.snapshotSig.Peek(); snap != nil {
				nt.fitToTree(nt.buildCurrentTreePeek(*snap))
			}
		}},
		{ID: "expand", Title: lblExpand, Run: nt.expandAllAndFit},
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

func (nt *netTopoSession) expandAllAndFit() {
	nt.collapsedSig.Set(map[string]bool{})
	if snap := nt.snapshotSig.Peek(); snap != nil {
		nt.fitToTree(nt.buildCurrentTreePeek(*snap))
	}
	nt.bump()
}

func (nt *netTopoSession) collapseDefaultAndFit() {
	if snap := nt.snapshotSig.Peek(); snap != nil {
		defCol := nettopo.DefaultCollapsedNodes(*snap)
		nt.collapsedSig.Set(defCol)
		nt.fitToTree(nt.buildCurrentTreePeek(*snap))
	}
	nt.bump()
}

func (nt *netTopoSession) fitToTree(tree nettopo.TreeGraph) {
	if len(tree.Nodes) == 0 {
		return
	}
	viewW := nt.viewportW
	viewH := nt.viewportH
	if viewW < 240 {
		viewW = 880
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
		x2 := x1 + n.W + 18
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
	padX := float32(36)
	padTop := float32(46)
	padBot := float32(52)
	usableW := viewW - padX*2
	usableH := viewH - padTop - padBot
	if usableW < 140 {
		usableW = 140
	}
	if usableH < 140 {
		usableH = 140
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
	} else if z > 105 {
		z = 105
	}
	scale = float32(z) / 100.0
	panX := padX + (usableW-graphW*scale)*0.5 - minX*scale
	panY := padTop + (usableH-graphH*scale)*0.5 - minY*scale
	nt.lastFittedW = viewW
	nt.lastFittedH = viewH
	nt.lastFittedGraphW = tree.CanvasW
	nt.lastFittedGraphH = tree.CanvasH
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

func (nt *netTopoSession) clearAllActiveFilters() {
	nt.focusNICSig.Set("")
	nt.focusPeerSig.Set("")
	nt.focusListenSig.Set(false)
	nt.dirFilterSig.Set("all")
	nt.protoFilterSig.Set("all")
	nt.searchSig.Set("")
	if nt.ctx.SubInput != nil {
		nt.ctx.SubInput.Set("")
	}
	if snap := nt.snapshotSig.Peek(); snap != nil && !nt.userPannedOrZoomed {
		nt.fitToTree(nt.buildCurrentTreePeek(*snap))
	}
	nt.bump()
}

func (nt *netTopoSession) resetGraphFiltersAndLayout() {
	nt.activeDragAbort = nil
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
	ui.Shortcut(0, ui.KeyEscape, nt.handleEscapeKey)
	ui.Shortcut(ui.Cmd, ui.KeyEqual, func() {
		if nt.viewTab.Peek() == 0 {
			nt.userPannedOrZoomed = true
			nt.zoomCanvasAt(10, nt.viewportW*0.5, nt.viewportH*0.5)
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyMinus, func() {
		if nt.viewTab.Peek() == 0 {
			nt.userPannedOrZoomed = true
			nt.zoomCanvasAt(-10, nt.viewportW*0.5, nt.viewportH*0.5)
		}
	})
	ui.Shortcut(ui.Cmd, ui.Key0, func() {
		if nt.viewTab.Peek() == 0 {
			if snap := nt.snapshotSig.Peek(); snap != nil {
				nt.fitToTree(nt.buildCurrentTreePeek(*snap))
			}
		}
	})

	if nt.ctx.SubInput != nil {
		uikit.WatchChange(nt.ctx.SubInput, func(q string) {
			trimmed := strings.TrimSpace(q)
			if nt.searchSig.Peek() != trimmed {
				nt.searchSig.Set(trimmed)
				nt.bump()
			}
		})
	}
	uikit.WatchChange(nt.protoFilterSig, func(_ string) {
		if snap := nt.snapshotSig.Peek(); snap != nil && !nt.userPannedOrZoomed {
			nt.fitToTree(nt.buildCurrentTreePeek(*snap))
		}
		nt.bump()
	})

	ui.Column().Style(uikit.PageFill).Children(func() {
		nt.renderToolbar()
		ui.Divider()

		// UI1 Filter awareness summary strip when search, direction, protocol, or focus isolation is active
		ui.Dynamic(func() {
			q := nt.searchSig.Get()
			dir := nt.dirFilterSig.Get()
			proto := nt.protoFilterSig.Get()
			fNIC := nt.focusNICSig.Get()
			fPeer := nt.focusPeerSig.Get()
			fListen := nt.focusListenSig.Get()
			if q == "" && dir == "all" && proto == "all" && fNIC == "" && fPeer == "" && !fListen {
				return
			}
			snap := nt.snapshotSig.Get()
			if snap == nil {
				return
			}
			fullTree := nettopo.BuildHostTopologyTree(*snap, nettopo.TreeFilterOptions{Direction: "all"})
			curTree := nettopo.BuildHostTopologyTree(*snap, nettopo.TreeFilterOptions{
				Direction:       dir,
				Protocol:        proto,
				SearchQuery:     q,
				FocusNIC:        fNIC,
				FocusListenOnly: fListen,
				FocusRemoteIP:   fPeer,
			})
			uikit.FilterSummaryBar(len(curTree.Nodes), len(fullTree.Nodes), 0, "", nt.clearAllActiveFilters)
		})

		ui.Dynamic(func() {
			tab := nt.viewTab.Get()
			if tab == 1 {
				// Keep ScrollView outside snapshot/revision Dynamic so auto-refresh preserves scroll position.
				ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
					ui.Dynamic(func() {
						_ = nt.revisionSig.Get()
						snap := nt.snapshotSig.Get()
						if snap == nil {
							ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Padding(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								ui.Text(i18n.TFunc("正在读取本机网卡与网络拓扑…", "Collecting local network topology…")).
									Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							})
							return
						}
						nt.renderDetailTables(*snap)
					})
				})
				return
			}
			ui.Dynamic(func() {
				_ = nt.revisionSig.Get()
				snap := nt.snapshotSig.Get()
				if snap == nil {
					ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text(i18n.TFunc("正在读取本机网卡与网络拓扑…", "Collecting local network topology…")).
							Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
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
	})
}

func (nt *netTopoSession) renderToolbar() {
	ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Padding(7, 12),
		s.Gap(6),
		s.Align(s.Center),
		s.Wrap(true),
		s.Background(s.Palette.Surface),
	).Children(func() {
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

		ui.Dynamic(func() {
			curDir := nt.dirFilterSig.Get()
			snap := nt.snapshotSig.Get()
			zh := i18n.IsZH()
			var outCnt, inCnt, lsCnt int
			if snap != nil {
				for _, c := range snap.Connections {
					if c.Direction == nettopo.DirInbound {
						inCnt++
					} else {
						outCnt++
					}
				}
				lsCnt = len(snap.Listeners)
			}
			allCnt := outCnt + inCnt + lsCnt
			dirs := []struct {
				val string
				zh  string
				en  string
				cnt int
			}{
				{"all", "全部", "All", allCnt},
				{"outbound", "出站", "Outbound", outCnt},
				{"inbound", "入站", "Inbound", inCnt},
				{"listening", "监听", "Listen", lsCnt},
			}
			for _, d := range dirs {
				dCopy := d
				base := dCopy.en
				if zh {
					base = dCopy.zh
				}
				lbl := fmt.Sprintf("%s %d", base, dCopy.cnt)
				uikit.ChipButton(lbl, "", curDir == dCopy.val, func() {
					nt.dirFilterSig.Set(dCopy.val)
					if cur := nt.snapshotSig.Peek(); cur != nil && !nt.userPannedOrZoomed {
						nt.fitToTree(nt.buildCurrentTreePeek(*cur))
					}
					nt.bump()
				})
			}
		})

		// Dynamic protocol filter dropdown
		ui.Dynamic(func() {
			snap := nt.snapshotSig.Get()
			protoSet := map[string]bool{}
			if snap != nil {
				for _, c := range snap.Connections {
					if c.L7Proto != "" {
						protoSet[c.L7Proto] = true
					}
					if c.Proto != "" {
						protoSet[strings.ToUpper(c.Proto)] = true
					}
				}
				for _, l := range snap.Listeners {
					if l.L7Proto != "" {
						protoSet[l.L7Proto] = true
					}
					if l.Proto != "" {
						protoSet[strings.ToUpper(l.Proto)] = true
					}
				}
			}
			protos := make([]string, 0, len(protoSet))
			for k := range protoSet {
				protos = append(protos, k)
			}
			slices.Sort(protos)
			opts := append([]string{"all"}, protos...)
			ui.SelectNamed(nt.protoFilterSig, opts, func(v string) string {
				if v == "all" || v == "" {
					return i18n.T("全部协议", "All Protocols")
				}
				return v
			}).Label("Protocol Filter").Style(uikit.SquareControl, s.Width(116))
		})

		ui.Show(func() bool { return nt.viewTab.Get() == 0 }, func() {
			uikit.SecondaryButtonSM(i18n.TFunc("展开全部", "Expand All"), nt.expandAllAndFit)
			uikit.SecondaryButtonSM(i18n.TFunc("默认折叠", "Collapse Dense"), nt.collapseDefaultAndFit)
		})

		ui.Dynamic(func() {
			fNIC := nt.focusNICSig.Get()
			fPeer := nt.focusPeerSig.Get()
			fListen := nt.focusListenSig.Get()
			if fNIC == "" && fPeer == "" && !fListen {
				return
			}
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

		uikit.ToggleSwitch(nt.autoPollSig, "Auto Refresh Topology", i18n.T("自动刷新", "Auto (3s)"), nil)

		ui.Dynamic(func() {
			probing := nt.loadingSig.Get()
			uikit.Button(button.Options{
				Label:          i18n.T("刷新", "Refresh"),
				Variant:        button.VariantSecondary,
				Size:           button.SizeSM,
				Loading:        probing,
				LoadingLabel:   i18n.T("采集中…", "Probing…"),
				LoadingTooltip: i18n.T("正在后台采集本机网卡、路由与套接字快照…", "Collecting local network snapshot…"),
				OnClick:        nt.triggerRefreshAsync,
			})
		})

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
	var panOrigUserPanned bool

	rollbackPan := func() {
		if !panDragging {
			return
		}
		panDragging = false
		panMoved = false
		nt.userPannedOrZoomed = panOrigUserPanned
		nt.panXSig.Set(panOrigX)
		nt.panYSig.Set(panOrigY)
	}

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
			nt.userPannedOrZoomed = true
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
		edgeCanvas := ui.Box().
			Label("Topology Canvas").
			OnPointer(func(ev ui.PointerEvent) {
				switch ev.Kind {
				case ui.PointerPress:
					if ev.Button == 0 || ev.Button == 2 {
						panDragging = true
						panMoved = false
						panStartX = ev.Window.X
						panStartY = ev.Window.Y
						panOrigX = nt.panXSig.Peek()
						panOrigY = nt.panYSig.Peek()
						panOrigUserPanned = nt.userPannedOrZoomed
						nt.activeDragAbort = rollbackPan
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
				case ui.PointerCancel:
					rollbackPan()
					nt.activeDragAbort = nil
				case ui.PointerRelease:
					if panDragging && !panMoved && ev.Button == 0 {
						nt.selectedIDSig.Set("")
					}
					panDragging = false
					nt.activeDragAbort = nil
				}
			}).ContextMenu(func(m *ui.Menu) {
			uikit.StyleMenu(m)
			zh := i18n.PeekZH()
			lblExpand, lblDefault, lblCollapseNIC, lblFit, lblReset :=
				"Expand All Nodes", "Collapse Dense Nodes", "Collapse All NICs", "Fit to Viewport", "Reset Layout & Filters"
			if zh {
				lblExpand, lblDefault, lblCollapseNIC, lblFit, lblReset =
					"展开全部节点", "恢复默认折叠", "折叠全部网卡子树", "自适应居中视图", "重置布局与过滤条件"
			}
			m.Item(lblExpand).OnClick(nt.expandAllAndFit)
			m.Item(lblDefault).OnClick(nt.collapseDefaultAndFit)
			m.Item(lblCollapseNIC).OnClick(func() {
				cm := map[string]bool{}
				for _, nic := range snap.NICs {
					cm["nic:"+nic.Name] = true
				}
				nt.collapsedSig.Set(cm)
				nt.fitToTree(nt.buildCurrentTreePeek(snap))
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
			if r.W > 120 && r.H > 120 && !nt.userPannedOrZoomed && len(tree.Nodes) > 0 {
				dw := math.Abs(float64(r.W - nt.lastFittedW))
				dh := math.Abs(float64(r.H - nt.lastFittedH))
				dgw := math.Abs(float64(tree.CanvasW - nt.lastFittedGraphW))
				dgh := math.Abs(float64(tree.CanvasH - nt.lastFittedGraphH))
				if prevW <= 0 || prevH <= 0 || dw > 32 || dh > 32 || dgw > 32 || dgh > 32 {
					nt.lastFittedW = r.W
					nt.lastFittedH = r.H
					nt.lastFittedGraphW = tree.CanvasW
					nt.lastFittedGraphH = tree.CanvasH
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

		ui.Effect(func() {
			_ = nt.zoomPctSig.Get()
			_ = nt.panXSig.Get()
			_ = nt.panYSig.Get()
			_ = nt.offsetsSig.Get()
			_ = nt.selectedIDSig.Get()
			edgeCanvas.Repaint()
		})

		// Proportional mid-edge protocol/port badges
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
					boxW := float32(96) * scale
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

		// Draggable interactive node cards
		for _, nodeItem := range tree.Nodes {
			if nodeItem == nil {
				continue
			}
			nt.renderTopoNodeCard(nodeItem)
		}

		nt.renderFloatingStats(tree)
		nt.renderFloatingLegend()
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
	var hadOrigOffset bool

	rollbackNodeDrag := func() {
		if !dragging {
			return
		}
		dragging = false
		dragMoved = false
		cur := nt.offsetsSig.Peek()
		next := make(map[string]topoOffset, len(cur))
		for k, v := range cur {
			if k == n.ID && !hadOrigOffset {
				continue
			}
			next[k] = v
		}
		if hadOrigOffset {
			next[n.ID] = topoOffset{DX: origDX, DY: origDY}
		}
		nt.offsetsSig.Set(next)
	}

	ui.Box().
		Label("Node " + n.Title).
		OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button == 0 {
					dragging = true
					dragMoved = false
					startMouseX = ev.Window.X
					startMouseY = ev.Window.Y
					off, exists := nt.offsetsSig.Peek()[n.ID]
					hadOrigOffset = exists
					origDX = off.DX
					origDY = off.DY
					nt.activeDragAbort = rollbackNodeDrag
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
			case ui.PointerCancel:
				rollbackNodeDrag()
				nt.activeDragAbort = nil
			case ui.PointerRelease:
				if dragging && !dragMoved && ev.Button == 0 {
					nt.selectedIDSig.Set(n.ID)
				}
				dragging = false
				nt.activeDragAbort = nil
			}
		}).ContextMenu(func(m *ui.Menu) {
		uikit.StyleMenu(m)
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
		if n.Kind == nettopo.NodeKindNIC || n.Kind == nettopo.NodeKindGateway {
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
		} else if n.Kind == nettopo.NodeKindNIC || n.Kind == nettopo.NodeKindGateway {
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
					s.Padding(4*scale, basePadR*scale, 4*scale, basePadL*scale),
					s.Gap(2*scale),
				)
			}),
		).Children(func() {
			titleCol := s.Palette.Text
			if n.Dashed {
				titleCol = s.Hex("#f59e0b")
			}
			if !centered && n.Badge != "" {
				ui.Row().Style(
					s.Direction(s.Horizontal),
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Gap(4),
					s.Overflow(s.Clip),
				).Children(func() {
					ui.Text(n.Title).Style(
						s.FontWeight(s.Semibold),
						s.TextColor(titleCol),
						s.SingleLine(true),
						s.Grow(1),
						s.MinWidth(0),
						s.Overflow(s.Clip),
						s.Dynamic(func() s.Attr {
							scale := float32(nt.zoomPctSig.Get()) / 100.0
							if scale < 0.35 {
								scale = 0.35
							}
							return s.FontSize(11.5 * scale)
						}),
					)
					ui.Text(n.Badge).Style(
						s.Font("monospace"),
						s.FontWeight(s.Semibold),
						s.TextColor(accent),
						s.SingleLine(true),
						s.NoShrink(true),
						s.Dynamic(func() s.Attr {
							scale := float32(nt.zoomPctSig.Get()) / 100.0
							if scale < 0.35 {
								scale = 0.35
							}
							return s.FontSize(8.8 * scale)
						}),
					)
				})
			} else {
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
						return s.FontSize(12.0 * scale)
					}),
				)
			}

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
			baseHandleW := float32(24)
			handleBg := s.Palette.SurfaceHover
			handleText := s.Palette.Text
			if n.Collapsed {
				handleBg = s.Palette.Accent
				handleText = s.Palette.AccentText
				if n.HiddenChildren > 0 {
					handleLabel = fmt.Sprintf("+%d", n.HiddenChildren)
					baseHandleW = 28
				} else {
					handleLabel = "+"
				}
			}
			// >=24x24 keyboard-focusable collapse button (UI4)
			ui.ButtonBase().
				Focusable().
				Label("Toggle " + n.Title).
				Tooltip(i18n.T("展开 / 折叠下级拓扑节点", "Expand or collapse child nodes")).
				OnClick(func() { nt.toggleNodeCollapse(n.ID) }).
				Style(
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
						hw := max(float32(24), baseHandleW*scale)
						hh := max(float32(24), float32(24)*scale)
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
						return s.FontSize(max(float32(9.5), 9.5*scale))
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
	if !nt.userPannedOrZoomed {
		if snap := nt.snapshotSig.Peek(); snap != nil {
			nt.fitToTree(nt.buildCurrentTreePeek(*snap))
		}
	}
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
		stat("路由跳", "Hops", tree.GatewayCount)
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
		ui.Dynamic(func() {
			z := nt.zoomPctSig.Get()
			uikit.Button(button.Options{
				Label:          "-",
				Tooltip:        i18n.T("缩小拓扑图 (Ctrl+-)", "Zoom out (Ctrl+-)"),
				Variant:        button.VariantSecondary,
				Size:           button.SizeSM,
				Disabled:       z <= 35,
				DisabledReason: i18n.T("已达最小缩放比例 35%", "Minimum zoom 35% reached"),
				OnClick: func() {
					nt.userPannedOrZoomed = true
					nt.zoomCanvasAt(-10, nt.viewportW*0.5, nt.viewportH*0.5)
				},
			})
			ui.Text(fmt.Sprintf("%d%%", z)).Style(s.Width(40), s.Font("monospace"), s.FontSize(11), s.FontWeight(s.Semibold), s.SingleLine(true))
			uikit.Button(button.Options{
				Label:          "+",
				Tooltip:        i18n.T("放大拓扑图 (Ctrl+=)", "Zoom in (Ctrl+=)"),
				Variant:        button.VariantSecondary,
				Size:           button.SizeSM,
				Disabled:       z >= 180,
				DisabledReason: i18n.T("已达最大缩放比例 180%", "Maximum zoom 180% reached"),
				OnClick: func() {
					nt.userPannedOrZoomed = true
					nt.zoomCanvasAt(10, nt.viewportW*0.5, nt.viewportH*0.5)
				},
			})
		})
		uikit.VDivider()
		uikit.SecondaryButtonSM(i18n.TFunc("自适应", "Fit"), func() { nt.fitToTree(tree) })
		uikit.SecondaryButtonSM(i18n.TFunc("重置", "Reset"), nt.resetGraphFiltersAndLayout)
		uikit.VDivider()
		ui.Text(i18n.TFunc("拖拽平移/移节点 (Esc 撤销手势) · Ctrl+滚轮缩放", "Drag to pan/move (Esc aborts) · Ctrl+Wheel zoom")).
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
		s.Width(292),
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
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(14), s.Radius(0), s.Background(topoAccentColor(selectedNode.AccentKind)))
					ui.Text(selectedNode.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.SingleLine(true), s.Overflow(s.Clip))
				})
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
					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.MinHeight(24), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
						ui.Text(k).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
						ui.ButtonBase().
							Focusable().
							Label("Copy " + k).
							Tooltip(i18n.T("点击或按回车复制 ", "Click or press Enter to copy ") + vCopy).
							OnClick(func() {
								nt.copyText(vCopy, i18n.T("已复制: ", "Copied: ")+vCopy)
							}).
							Style(uikit.SquareControl, s.MinHeight(24), s.Padding(2, 4), s.Align(s.Center), s.Cursor(s.CursorPointer), s.MinWidth(0), s.Hover(s.Background(s.Palette.SurfaceHover))).
							Children(func() {
								ui.Text(vCopy).Style(s.Font("monospace"), s.FontSize(11), s.FontWeight(s.Medium), s.SingleLine(true), s.Overflow(s.Clip))
							})
					})
				}

				if selectedNode == nil {
					ui.Column().Style(uikit.CardBox, s.Gap(4)).Children(func() {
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

				ui.Column().Style(uikit.CardBox, s.Gap(4)).Children(func() {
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
						kvRow(i18n.T("下一跳网关", "Gateway IP"), firstOr(selectedNode.GatewayIP, "on-link"))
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
						kvRow(i18n.T("经由网关", "Via Gateway"), firstOr(selectedNode.GatewayIP, "on-link"))
						kvRow(i18n.T("匹配路由", "Route CIDR"), selectedNode.RouteCIDR)
						kvRow(i18n.T("主协议", "L7 Proto"), selectedNode.L7Proto)
					}
				})

				if len(selectedNode.Conns) > 0 {
					ui.Text(fmt.Sprintf(i18n.T("关联活跃套接字 (%d)", "Associated Sockets (%d)"), len(selectedNode.Conns))).
						Style(uikit.SectionHeading)
					limit := min(len(selectedNode.Conns), 30)
					for i := 0; i < limit; i++ {
						c := selectedNode.Conns[i]
						tuple := fmt.Sprintf("%s %s:%d -> %s:%d", strings.ToUpper(c.Proto), c.LocalIP, c.LocalPort, c.RemoteIP, c.RemotePort)
						procInfo := c.L7Proto
						if c.Process != "" {
							procInfo = fmt.Sprintf("%s · %s (PID %d)", c.L7Proto, c.Process, c.PID)
						}
						ui.ButtonBase().
							Focusable().
							Label(tuple).
							OnClick(func() {
								nt.copyText(tuple, i18n.T("已复制连接五元组", "Copied socket tuple"))
							}).
							Style(uikit.SquareControl, s.Width(s.Fill)).
							Children(func() {
								ui.Column().Style(uikit.CardBox, s.Padding(7, 9), s.Gap(2), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).Children(func() {
									ui.Text(tuple).Style(s.Font("monospace"), s.FontSize(10.5), s.SingleLine(true), s.Overflow(s.Clip))
									ui.Text(procInfo).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Overflow(s.Clip))
								})
							})
					}
				}
			})
		})
	})
}

func classifyNICTreeGroup(nic nettopo.NICInfo) string {
	switch nic.Type {
	case nettopo.NICTypeBridge:
		return "bridge"
	case nettopo.NICTypeLoopback, nettopo.NICTypeTunnel, nettopo.NICTypeWireGuard:
		return "virtual"
	default:
		low := strings.ToLower(nic.Name)
		for _, pfx := range []string{"veth", "tun", "tap", "utun", "wg", "tailscale", "docker", "br-", "virbr", "lo"} {
			if strings.HasPrefix(low, pfx) {
				if strings.HasPrefix(low, "docker") || strings.HasPrefix(low, "br-") || strings.HasPrefix(low, "virbr") {
					return "bridge"
				}
				return "virtual"
			}
		}
		return "physical"
	}
}

func formatNICSummaryClipboard(nic nettopo.NICInfo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Interface: %s (%s, %s, MTU %d)\n", nic.Name, strings.ToUpper(string(nic.Type)), nic.State, nic.MTU)
	if nic.MAC != "" {
		fmt.Fprintf(&b, "MAC:       %s\n", nic.MAC)
	}
	if len(nic.IPv4s) > 0 {
		fmt.Fprintf(&b, "IPv4:      %s\n", strings.Join(nic.IPv4s, ", "))
	}
	if len(nic.IPv6s) > 0 {
		fmt.Fprintf(&b, "IPv6:      %s\n", strings.Join(nic.IPv6s, ", "))
	}
	fmt.Fprintf(&b, "Traffic:   RX %s / TX %s", formatBytesCompact(nic.RxBytes), formatBytesCompact(nic.TxBytes))
	return b.String()
}

func (nt *netTopoSession) toggleTableSection(key string) {
	cur := nt.tableSecFoldSig.Peek()
	next := make(map[string]bool, len(cur)+1)
	for k, v := range cur {
		next[k] = v
	}
	next[key] = !next[key]
	nt.tableSecFoldSig.Set(next)
}

func (nt *netTopoSession) renderDetailTables(snap nettopo.HostTopologySnapshot) {
	query := strings.ToLower(strings.TrimSpace(nt.searchSig.Get()))
	dirFilter := nt.dirFilterSig.Get()
	protoFilter := nt.protoFilterSig.Get()
	foldedMap := nt.tableSecFoldSig.Get()

	matchFilter := func(parts ...string) bool {
		if query == "" {
			return true
		}
		return strings.Contains(strings.ToLower(strings.Join(parts, " ")), query)
	}

	var physNICs, bridgeNICs, virtNICs []nettopo.NICInfo
	for _, nic := range snap.NICs {
		ips := strings.Join(append(append([]string(nil), nic.IPv4s...), nic.IPv6s...), " ")
		if !matchFilter(nic.Name, string(nic.Type), nic.MAC, ips) {
			continue
		}
		switch classifyNICTreeGroup(nic) {
		case "bridge":
			bridgeNICs = append(bridgeNICs, nic)
		case "virtual":
			virtNICs = append(virtNICs, nic)
		default:
			physNICs = append(physNICs, nic)
		}
	}

	ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(12)).Children(func() {
		// 1. Categorized Network Interface Tree (Physical / Bridge / Virtual)
		ui.Text(fmt.Sprintf(i18n.T("本机网络接口分类树 (%d)", "Categorized Network Interface Tree (%d)"), len(snap.NICs))).
			Style(uikit.SectionHeading)

		nicGroups := []struct {
			key   string
			zh    string
			en    string
			color s.Color
			items []nettopo.NICInfo
		}{
			{"nic_phys", "物理与主用网络接口 (Physical / Primary)", "Physical & Primary Interfaces", s.Hex("#10b981"), physNICs},
			{"nic_bridge", "网桥与容器网络 (Bridge / Container)", "Bridge & Container Interfaces", s.Hex("#14b8a6"), bridgeNICs},
			{"nic_virt", "虚拟隧道与回环接口 (Virtual / Tunnel / Loopback)", "Virtual, Tunnel & Loopback Interfaces", s.Hex("#94a3b8"), virtNICs},
		}

		for _, grp := range nicGroups {
			if len(grp.items) == 0 {
				continue
			}
			gCopy := grp
			isFolded := foldedMap[gCopy.key]
			upCnt := 0
			for _, it := range gCopy.items {
				if it.State == "UP" {
					upCnt++
				}
			}
			ui.Column().Style(uikit.CardBox, s.Padding(8, 10), s.Gap(6)).Children(func() {
				ui.ButtonBase().
					Focusable().
					Label(i18n.T(gCopy.zh, gCopy.en)).
					OnClick(func() {
						nt.toggleTableSection(gCopy.key)
					}).
					Style(uikit.SquareControl, s.Width(s.Fill)).
					Children(func() {
						ui.Row().Style(
							s.Direction(s.Horizontal),
							s.Width(s.Fill),
							s.MinHeight(26),
							s.Align(s.Center),
							s.Gap(8),
							s.Padding(2, 4),
							s.Cursor(s.CursorPointer),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
						).Children(func() {
							arrow := "▾"
							if isFolded {
								arrow = "▸"
							}
							ui.Text(arrow).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(gCopy.color))
							ui.Box().Style(s.Width(8), s.Height(8), s.Radius(0), s.Background(gCopy.color))
							ui.Text(i18n.T(gCopy.zh, gCopy.en)).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1), s.SingleLine(true))
							ui.Text(fmt.Sprintf("%d UP / %d", upCnt, len(gCopy.items))).
								Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						})
					})

				if !isFolded {
					for _, nic := range gCopy.items {
						nicCopy := nic
						ips := append(append([]string(nil), nicCopy.IPv4s...), nicCopy.IPv6s...)
						ipText := strings.Join(ips, "  ·  ")
						if ipText == "" {
							ipText = "—"
						}
						stateCol := s.Palette.TextMuted
						if nicCopy.State == "UP" {
							stateCol = s.Hex("#10b981")
						}
						ui.ButtonBase().
							Focusable().
							Label("NIC " + nicCopy.Name).
							OnClick(func() {
								nt.copyText(formatNICSummaryClipboard(nicCopy), i18n.T("已复制网卡完整信息: ", "Copied NIC summary: ")+nicCopy.Name)
							}).
							Style(uikit.SquareControl, s.Width(s.Fill)).
							Children(func() {
								ui.Row().Style(
									s.Direction(s.Horizontal),
									s.Width(s.Fill),
									s.Padding(7, 10),
									s.Gap(12),
									s.Align(s.Center),
									s.Background(s.Palette.Background),
									s.BorderWidth(1, 1, 1, 3),
									s.BorderColor(topoAccentColor(string(nicCopy.Type))),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
									s.Cursor(s.CursorPointer),
								).Children(func() {
									ui.Column().Style(s.Width(148), s.NoShrink(true), s.Gap(2)).Children(func() {
										ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
											ui.Text(nicCopy.Name).Style(s.Font("monospace"), s.FontSize(12.5), s.FontWeight(s.Bold), s.SingleLine(true))
											ui.Text(nicCopy.State).Style(s.Font("monospace"), s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(stateCol))
										})
										ui.Text(fmt.Sprintf("%s · MTU %d", strings.ToUpper(string(nicCopy.Type)), nicCopy.MTU)).
											Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
									})

									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
										ui.Text(ipText).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Overflow(s.Clip))
										ui.Text("MAC  "+firstOr(nicCopy.MAC, "—")).
											Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
									})

									ui.Column().Style(s.Align(s.End), s.NoShrink(true), s.Gap(2)).Children(func() {
										ui.Text(fmt.Sprintf("RX %s  /  TX %s", formatBytesCompact(nicCopy.RxBytes), formatBytesCompact(nicCopy.TxBytes))).
											Style(s.Font("monospace"), s.FontSize(11), s.SingleLine(true))
										ui.Text(fmt.Sprintf("↓ %s/s  ·  ↑ %s/s", formatBytesCompact(uint64(nicCopy.RxRateBps)), formatBytesCompact(uint64(nicCopy.TxRateBps)))).
											Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.Accent), s.SingleLine(true))
									})
								})
							})
					}
				}
			})
		}

		// 2. Listening Ports Structured Grid
		if dirFilter == "all" || dirFilter == "listening" {
			ui.Text(fmt.Sprintf(i18n.T("本机监听端口 (%d)", "Listening Ports (%d)"), len(snap.Listeners))).Style(uikit.SectionHeading)
			ui.Column().Style(uikit.CardBox, s.Padding(8, 10), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(2, 6), s.Gap(8)).Children(func() {
					ui.Text("PROTO").Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(58))
					ui.Text(i18n.T("监听地址", "BIND:PORT")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(186))
					ui.Text("L7").Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(96))
					ui.Text(i18n.T("暴露范围", "SCOPE")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(92))
					ui.Text("NIC").Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(92))
					ui.Text(i18n.T("所属进程 (PID)", "PROCESS")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				})
				ui.Divider()
				shown := 0
				for _, ls := range snap.Listeners {
					if protoFilter != "all" && !strings.EqualFold(ls.L7Proto, protoFilter) && !strings.EqualFold(ls.Proto, protoFilter) {
						continue
					}
					if !matchFilter(ls.Proto, ls.BindIP, strconv.Itoa(ls.Port), ls.Process, ls.L7Proto, ls.NIC) {
						continue
					}
					shown++
					lsCopy := ls
					addr := fmt.Sprintf("%s:%d", lsCopy.BindIP, lsCopy.Port)
					proc := firstOr(lsCopy.Process, "system")
					if lsCopy.PID > 0 {
						proc = fmt.Sprintf("%s (PID %d)", proc, lsCopy.PID)
					}
					ui.ButtonBase().
						Focusable().
						Label("Listen " + addr).
						OnClick(func() {
							nt.copyText(addr, i18n.T("已复制监听地址 ", "Copied listen address ")+addr)
						}).
						Style(uikit.SquareControl, s.Width(s.Fill)).
						Children(func() {
							ui.Row().Style(
								s.Direction(s.Horizontal),
								s.Width(s.Fill),
								s.MinHeight(24),
								s.Padding(4, 6),
								s.Gap(8),
								s.Align(s.Center),
								s.Hover(s.Background(s.Palette.SurfaceHover)),
								s.Cursor(s.CursorPointer),
							).Children(func() {
								ui.Text(strings.ToUpper(lsCopy.Proto)).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Hex("#f59e0b")), s.FontWeight(s.Semibold), s.Width(58))
								ui.Text(addr).Style(s.Font("monospace"), s.FontSize(11.5), s.Width(186), s.SingleLine(true), s.Overflow(s.Clip))
								ui.Text(lsCopy.L7Proto).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.Accent), s.Width(96), s.SingleLine(true))
								ui.Text(strings.ToUpper(string(lsCopy.Exposure))).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(92))
								ui.Text(lsCopy.NIC).Style(s.Font("monospace"), s.FontSize(11), s.Width(92), s.SingleLine(true))
								ui.Text(proc).Style(s.Font("monospace"), s.FontSize(11), s.Grow(1), s.SingleLine(true), s.Overflow(s.Clip))
							})
						})
				}
				if shown == 0 {
					ui.Text(i18n.TFunc("暂无匹配监听端口", "No matching listening ports")).
						Style(s.Padding(6), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				}
			})
		}

		// 3. Active Socket Connections Structured Grid
		if dirFilter != "listening" {
			ui.Text(fmt.Sprintf(i18n.T("活跃套接字连接 (%d)", "Active Socket Connections (%d)"), len(snap.Connections))).Style(uikit.SectionHeading)
			ui.Column().Style(uikit.CardBox, s.Padding(8, 10), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(2, 6), s.Gap(8)).Children(func() {
					ui.Text("DIR").Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(54))
					ui.Text("PROTO").Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(54))
					ui.Text(i18n.T("本地端点 -> 远端端点", "LOCAL -> REMOTE")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(286))
					ui.Text("L7").Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(86))
					ui.Text(i18n.T("网卡 / 网关", "NIC / GW")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(164))
					ui.Text(i18n.T("进程 (PID)", "PROCESS")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				})
				ui.Divider()
				shown := 0
				for _, c := range snap.Connections {
					if dirFilter == "outbound" && c.Direction != nettopo.DirOutbound {
						continue
					}
					if dirFilter == "inbound" && c.Direction != nettopo.DirInbound {
						continue
					}
					if protoFilter != "all" && !strings.EqualFold(c.L7Proto, protoFilter) && !strings.EqualFold(c.Proto, protoFilter) {
						continue
					}
					if !matchFilter(c.Proto, c.LocalIP, strconv.Itoa(c.LocalPort), c.RemoteIP, strconv.Itoa(c.RemotePort), c.Process, c.L7Proto, c.OutNIC, c.GatewayIP) {
						continue
					}
					if shown >= 80 {
						break
					}
					shown++
					cCopy := c
					dirBadge := "OUT"
					dirCol := s.Hex("#22d3ee")
					if cCopy.Direction == nettopo.DirInbound {
						dirBadge = "IN"
						dirCol = s.Hex("#a78bfa")
					}
					tuple := fmt.Sprintf("%s:%d -> %s:%d", cCopy.LocalIP, cCopy.LocalPort, cCopy.RemoteIP, cCopy.RemotePort)
					hopInfo := cCopy.OutNIC
					if cCopy.GatewayIP != "" {
						hopInfo = fmt.Sprintf("%s · %s", cCopy.OutNIC, cCopy.GatewayIP)
					}
					proc := firstOr(cCopy.Process, cCopy.State)
					if cCopy.PID > 0 && cCopy.Process != "" {
						proc = fmt.Sprintf("%s (%d)", cCopy.Process, cCopy.PID)
					}
					ui.ButtonBase().
						Focusable().
						Label("Socket " + tuple).
						OnClick(func() {
							nt.copyText(tuple, i18n.T("已复制连接: ", "Copied socket: ")+tuple)
						}).
						Style(uikit.SquareControl, s.Width(s.Fill)).
						Children(func() {
							ui.Row().Style(
								s.Direction(s.Horizontal),
								s.Width(s.Fill),
								s.MinHeight(24),
								s.Padding(4, 6),
								s.Gap(8),
								s.Align(s.Center),
								s.Hover(s.Background(s.Palette.SurfaceHover)),
								s.Cursor(s.CursorPointer),
							).Children(func() {
								ui.Text(dirBadge).Style(s.Font("monospace"), s.FontSize(10.5), s.FontWeight(s.Bold), s.TextColor(dirCol), s.Width(54))
								ui.Text(strings.ToUpper(cCopy.Proto)).Style(s.Font("monospace"), s.FontSize(11), s.Width(54))
								ui.Text(tuple).Style(s.Font("monospace"), s.FontSize(11), s.Width(286), s.SingleLine(true), s.Overflow(s.Clip))
								ui.Text(cCopy.L7Proto).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.Accent), s.Width(86), s.SingleLine(true))
								ui.Text(hopInfo).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(164), s.SingleLine(true), s.Overflow(s.Clip))
								ui.Text(proc).Style(s.Font("monospace"), s.FontSize(11), s.Grow(1), s.SingleLine(true), s.Overflow(s.Clip))
							})
						})
				}
				if shown == 0 {
					ui.Text(i18n.TFunc("暂无匹配活跃连接", "No matching active connections")).
						Style(s.Padding(6), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				}
			})
		}

		// 4. Kernel Routing Table & ARP Neighbors Structured Grid
		ui.Text(fmt.Sprintf(i18n.T("内核路由表 (%d) 与 ARP 邻居缓存 (%d)", "Routing Table (%d) & ARP Neighbors (%d)"), len(snap.Routes), len(snap.Neighbors))).
			Style(uikit.SectionHeading)
		ui.Column().Style(uikit.CardBox, s.Padding(8, 10), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(2, 6), s.Gap(8)).Children(func() {
				ui.Text(i18n.T("目标网段 (DST)", "DESTINATION")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(220))
				ui.Text(i18n.T("下一跳网关", "GATEWAY")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(180))
				ui.Text(i18n.T("出站接口", "INTERFACE")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(120))
				ui.Text("METRIC").Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			})
			ui.Divider()
			shown := 0
			for _, rt := range snap.Routes {
				if !matchFilter(rt.Dst, rt.Gateway, rt.Dev, rt.RawLine) {
					continue
				}
				if shown >= 40 {
					break
				}
				shown++
				rtCopy := rt
				gw := firstOr(rtCopy.Gateway, "on-link")
				lineCopy := strings.TrimSpace(firstOr(rtCopy.RawLine, fmt.Sprintf("%s via %s dev %s", rtCopy.Dst, gw, rtCopy.Dev)))
				ui.ButtonBase().
					Focusable().
					Label("Route " + rtCopy.Dst).
					OnClick(func() {
						nt.copyText(lineCopy, i18n.T("已复制路由条目", "Copied route entry"))
					}).
					Style(uikit.SquareControl, s.Width(s.Fill)).
					Children(func() {
						ui.Row().Style(
							s.Direction(s.Horizontal),
							s.Width(s.Fill),
							s.MinHeight(24),
							s.Padding(4, 6),
							s.Gap(8),
							s.Align(s.Center),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
							s.Cursor(s.CursorPointer),
						).Children(func() {
							ui.Text(rtCopy.Dst).Style(s.Font("monospace"), s.FontSize(11.5), s.Width(220), s.SingleLine(true), s.Overflow(s.Clip))
							ui.Text(gw).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.Accent), s.Width(180), s.SingleLine(true))
							ui.Text(rtCopy.Dev).Style(s.Font("monospace"), s.FontSize(11), s.Width(120), s.SingleLine(true))
							ui.Text(strconv.Itoa(rtCopy.Metric)).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
						})
					})
			}
			if shown == 0 {
				ui.Text(i18n.TFunc("暂无匹配路由条目", "No matching routes")).
					Style(s.Padding(6), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			}
		})

		ui.Column().Style(uikit.CardBox, s.Padding(8, 10), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(2, 6), s.Gap(8)).Children(func() {
				ui.Text(i18n.T("邻居 IP (ARP)", "NEIGHBOR IP")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(220))
				ui.Text(i18n.T("链路层地址 (MAC)", "LLADDR / MAC")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(180))
				ui.Text(i18n.T("接口", "INTERFACE")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(120))
				ui.Text(i18n.T("状态", "STATE")).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			})
			ui.Divider()
			nbShown := 0
			for _, nb := range snap.Neighbors {
				if !matchFilter(nb.Dst, nb.LLAddr, nb.Dev, nb.State) {
					continue
				}
				if nbShown >= 60 {
					break
				}
				nbShown++
				nbCopy := nb
				mac := firstOr(nbCopy.LLAddr, "—")
				st := firstOr(nbCopy.State, "—")
				lineCopy := strings.TrimSpace(fmt.Sprintf("%s lladdr %s dev %s %s", nbCopy.Dst, mac, nbCopy.Dev, st))
				ui.ButtonBase().
					Focusable().
					Label("Neighbor " + nbCopy.Dst).
					OnClick(func() {
						nt.copyText(lineCopy, i18n.T("已复制 ARP 邻居条目", "Copied ARP neighbor entry"))
					}).
					Style(uikit.SquareControl, s.Width(s.Fill)).
					Children(func() {
						ui.Row().Style(
							s.Direction(s.Horizontal),
							s.Width(s.Fill),
							s.MinHeight(24),
							s.Padding(4, 6),
							s.Gap(8),
							s.Align(s.Center),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
							s.Cursor(s.CursorPointer),
						).Children(func() {
							ui.Text(nbCopy.Dst).Style(s.Font("monospace"), s.FontSize(11.5), s.Width(220), s.SingleLine(true), s.Overflow(s.Clip))
							ui.Text(mac).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.Accent), s.Width(180), s.SingleLine(true))
							ui.Text(nbCopy.Dev).Style(s.Font("monospace"), s.FontSize(11), s.Width(120), s.SingleLine(true))
							ui.Text(st).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
						})
					})
			}
			if nbShown == 0 {
				ui.Text(i18n.TFunc("暂无匹配 ARP 邻居条目", "No matching ARP neighbors")).
					Style(s.Padding(6), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			}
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
