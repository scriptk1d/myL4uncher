//go:build linux

package screenrec

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
)

var portalTokenCounter uint64

var (
	gstProbeMu    sync.Mutex
	gstPluginCaps = map[string]bool{}
)

// ErrPortalCancelled indicates the user dismissed or cancelled the native system screen/window picker dialog.
var ErrPortalCancelled = errors.New("recording cancelled in system screen/window picker")

func hasGstElement(name string) bool {
	gstProbeMu.Lock()
	if ok, seen := gstPluginCaps[name]; seen {
		gstProbeMu.Unlock()
		return ok
	}
	gstProbeMu.Unlock()

	inspect, ok := lookupBin("gst-inspect-1.0")
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	avail := exec.CommandContext(ctx, inspect, name).Run() == nil

	gstProbeMu.Lock()
	gstPluginCaps[name] = avail
	gstProbeMu.Unlock()
	return avail
}

func hasGstRawPipeBridge() bool {
	if _, ok := lookupBin("gst-launch-1.0"); !ok {
		return false
	}
	return hasGstElement("pipewiresrc") && hasGstElement("videoconvert") && hasGstElement("fdsink")
}

// hasNativePortalPipeWire reports whether pure-Go XDG Desktop Portal ScreenCast + PipeWire is usable
// (either with native GStreamer encoders or via the raw PipeWire -> FFmpeg/GIF bridge).
func hasNativePortalPipeWire() bool {
	if !isWaylandEnv() {
		return false
	}
	if _, ok := lookupBin("gst-launch-1.0"); !ok {
		return false
	}
	if !hasGstElement("pipewiresrc") {
		return false
	}
	if _, err := probeGstEncoderPipeline(FormatMP4, QualityMedium); err == nil {
		return true
	}
	if _, err := probeGstEncoderPipeline(FormatWebM, QualityMedium); err == nil {
		return true
	}
	// Fallback bridge: GStreamer pipewiresrc raw RGBA -> ffmpeg (or built-in GIF) requires no gst-plugins-ugly!
	if hasGstRawPipeBridge() {
		if _, hasFF := lookupBin("ffmpeg"); hasFF {
			return true
		}
	}
	return false
}

// portalSourceTypesForMode maps myL4uncher capture modes to XDG Portal ScreenCast source type masks:
// 1 = Monitor, 2 = Window.
func portalSourceTypesForMode(mode screencap.CaptureMode) uint32 {
	switch mode {
	case screencap.ModeActiveWindow:
		return 2 // Window picker
	case screencap.ModeFullScreen:
		return 1 | 2 // Monitor or Window picker
	default:
		return 1 | 2
	}
}

func probeGstEncoderPipeline(format OutputFormat, quality QualityPreset) ([]string, error) {
	bitrateKbps := "5000"
	bitrateBps := "5000000"
	switch quality {
	case QualityLow:
		bitrateKbps = "2200"
		bitrateBps = "2200000"
	case QualityHigh:
		bitrateKbps = "9000"
		bitrateBps = "9000000"
	}

	if format == FormatWebM {
		switch {
		case hasGstElement("vp8enc") && hasGstElement("webmmux"):
			return []string{"vp8enc", "deadline=1", "cpu-used=4", "target-bitrate=" + bitrateBps, "!", "webmmux"}, nil
		case hasGstElement("vp9enc") && hasGstElement("webmmux"):
			return []string{"vp9enc", "deadline=1", "cpu-used=6", "target-bitrate=" + bitrateBps, "!", "webmmux"}, nil
		case hasGstElement("avenc_vp8") && hasGstElement("webmmux"):
			return []string{"avenc_vp8", "!", "webmmux"}, nil
		}
		return nil, errors.New("no GStreamer WebM encoder (vp8enc/vp9enc + webmmux) installed")
	}

	if hasGstElement("mp4mux") {
		switch {
		case hasGstElement("x264enc"):
			return []string{
				"x264enc", "speed-preset=ultrafast", "tune=zerolatency", "bitrate=" + bitrateKbps,
				"!", "video/x-h264,profile=baseline", "!", "mp4mux", "faststart=true",
			}, nil
		case hasGstElement("vah264enc") && hasGstElement("h264parse"):
			return []string{"vah264enc", "!", "h264parse", "!", "mp4mux", "faststart=true"}, nil
		case hasGstElement("vaapih264enc") && hasGstElement("h264parse"):
			return []string{"vaapih264enc", "!", "h264parse", "!", "mp4mux", "faststart=true"}, nil
		case hasGstElement("openh264enc") && hasGstElement("h264parse"):
			return []string{"openh264enc", "bitrate=" + bitrateBps, "!", "h264parse", "!", "mp4mux", "faststart=true"}, nil
		case hasGstElement("avenc_h264") && hasGstElement("h264parse"):
			return []string{"avenc_h264", "!", "h264parse", "!", "mp4mux", "faststart=true"}, nil
		case hasGstElement("avenc_mpeg4"):
			return []string{"avenc_mpeg4", "!", "mp4mux", "faststart=true"}, nil
		}
	}
	return nil, errors.New("no GStreamer MP4 encoder (x264enc/openh264enc/vaapih264enc + mp4mux) installed")
}

