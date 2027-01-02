package screenrec

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/myL4uncher/pkg/sysfallback"
)

// OutputFormat selects the output container for screen recordings.
type OutputFormat string

const (
	FormatGIF  OutputFormat = "gif"
	FormatMP4  OutputFormat = "mp4"
	FormatWebM OutputFormat = "webm"
)

// QualityPreset tunes bitrate/CRF or GIF resolution scaling.
type QualityPreset string

const (
	QualityLow    QualityPreset = "low"
	QualityMedium QualityPreset = "medium"
	QualityHigh   QualityPreset = "high"
)

// RecordState tracks the live lifecycle of the screen recorder.
type RecordState string

const (
	StateIdle       RecordState = "idle"
	StateCountdown  RecordState = "countdown"
	StatePicking    RecordState = "picking"
	StateRecording  RecordState = "recording"
	StatePaused     RecordState = "paused"
	StateFinalizing RecordState = "finalizing"
)

// RecordOptions configures one recording session.
type RecordOptions struct {
	Mode          screencap.CaptureMode
	Region        image.Rectangle
	DisplayBounds image.Rectangle
	MultiDisplay  bool
	ScaleFactor   float64
	AspectRatio   screencap.AspectRatio
	Format        OutputFormat
	FPS           int
	Quality       QualityPreset
	DelaySec      int
	IncludeCursor bool
	RecordAudio   bool
	OutputDir     string
	NameTemplate  string
	// BackendPreference optionally forces "portal-pipewire", "ffmpeg-pipe", or "builtin-gif" (empty = auto).
	BackendPreference string
	// FrameSource overrides frame acquisition for built-in GIF and ffmpeg-pipe recording (defaults to screencap.Capture).
	FrameSource func(ctx context.Context, opts screencap.CaptureOptions) (*image.NRGBA, error)
	// HasLiveAnnotations optionally reports whether live annotations are active so video encoders
	// can route through the composited ffmpeg-pipe backend.
	HasLiveAnnotations func() bool
}

// BackendStatus describes recorder capability on the current platform.
type BackendStatus struct {
	Format    OutputFormat
	Backend   string
	Available bool
	Detail    string
}

// StatusSnapshot is an immutable telemetry snapshot safe to read from UI threads.
type StatusSnapshot struct {
	State          RecordState
	Format         OutputFormat
	Backend        string
	CountdownLeft  int
	Elapsed        time.Duration
	FrameCount     int
	OutputPath     string
	LastError      string
	CanPauseResume bool
}

// ProbeBackends checks built-in and OS video encoder availability.
func ProbeBackends() []BackendStatus {
	out := []BackendStatus{
		{
			Format:    FormatGIF,
			Backend:   "builtin-gif",
			Available: true,
			Detail:    "Built-in animated GIF recorder (no external encoder required)",
		},
	}

	mp4Backend, mp4Detail := detectVideoBackend(FormatMP4)
	out = append(out, BackendStatus{
		Format:    FormatMP4,
		Backend:   mp4Backend,
		Available: mp4Backend != "",
		Detail:    mp4Detail,
	})

	webmBackend, webmDetail := detectVideoBackend(FormatWebM)
	out = append(out, BackendStatus{
		Format:    FormatWebM,
		Backend:   webmBackend,
		Available: webmBackend != "",
		Detail:    webmDetail,
	})
	return out
}

func detectVideoBackend(format OutputFormat) (string, string) {
	switch runtime.GOOS {
	case "linux":
		if isWaylandEnv() {
			// On KDE/GNOME/Cosmic Wayland, prioritize native XDG Desktop Portal ScreenCast + PipeWire
			// so the compositor presents its native Window/Monitor picker and streams GPU frames smoothly.
			if hasGStreamerPipeWire() {
				return "portal-pipewire", "Native Wayland XDG Portal + PipeWire (system window/screen picker)"
			}
			// wl-screenrec and wf-recorder require wlroots wlr-screencopy; never pick them on KDE/GNOME.
			if isWlrootsWayland() {
				if _, ok := lookupBin("wl-screenrec"); ok {
					return "wl-screenrec", "Wayland hardware-accelerated recorder"
				}
				if _, ok := lookupBin("wf-recorder"); ok {
					return "wf-recorder", "Wayland wlroots screen recorder"
				}
			}
			if _, ok := lookupBin("ffmpeg"); ok && hasFastNonInteractiveCapture() {
				return "ffmpeg-pipe", "Wayland frame-composited FFmpeg encoder"
			}
			if _, ok := lookupBin("ffmpeg"); ok {
				return "ffmpeg-pipe", "Wayland FFmpeg frame-pipe encoder"
			}
			return "", "Install gstreamer + gst-plugin-pipewire (recommended) or ffmpeg for Wayland video recording"
		}
		if _, ok := lookupBin("ffmpeg"); ok {
			return "ffmpeg", "Cross-platform X11 video encoder"
		}
		return "", "Install ffmpeg for MP4/WebM recording (built-in GIF works immediately)"
	case "darwin":
		if _, ok := lookupBin("ffmpeg"); ok {
			return "ffmpeg", "macOS AVFoundation video encoder"
		}
		if format == FormatMP4 {
			if _, ok := lookupBin("screencapture"); ok {
				return "screencapture", "Native macOS video capture"
			}
		}
		return "", "Install ffmpeg for MP4/WebM recording (built-in GIF works immediately)"
	case "windows":
		if _, ok := lookupBin("ffmpeg"); ok {
			return "ffmpeg", "Windows GDI screen video encoder"
		}
		return "", "Install ffmpeg for MP4/WebM recording (built-in GIF works immediately)"
	default:
		if _, ok := lookupBin("ffmpeg"); ok {
			return "ffmpeg", "Cross-platform video encoder"
		}
		return "", "No external video encoder found"
	}
}

