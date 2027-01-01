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
	StateRecording  RecordState = "recording"
	StatePaused     RecordState = "paused"
	StateFinalizing RecordState = "finalizing"
)

// RecordOptions configures one recording session.
type RecordOptions struct {
	Mode          screencap.CaptureMode
	Region        image.Rectangle
	AspectRatio   screencap.AspectRatio
	Format        OutputFormat
	FPS           int
	Quality       QualityPreset
	DelaySec      int
	IncludeCursor bool
	RecordAudio   bool
	OutputDir     string
	NameTemplate  string
	// FrameSource overrides frame acquisition for built-in GIF recording (defaults to screencap.Capture).
	FrameSource func(ctx context.Context, opts screencap.CaptureOptions) (*image.NRGBA, error)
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
		isWayland := strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != "" ||
			strings.EqualFold(strings.TrimSpace(os.Getenv("XDG_SESSION_TYPE")), "wayland")
		if isWayland {
			if _, err := exec.LookPath("wl-screenrec"); err == nil {
				return "wl-screenrec", "Wayland hardware-accelerated recorder"
			}
			if _, err := exec.LookPath("wf-recorder"); err == nil {
				return "wf-recorder", "Wayland wlroots screen recorder"
			}
		}
		if _, err := exec.LookPath("ffmpeg"); err == nil {
			return "ffmpeg", "Cross-platform video encoder"
		}
		if isWayland {
			return "", "Install wf-recorder, wl-screenrec, or ffmpeg for video recording"
		}
		return "", "Install ffmpeg for MP4/WebM recording (built-in GIF works immediately)"
	case "darwin":
		if format == FormatMP4 {
			if _, err := exec.LookPath("screencapture"); err == nil {
				return "screencapture", "Native macOS video capture"
			}
		}
		if _, err := exec.LookPath("ffmpeg"); err == nil {
			return "ffmpeg", "Cross-platform video encoder"
		}
		return "", "Install ffmpeg for WebM recording"
	case "windows":
		if _, err := exec.LookPath("ffmpeg"); err == nil {
			return "ffmpeg", "Windows GDI screen video encoder"
		}
		return "", "Install ffmpeg for MP4/WebM recording (built-in GIF works immediately)"
	default:
		if _, err := exec.LookPath("ffmpeg"); err == nil {
			return "ffmpeg", "Cross-platform video encoder"
		}
		return "", "No external video encoder found"
	}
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

	var backend string
	if opts.Format == FormatGIF {
		backend = "builtin-gif"
	} else {
		var detail string
		backend, detail = detectVideoBackend(opts.Format)
		if backend == "" {
			r.lastErr = detail
			r.mu.Unlock()
			return errors.New(detail)
		}
	}

	outPath, err := buildOutputPath(opts.OutputDir, opts.NameTemplate, opts.Format)
	if err != nil {
		r.lastErr = err.Error()
		r.mu.Unlock()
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
	r.canPause = (opts.Format == FormatGIF)
	r.cancelFn = cancel
	r.stopCh = make(chan struct{})
	r.doneCh = make(chan struct{})
	if opts.DelaySec > 0 {
		r.state = StateCountdown
	} else {
		r.state = StateRecording
		r.startedAt = time.Now()
	}
	snap := r.snapshotLocked()
	r.mu.Unlock()

	r.emitState(snap)
	go r.runSession(ctx, opts, backend, outPath)
	return nil
}

// Pause suspends frame capture on pause-capable sessions (built-in GIF).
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
	stopCh := r.stopCh
	done := r.doneCh
	r.mu.Unlock()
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
		r.mu.Lock()
		done := r.doneCh
		r.state = StateIdle
		r.countdown = 0
		r.cancelFn = nil
		r.stopCh = nil
		r.doneCh = nil
		snap := r.snapshotLocked()
		r.mu.Unlock()
		if done != nil {
			close(done)
		}
		r.emitState(snap)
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
	if opts.Format == FormatGIF {
		w, h, err = r.recordGIF(ctx, stopCh, opts, outPath)
	} else {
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
		Backend:    backend,
		CreatedAt:  time.Now(),
	}
	if r.history != nil {
		r.history.Add(entry)
	}
	if onFin != nil {
		onFin(entry, nil)
	}
}

