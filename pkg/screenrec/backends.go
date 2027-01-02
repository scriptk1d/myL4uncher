package screenrec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/myL4uncher/pkg/sysfallback"
)

// tailBuffer keeps the last maxBytes written to stderr so external encoder failures
// report actionable diagnostics without unbounded memory growth.
type tailBuffer struct {
	mu       sync.Mutex
	maxBytes int
	buf      []byte
}

func newTailBuffer(maxBytes int) *tailBuffer {
	if maxBytes <= 0 {
		maxBytes = 4096
	}
	return &tailBuffer{maxBytes: maxBytes}
}

func (tb *tailBuffer) Write(p []byte) (int, error) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.buf = append(tb.buf, p...)
	if len(tb.buf) > tb.maxBytes {
		tb.buf = append([]byte(nil), tb.buf[len(tb.buf)-tb.maxBytes:]...)
	}
	return len(p), nil
}

func (tb *tailBuffer) LastSummary() string {
	tb.mu.Lock()
	raw := strings.TrimSpace(string(tb.buf))
	tb.mu.Unlock()
	if raw == "" {
		return ""
	}
	lines := strings.Split(raw, "\n")
	var kept []string
	for i := len(lines) - 1; i >= 0 && len(kept) < 3; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		kept = append(kept, line)
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return strings.Join(kept, " | ")
}

func lookupBin(names ...string) (string, bool) {
	return sysfallback.LookupHostBinary(names...)
}

func isWaylandEnv() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	return strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != "" ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("XDG_SESSION_TYPE")), "wayland")
}

func isWlrootsWayland() bool {
	if !isWaylandEnv() {
		return false
	}
	if strings.TrimSpace(os.Getenv("HYPRLAND_INSTANCE_SIGNATURE")) != "" ||
		strings.TrimSpace(os.Getenv("SWAYSOCK")) != "" ||
		strings.TrimSpace(os.Getenv("RIVER_SOCKET")) != "" ||
		strings.TrimSpace(os.Getenv("NIRI_SOCKET")) != "" ||
		strings.TrimSpace(os.Getenv("WAYFIRE_CONFIG_FILE")) != "" {
		return true
	}
	desk := strings.ToLower(strings.TrimSpace(os.Getenv("XDG_CURRENT_DESKTOP")))
	if strings.Contains(desk, "kde") || strings.Contains(desk, "plasma") || strings.Contains(desk, "gnome") {
		return false
	}
	for _, k := range []string{"hyprland", "sway", "wlroots", "river", "niri", "wayfire", "labwc"} {
		if strings.Contains(desk, k) {
			return true
		}
	}
	return false
}

func isKDEWayland() bool {
	if !isWaylandEnv() {
		return false
	}
	desk := strings.ToLower(strings.TrimSpace(os.Getenv("XDG_CURRENT_DESKTOP")))
	return strings.Contains(desk, "kde") || strings.Contains(desk, "plasma") || strings.TrimSpace(os.Getenv("KDE_FULL_SESSION")) != ""
}

func isGNOMEWayland() bool {
	if !isWaylandEnv() {
		return false
	}
	desk := strings.ToLower(strings.TrimSpace(os.Getenv("XDG_CURRENT_DESKTOP")))
	return strings.Contains(desk, "gnome")
}

// hasFastNonInteractiveCapture reports whether screencap.Capture can grab frames continuously
// without triggering interactive OS permission prompts on each frame.
func hasFastNonInteractiveCapture() bool {
	if runtime.GOOS != "linux" || !isWaylandEnv() {
		return true
	}
	if _, ok := lookupBin("grim"); ok && isWlrootsWayland() {
		return true
	}
	if _, ok := lookupBin("spectacle"); ok && isKDEWayland() {
		return true
	}
	if isGNOMEWayland() {
		if _, ok := lookupBin("gdbus"); ok {
			return true
		}
		if _, ok := lookupBin("gnome-screenshot"); ok {
			return true
		}
	}
	return false
}

type ffmpegEncoderCaps struct {
	mp4Codec    string
	webmCodec   string
	vaapiDevice string
	mp4HWAccel  bool
	webmHWAccel bool
}