type portalScreenCastSession struct {
	conn        *dbus.Conn
	sessionPath dbus.ObjectPath
	nodeID      uint32
	streamW     int
	streamH     int
	pwFile      *os.File
}

func (s *portalScreenCastSession) Close() {
	if s == nil {
		return
	}
	if s.pwFile != nil {
		_ = s.pwFile.Close()
		s.pwFile = nil
	}
	if s.conn != nil {
		if s.sessionPath != "" {
			obj := s.conn.Object("org.freedesktop.portal.Desktop", s.sessionPath)
			_ = obj.Call("org.freedesktop.portal.Session.Close", 0).Err
		}
		_ = s.conn.Close()
		s.conn = nil
	}
}

func openPortalScreenCast(ctx context.Context, stopCh <-chan struct{}, opts RecordOptions) (*portalScreenCastSession, error) {
	conn, err := dbus.SessionBusPrivate()
	if err != nil {
		return nil, fmt.Errorf("connect session D-Bus: %w", err)
	}
	cleanupConn := true
	defer func() {
		if cleanupConn {
			_ = conn.Close()
		}
	}()
	if err := conn.Auth(nil); err != nil {
		return nil, fmt.Errorf("D-Bus auth: %w", err)
	}
	if err := conn.Hello(); err != nil {
		return nil, fmt.Errorf("D-Bus hello: %w", err)
	}
	if !conn.SupportsUnixFDs() {
		return nil, errors.New("session D-Bus transport does not support PipeWire Unix FD passing")
	}

	names := conn.Names()
	if len(names) == 0 {
		return nil, errors.New("empty D-Bus unique sender name")
	}
	sender := strings.ReplaceAll(strings.TrimPrefix(names[0], ":"), ".", "_")
	portal := conn.Object("org.freedesktop.portal.Desktop", dbus.ObjectPath("/org/freedesktop/portal/desktop"))

	sigCh := make(chan *dbus.Signal, 32)
	conn.Signal(sigCh)
	defer conn.RemoveSignal(sigCh)

	callPortalReq := func(reqCtx context.Context, method string, prefixArgs []any, reqOpts map[string]dbus.Variant) (map[string]dbus.Variant, error) {
		seq := atomic.AddUint64(&portalTokenCounter, 1)
		tok := fmt.Sprintf("myl4rec_%d_%d", os.Getpid(), seq)
		expectedPath := dbus.ObjectPath(fmt.Sprintf("/org/freedesktop/portal/desktop/request/%s/%s", sender, tok))

		if err := conn.AddMatchSignal(
			dbus.WithMatchObjectPath(expectedPath),
			dbus.WithMatchInterface("org.freedesktop.portal.Request"),
			dbus.WithMatchMember("Response"),
		); err != nil {
			return nil, err
		}
		defer func() {
			_ = conn.RemoveMatchSignal(
				dbus.WithMatchObjectPath(expectedPath),
				dbus.WithMatchInterface("org.freedesktop.portal.Request"),
				dbus.WithMatchMember("Response"),
			)
		}()

		optsMap := make(map[string]dbus.Variant, len(reqOpts)+1)
		for k, v := range reqOpts {
			optsMap[k] = v
		}
		optsMap["handle_token"] = dbus.MakeVariant(tok)

		args := make([]any, 0, len(prefixArgs)+1)
		args = append(args, prefixArgs...)
		args = append(args, optsMap)

		var actualPath dbus.ObjectPath
		call := portal.CallWithContext(reqCtx, "org.freedesktop.portal.ScreenCast."+method, 0, args...)
		if call.Err != nil {
			return nil, fmt.Errorf("portal ScreenCast.%s: %w", method, call.Err)
		}
		_ = call.Store(&actualPath)
		if actualPath == "" {
			actualPath = expectedPath
		}
		if actualPath != expectedPath {
			_ = conn.AddMatchSignal(
				dbus.WithMatchObjectPath(actualPath),
				dbus.WithMatchInterface("org.freedesktop.portal.Request"),
				dbus.WithMatchMember("Response"),
			)
			defer func() {
				_ = conn.RemoveMatchSignal(
					dbus.WithMatchObjectPath(actualPath),
					dbus.WithMatchInterface("org.freedesktop.portal.Request"),
					dbus.WithMatchMember("Response"),
				)
			}()
		}

		for {
			select {
			case <-reqCtx.Done():
				return nil, reqCtx.Err()
			case <-stopCh:
				return nil, ErrPortalCancelled
			case sig, ok := <-sigCh:
				if !ok {
					return nil, errors.New("D-Bus signal channel closed")
				}
				if sig == nil || sig.Name != "org.freedesktop.portal.Request.Response" {
					continue
				}
				if sig.Path != actualPath && sig.Path != expectedPath {
					continue
				}
				if len(sig.Body) < 2 {
					return nil, errors.New("malformed portal response signal")
				}
				code, _ := sig.Body[0].(uint32)
				results, _ := sig.Body[1].(map[string]dbus.Variant)
				if code == 1 {
					return nil, ErrPortalCancelled
				}
				if code != 0 {
					return nil, fmt.Errorf("portal ScreenCast.%s failed (response=%d)", method, code)
				}
				return results, nil
			}
		}
	}

	// 1. CreateSession
	createCtx, createCancel := context.WithTimeout(ctx, 10*time.Second)
	sessTok := fmt.Sprintf("myl4sess_%d_%d", os.Getpid(), atomic.AddUint64(&portalTokenCounter, 1))
	r1, err := callPortalReq(createCtx, "CreateSession", nil, map[string]dbus.Variant{
		"session_handle_token": dbus.MakeVariant(sessTok),
	})
	createCancel()
	if err != nil {
		return nil, err
	}
	sessStr, _ := r1["session_handle"].Value().(string)
	if sessStr == "" {
		return nil, errors.New("portal CreateSession returned empty session_handle")
	}
	sessPath := dbus.ObjectPath(sessStr)
	closeSessOnErr := true
	defer func() {
		if closeSessOnErr {
			_ = conn.Object("org.freedesktop.portal.Desktop", sessPath).Call("org.freedesktop.portal.Session.Close", 0).Err
		}
	}()

	// 2. SelectSources
	cursorMode := uint32(1) // Hidden
	if opts.IncludeCursor {
		cursorMode = 2 // Embedded
	}
	selCtx, selCancel := context.WithTimeout(ctx, 15*time.Second)
	_, err = callPortalReq(selCtx, "SelectSources", []any{sessPath}, map[string]dbus.Variant{
		"types":        dbus.MakeVariant(portalSourceTypesForMode(opts.Mode)),
		"multiple":     dbus.MakeVariant(false),
		"cursor_mode":  dbus.MakeVariant(cursorMode),
		"persist_mode": dbus.MakeVariant(uint32(0)),
	})
	selCancel()
	if err != nil {
		return nil, err
	}

	// 3. Start (presents the native KDE Plasma / GNOME Wayland window/screen chooser dialog!)
	startCtx, startCancel := context.WithTimeout(ctx, 3*time.Minute)
	r3, err := callPortalReq(startCtx, "Start", []any{sessPath, ""}, map[string]dbus.Variant{})
	startCancel()
	if err != nil {
		return nil, err
	}

	nodeID, sw, sh, ok := parsePortalStream(r3["streams"])
	if !ok {
		return nil, errors.New("portal ScreenCast.Start returned no PipeWire streams")
	}

	// 4. OpenPipeWireRemote -> receives real PipeWire Unix FD
	fdCtx, fdCancel := context.WithTimeout(ctx, 10*time.Second)
	var pwFD dbus.UnixFD
	err = portal.CallWithContext(
		fdCtx,
		"org.freedesktop.portal.ScreenCast.OpenPipeWireRemote",
		0,
		sessPath,
		map[string]dbus.Variant{},
	).Store(&pwFD)
	fdCancel()
	if err != nil {
		return nil, fmt.Errorf("OpenPipeWireRemote: %w", err)
	}
	if pwFD < 0 {
		return nil, errors.New("OpenPipeWireRemote returned invalid file descriptor")
	}

	pwFile := os.NewFile(uintptr(pwFD), "pipewire-remote")
	if pwFile == nil {
		return nil, errors.New("failed to wrap PipeWire FD")
	}

	cleanupConn = false
	closeSessOnErr = false
	return &portalScreenCastSession{
		conn:        conn,
		sessionPath: sessPath,
		nodeID:      nodeID,
		streamW:     sw,
		streamH:     sh,
		pwFile:      pwFile,
	}, nil
}

