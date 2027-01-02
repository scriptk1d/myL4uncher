package screenrec

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/sysfallback"
)

// AudioDevice describes a discoverable system desktop audio monitor or microphone input device.
type AudioDevice struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IsMonitor bool   `json:"is_monitor"`
	IsDefault bool   `json:"is_default"`
	Backend   string `json:"backend"` // "pulse", "dshow", "avfoundation"
}

// ResolvedAudioTrack holds one verified FFmpeg audio input stream and its DSP filter settings.
type ResolvedAudioTrack struct {
	Role          string // "system" or "mic"
	InputFormat   string // "pulse", "dshow", "avfoundation"
	Device        string
	GainDB        float64
	NoiseSuppress bool
}

// ListAudioDevices discovers available desktop loopback (system audio) and microphone devices.
func ListAudioDevices() (systemOutputs []AudioDevice, micInputs []AudioDevice) {
	switch runtime.GOOS {
	case "linux":
		return listLinuxPulseAudioDevices()
	case "windows":
		return listWindowsDShowAudioDevices()
	case "darwin":
		return listDarwinAVFAudioDevices()
	default:
		return nil, nil
	}
}

func listLinuxPulseAudioDevices() (systemOutputs []AudioDevice, micInputs []AudioDevice) {
	pactl, ok := lookupBin("pactl")
	if !ok {
		return []AudioDevice{{ID: "default", Name: "Default Desktop Audio", IsMonitor: true, IsDefault: true, Backend: "pulse"}},
			[]AudioDevice{{ID: "default", Name: "Default Microphone", IsMonitor: false, IsDefault: true, Backend: "pulse"}}
	}

	var defaultSink, defaultSource string
	{
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := exec.CommandContext(ctx, pactl, "info").Output()
		cancel()
		if err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				t := strings.TrimSpace(line)
				if v, ok := strings.CutPrefix(t, "Default Sink:"); ok {
					defaultSink = strings.TrimSpace(v)
				} else if v, ok := strings.CutPrefix(t, "Default Source:"); ok {
					defaultSource = strings.TrimSpace(v)
				}
			}
		}
	}

	defaultMonitor := ""
	if defaultSink != "" {
		defaultMonitor = defaultSink + ".monitor"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	out, err := exec.CommandContext(ctx, pactl, "list", "sources").Output()
	cancel()
	if err == nil && len(out) > 0 {
		systemOutputs, micInputs = parsePactlSourcesOutput(string(out), defaultMonitor, defaultSource)
	}

	if len(systemOutputs) == 0 {
		id := "@DEFAULT_MONITOR@"
		if defaultMonitor != "" {
			id = defaultMonitor
		}
		systemOutputs = append(systemOutputs, AudioDevice{
			ID:        id,
			Name:      "Default Desktop Audio",
			IsMonitor: true,
			IsDefault: true,
			Backend:   "pulse",
		})
	}
	if len(micInputs) == 0 {
		id := "default"
		if defaultSource != "" && !strings.HasSuffix(defaultSource, ".monitor") {
			id = defaultSource
		}
		micInputs = append(micInputs, AudioDevice{
			ID:        id,
			Name:      "Default Microphone",
			IsMonitor: false,
			IsDefault: true,
			Backend:   "pulse",
		})
	}
	return systemOutputs, micInputs
}