var (
	ffmpegCapsMu    sync.Mutex
	ffmpegCapsCache = map[string]ffmpegEncoderCaps{}
)

// ActiveEncoderInfo reports the verified MP4/WebM FFmpeg encoders and whether GPU hardware encoding is active.
func ActiveEncoderInfo(ffmpegBin string) (mp4Codec, webmCodec string, hwAccel bool) {
	caps := probeFFmpegEncoders(ffmpegBin)
	return caps.mp4Codec, caps.webmCodec, caps.mp4HWAccel || caps.webmHWAccel
}

func detectVAAPIDevice() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	for _, dev := range []string{"/dev/dri/renderD128", "/dev/dri/renderD129"} {
		if fi, err := os.Stat(dev); err == nil && !fi.IsDir() {
			return dev
		}
	}
	return ""
}

func isGPUVideoDisabled() bool {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("MYL4UNCHER_GPU")))
	return env == "0" || env == "off" || env == "false" || env == "cpu"
}

func probeFFmpegEncoderWorks(ffmpegBin string, format OutputFormat, caps ffmpegEncoderCaps) bool {
	args := []string{"-hide_banner", "-loglevel", "error"}
	args = append(args, ffmpegHWGlobalArgs(format, caps)...)
	args = append(args, "-f", "lavfi", "-i", "color=c=black:s=64x64:d=0.04", "-frames:v", "1")
	args = appendFFmpegCodecArgs(args, format, QualityMedium, caps)
	args = append(args, "-f", "null", "-")

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpegBin, args...)
	sysfallback.HideSubprocessWindow(cmd)
	return cmd.Run() == nil
}

func hwMP4CandidatesForOS() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"h264_videotoolbox"}
	case "windows":
		return []string{"h264_nvenc", "h264_amf", "h264_qsv", "h264_mf"}
	case "linux":
		return []string{"h264_nvenc", "h264_vaapi", "h264_qsv"}
	default:
		return nil
	}
}

func hwWebMCandidatesForOS() []string {
	switch runtime.GOOS {
	case "linux":
		return []string{"vp9_vaapi", "vp9_qsv"}
	case "windows":
		return []string{"vp9_qsv"}
	default:
		return nil
	}
}

func probeFFmpegEncoders(ffmpegBin string) ffmpegEncoderCaps {
	ffmpegCapsMu.Lock()
	if c, ok := ffmpegCapsCache[ffmpegBin]; ok {
		ffmpegCapsMu.Unlock()
		return c
	}
	ffmpegCapsMu.Unlock()

	caps := ffmpegEncoderCaps{
		mp4Codec:  "libx264",
		webmCodec: "libvpx-vp9",
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpegBin, "-hide_banner", "-encoders")
	sysfallback.HideSubprocessWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err == nil && len(out) > 0 {
		txt := string(out)
		vaapiDev := detectVAAPIDevice()
		gpuEnabled := !isGPUVideoDisabled()

		// 1. Prefer verified hardware GPU H.264 encoders (1-frame smoke probe prevents driver mismatch crashes).
		if gpuEnabled {
			for _, cand := range hwMP4CandidatesForOS() {
				if !strings.Contains(txt, " "+cand+" ") {
					continue
				}
				if cand == "h264_vaapi" && vaapiDev == "" {
					continue
				}
				testCaps := ffmpegEncoderCaps{mp4Codec: cand, vaapiDevice: vaapiDev}
				if probeFFmpegEncoderWorks(ffmpegBin, FormatMP4, testCaps) {
					caps.mp4Codec = cand
					caps.mp4HWAccel = true
					if cand == "h264_vaapi" {
						caps.vaapiDevice = vaapiDev
					}
					break
				}
			}
		}

		// 2. Fallback to software H.264 encoders when no hardware GPU encoder passes verification.
		if !caps.mp4HWAccel {
			switch {
			case strings.Contains(txt, " libx264 "):
				caps.mp4Codec = "libx264"
			case strings.Contains(txt, " libopenh264 "):
				caps.mp4Codec = "libopenh264"
			case strings.Contains(txt, " h264_mf "):
				caps.mp4Codec = "h264_mf"
			case strings.Contains(txt, " h264_videotoolbox "):
				caps.mp4Codec = "h264_videotoolbox"
			case strings.Contains(txt, " mpeg4 "):
				caps.mp4Codec = "mpeg4"
			}
		}

		// 3. Prefer verified hardware GPU VP9 encoders for WebM, else software VP9/VP8/AV1.
		if gpuEnabled {
			for _, cand := range hwWebMCandidatesForOS() {
				if !strings.Contains(txt, " "+cand+" ") {
					continue
				}
				if cand == "vp9_vaapi" && vaapiDev == "" {
					continue
				}
				testCaps := ffmpegEncoderCaps{webmCodec: cand, vaapiDevice: vaapiDev}
				if probeFFmpegEncoderWorks(ffmpegBin, FormatWebM, testCaps) {
					caps.webmCodec = cand
					caps.webmHWAccel = true
					if cand == "vp9_vaapi" {
						caps.vaapiDevice = vaapiDev
					}
					break
				}
			}
		}
		if !caps.webmHWAccel {
			switch {
			case strings.Contains(txt, " libvpx-vp9 "):
				caps.webmCodec = "libvpx-vp9"
			case strings.Contains(txt, " libvpx "):
				caps.webmCodec = "libvpx"
			case strings.Contains(txt, " libaom-av1 "):
				caps.webmCodec = "libaom-av1"
			}
		}
	}

	ffmpegCapsMu.Lock()
	ffmpegCapsCache[ffmpegBin] = caps
	ffmpegCapsMu.Unlock()
	return caps
}

