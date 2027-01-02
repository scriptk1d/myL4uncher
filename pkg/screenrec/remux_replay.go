package screenrec

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/sysfallback"
)

// RemuxToMP4 losslessly remuxes a Matroska (.mkv) or QuickTime (.mov) recording into an MP4
// container with faststart moov atom using zero-reencode stream copy (-c copy).
func RemuxToMP4(ctx context.Context, srcPath string) (string, error) {
	if strings.TrimSpace(srcPath) == "" {
		return "", errors.New("empty source path")
	}
	ext := strings.ToLower(filepath.Ext(srcPath))
	if ext == ".mp4" {
		return srcPath, nil
	}
	ffmpegBin, ok := lookupBin("ffmpeg")
	if !ok {
		return "", errors.New("ffmpeg not found for remuxing")
	}
	dstPath := strings.TrimSuffix(srcPath, filepath.Ext(srcPath)) + ".mp4"
	if dstPath == srcPath {
		dstPath = srcPath + ".mp4"
	}
	rCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(rCtx, ffmpegBin,
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", srcPath,
		"-c", "copy",
		"-movflags", "+faststart",
		dstPath,
	)
	sysfallback.HideSubprocessWindow(cmd)
	stderrBuf := newTailBuffer(2048)
	cmd.Stderr = stderrBuf
	if err := cmd.Run(); err != nil {
		_ = os.Remove(dstPath)
		msg := stderrBuf.LastSummary()
		if msg != "" {
			return "", fmt.Errorf("remux to mp4 failed: %w (%s)", err, msg)
		}
		return "", fmt.Errorf("remux to mp4 failed: %w", err)
	}
	if err := validateRecordedOutput(dstPath, nil, ""); err != nil {
		_ = os.Remove(dstPath)
		return "", err
	}
	return dstPath, nil
}

// replayBufferState tracks the temporary segment ring directory for an active rolling Replay Buffer.
type replayBufferState struct {
	dir        string
	ext        string
	outDir     string
	template   string
	format     OutputFormat
	width      int
	height     int
	fps        int
	backend    string
	segmentSec int
	windowSec  int
}

func (rb *replayBufferState) cleanup() {
	if rb != nil && rb.dir != "" {
		_ = os.RemoveAll(rb.dir)
	}
}

func (rb *replayBufferState) saveClip(ctx context.Context) (RecordingEntry, error) {
	if rb == nil || rb.dir == "" {
		return RecordingEntry{}, errors.New("replay buffer is not active")
	}
	ffmpegBin, ok := lookupBin("ffmpeg")
	if !ok {
		return RecordingEntry{}, errors.New("ffmpeg not found for saving replay")
	}
	entries, err := os.ReadDir(rb.dir)
	if err != nil {
		return RecordingEntry{}, err
	}
	type segFile struct {
		path    string
		modTime time.Time
		size    int64
	}
	var segs []segFile
	for _, de := range entries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), "."+rb.ext) {
			continue
		}
		fi, err := de.Info()
		if err != nil || fi.Size() < 1024 {
			continue
		}
		segs = append(segs, segFile{
			path:    filepath.Join(rb.dir, de.Name()),
			modTime: fi.ModTime(),
			size:    fi.Size(),
		})
	}
	if len(segs) == 0 {
		return RecordingEntry{}, errors.New("replay buffer has no completed segments yet (wait a few seconds)")
	}
	// Sort oldest -> newest by modification time so wrapped segment numbers play in true chronological order.
	sort.Slice(segs, func(i, j int) bool {
		return segs[i].modTime.Before(segs[j].modTime)
	})
	// Drop the very newest segment if it was modified within the last 250ms (still being actively written),
	// unless it is the only segment available.
	if len(segs) > 1 && time.Since(segs[len(segs)-1].modTime) < 250*time.Millisecond {
		segs = segs[:len(segs)-1]
	}
	maxKeep := max(1, (rb.windowSec+rb.segmentSec-1)/rb.segmentSec)
	if len(segs) > maxKeep {
		segs = segs[len(segs)-maxKeep:]
	}

	listPath := filepath.Join(rb.dir, fmt.Sprintf("concat-%d.txt", time.Now().UnixNano()))
	var sb strings.Builder
	for _, sf := range segs {
		escaped := strings.ReplaceAll(sf.path, "'", "'\\''")
		fmt.Fprintf(&sb, "file '%s'\n", escaped)
	}
	if err := os.WriteFile(listPath, []byte(sb.String()), 0o600); err != nil {
		return RecordingEntry{}, err
	}
	defer os.Remove(listPath)

	outFmt := rb.format
	if outFmt == FormatGIF || outFmt == "" {
		outFmt = FormatMP4
	}
	outPath, err := buildReplayOutputPath(rb.outDir, rb.template, outFmt)
	if err != nil {
		return RecordingEntry{}, err
	}

	cCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "concat", "-safe", "0", "-i", listPath,
		"-c", "copy",
	}
	if outFmt == FormatMP4 || outFmt == FormatMOV {
		args = append(args, "-movflags", "+faststart")
	}
	args = append(args, outPath)
	cmd := exec.CommandContext(cCtx, ffmpegBin, args...)
	sysfallback.HideSubprocessWindow(cmd)
	stderrBuf := newTailBuffer(2048)
	cmd.Stderr = stderrBuf
	if err := cmd.Run(); err != nil {
		_ = os.Remove(outPath)
		return RecordingEntry{}, validateRecordedOutput(outPath, err, stderrBuf.LastSummary())
	}
	if err := validateRecordedOutput(outPath, nil, stderrBuf.LastSummary()); err != nil {
		_ = os.Remove(outPath)
		return RecordingEntry{}, err
	}
	var sizeBytes int64
	if st, err := os.Stat(outPath); err == nil {
		sizeBytes = st.Size()
	}
	return RecordingEntry{
		ID:         fmt.Sprintf("replay-%d", time.Now().UnixNano()),
		FilePath:   outPath,
		Format:     outFmt,
		Width:      rb.width,
		Height:     rb.height,
		FPS:        rb.fps,
		DurationMS: int64(len(segs) * rb.segmentSec * 1000),
		SizeBytes:  sizeBytes,
		CreatedAt:  time.Now(),
		Backend:    rb.backend + "+replay",
	}, nil
}

func buildReplayOutputPath(dir, nameTemplate string, format OutputFormat) (string, error) {
	if strings.TrimSpace(dir) == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, "Videos", "myL4uncher")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	ext := string(format)
	if ext == "" {
		ext = "mp4"
	}
	now := time.Now()
	stamp := now.Format("20060102_150405")
	name := strings.TrimSpace(nameTemplate)
	if name == "" {
		name = "Replay_" + stamp
	} else {
		name = strings.ReplaceAll(name, "{timestamp}", stamp)
		name = strings.ReplaceAll(name, "{date}", now.Format("20060102"))
		name = strings.ReplaceAll(name, "{time}", now.Format("150405"))
		if !strings.HasPrefix(strings.ToLower(name), "replay") {
			name = "Replay_" + name
		}
	}
	name = strings.TrimSuffix(name, "."+ext)
	out := filepath.Join(dir, name+"."+ext)
	for i := 1; i < 1000; i++ {
		if _, err := os.Stat(out); os.IsNotExist(err) {
			break
		}
		out = filepath.Join(dir, fmt.Sprintf("%s_%d.%s", name, i, ext))
	}
	return out, nil
}