func parsePactlSourcesOutput(raw, defaultMonitor, defaultSource string) (systemOutputs []AudioDevice, micInputs []AudioDevice) {
	var curName, curDesc, curMonitorOf string
	flush := func() {
		if curName == "" {
			return
		}
		label := curDesc
		if label == "" {
			label = curName
		}
		isMon := strings.HasSuffix(curName, ".monitor") || (curMonitorOf != "" && curMonitorOf != "n/a")
		dev := AudioDevice{
			ID:        curName,
			Name:      label,
			IsMonitor: isMon,
			Backend:   "pulse",
		}
		if isMon {
			dev.IsDefault = (defaultMonitor != "" && curName == defaultMonitor)
			systemOutputs = append(systemOutputs, dev)
		} else {
			dev.IsDefault = (defaultSource != "" && curName == defaultSource)
			micInputs = append(micInputs, dev)
		}
		curName, curDesc, curMonitorOf = "", "", ""
	}
	for _, line := range strings.Split(raw, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "Source #") {
			flush()
			continue
		}
		if v, ok := strings.CutPrefix(t, "Name:"); ok {
			curName = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(t, "Description:"); ok {
			curDesc = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(t, "Monitor of Sink:"); ok {
			curMonitorOf = strings.TrimSpace(v)
		}
	}
	flush()
	// Put default device first in each list for convenient selection.
	moveDefaultFirst := func(list []AudioDevice) {
		for i := range list {
			if list[i].IsDefault && i > 0 {
				d := list[i]
				copy(list[1:i+1], list[0:i])
				list[0] = d
				break
			}
		}
		if len(list) > 0 && !list[0].IsDefault {
			list[0].IsDefault = true
		}
	}
	moveDefaultFirst(systemOutputs)
	moveDefaultFirst(micInputs)
	return systemOutputs, micInputs
}

var dshowAudioRe = regexp.MustCompile(`"([^"]+)"\s+\(audio\)`)

func parseWindowsDShowAudioOutput(raw string) (systemOutputs []AudioDevice, micInputs []AudioDevice) {
	inAudio := false
	for _, line := range strings.Split(raw, "\n") {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "directshow audio devices") {
			inAudio = true
			continue
		}
		if strings.Contains(lower, "directshow video devices") {
			inAudio = false
			continue
		}
		if strings.Contains(lower, "alternative name") {
			continue
		}
		m := dshowAudioRe.FindStringSubmatch(line)
		var name string
		if len(m) == 2 {
			name = strings.TrimSpace(m[1])
		} else if inAudio {
			q0 := strings.IndexByte(line, '"')
			q1 := strings.LastIndexByte(line, '"')
			if q0 >= 0 && q1 > q0 {
				name = strings.TrimSpace(line[q0+1 : q1])
			}
		}
		if name == "" {
			continue
		}
		lName := strings.ToLower(name)
		isLoopback := strings.Contains(lName, "stereo mix") ||
			strings.Contains(lName, "立体声混音") ||
			strings.Contains(lName, "loopback") ||
			strings.Contains(lName, "virtual-audio-capturer") ||
			strings.Contains(lName, "cable output") ||
			strings.Contains(lName, "voicemeeter") ||
			strings.Contains(lName, "what u hear")
		dev := AudioDevice{
			ID:        "audio=" + name,
			Name:      name,
			IsMonitor: isLoopback,
			Backend:   "dshow",
		}
		if isLoopback {
			if len(systemOutputs) == 0 {
				dev.IsDefault = true
			}
			systemOutputs = append(systemOutputs, dev)
		} else {
			if len(micInputs) == 0 {
				dev.IsDefault = true
			}
			micInputs = append(micInputs, dev)
		}
	}
	return systemOutputs, micInputs
}

func listWindowsDShowAudioDevices() (systemOutputs []AudioDevice, micInputs []AudioDevice) {
	ffmpegBin, ok := lookupBin("ffmpeg")
	if !ok {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpegBin, "-hide_banner", "-list_devices", "true", "-f", "dshow", "-i", "dummy")
	sysfallback.HideSubprocessWindow(cmd)
	out, _ := cmd.CombinedOutput()
	return parseWindowsDShowAudioOutput(string(out))
}