func ffmpegHWGlobalArgs(format OutputFormat, caps ffmpegEncoderCaps) []string {
	if caps.vaapiDevice == "" {
		return nil
	}
	if (format == FormatWebM && caps.webmCodec == "vp9_vaapi") ||
		(format != FormatWebM && caps.mp4Codec == "h264_vaapi") {
		return []string{"-vaapi_device", caps.vaapiDevice}
	}
	return nil
}

func appendFFmpegCodecArgs(args []string, format OutputFormat, quality QualityPreset, caps ffmpegEncoderCaps) []string {
	crf := "23"
	bitrate := "4000k"
	switch quality {
	case QualityLow:
		crf = "30"
		bitrate = "1800k"
	case QualityHigh:
		crf = "18"
		bitrate = "8000k"
	}

	// Pad odd widths/heights to even dimensions so yuv420p/nv12 encoders never abort.
	padFilter := "pad=ceil(iw/2)*2:ceil(ih/2)*2"

	if format == FormatWebM {
		switch caps.webmCodec {
		case "vp9_vaapi":
			args = append(args, "-vf", padFilter+",format=nv12,hwupload", "-c:v", "vp9_vaapi", "-b:v", bitrate)
		case "vp9_qsv":
			args = append(args, "-vf", padFilter, "-c:v", "vp9_qsv", "-global_quality", crf, "-pix_fmt", "nv12")
		case "libvpx":
			args = append(args, "-vf", padFilter, "-c:v", "libvpx", "-crf", crf, "-b:v", bitrate, "-deadline", "realtime", "-cpu-used", "5")
		case "libaom-av1":
			args = append(args, "-vf", padFilter, "-c:v", "libaom-av1", "-crf", crf, "-b:v", "0", "-cpu-used", "8")
		default:
			args = append(args, "-vf", padFilter, "-c:v", "libvpx-vp9", "-crf", crf, "-b:v", "0", "-deadline", "realtime", "-cpu-used", "6")
		}
		return args
	}

	switch caps.mp4Codec {
	case "h264_nvenc":
		args = append(args, "-vf", padFilter, "-c:v", "h264_nvenc", "-preset", "p1", "-tune", "ll", "-rc", "vbr", "-cq", crf, "-b:v", bitrate, "-pix_fmt", "yuv420p", "-movflags", "+faststart")
	case "h264_vaapi":
		args = append(args, "-vf", padFilter+",format=nv12,hwupload", "-c:v", "h264_vaapi", "-qp", crf, "-movflags", "+faststart")
	case "h264_amf":
		args = append(args, "-vf", padFilter, "-c:v", "h264_amf", "-usage", "ultralowlatency", "-quality", "speed", "-b:v", bitrate, "-pix_fmt", "yuv420p", "-movflags", "+faststart")
	case "h264_qsv":
		args = append(args, "-vf", padFilter, "-c:v", "h264_qsv", "-preset", "veryfast", "-global_quality", crf, "-pix_fmt", "nv12", "-movflags", "+faststart")
	case "h264_videotoolbox":
		args = append(args, "-vf", padFilter, "-c:v", "h264_videotoolbox", "-realtime", "true", "-b:v", bitrate, "-pix_fmt", "yuv420p", "-movflags", "+faststart")
	case "h264_mf":
		args = append(args, "-vf", padFilter, "-c:v", "h264_mf", "-rate_control", "u_vbr", "-b:v", bitrate, "-pix_fmt", "yuv420p", "-movflags", "+faststart")
	case "libx264":
		args = append(args, "-vf", padFilter, "-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-crf", crf, "-pix_fmt", "yuv420p", "-movflags", "+faststart")
	case "libopenh264":
		args = append(args, "-vf", padFilter, "-c:v", "libopenh264", "-b:v", bitrate, "-pix_fmt", "yuv420p", "-movflags", "+faststart")
	default:
		args = append(args, "-vf", padFilter, "-c:v", "mpeg4", "-q:v", "5", "-pix_fmt", "yuv420p", "-movflags", "+faststart")
	}
	return args
}