func chooseRecordingBackend(opts RecordOptions, hasPortal, hasFFmpeg bool, detectedBackend, detectedDetail string) (string, string) {
	liveAnn := opts.HasLiveAnnotations != nil && opts.HasLiveAnnotations()

	// Custom frame source (e.g. unit tests or synthetic capture) always uses frame-piped backends.
	if opts.FrameSource != nil {
		if opts.Format == FormatGIF {
			return "builtin-gif", ""
		}
		if hasFFmpeg {
			return "ffmpeg-pipe", ""
		}
		return detectedBackend, detectedDetail
	}

	// Explicit user engine override.
	switch strings.ToLower(strings.TrimSpace(opts.BackendPreference)) {
	case "portal-pipewire":
		if hasPortal && (opts.Format != FormatGIF || hasFFmpeg) {
			return "portal-pipewire", ""
		}
	case "ffmpeg-pipe":
		if hasFFmpeg && opts.Format != FormatGIF {
			return "ffmpeg-pipe", ""
		}
	case "builtin-gif":
		if opts.Format == FormatGIF {
			return "builtin-gif", ""
		}
	}

	// On Wayland, Window recording always uses native Portal ScreenCast + PipeWire so the system window
	// chooser pops up and the compositor locks capture strictly to the selected window (including GIF & live annotations).
	if opts.Mode == screencap.ModeActiveWindow && hasPortal && (opts.Format != FormatGIF || hasFFmpeg) {
		return "portal-pipewire", ""
	}

	// Live annotations need per-frame software compositing.
	if liveAnn {
		if opts.Format == FormatGIF {
			return "builtin-gif", ""
		}
		if hasFFmpeg {
			return "ffmpeg-pipe", ""
		}
	}

	if opts.Format == FormatGIF {
		return "builtin-gif", ""
	}

	// Custom region crop routes through ffmpeg-pipe when Portal PipeWire would otherwise capture a whole screen/window.
	if opts.Mode == screencap.ModeRegion && detectedBackend == "portal-pipewire" && hasFFmpeg {
		return "ffmpeg-pipe", ""
	}
	return detectedBackend, detectedDetail
}

// Recorder coordinates screen recording lifecycle, countdown, pause/resume, stop, and cancellation.
type Recorder struct {
	mu          sync.Mutex
	history     *HistoryStore
	state       RecordState
	opts        RecordOptions
	backend     string
	countdown   int
	startedAt   time.Time
	pausedAt    time.Time
	pausedTotal time.Duration
	frameCount  int
	outputPath  string
	lastErr     string
	canPause    bool
	cancelFn    context.CancelFunc
	stopCh      chan struct{}
	doneCh      chan struct{}
	onState     func(StatusSnapshot)
	onFinished  func(RecordingEntry, error)

	compMu     sync.RWMutex
	compositor func(*image.NRGBA) *image.NRGBA
}

// SetFrameCompositor registers an optional per-frame overlay compositor (such as live annotations)
// invoked on each captured frame prior to encoding.
func (r *Recorder) SetFrameCompositor(fn func(*image.NRGBA) *image.NRGBA) {
	r.compMu.Lock()
	r.compositor = fn
	r.compMu.Unlock()
}

func (r *Recorder) getCompositor() func(*image.NRGBA) *image.NRGBA {
	r.compMu.RLock()
	fn := r.compositor
	r.compMu.RUnlock()
	return fn
}

// NewRecorder creates a screen recorder backed by an optional history store.
func NewRecorder(history *HistoryStore) *Recorder {
	return &Recorder{
		history: history,
		state:   StateIdle,
	}
}

// SetCallbacks installs optional state-change and completion hooks.
func (r *Recorder) SetCallbacks(onState func(StatusSnapshot), onFinished func(RecordingEntry, error)) {
	r.mu.Lock()
	r.onState = onState
	r.onFinished = onFinished
	r.mu.Unlock()
}

// Snapshot returns the current live recording status.
func (r *Recorder) Snapshot() StatusSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotLocked()
}

func (r *Recorder) snapshotLocked() StatusSnapshot {
	var elapsed time.Duration
	if r.state == StateRecording && !r.startedAt.IsZero() {
		elapsed = time.Since(r.startedAt) - r.pausedTotal
	} else if r.state == StatePaused && !r.startedAt.IsZero() && !r.pausedAt.IsZero() {
		elapsed = r.pausedAt.Sub(r.startedAt) - r.pausedTotal
	}
	if elapsed < 0 {
		elapsed = 0
	}
	return StatusSnapshot{
		State:          r.state,
		Format:         r.opts.Format,
		Backend:        r.backend,
		CountdownLeft:  r.countdown,
		Elapsed:        elapsed,
		FrameCount:     r.frameCount,
		OutputPath:     r.outputPath,
		LastError:      r.lastErr,
		CanPauseResume: r.canPause,
	}
}