func listDarwinAVFAudioDevices() (systemOutputs []AudioDevice, micInputs []AudioDevice) {
	ffmpegBin, ok := lookupBin("ffmpeg")
	if !ok {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpegBin, "-hide_banner", "-f", "avfoundation", "-list_devices", "true", "-i", "")
	out, _ := cmd.CombinedOutput()
	section := ""
	for _, rawLine := range strings.Split(string(out), "\n") {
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
		if section != "audio" {
			continue
		}
		m := avfDeviceLineRe.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		idx := strings.TrimSpace(m[1])
		name := strings.TrimSpace(m[2])
		lName := strings.ToLower(name)
		isLoop := strings.Contains(lName, "blackhole") || strings.Contains(lName, "soundflower") || strings.Contains(lName, "loopback")
		dev := AudioDevice{
			ID:        ":" + idx,
			Name:      name,
			IsMonitor: isLoop,
			Backend:   "avfoundation",
		}
		if isLoop {
			if len(systemOutputs) == 0 {
				dev.IsDefault = true
			}
			systemOutputs = append(systemOutputs, dev)
		} else {
			if len(micInputs) == 0 {
				dev.IsDefault = true
			}
			micInputs = append(micInputs, dev)
		}
	}
	return systemOutputs, micInputs
}

func probeFFmpegAudioInput(ffmpegBin, inputFmt, device string) bool {
	if ffmpegBin == "" || inputFmt == "" || device == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1800*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpegBin,
		"-hide_banner", "-loglevel", "error",
		"-f", inputFmt, "-i", device,
		"-t", "0.05", "-f", "null", "-",
	)
	sysfallback.HideSubprocessWindow(cmd)
	return cmd.Run() == nil
}

// resolveAudioTracks turns RecordOptions audio preferences into verified FFmpeg audio tracks.
// Any unavailable/unplugged audio device is skipped safely instead of stalling or failing the recording.
func resolveAudioTracks(ffmpegBin string, opts RecordOptions, verify bool) []ResolvedAudioTrack {
	wantSys := opts.RecordSystemAudio
	wantMic := opts.RecordMicAudio
	// Legacy single toggle RecordAudio enables both Desktop Audio and Mic if neither granular track is set.
	if opts.RecordAudio && !wantSys && !wantMic {
		wantSys = true
		wantMic = true
	}
	if !wantSys && !wantMic {
		return nil
	}

	sysDevs, micDevs := ListAudioDevices()
	var tracks []ResolvedAudioTrack

	pickDevice := func(requested string, list []AudioDevice, fallbackFmt, fallbackID string) (string, string) {
		req := strings.TrimSpace(requested)
		if req != "" && !strings.EqualFold(req, "default") && !strings.EqualFold(req, "auto") {
			for _, d := range list {
				if d.ID == req || d.Name == req {
					return d.Backend, d.ID
				}
			}
			return fallbackFmt, req
		}
		if len(list) > 0 {
			return list[0].Backend, list[0].ID
		}
		return fallbackFmt, fallbackID
	}

	var defFmt, defSysID, defMicID string
	switch runtime.GOOS {
	case "linux":
		defFmt = "pulse"
		defSysID = "@DEFAULT_MONITOR@"
		defMicID = "default"
	case "windows":
		defFmt = "dshow"
	case "darwin":
		defFmt = "avfoundation"
		defMicID = ":0"
	}

	if wantSys {
		fmtName, devID := pickDevice(opts.SystemAudioDevice, sysDevs, defFmt, defSysID)
		if fmtName != "" && devID != "" {
			if !verify || probeFFmpegAudioInput(ffmpegBin, fmtName, devID) {
				tracks = append(tracks, ResolvedAudioTrack{
					Role:        "system",
					InputFormat: fmtName,
					Device:      devID,
					GainDB:      clampFloat64(opts.SystemAudioGainDB, -30, 12),
				})
			}
		}
	}
	if wantMic {
		fmtName, devID := pickDevice(opts.MicAudioDevice, micDevs, defFmt, defMicID)
		// Avoid duplicating the exact same device twice.
		dup := false
		for _, t := range tracks {
			if t.InputFormat == fmtName && t.Device == devID {
				dup = true
				break
			}
		}
		if !dup && fmtName != "" && devID != "" {
			if !verify || probeFFmpegAudioInput(ffmpegBin, fmtName, devID) {
				tracks = append(tracks, ResolvedAudioTrack{
					Role:          "mic",
					InputFormat:   fmtName,
					Device:        devID,
					GainDB:        clampFloat64(opts.MicAudioGainDB, -30, 12),
					NoiseSuppress: opts.MicNoiseSuppress,
				})
			}
		}
	}
	return tracks
}