var avfDeviceLineRe = regexp.MustCompile(`\[(\d+)\]\s+(.+)$`)

// parseAVFoundationDevices extracts the first screen capture device index and audio device index
// from `ffmpeg -f avfoundation -list_devices true -i ""` output.
func parseAVFoundationDevices(output string) (videoIdx string, audioIdx string) {
	videoIdx = "1"
	audioIdx = "none"
	section := ""
	firstAudio := ""
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		lower := strings.ToLower(line)
		if strings.Contains(lower, "avfoundation video devices") {
			section = "video"
			continue
		}
		if strings.Contains(lower, "avfoundation audio devices") {
			section = "audio"
			continue
		}
		m := avfDeviceLineRe.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		idx := strings.TrimSpace(m[1])
		name := strings.ToLower(strings.TrimSpace(m[2]))
		if section == "video" && strings.Contains(name, "capture screen") {
			videoIdx = idx
			section = "video_found"
		} else if section == "audio" && firstAudio == "" {
			firstAudio = idx
		}
	}
	if firstAudio != "" {
		audioIdx = firstAudio
	}
	return videoIdx, audioIdx
}

func probeDarwinAVFoundation(ffmpegBin string) (string, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpegBin, "-hide_banner", "-f", "avfoundation", "-list_devices", "true", "-i", "")
	out, _ := cmd.CombinedOutput()
	return parseAVFoundationDevices(string(out))
}

var xrandrCurrentRe = regexp.MustCompile(`current\s+(\d+)\s*x\s*(\d+)`)
var xdpyDimRe = regexp.MustCompile(`dimensions:\s+(\d+)x(\d+)\s+pixels`)

func detectX11ScreenSize() (int, int) {
	if bin, ok := lookupBin("xrandr"); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := exec.CommandContext(ctx, bin, "--current").Output()
		cancel()
		if err == nil {
			if m := xrandrCurrentRe.FindSubmatch(out); len(m) == 3 {
				w, _ := strconv.Atoi(string(m[1]))
				h, _ := strconv.Atoi(string(m[2]))
				if w > 0 && h > 0 {
					return w, h
				}
			}
		}
	}
	if bin, ok := lookupBin("xdpyinfo"); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := exec.CommandContext(ctx, bin).Output()
		cancel()
		if err == nil {
			if m := xdpyDimRe.FindSubmatch(out); len(m) == 3 {
				w, _ := strconv.Atoi(string(m[1]))
				h, _ := strconv.Atoi(string(m[2]))
				if w > 0 && h > 0 {
					return w, h
				}
			}
		}
	}
	return 0, 0
}