func (r *Recorder) emitState(snap StatusSnapshot) {
	r.mu.Lock()
	cb := r.onState
	r.mu.Unlock()
	if cb != nil {
		cb(snap)
	}
}

// Start begins a new recording session (optionally with countdown).
func (r *Recorder) Start(opts RecordOptions) error {
	r.mu.Lock()
	if r.state != StateIdle {
		r.mu.Unlock()
		return errors.New("recording session already active")
	}
	if opts.Format == "" {
		opts.Format = FormatGIF
	}
	if opts.FPS <= 0 {
		if opts.Format == FormatGIF {
			opts.FPS = 10
		} else {
			opts.FPS = 30
		}
	}
	if opts.FPS > 60 {
		opts.FPS = 60
	}
	if opts.Quality == "" {
		opts.Quality = QualityMedium
	}
	if opts.Mode == "" {
		opts.Mode = screencap.ModeFullScreen
	}
	if opts.DelaySec < 0 {
		opts.DelaySec = 0
	}
	if opts.DelaySec > 30 {
		opts.DelaySec = 30
	}

	detectedBackend, detectedDetail := detectVideoBackend(opts.Format)
	_, hasFFmpeg := lookupBin("ffmpeg")
	backend, detail := chooseRecordingBackend(opts, hasGStreamerPipeWire(), hasFFmpeg, detectedBackend, detectedDetail)
	if backend == "" {
		r.lastErr = detail
		snap := r.snapshotLocked()
		r.mu.Unlock()
		r.emitState(snap)
		return errors.New(detail)
	}

	outPath, err := buildOutputPath(opts.OutputDir, opts.NameTemplate, opts.Format)
	if err != nil {
		r.lastErr = err.Error()
		snap := r.snapshotLocked()
		r.mu.Unlock()
		r.emitState(snap)
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	r.opts = opts
	r.backend = backend
	r.outputPath = outPath
	r.lastErr = ""
	r.frameCount = 0
	r.startedAt = time.Time{}
	r.pausedAt = time.Time{}
	r.pausedTotal = 0
	r.countdown = opts.DelaySec
	r.canPause = (backend == "builtin-gif" || backend == "ffmpeg-pipe")
	r.cancelFn = cancel
	r.stopCh = make(chan struct{})
	r.doneCh = make(chan struct{})
	switch {
	case opts.DelaySec > 0:
		r.state = StateCountdown
	case backend == "portal-pipewire":
		r.state = StatePicking
	default:
		r.state = StateRecording
		r.startedAt = time.Now()
	}
	snap := r.snapshotLocked()
	r.mu.Unlock()

	r.emitState(snap)
	go r.runSession(ctx, opts, backend, outPath)
	return nil
}

// Pause suspends frame capture on pause-capable sessions (built-in GIF and ffmpeg-pipe).
func (r *Recorder) Pause() bool {
	r.mu.Lock()
	if r.state != StateRecording || !r.canPause {
		r.mu.Unlock()
		return false
	}
	r.state = StatePaused
	r.pausedAt = time.Now()
	snap := r.snapshotLocked()
	r.mu.Unlock()
	r.emitState(snap)
	return true
}

// Resume resumes a paused recording session.
func (r *Recorder) Resume() bool {
	r.mu.Lock()
	if r.state != StatePaused {
		r.mu.Unlock()
		return false
	}
	if !r.pausedAt.IsZero() {
		r.pausedTotal += time.Since(r.pausedAt)
		r.pausedAt = time.Time{}
	}
	r.state = StateRecording
	snap := r.snapshotLocked()
	r.mu.Unlock()
	r.emitState(snap)
	return true
}

// Stop signals the active recording to finalize cleanly and waits until completion.
func (r *Recorder) Stop() {
	r.mu.Lock()
	if r.state == StateIdle {
		r.mu.Unlock()
		return
	}
	if r.state == StateCountdown {
		cancel := r.cancelFn
		done := r.doneCh
		r.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if done != nil {
			<-done
		}
		return
	}
	var emitFinalizing *StatusSnapshot
	if r.state == StateRecording || r.state == StatePaused {
		r.state = StateFinalizing
		snap := r.snapshotLocked()
		emitFinalizing = &snap
	}
	stopCh := r.stopCh
	done := r.doneCh
	r.mu.Unlock()
	if emitFinalizing != nil {
		r.emitState(*emitFinalizing)
	}
	if stopCh != nil {
		select {
		case <-stopCh:
		default:
			close(stopCh)
		}
	}
	if done != nil {
		<-done
	}
}

// Cancel aborts the active recording and deletes any partial output file.
func (r *Recorder) Cancel() {
	r.mu.Lock()
	if r.state == StateIdle {
		r.mu.Unlock()
		return
	}
	cancel := r.cancelFn
	done := r.doneCh
	outPath := r.outputPath
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	if outPath != "" {
		_ = os.Remove(outPath)
	}
}

func (r *Recorder) runSession(ctx context.Context, opts RecordOptions, backend, outPath string) {
	defer func() {
		var panicErr error
		if rec := recover(); rec != nil {
			panicErr = fmt.Errorf("screen recording recovered from internal panic: %v", rec)
		}
		r.mu.Lock()
		done := r.doneCh
		r.state = StateIdle
		r.countdown = 0
		r.cancelFn = nil
		r.stopCh = nil
		r.doneCh = nil
		if panicErr != nil {
			r.lastErr = panicErr.Error()
		}
		onFin := r.onFinished
		snap := r.snapshotLocked()
		r.mu.Unlock()
		if done != nil {
			close(done)
		}
		r.emitState(snap)
		if panicErr != nil && onFin != nil {
			onFin(RecordingEntry{}, panicErr)
		}
	}()

	// Countdown phase.
	for rem := opts.DelaySec; rem > 0; rem-- {
		r.mu.Lock()
		r.countdown = rem
		snap := r.snapshotLocked()
		r.mu.Unlock()
		r.emitState(snap)

		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}

	r.mu.Lock()
	r.state = StateRecording
	r.countdown = 0
	r.startedAt = time.Now()
	snap := r.snapshotLocked()
	stopCh := r.stopCh
	r.mu.Unlock()
	r.emitState(snap)

	var (
		w, h int
		err  error
	)
	switch backend {
	case "builtin-gif":
		w, h, err = r.recordGIF(ctx, stopCh, opts, outPath)
	case "ffmpeg-pipe":
		w, h, err = r.recordFFmpegPipe(ctx, stopCh, opts, outPath)
	case "portal-pipewire":
		w, h, err = r.recordPortalPipeWire(ctx, stopCh, opts, outPath)
	default:
		w, h, err = r.recordExternalVideo(ctx, stopCh, opts, backend, outPath)
	}

	if ctx.Err() != nil {
		_ = os.Remove(outPath)
		return
	}

	r.mu.Lock()
	elapsed := time.Since(r.startedAt) - r.pausedTotal
	if elapsed < 0 {
		elapsed = 0
	}
	actualBackend := r.backend
	if err != nil {
		r.lastErr = err.Error()
	}
	onFin := r.onFinished
	r.mu.Unlock()

	if err != nil {
		if onFin != nil {
			onFin(RecordingEntry{}, err)
		}
		return
	}

	var sizeBytes int64
	if st, statErr := os.Stat(outPath); statErr == nil {
		sizeBytes = st.Size()
	}
	entry := RecordingEntry{
		ID:         fmt.Sprintf("rec-%d", time.Now().UnixNano()),
		FilePath:   outPath,
		Format:     opts.Format,
		Width:      w,
		Height:     h,
		FPS:        opts.FPS,
		DurationMS: elapsed.Milliseconds(),
		SizeBytes:  sizeBytes,
		Backend:    actualBackend,
		CreatedAt:  time.Now(),
	}
	if r.history != nil {
		r.history.Add(entry)
	}
	if onFin != nil {
		onFin(entry, nil)
	}
}

// lockCaptureOptions freezes ModeActiveWindow onto a fixed bounding rectangle once at recording start
// so frame-based backends never jump to whichever window the mouse hovers or focuses later.
func lockCaptureOptions(opts RecordOptions, winResolver func(image.Rectangle, float64) image.Rectangle) screencap.CaptureOptions {
	capOpts := screencap.CaptureOptions{
		Mode:          opts.Mode,
		Region:        opts.Region,
		DisplayBounds: opts.DisplayBounds,
		MultiDisplay:  opts.MultiDisplay,
		ScaleFactor:   opts.ScaleFactor,
		AspectRatio:   opts.AspectRatio,
		IncludeCursor: opts.IncludeCursor,
	}
	if opts.Mode == screencap.ModeActiveWindow {
		if !opts.Region.Empty() {
			capOpts.Mode = screencap.ModeRegion
			capOpts.Region = opts.Region.Canon()
		} else if winResolver != nil {
			if locked := winResolver(opts.DisplayBounds, opts.ScaleFactor); locked.Dx() >= 32 && locked.Dy() >= 32 {
				capOpts.Mode = screencap.ModeRegion
				capOpts.Region = locked.Canon()
			}
		}
	}
	return capOpts
}

func makeFrameGrabber(opts RecordOptions) (screencap.CaptureOptions, func(context.Context, screencap.CaptureOptions) (*image.NRGBA, error)) {
	var resolver func(image.Rectangle, float64) image.Rectangle
	if opts.FrameSource == nil {
		resolver = resolveActiveWindowRect
	}
	capOpts := lockCaptureOptions(opts, resolver)
	grab := opts.FrameSource
	if grab == nil {
		grab = func(c context.Context, co screencap.CaptureOptions) (*image.NRGBA, error) {
			res, err := screencap.Capture(c, co)
			if err != nil {
				return nil, err
			}
			return res.Image, nil
		}
	}
	return capOpts, grab
}

// newStopCancellableContext returns a child context that cancels immediately when stopCh closes
// so in-flight frame grabs abort in milliseconds while the parent session ctx stays open for encoding.
func newStopCancellableContext(ctx context.Context, stopCh <-chan struct{}) (context.Context, context.CancelFunc) {
	grabCtx, grabCancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-stopCh:
			grabCancel()
		case <-grabCtx.Done():
		}
	}()
	return grabCtx, grabCancel
}