func clampFloat64(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// appendFFmpegAudioInputArgs appends verified live audio input arguments after video input 0.
func appendFFmpegAudioInputArgs(args []string, tracks []ResolvedAudioTrack) []string {
	for _, tr := range tracks {
		args = append(args, "-thread_queue_size", "1024")
		if tr.InputFormat == "pulse" || tr.InputFormat == "dshow" {
			args = append(args, "-use_wallclock_as_timestamps", "1")
		}
		args = append(args, "-f", tr.InputFormat, "-i", tr.Device)
	}
	return args
}

// appendFFmpegAudioMixAndCodecArgs appends audio DSP/mixing filtergraph, mapping, sample rate,
// bitrate, and codec flags. When isPipedVideo is true, -shortest guarantees FFmpeg terminates
// immediately once the video pipe hits EOF rather than hanging on infinite live audio streams.
func appendFFmpegAudioMixAndCodecArgs(args []string, opts RecordOptions, tracks []ResolvedAudioTrack, isPipedVideo bool) []string {
	if len(tracks) == 0 {
		return args
	}

	sampleRate := opts.AudioSampleRate
	if sampleRate != 44100 && sampleRate != 48000 {
		sampleRate = 48000
	}
	audioBitrate := opts.AudioBitrateKbps
	if audioBitrate < 64 || audioBitrate > 512 {
		audioBitrate = 192
	}

	audioCodec := strings.ToLower(strings.TrimSpace(opts.AudioCodec))
	if opts.Format == FormatWebM {
		audioCodec = "libopus"
	} else {
		switch audioCodec {
		case "opus", "libopus":
			audioCodec = "libopus"
		case "flac":
			audioCodec = "flac"
		default:
			audioCodec = "aac"
		}
	}

	buildTrackChain := func(idx int, tr ResolvedAudioTrack) string {
		var parts []string
		if tr.NoiseSuppress {
			parts = append(parts, "highpass=f=80", "afftdn=nf=-25")
		}
		if math.Abs(tr.GainDB) >= 0.5 {
			parts = append(parts, fmt.Sprintf("volume=%.1fdB", tr.GainDB))
		}
		// Normalize timestamps cleanly to prevent A/V drift on live streams.
		parts = append(parts, "aresample=async=1:first_pts=0")
		return fmt.Sprintf("[%d:a]%s[a%d]", idx, strings.Join(parts, ","), idx)
	}

	if len(tracks) == 1 {
		chain := buildTrackChain(1, tracks[0])
		args = append(args, "-filter_complex", chain, "-map", "0:v:0", "-map", "[a1]")
	} else {
		var chains []string
		var mixInputs strings.Builder
		for i, tr := range tracks {
			inIdx := i + 1
			chains = append(chains, buildTrackChain(inIdx, tr))
			fmt.Fprintf(&mixInputs, "[a%d]", inIdx)
		}
		// duration=first + normalize=0 keeps desktop + mic levels balanced and exits cleanly with video.
		chains = append(chains, fmt.Sprintf("%samix=inputs=%d:duration=first:dropout_transition=0:normalize=0[aout]", mixInputs.String(), len(tracks)))
		args = append(args, "-filter_complex", strings.Join(chains, ";"), "-map", "0:v:0", "-map", "[aout]")
	}

	args = append(args, "-c:a", audioCodec, "-ar", fmt.Sprintf("%d", sampleRate), "-ac", "2")
	if audioCodec != "flac" {
		args = append(args, "-b:a", fmt.Sprintf("%dk", audioBitrate))
	}
	if isPipedVideo {
		args = append(args, "-shortest")
	}
	return args
}