func parsePortalStream(v dbus.Variant) (nodeID uint32, w, h int, ok bool) {
	raw := v.Value()
	if raw == nil {
		return 0, 0, 0, false
	}
	extractSize := func(props map[string]dbus.Variant) (int, int) {
		sv, exists := props["size"]
		if !exists {
			return 0, 0
		}
		if pair, ok := sv.Value().([]any); ok && len(pair) >= 2 {
			return anyToInt(pair[0]), anyToInt(pair[1])
		}
		if pair, ok := sv.Value().([]int32); ok && len(pair) >= 2 {
			return int(pair[0]), int(pair[1])
		}
		return 0, 0
	}
	switch streams := raw.(type) {
	case [][]any:
		if len(streams) == 0 || len(streams[0]) == 0 {
			return 0, 0, 0, false
		}
		nid, okN := streams[0][0].(uint32)
		if !okN {
			return 0, 0, 0, false
		}
		if len(streams[0]) >= 2 {
			if props, okP := streams[0][1].(map[string]dbus.Variant); okP {
				w, h = extractSize(props)
			}
		}
		return nid, w, h, true
	case []any:
		if len(streams) == 0 {
			return 0, 0, 0, false
		}
		if row, okR := streams[0].([]any); okR && len(row) >= 1 {
			if nid, okN := row[0].(uint32); okN {
				if len(row) >= 2 {
					if props, okP := row[1].(map[string]dbus.Variant); okP {
						w, h = extractSize(props)
					}
				}
				return nid, w, h, true
			}
		}
	}
	return 0, 0, 0, false
}

func anyToInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int32:
		return int(n)
	case int64:
		return int(n)
	case uint32:
		return int(n)
	case uint64:
		return int(n)
	default:
		return 0
	}
}

func (r *Recorder) recordPortalPipeWireNative(ctx context.Context, stopCh <-chan struct{}, opts RecordOptions, outPath string) (int, int, error) {
	gstBin, ok := lookupBin("gst-launch-1.0")
	if !ok {
		return 0, 0, errors.New("gst-launch-1.0 is required for Wayland PipeWire recording")
	}

	targetFmt := opts.Format
	recordPath := outPath
	convertToGIF := false
	encPipeline, encErr := probeGstEncoderPipeline(targetFmt, opts.Quality)
	if opts.Format == FormatGIF {
		if _, hasFF := lookupBin("ffmpeg"); hasFF {
			if p, pErr := probeGstEncoderPipeline(FormatMP4, opts.Quality); pErr == nil {
				convertToGIF = true
				targetFmt = FormatMP4
				encPipeline = p
				encErr = nil
				recordPath = filepath.Join(os.TempDir(), fmt.Sprintf("myl4-portal-%d.mp4", time.Now().UnixNano()))
				defer func() { _ = os.Remove(recordPath) }()
			}
		}
	}

	liveAnn := opts.HasLiveAnnotations != nil && opts.HasLiveAnnotations()
	canRawBridge := hasGstRawPipeBridge() && (opts.Format == FormatGIF || func() bool { _, ok := lookupBin("ffmpeg"); return ok }())
	if encErr != nil && !canRawBridge {
		return 0, 0, encErr
	}

	// Notify UI that the native system window/screen chooser is open.
	r.mu.Lock()
	r.state = StatePicking
	r.startedAt = time.Time{}
	pickSnap := r.snapshotLocked()
	r.mu.Unlock()
	r.emitState(pickSnap)

	sess, err := openPortalScreenCast(ctx, stopCh, opts)
	if err != nil {
		return 0, 0, err
	}
	defer sess.Close()

	// Prefer raw RGBA PipeWire -> FFmpeg Studio bridge whenever ffmpeg is available and any Studio
	// feature (audio mixing, live annotations, MKV/MOV, Replay Buffer, custom encoder/scaling, GIF) is requested.
	wantsStudioBridge := liveAnn ||
		encErr != nil ||
		opts.Format == FormatGIF ||
		opts.Format == FormatMKV ||
		opts.Format == FormatMOV ||
		opts.WantsAudio() ||
		opts.ReplayBufferSec > 0 ||
		(strings.TrimSpace(opts.OutputResolution) != "" && !strings.EqualFold(strings.TrimSpace(opts.OutputResolution), "native")) ||
		(strings.TrimSpace(opts.VideoEncoder) != "" && !strings.EqualFold(strings.TrimSpace(opts.VideoEncoder), "auto")) ||
		(strings.TrimSpace(opts.RateControl) != "" && !strings.EqualFold(strings.TrimSpace(opts.RateControl), "crf")) ||
		opts.CRF > 0 || opts.VideoBitrateKbps > 0 || opts.KeyframeSec > 0
	useRawBridge := canRawBridge && sess.streamW >= 16 && sess.streamH >= 16 && wantsStudioBridge

	r.mu.Lock()
	r.state = StateRecording
	r.startedAt = time.Now()
	if useRawBridge {
		r.canPause = true
	}
	recSnap := r.snapshotLocked()
	r.mu.Unlock()
	r.emitState(recSnap)

	if useRawBridge {
		return r.recordPortalPipeWireBridge(ctx, stopCh, opts, gstBin, sess, outPath)
	}

	fps := opts.FPS
	if fps < 5 {
		fps = 15
	}
	if fps > 120 {
		fps = 120
	}

	// ExtraFiles[0] is guaranteed by Go os/exec to be inherited as FD 3 in the child process.
	args := []string{
		"-e",
		"pipewiresrc", "fd=3", fmt.Sprintf("path=%d", sess.nodeID), "do-timestamp=true", "keepalive-time=200", "!",
		"videoconvert", "!",
		"videorate", "!",
		fmt.Sprintf("video/x-raw,framerate=%d/1", fps), "!",
	}
	args = append(args, encPipeline...)
	args = append(args, "!", "filesink", "location="+recordPath)

	cmd := exec.CommandContext(ctx, gstBin, args...)
	setChildProcessGroup(cmd)
	cmd.ExtraFiles = []*os.File{sess.pwFile}
	stderrBuf := newTailBuffer(4096)
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		return 0, 0, fmt.Errorf("launch gst-launch-1.0: %w", err)
	}

	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	outW, outH := sess.streamW, sess.streamH
	if outW <= 0 || outH <= 0 {
		outW, outH = opts.DisplayBounds.Dx(), opts.DisplayBounds.Dy()
	}

	var waitErr error
	stopped := false
	for !stopped {
		select {
		case waitErr = <-waitCh:
			stopped = true
		case <-ctx.Done():
			killProcessTree(cmd)
			sess.Close()
			select {
			case <-waitCh:
			case <-time.After(1500 * time.Millisecond):
			}
			return 0, 0, ctx.Err()
		case <-stopCh:
			r.mu.Lock()
			r.state = StateFinalizing
			snap := r.snapshotLocked()
			r.mu.Unlock()
			r.emitState(snap)
			signalInterruptProcess(cmd)
			// If the captured window/screen is completely static, pipewiresrc may wait for a new buffer before
			// forwarding EOS; closing the Portal session after a short grace forces immediate clean EOS!
			select {
			case waitErr = <-waitCh:
			case <-time.After(500 * time.Millisecond):
				sess.Close()
				select {
				case waitErr = <-waitCh:
				case <-time.After(2500 * time.Millisecond):
					killProcessTree(cmd)
					select {
					case waitErr = <-waitCh:
					case <-time.After(1 * time.Second):
					}
				}
			}
			stopped = true
		case <-ticker.C:
			r.mu.Lock()
			r.frameCount += max(1, fps/2)
			snap := r.snapshotLocked()
			r.mu.Unlock()
			r.emitState(snap)
		}
	}

	if vErr := validateRecordedOutput(recordPath, waitErr, stderrBuf.LastSummary()); vErr != nil {
		return 0, 0, vErr
	}

	if convertToGIF {
		if err := transcodeVideoToGIF(ctx, recordPath, outPath, fps, opts.Quality); err != nil {
			return 0, 0, err
		}
	}
	return outW, outH, nil
}