func isStopped(stopCh <-chan struct{}) bool {
	if stopCh == nil {
		return false
	}
	select {
	case <-stopCh:
		return true
	default:
		return false
	}
}

func (r *Recorder) recordGIF(ctx context.Context, stopCh <-chan struct{}, opts RecordOptions, outPath string) (int, int, error) {
	fps := opts.FPS
	if fps < 2 {
		fps = 2
	}
	if fps > 24 {
		fps = 24
	}
	interval := time.Second / time.Duration(fps)
	defaultDelayCS := max(2, 100/fps)

	capOpts, grab := makeFrameGrabber(opts)
	grabCtx, grabCancel := newStopCancellableContext(ctx, stopCh)
	defer grabCancel()

	var frames []*image.Paletted
	var delays []int
	var outW, outH int
	var lastCaptureAt time.Time
	consecutiveErrs := 0

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	captureOne := func() error {
		now := time.Now()
		img, err := grab(grabCtx, capOpts)
		if err != nil {
			return err
		}
		if img == nil {
			return errors.New("empty frame captured")
		}
		maxW := 960
		switch opts.Quality {
		case QualityLow:
			maxW = 640
		case QualityHigh:
			maxW = 1280
		}
		if img.Bounds().Dx() > maxW {
			newH := max(1, (img.Bounds().Dy()*maxW)/img.Bounds().Dx())
			img = screencap.ResizeBilinear(img, maxW, newH)
		}
		if outW == 0 {
			outW, outH = img.Bounds().Dx(), img.Bounds().Dy()
		} else if img.Bounds().Dx() != outW || img.Bounds().Dy() != outH {
			img = screencap.ResizeBilinear(img, outW, outH)
		}
		if comp := r.getCompositor(); comp != nil {
			if overlaid := comp(img); overlaid != nil {
				img = overlaid
			}
		}
		pal := image.NewPaletted(image.Rect(0, 0, outW, outH), palette.Plan9)
		draw.FloydSteinberg.Draw(pal, pal.Bounds(), img, img.Bounds().Min)

		// Match previous frame delay to actual wall-clock delta so GIF playback stays 1:1.
		if !lastCaptureAt.IsZero() && len(delays) > 0 {
			dtCS := int(now.Sub(lastCaptureAt).Milliseconds() / 10)
			if dtCS < 2 {
				dtCS = 2
			}
			if dtCS > 50 {
				dtCS = 50
			}
			delays[len(delays)-1] = dtCS
		}
		lastCaptureAt = now

		frames = append(frames, pal)
		delays = append(delays, defaultDelayCS)

		r.mu.Lock()
		r.frameCount = len(frames)
		snap := r.snapshotLocked()
		r.mu.Unlock()
		r.emitState(snap)
		return nil
	}

	if err := captureOne(); err != nil && ctx.Err() == nil && !isStopped(stopCh) {
		return 0, 0, fmt.Errorf("failed to capture initial frame: %w", err)
	}

loop:
	for {
		select {
		case <-ctx.Done():
			return 0, 0, ctx.Err()
		case <-stopCh:
			break loop
		case <-ticker.C:
			r.mu.Lock()
			paused := r.state == StatePaused
			r.mu.Unlock()
			if paused {
				lastCaptureAt = time.Time{}
				continue
			}
			if err := captureOne(); err != nil {
				if isStopped(stopCh) {
					break loop
				}
				consecutiveErrs++
				if consecutiveErrs >= 5 && ctx.Err() == nil {
					return 0, 0, fmt.Errorf("screen capture interrupted: %w", err)
				}
			} else {
				consecutiveErrs = 0
			}
		}
	}

	r.mu.Lock()
	r.state = StateFinalizing
	snap := r.snapshotLocked()
	r.mu.Unlock()
	r.emitState(snap)

	if len(frames) == 0 {
		return 0, 0, errors.New("no frames captured")
	}
	f, err := os.Create(outPath)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()

	anim := &gif.GIF{
		Image: frames,
		Delay: delays,
	}
	if err := gif.EncodeAll(f, anim); err != nil {
		return 0, 0, err
	}
	return outW, outH, nil
}