// resolveActiveWindowRect resolves a best-effort bounding rectangle for ModeActiveWindow.
func resolveActiveWindowRect(displayBounds image.Rectangle, scaleFactor float64) image.Rectangle {
	if runtime.GOOS == "linux" {
		if xdo, ok := lookupBin("xdotool"); ok {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			out, err := exec.CommandContext(ctx, xdo, "getactivewindow", "getwindowgeometry", "--shell").Output()
			cancel()
			if err == nil {
				var x, y, w, h int
				for _, line := range strings.Split(string(out), "\n") {
					kv := strings.SplitN(strings.TrimSpace(line), "=", 2)
					if len(kv) != 2 {
						continue
					}
					v, _ := strconv.Atoi(kv[1])
					switch kv[0] {
					case "X":
						x = v
					case "Y":
						y = v
					case "WIDTH":
						w = v
					case "HEIGHT":
						h = v
					}
				}
				if w >= 16 && h >= 16 {
					return image.Rect(max(0, x), max(0, y), max(0, x)+w, max(0, y)+h)
				}
			}
		}
	}
	if scaleFactor <= 0 {
		scaleFactor = 1.0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	wins := screencap.DetectVisibleWindows(ctx, displayBounds, scaleFactor, os.Getpid())
	for _, w := range wins {
		r := w.Bounds.Canon()
		if r.Dx() >= 32 && r.Dy() >= 32 {
			minX := int(float64(displayBounds.Min.X+r.Min.X) * scaleFactor)
			minY := int(float64(displayBounds.Min.Y+r.Min.Y) * scaleFactor)
			maxX := int(float64(displayBounds.Min.X+r.Max.X) * scaleFactor)
			maxY := int(float64(displayBounds.Min.Y+r.Max.Y) * scaleFactor)
			return image.Rect(max(0, minX), max(0, minY), max(0, maxX), max(0, maxY))
		}
	}
	return image.Rectangle{}
}

func hasLinuxPulseAudio() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	if pactl, ok := lookupBin("pactl"); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		err := exec.CommandContext(ctx, pactl, "info").Run()
		cancel()
		return err == nil
	}
	return false
}

func hasGStreamerPipeWire() bool {
	return hasNativePortalPipeWire()
}

// IsWaylandPortalAvailable reports whether native Wayland XDG Portal ScreenCast + PipeWire recording is ready.
func IsWaylandPortalAvailable() bool {
	return hasNativePortalPipeWire()
}

// validateRecordedOutput verifies the finalized file exists and is non-empty.
func validateRecordedOutput(outPath string, fallbackErr error, stderrSummary string) error {
	st, err := os.Stat(outPath)
	if err != nil || st.Size() == 0 {
		_ = os.Remove(outPath)
		if stderrSummary != "" {
			return fmt.Errorf("recording failed: %s", stderrSummary)
		}
		if fallbackErr != nil {
			return fmt.Errorf("recording failed: %w", fallbackErr)
		}
		return errors.New("recording produced an empty output file")
	}
	return nil
}

// clampEven reduces odd dimensions by 1 (minimum 2) for video codecs requiring even frames.
func clampEven(v int) int {
	if v < 2 {
		return 2
	}
	return v &^ 1
}

// buildFFmpegPipeArgs builds arguments for streaming raw RGBA frames into ffmpeg stdin.
func buildFFmpegPipeArgs(opts RecordOptions, w, h, fps int, caps ffmpegEncoderCaps, outPath string) []string {
	args := []string{
		"-y",
		"-loglevel", "error",
	}
	args = append(args, ffmpegHWGlobalArgs(opts.Format, caps)...)
	args = append(args,
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", w, h),
		"-r", fmt.Sprintf("%d", max(2, fps)),
		"-i", "pipe:0",
	)
	args = appendFFmpegCodecArgs(args, opts.Format, opts.Quality, caps)
	args = append(args, outPath)
	return args
}

// nrgbaBytes returns a tight W*H*4 RGBA buffer matching img's bounds.
func nrgbaBytes(img *image.NRGBA) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	rowBytes := w * 4
	if img.Stride == rowBytes && b.Min.X == 0 && b.Min.Y == 0 {
		return img.Pix[:h*rowBytes]
	}
	var out bytes.Buffer
	out.Grow(w * h * 4)
	for y := 0; y < h; y++ {
		off := img.PixOffset(b.Min.X, b.Min.Y+y)
		out.Write(img.Pix[off : off+rowBytes])
	}
	return out.Bytes()
}