// recordPortalPipeWireBridge pulls raw RGBA frames from the locked Wayland Portal PipeWire node
// via gst-launch-1.0 fdsink, composites live annotations in Go, mixes verified desktop+mic audio,
// supports pause/resume & Replay Buffer, and streams into FFmpeg or built-in GIF with guaranteed instant Stop().
func (r *Recorder) recordPortalPipeWireBridge(
	ctx context.Context,
	stopCh <-chan struct{},
	opts RecordOptions,
	gstBin string,
	sess *portalScreenCastSession,
	outPath string,
) (int, int, error) {
	fps := opts.FPS
	if opts.Format == FormatGIF {
		if fps < 2 {
			fps = 10
		}
		if fps > 20 {
			fps = 20
		}
	} else {
		if fps < 5 {
			fps = 30
		}
		if fps > 120 {
			fps = 120
		}
	}

	outW, outH := sess.streamW, sess.streamH
	maxW := 1920
	if opts.Format == FormatGIF {
		maxW = 960
		if opts.Quality == QualityLow {
			maxW = 640
		} else if opts.Quality == QualityHigh {
			maxW = 1280
		}
	} else {
		if opts.Quality == QualityLow {
			maxW = 1280
		} else if opts.Quality == QualityHigh {
			maxW = 3840
		}
		if tw, _ := parseOutputResolution(opts.OutputResolution); tw > 0 {
			maxW = max(maxW, tw)
		}
	}
	if outW > maxW {
		outH = max(2, (outH*maxW)/outW)
		outW = maxW
	}
	outW = clampEven(outW)
	outH = clampEven(outH)

	gstCtx, gstCancel := context.WithCancel(ctx)
	defer gstCancel()

	gstArgs := []string{
		"-q",
		"pipewiresrc", "fd=3", fmt.Sprintf("path=%d", sess.nodeID), "do-timestamp=true", "keepalive-time=200", "!",
		"videoconvert", "!",
	}
	if hasGstElement("videoscale") {
		gstArgs = append(gstArgs, "videoscale", "!")
	}
	if hasGstElement("videorate") {
		gstArgs = append(gstArgs, "videorate", "!")
	}
	gstArgs = append(gstArgs,
		fmt.Sprintf("video/x-raw,format=RGBA,width=%d,height=%d,framerate=%d/1", outW, outH, fps), "!",
		"fdsink", "fd=1",
	)

	gstCmd := exec.CommandContext(gstCtx, gstBin, gstArgs...)
	setChildProcessGroup(gstCmd)
	gstCmd.ExtraFiles = []*os.File{sess.pwFile}
	gstStderr := newTailBuffer(2048)
	gstCmd.Stderr = gstStderr
	rawOut, err := gstCmd.StdoutPipe()
	if err != nil {
		return 0, 0, err
	}
	if err := gstCmd.Start(); err != nil {
		return 0, 0, fmt.Errorf("launch PipeWire frame bridge: %w", err)
	}
	gstDone := make(chan error, 1)
	go func() { gstDone <- gstCmd.Wait() }()

	frameBytes := outW * outH * 4
	buf := make([]byte, frameBytes)

	if opts.Format == FormatGIF {
		// Stop the PipeWire reader immediately the instant stopCh closes so Stop() never hangs.
		go func() {
			select {
			case <-stopCh:
				gstCancel()
				killProcessTree(gstCmd)
				sess.Close()
			case <-gstCtx.Done():
			}
		}()

		var frames []*image.Paletted
		var delays []int
		defaultDelayCS := max(2, 100/fps)
		var lastAt time.Time
		for {
			if _, rErr := io.ReadFull(rawOut, buf); rErr != nil {
				break
			}
			r.mu.Lock()
			paused := r.state == StatePaused
			r.mu.Unlock()
			if paused {
				lastAt = time.Time{}
				continue
			}
			img := &image.NRGBA{
				Pix:    append([]byte(nil), buf...),
				Stride: outW * 4,
				Rect:   image.Rect(0, 0, outW, outH),
			}
			if comp := r.getCompositor(); comp != nil {
				if overlaid := comp(img); overlaid != nil {
					img = overlaid
				}
			}
			pal := image.NewPaletted(image.Rect(0, 0, outW, outH), palette.Plan9)
			draw.FloydSteinberg.Draw(pal, pal.Bounds(), img, img.Bounds().Min)
			now := time.Now()
			if !lastAt.IsZero() && len(delays) > 0 {
				dtCS := max(2, min(50, int(now.Sub(lastAt).Milliseconds()/10)))
				delays[len(delays)-1] = dtCS
			}
			lastAt = now
			frames = append(frames, pal)
			delays = append(delays, defaultDelayCS)

			r.mu.Lock()
			r.frameCount = len(frames)
			snap := r.snapshotLocked()
			r.mu.Unlock()
			r.emitState(snap)
		}
		gstCancel()
		killProcessTree(gstCmd)
		select {
		case <-gstDone:
		case <-time.After(1500 * time.Millisecond):
		}
		if ctx.Err() != nil {
			return 0, 0, ctx.Err()
		}
		if len(frames) == 0 {
			return 0, 0, validateRecordedOutput(outPath, errors.New("no PipeWire frames received"), gstStderr.LastSummary())
		}
		f, err := os.Create(outPath)
		if err != nil {
			return 0, 0, err
		}
		defer f.Close()
		if err := gif.EncodeAll(f, &gif.GIF{Image: frames, Delay: delays}); err != nil {
			return 0, 0, err
		}
		return outW, outH, nil
	}

	ffmpegBin, ok := lookupBin("ffmpeg")
	if !ok {
		gstCancel()
		killProcessTree(gstCmd)
		<-gstDone
		return 0, 0, errors.New("ffmpeg not found for PipeWire video bridge")
	}

	tracks := resolveAudioTracks(ffmpegBin, opts, true)
	var replayDir, replayExt string
	replaySegSec := 5
	if opts.ReplayBufferSec > 0 {
		if opts.ReplayBufferSec <= 15 {
			replaySegSec = 3
		}
		tmpDir, tErr := os.MkdirTemp("", "myl4-replay-*")
		if tErr != nil {
			gstCancel()
			killProcessTree(gstCmd)
			<-gstDone
			return 0, 0, fmt.Errorf("create replay buffer dir: %w", tErr)
		}
		replayDir = tmpDir
		replayExt = "mkv"
		if opts.Format == FormatWebM {
			replayExt = "webm"
		}
	}

	caps := probeFFmpegEncoders(ffmpegBin)
	ffArgs, activeCodec := buildFFmpegPipeArgsWithAudio(opts, outW, outH, fps, caps, tracks, outPath, replayDir, replayExt, replaySegSec)

	r.mu.Lock()
	r.activeEncoder = activeCodec
	r.audioTracks = len(tracks)
	r.audioSummary = formatAudioSummary(tracks)
	if replayDir != "" {
		r.replay = &replayBufferState{
			dir:        replayDir,
			ext:        replayExt,
			outDir:     opts.OutputDir,
			template:   opts.NameTemplate,
			format:     opts.Format,
			width:      outW,
			height:     outH,
			fps:        fps,
			backend:    r.backend,
			segmentSec: replaySegSec,
			windowSec:  opts.ReplayBufferSec,
		}
	}
	snapInit := r.snapshotLocked()
	r.mu.Unlock()
	r.emitState(snapInit)

	ffCmd := exec.CommandContext(ctx, ffmpegBin, ffArgs...)
	setChildProcessGroup(ffCmd)
	ffStderr := newTailBuffer(4096)
	ffCmd.Stderr = ffStderr
	ffIn, err := ffCmd.StdinPipe()
	if err != nil {
		gstCancel()
		killProcessTree(gstCmd)
		<-gstDone
		return 0, 0, err
	}
	if err := ffCmd.Start(); err != nil {
		gstCancel()
		killProcessTree(gstCmd)
		<-gstDone
		return 0, 0, err
	}
	ffWait := make(chan error, 1)
	go func() { ffWait <- ffCmd.Wait() }()

	var closeFFInOnce sync.Once
	closeFFIn := func() {
		closeFFInOnce.Do(func() {
			_ = ffIn.Close()
		})
	}

	// Coordinated Stop/Cancel watcher: unblocks BOTH gst rawOut.ReadFull AND ffIn.Write immediately,
	// then enforces a tight flush deadline so Wayland recording NEVER hangs on Stop().
	watchDone := make(chan struct{})
	defer close(watchDone)
	go func() {
		select {
		case <-stopCh:
			gstCancel()
			killProcessTree(gstCmd)
			sess.Close()
			closeFFIn()
			select {
			case <-watchDone:
				return
			case <-time.After(2200 * time.Millisecond):
				signalInterruptProcess(ffCmd)
				select {
				case <-watchDone:
					return
				case <-time.After(1300 * time.Millisecond):
					killProcessTree(ffCmd)
				}
			}
		case <-ctx.Done():
			gstCancel()
			killProcessTree(gstCmd)
			sess.Close()
			closeFFIn()
			killProcessTree(ffCmd)
		case <-watchDone:
		}
	}()

	frameCount := 0
	for {
		if _, rErr := io.ReadFull(rawOut, buf); rErr != nil {
			break
		}
		r.mu.Lock()
		paused := r.state == StatePaused
		r.mu.Unlock()
		if paused {
			continue
		}
		payload := buf
		if comp := r.getCompositor(); comp != nil {
			img := &image.NRGBA{
				Pix:    append([]byte(nil), buf...),
				Stride: outW * 4,
				Rect:   image.Rect(0, 0, outW, outH),
			}
			if overlaid := comp(img); overlaid != nil {
				payload = nrgbaBytes(overlaid)
			}
		}
		if _, wErr := ffIn.Write(payload); wErr != nil {
			break
		}
		frameCount++
		if frameCount == 1 || frameCount%max(1, fps/3) == 0 {
			r.mu.Lock()
			r.frameCount = frameCount
			snap := r.snapshotLocked()
			r.mu.Unlock()
			r.emitState(snap)
		}
	}

	gstCancel()
	killProcessTree(gstCmd)
	select {
	case <-gstDone:
	case <-time.After(1500 * time.Millisecond):
	}
	closeFFIn()

	var waitErr error
	select {
	case waitErr = <-ffWait:
	case <-time.After(3500 * time.Millisecond):
		killProcessTree(ffCmd)
		select {
		case waitErr = <-ffWait:
		case <-time.After(1 * time.Second):
		}
	}
	if ctx.Err() != nil {
		return 0, 0, ctx.Err()
	}
	if replayDir != "" {
		return outW, outH, nil
	}
	summary := ffStderr.LastSummary()
	if summary == "" {
		summary = gstStderr.LastSummary()
	}
	if err := validateRecordedOutput(outPath, waitErr, summary); err != nil {
		return 0, 0, err
	}
	return outW, outH, nil
}

func transcodeVideoToGIF(ctx context.Context, srcVideo, dstGIF string, fps int, quality QualityPreset) error {
	ffmpegBin, ok := lookupBin("ffmpeg")
	if !ok {
		return errors.New("ffmpeg not found for GIF conversion")
	}
	maxW := 960
	switch quality {
	case QualityLow:
		maxW = 640
	case QualityHigh:
		maxW = 1280
	}
	if fps < 5 {
		fps = 10
	}
	if fps > 20 {
		fps = 20
	}
	vf := fmt.Sprintf("fps=%d,scale='min(%d,iw)':-1:flags=lanczos,split[s0][s1];[s0]palettegen=stats_mode=diff[p];[s1][p]paletteuse=dither=bayer:bayer_scale=3", fps, maxW)
	convCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(convCtx, ffmpegBin, "-y", "-loglevel", "error", "-i", srcVideo, "-vf", vf, dstGIF)
	stderrBuf := newTailBuffer(2048)
	cmd.Stderr = stderrBuf
	if err := cmd.Run(); err != nil {
		return validateRecordedOutput(dstGIF, err, stderrBuf.LastSummary())
	}
	return validateRecordedOutput(dstGIF, nil, stderrBuf.LastSummary())
}