// recordFFmpegPipe captures frames via screencap.Capture (or custom FrameSource), composites any
// active live annotations, and streams raw RGBA frames into ffmpeg stdin. This works reliably across
// Wayland (KDE/GNOME/wlroots), X11, Windows, and macOS, and supports pause/resume cleanly.
func (r *Recorder) recordFFmpegPipe(ctx context.Context, stopCh <-chan struct{}, opts RecordOptions, outPath string) (int, int, error) {
	ffmpegBin, ok := lookupBin("ffmpeg")
	if !ok {
		return 0, 0, errors.New("ffmpeg not found on PATH")
	}

	fps := opts.FPS
	if fps < 2 {
		fps = 2
	}
	if fps > 30 {
		fps = 30
	}
	interval := time.Second / time.Duration(fps)
	capOpts, grab := makeFrameGrabber(opts)
	grabCtx, grabCancel := newStopCancellableContext(ctx, stopCh)
	defer grabCancel()

	firstImg, err := grab(grabCtx, capOpts)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to capture initial frame: %w", err)
	}
	if firstImg == nil {
		return 0, 0, errors.New("empty initial frame captured")
	}

	maxW := 1920
	switch opts.Quality {
	case QualityLow:
		maxW = 1280
	case QualityHigh:
		maxW = 3840
	}
	outW, outH := firstImg.Bounds().Dx(), firstImg.Bounds().Dy()
	if outW > maxW {
		outH = max(2, (outH*maxW)/outW)
		outW = maxW
	}
	outW = clampEven(outW)
	outH = clampEven(outH)

	caps := probeFFmpegEncoders(ffmpegBin)
	args := buildFFmpegPipeArgs(opts, outW, outH, fps, caps, outPath)
	cmd := exec.CommandContext(ctx, ffmpegBin, args...)
	sysfallback.HideSubprocessWindow(cmd)
	stderrBuf := newTailBuffer(4096)
	cmd.Stderr = stderrBuf
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return 0, 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, 0, err
	}

	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	writeFrame := func(img *image.NRGBA) error {
		if img.Bounds().Dx() != outW || img.Bounds().Dy() != outH {
			img = screencap.ResizeBilinear(img, outW, outH)
		}
		if comp := r.getCompositor(); comp != nil {
			if overlaid := comp(img); overlaid != nil {
				img = overlaid
			}
		}
		_, wErr := stdin.Write(nrgbaBytes(img))
		if wErr != nil {
			return wErr
		}
		r.mu.Lock()
		r.frameCount++
		snap := r.snapshotLocked()
		r.mu.Unlock()
		r.emitState(snap)
		return nil
	}

	if err := writeFrame(firstImg); err != nil {
		_ = stdin.Close()
		<-waitCh
		return 0, 0, validateRecordedOutput(outPath, err, stderrBuf.LastSummary())
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	consecutiveErrs := 0

loop:
	for {
		select {
		case <-ctx.Done():
			_ = stdin.Close()
			_ = cmd.Process.Kill()
			<-waitCh
			return 0, 0, ctx.Err()
		case wErr := <-waitCh:
			_ = stdin.Close()
			return 0, 0, validateRecordedOutput(outPath, wErr, stderrBuf.LastSummary())
		case <-stopCh:
			break loop
		case <-ticker.C:
			r.mu.Lock()
			paused := r.state == StatePaused
			r.mu.Unlock()
			if paused {
				continue
			}
			img, gErr := grab(grabCtx, capOpts)
			if gErr != nil || img == nil {
				if isStopped(stopCh) {
					break loop
				}
				consecutiveErrs++
				if consecutiveErrs >= 5 && ctx.Err() == nil {
					_ = stdin.Close()
					<-waitCh
					if gErr == nil {
						gErr = errors.New("empty frame captured")
					}
					return 0, 0, fmt.Errorf("screen capture interrupted: %w", gErr)
				}
				continue
			}
			consecutiveErrs = 0
			if err := writeFrame(img); err != nil {
				break loop
			}
		}
	}

	r.mu.Lock()
	r.state = StateFinalizing
	snap := r.snapshotLocked()
	r.mu.Unlock()
	r.emitState(snap)

	// Closing stdin cleanly signals EOF to ffmpeg so it flushes and writes the MP4 moov atom on all OSes.
	_ = stdin.Close()
	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		waitErr = <-waitCh
	}

	if err := validateRecordedOutput(outPath, waitErr, stderrBuf.LastSummary()); err != nil {
		return 0, 0, err
	}
	return outW, outH, nil
}