func (r *Recorder) recordGIF(ctx context.Context, stopCh <-chan struct{}, opts RecordOptions, outPath string) (int, int, error) {
	fps := opts.FPS
	if fps < 2 {
		fps = 2
	}
	if fps > 24 {
		fps = 24 // Practical GIF ceiling for smooth CPU usage
	}
	interval := time.Second / time.Duration(fps)
	delayCS := max(2, 100/fps) // GIF delay is in 1/100th second units

	capOpts := screencap.CaptureOptions{
		Mode:          opts.Mode,
		Region:        opts.Region,
		AspectRatio:   opts.AspectRatio,
		IncludeCursor: opts.IncludeCursor,
	}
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

	var frames []*image.Paletted
	var delays []int
	var outW, outH int

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	captureOne := func() error {
		img, err := grab(ctx, capOpts)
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
		frames = append(frames, pal)
		delays = append(delays, delayCS)

		r.mu.Lock()
		r.frameCount = len(frames)
		snap := r.snapshotLocked()
		r.mu.Unlock()
		r.emitState(snap)
		return nil
	}

	// Capture an immediate first frame so short recordings always have content.
	if err := captureOne(); err != nil && ctx.Err() == nil {
		return 0, 0, err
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
				continue
			}
			_ = captureOne()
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

func (r *Recorder) recordExternalVideo(ctx context.Context, stopCh <-chan struct{}, opts RecordOptions, backend, outPath string) (int, int, error) {
	var args []string
	switch backend {
	case "wl-screenrec":
		args = []string{"-f", outPath}
		if opts.Mode == screencap.ModeRegion && !opts.Region.Empty() {
			reg := opts.Region.Canon()
			args = append(args, "-g", fmt.Sprintf("%d,%d %dx%d", reg.Min.X, reg.Min.Y, reg.Dx(), reg.Dy()))
		}
		if opts.RecordAudio {
			args = append(args, "--audio")
		}
	case "wf-recorder":
		args = []string{"-f", outPath}
		if opts.Mode == screencap.ModeRegion && !opts.Region.Empty() {
			reg := opts.Region.Canon()
			args = append(args, "-g", fmt.Sprintf("%d,%d %dx%d", reg.Min.X, reg.Min.Y, reg.Dx(), reg.Dy()))
		}
		if opts.RecordAudio {
			args = append(args, "-a")
		}
	case "screencapture":
		args = []string{"-v"}
		if opts.IncludeCursor {
			args = append(args, "-C")
		}
		if opts.Mode == screencap.ModeRegion && !opts.Region.Empty() {
			reg := opts.Region.Canon()
			args = append(args, "-R", fmt.Sprintf("%d,%d,%d,%d", reg.Min.X, reg.Min.Y, reg.Dx(), reg.Dy()))
		}
		args = append(args, outPath)
	case "ffmpeg":
		args = buildFFmpegArgs(opts, outPath)
	default:
		return 0, 0, fmt.Errorf("unsupported video backend: %s", backend)
	}

	cmd := exec.CommandContext(ctx, backend, args...)
	stdin, _ := cmd.StdinPipe()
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
			if err != nil && ctx.Err() == nil {
				return 0, 0, err
			}
			return opts.Region.Dx(), opts.Region.Dy(), nil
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
			if backend == "ffmpeg" && stdin != nil {
				_, _ = stdin.Write([]byte("q\n"))
				_ = stdin.Close()
			} else {
				_ = cmd.Process.Signal(os.Interrupt)
			}
			select {
			case <-waitCh:
			case <-time.After(6 * time.Second):
				_ = cmd.Process.Kill()
				<-waitCh
			}
			return opts.Region.Dx(), opts.Region.Dy(), nil
		case <-ticker.C:
			r.mu.Lock()
			r.frameCount += opts.FPS / 2
			snap := r.snapshotLocked()
			r.mu.Unlock()
			r.emitState(snap)
		}
	}
}

func buildFFmpegArgs(opts RecordOptions, outPath string) []string {
	fpsStr := fmt.Sprintf("%d", opts.FPS)
	args := []string{"-y", "-framerate", fpsStr}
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
			args = append(args,
				"-offset_x", fmt.Sprintf("%d", reg.Min.X),
				"-offset_y", fmt.Sprintf("%d", reg.Min.Y),
				"-video_size", fmt.Sprintf("%dx%d", reg.Dx(), reg.Dy()),
			)
		}
		args = append(args, "-i", "desktop")
	case "darwin":
		args = append(args, "-f", "avfoundation", "-i", "1:none")
	default: // linux x11grab
		disp := os.Getenv("DISPLAY")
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
			args = append(args, "-video_size", fmt.Sprintf("%dx%d", reg.Dx(), reg.Dy()))
			args = append(args, "-i", fmt.Sprintf("%s+%d,%d", disp, reg.Min.X, reg.Min.Y))
		} else {
			args = append(args, "-i", disp)
		}
	}

	crf := "23"
	switch opts.Quality {
	case QualityLow:
		crf = "30"
	case QualityHigh:
		crf = "18"
	}
	if opts.Format == FormatWebM {
		args = append(args, "-c:v", "libvpx-vp9", "-crf", crf, "-b:v", "0")
	} else {
		args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-crf", crf, "-pix_fmt", "yuv420p")
	}
	args = append(args, outPath)
	return args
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
