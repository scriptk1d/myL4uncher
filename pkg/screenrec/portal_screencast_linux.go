//go:build linux

package screenrec

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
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

// hasNativePortalPipeWire reports whether pure-Go XDG Desktop Portal ScreenCast + GStreamer PipeWire is usable.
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
	if _, err := probeGstEncoderPipeline(FormatMP4, QualityMedium); err != nil {
		if _, err2 := probeGstEncoderPipeline(FormatWebM, QualityMedium); err2 != nil {
			return false
		}
	}
	return true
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
	if opts.Format == FormatGIF {
		if _, hasFF := lookupBin("ffmpeg"); !hasFF {
			return 0, 0, errors.New("ffmpeg is required to convert Wayland PipeWire stream to GIF")
		}
		convertToGIF = true
		targetFmt = FormatMP4
		recordPath = filepath.Join(os.TempDir(), fmt.Sprintf("myl4-portal-%d.mp4", time.Now().UnixNano()))
		defer func() { _ = os.Remove(recordPath) }()
	}

	encPipeline, err := probeGstEncoderPipeline(targetFmt, opts.Quality)
	if err != nil {
		return 0, 0, err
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

	// Transition cleanly into active recording right after user confirms source in native dialog.
	r.mu.Lock()
	r.state = StateRecording
	r.startedAt = time.Now()
	recSnap := r.snapshotLocked()
	r.mu.Unlock()
	r.emitState(recSnap)

	fps := opts.FPS
	if fps < 5 {
		fps = 15
	}
	if fps > 60 {
		fps = 60
	}

	// ExtraFiles[0] is guaranteed by Go os/exec to be inherited as FD 3 in the child process.
	args := []string{
		"-e",
		"pipewiresrc", "fd=3", fmt.Sprintf("path=%d", sess.nodeID), "do-timestamp=true", "keepalive-time=1000", "!",
		"videoconvert", "!",
		"videorate", "!",
		fmt.Sprintf("video/x-raw,framerate=%d/1", fps), "!",
	}
	args = append(args, encPipeline...)
	args = append(args, "!", "filesink", "location="+recordPath)

	cmd := exec.CommandContext(ctx, gstBin, args...)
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
			_ = cmd.Process.Kill()
			<-waitCh
			return 0, 0, ctx.Err()
		case <-stopCh:
			r.mu.Lock()
			r.state = StateFinalizing
			snap := r.snapshotLocked()
			r.mu.Unlock()
			r.emitState(snap)
			_ = cmd.Process.Signal(syscall.SIGINT)
			select {
			case waitErr = <-waitCh:
			case <-time.After(10 * time.Second):
				_ = cmd.Process.Kill()
				waitErr = <-waitCh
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