func (r *Recorder) recordPortalPipeWire(ctx context.Context, stopCh <-chan struct{}, opts RecordOptions, outPath string) (int, int, error) {
	w, h, err := r.recordPortalPipeWireNative(ctx, stopCh, opts, outPath)
	if err == nil {
		return w, h, nil
	}
	// Never silently record when the user explicitly cancelled the system window/screen picker dialog.
	if errors.Is(err, ErrPortalCancelled) || ctx.Err() != nil {
		_ = os.Remove(outPath)
		return 0, 0, err
	}
	// If the user explicitly locked portal-pipewire, surface the exact diagnostic error.
	if strings.EqualFold(strings.TrimSpace(opts.BackendPreference), "portal-pipewire") {
		return 0, 0, err
	}
	// Fallback to frame-composited ffmpeg-pipe or built-in GIF on technical portal/PipeWire failure.
	if opts.Format == FormatGIF {
		r.mu.Lock()
		r.backend = "builtin-gif"
		r.canPause = true
		r.state = StateRecording
		r.startedAt = time.Now()
		snap := r.snapshotLocked()
		r.mu.Unlock()
		r.emitState(snap)
		return r.recordGIF(ctx, stopCh, opts, outPath)
	}
	if _, hasFFmpeg := lookupBin("ffmpeg"); hasFFmpeg {
		r.mu.Lock()
		r.backend = "ffmpeg-pipe"
		r.canPause = true
		r.state = StateRecording
		r.startedAt = time.Now()
		snap := r.snapshotLocked()
		r.mu.Unlock()
		r.emitState(snap)
		return r.recordFFmpegPipe(ctx, stopCh, opts, outPath)
	}
	return 0, 0, err
}

func (r *Recorder) recordExternalVideo(ctx context.Context, stopCh <-chan struct{}, opts RecordOptions, backend, outPath string) (int, int, error) {
	binPath, ok := lookupBin(backend)
	if !ok {
		return 0, 0, fmt.Errorf("video recorder binary not found: %s", backend)
	}

	effectiveOpts := opts
	if opts.Mode == screencap.ModeActiveWindow {
		if wr := resolveActiveWindowRect(opts.DisplayBounds, opts.ScaleFactor); !wr.Empty() {
			effectiveOpts.Mode = screencap.ModeRegion
			effectiveOpts.Region = wr
		}
	}

	var args []string
	var estW, estH int
	if effectiveOpts.Mode == screencap.ModeRegion && !effectiveOpts.Region.Empty() {
		reg := effectiveOpts.Region.Canon()
		estW, estH = reg.Dx(), reg.Dy()
	} else if !effectiveOpts.DisplayBounds.Empty() {
		estW, estH = effectiveOpts.DisplayBounds.Dx(), effectiveOpts.DisplayBounds.Dy()
	}

	switch backend {
	case "wl-screenrec":
		args = []string{"-f", outPath}
		if effectiveOpts.Mode == screencap.ModeRegion && !effectiveOpts.Region.Empty() {
			reg := effectiveOpts.Region.Canon()
			args = append(args, "-g", fmt.Sprintf("%d,%d %dx%d", reg.Min.X, reg.Min.Y, reg.Dx(), reg.Dy()))
		}
		if effectiveOpts.RecordAudio {
			args = append(args, "--audio")
		}
	case "wf-recorder":
		args = []string{"-f", outPath}
		if effectiveOpts.Mode == screencap.ModeRegion && !effectiveOpts.Region.Empty() {
			reg := effectiveOpts.Region.Canon()
			args = append(args, "-g", fmt.Sprintf("%d,%d %dx%d", reg.Min.X, reg.Min.Y, reg.Dx(), reg.Dy()))
		}
		if effectiveOpts.RecordAudio {
			args = append(args, "-a")
		}
	case "screencapture":
		args = []string{"-v"}
		if effectiveOpts.IncludeCursor {
			args = append(args, "-C")
		}
		if effectiveOpts.Mode == screencap.ModeRegion && !effectiveOpts.Region.Empty() {
			reg := effectiveOpts.Region.Canon()
			args = append(args, "-R", fmt.Sprintf("%d,%d,%d,%d", reg.Min.X, reg.Min.Y, reg.Dx(), reg.Dy()))
		}
		args = append(args, outPath)
	case "ffmpeg":
		args, estW, estH = buildFFmpegArgs(binPath, effectiveOpts, outPath)
	default:
		return 0, 0, fmt.Errorf("unsupported video backend: %s", backend)
	}

	cmd := exec.CommandContext(ctx, binPath, args...)
	sysfallback.HideSubprocessWindow(cmd)
	stderrBuf := newTailBuffer(4096)
	cmd.Stderr = stderrBuf
	stdin, _ := cmd.StdinPipe()
	startedAt := time.Now()
	if err := cmd.Start(); err != nil {
		return 0, 0, err
	}

	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case err := <-waitCh:
			if vErr := validateRecordedOutput(outPath, err, stderrBuf.LastSummary()); vErr != nil {
				// If a native backend fails immediately (e.g. compositor incompatibility, x11grab on Wayland,
				// or AVFoundation device failure), transparently fall back to frame-composited ffmpeg-pipe.
				if time.Since(startedAt) < 3*time.Second && ctx.Err() == nil {
					if _, hasFFmpeg := lookupBin("ffmpeg"); hasFFmpeg {
						r.mu.Lock()
						r.backend = "ffmpeg-pipe"
						r.canPause = true
						snap := r.snapshotLocked()
						r.mu.Unlock()
						r.emitState(snap)
						return r.recordFFmpegPipe(ctx, stopCh, opts, outPath)
					}
				}
				return 0, 0, vErr
			}
			return estW, estH, nil
		case <-ctx.Done():
			if stdin != nil {
				_ = stdin.Close()
			}
			_ = cmd.Process.Kill()
			<-waitCh
			return 0, 0, ctx.Err()
		case <-stopCh:
			r.mu.Lock()
			r.state = StateFinalizing
			snap := r.snapshotLocked()
			r.mu.Unlock()
			r.emitState(snap)
			if backend == "ffmpeg" && stdin != nil {
				_, _ = stdin.Write([]byte("q\n"))
				_ = stdin.Close()
			} else if runtime.GOOS != "windows" {
				_ = cmd.Process.Signal(os.Interrupt)
			}
			var waitErr error
			select {
			case waitErr = <-waitCh:
			case <-time.After(4 * time.Second):
				_ = cmd.Process.Kill()
				waitErr = <-waitCh
			}
			if vErr := validateRecordedOutput(outPath, waitErr, stderrBuf.LastSummary()); vErr != nil {
				return 0, 0, vErr
			}
			return estW, estH, nil
		case <-ticker.C:
			r.mu.Lock()
			r.frameCount += max(1, opts.FPS/2)
			snap := r.snapshotLocked()
			r.mu.Unlock()
			r.emitState(snap)
		}
	}
}

func buildFFmpegArgs(ffmpegBin string, opts RecordOptions, outPath string) ([]string, int, int) {
	fpsStr := fmt.Sprintf("%d", max(2, opts.FPS))
	args := []string{"-y", "-loglevel", "error", "-framerate", fpsStr}
	var estW, estH int
	audioAdded := false

	switch runtime.GOOS {
	case "windows":
		args = append(args, "-f", "gdigrab")
		if opts.IncludeCursor {
			args = append(args, "-draw_mouse", "1")
		} else {
			args = append(args, "-draw_mouse", "0")
		}
		if opts.Mode == screencap.ModeRegion && !opts.Region.Empty() {
			reg := opts.Region.Canon()
			estW, estH = reg.Dx(), reg.Dy()
			args = append(args,
				"-offset_x", fmt.Sprintf("%d", reg.Min.X),
				"-offset_y", fmt.Sprintf("%d", reg.Min.Y),
				"-video_size", fmt.Sprintf("%dx%d", reg.Dx(), reg.Dy()),
			)
		} else if !opts.DisplayBounds.Empty() {
			estW, estH = opts.DisplayBounds.Dx(), opts.DisplayBounds.Dy()
		}
		args = append(args, "-i", "desktop")
	case "darwin":
		vIdx, aIdx := probeDarwinAVFoundation(ffmpegBin)
		inSpec := vIdx + ":none"
		if opts.RecordAudio && aIdx != "none" {
			inSpec = vIdx + ":" + aIdx
			audioAdded = true
		}
		args = append(args, "-f", "avfoundation")
		if opts.IncludeCursor {
			args = append(args, "-capture_cursor", "1")
		} else {
			args = append(args, "-capture_cursor", "0")
		}
		args = append(args, "-i", inSpec)
		if !opts.DisplayBounds.Empty() {
			estW, estH = opts.DisplayBounds.Dx(), opts.DisplayBounds.Dy()
		}
	default: // linux x11grab
		disp := strings.TrimSpace(os.Getenv("DISPLAY"))
		if disp == "" {
			disp = ":0.0"
		}
		args = append(args, "-f", "x11grab")
		if opts.IncludeCursor {
			args = append(args, "-draw_mouse", "1")
		} else {
			args = append(args, "-draw_mouse", "0")
		}
		if opts.Mode == screencap.ModeRegion && !opts.Region.Empty() {
			reg := opts.Region.Canon()
			estW, estH = reg.Dx(), reg.Dy()
			args = append(args, "-video_size", fmt.Sprintf("%dx%d", reg.Dx(), reg.Dy()))
			args = append(args, "-i", fmt.Sprintf("%s+%d,%d", disp, reg.Min.X, reg.Min.Y))
		} else {
			sw, sh := detectX11ScreenSize()
			if sw > 0 && sh > 0 {
				estW, estH = sw, sh
				args = append(args, "-video_size", fmt.Sprintf("%dx%d", sw, sh))
			} else if !opts.DisplayBounds.Empty() {
				sf := opts.ScaleFactor
				if sf <= 0 {
					sf = 1.0
				}
				estW = int(float64(opts.DisplayBounds.Dx()) * sf)
				estH = int(float64(opts.DisplayBounds.Dy()) * sf)
				if estW > 0 && estH > 0 {
					args = append(args, "-video_size", fmt.Sprintf("%dx%d", estW, estH))
				}
			}
			args = append(args, "-i", disp)
		}
		if opts.RecordAudio && hasLinuxPulseAudio() {
			args = append(args, "-f", "pulse", "-i", "default")
			audioAdded = true
		}
	}

	caps := probeFFmpegEncoders(ffmpegBin)
	if hwArgs := ffmpegHWGlobalArgs(opts.Format, caps); len(hwArgs) > 0 {
		args = append(hwArgs, args...)
	}
	args = appendFFmpegCodecArgs(args, opts.Format, opts.Quality, caps)
	if audioAdded {
		if opts.Format == FormatWebM {
			args = append(args, "-c:a", "libopus", "-b:a", "128k")
		} else {
			args = append(args, "-c:a", "aac", "-b:a", "128k")
		}
	}
	args = append(args, outPath)
	return args, estW, estH
}

func buildOutputPath(dir, nameTemplate string, format OutputFormat) (string, error) {
	if strings.TrimSpace(dir) == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, "Videos", "myL4uncher")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if strings.TrimSpace(nameTemplate) == "" {
		nameTemplate = "Recording_{date}_{time}"
	}
	now := time.Now()
	name := strings.ReplaceAll(nameTemplate, "{date}", now.Format("20060102"))
	name = strings.ReplaceAll(name, "{time}", now.Format("150405"))
	ext := string(format)
	if ext == "" {
		ext = "gif"
	}
	out := filepath.Join(dir, name+"."+ext)
	for i := 1; i < 1000; i++ {
		if _, err := os.Stat(out); os.IsNotExist(err) {
			break
		}
		out = filepath.Join(dir, fmt.Sprintf("%s_%d.%s", name, i, ext))
	}
	return out, nil
}
