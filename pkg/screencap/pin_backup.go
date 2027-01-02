package screencap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type persistedGroupsFile struct {
	Version     int      `json:"version"`
	Groups      []string `json:"groups"`
	ActiveGroup string   `json:"active_group"`
}

type persistedPinRecord struct {
	ID            string              `json:"id"`
	Kind          PinKind             `json:"kind"`
	Title         string              `json:"title"`
	Group         string              `json:"group"`
	AssetHash     string              `json:"asset_hash,omitempty"`
	FrameHashes   []string            `json:"frame_hashes,omitempty"`
	FrameDelaysMS []int               `json:"frame_delays_ms,omitempty"`
	FrameIdx      int                 `json:"frame_idx,omitempty"`
	AnimPaused    bool                `json:"anim_paused,omitempty"`
	AnimSpeed     float64             `json:"anim_speed,omitempty"`
	ColorCard     color.NRGBA         `json:"color_card,omitempty"`
	ColorFormat   string              `json:"color_format,omitempty"`
	TextContent   string              `json:"text_content,omitempty"`
	FilePaths     []string            `json:"file_paths,omitempty"`
	AlwaysOnTop   bool                `json:"always_on_top"`
	AllWorkspaces bool                `json:"all_workspaces"`
	Opacity       float64             `json:"opacity"`
	ZoomPct       int                 `json:"zoom_pct"`
	RotationSteps int                 `json:"rotation_steps"`
	FlipH         bool                `json:"flip_h"`
	FlipV         bool                `json:"flip_v"`
	Grayscale     bool                `json:"grayscale"`
	Inverted      bool                `json:"inverted"`
	ClickThrough  bool                `json:"click_through"`
	ThumbnailMode bool                `json:"thumbnail_mode"`
	ThumbnailFree bool                `json:"thumbnail_free"`
	ThumbnailW    int                 `json:"thumbnail_w"`
	ThumbnailH    int                 `json:"thumbnail_h"`
	FreeThumbW    int                 `json:"free_thumb_w,omitempty"`
	FreeThumbH    int                 `json:"free_thumb_h,omitempty"`
	HasPreThumb   bool                `json:"has_pre_thumb,omitempty"`
	PreThumbX     int                 `json:"pre_thumb_x,omitempty"`
	PreThumbY     int                 `json:"pre_thumb_y,omitempty"`
	PreThumbW     int                 `json:"pre_thumb_w,omitempty"`
	PreThumbH     int                 `json:"pre_thumb_h,omitempty"`
	PreThumbZoom  int                 `json:"pre_thumb_zoom,omitempty"`
	AlphaBgMode   AlphaBackgroundMode `json:"alpha_bg_mode"`
	CropRect      [4]int              `json:"crop_rect,omitempty"`
	ScreenX       int                 `json:"screen_x"`
	ScreenY       int                 `json:"screen_y"`
	HasScreenPos  bool                `json:"has_screen_pos"`
	LogicalW      int                 `json:"logical_w"`
	LogicalH      int                 `json:"logical_h"`
	Visible       bool                `json:"visible"`
	CreatedAt     time.Time           `json:"created_at"`
}

type persistedPinsFile struct {
	Version int                  `json:"version"`
	NextSeq int                  `json:"next_seq"`
	Items   []persistedPinRecord `json:"items"`
	Closed  []persistedPinRecord `json:"closed,omitempty"`
}

type persistedDocFile struct {
	Version     int          `json:"version"`
	Annotations []Annotation `json:"annotations"`
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".pin-backup-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func savePinAssetRawPNG(assetsDir string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:16])
	assetPath := filepath.Join(assetsDir, hash+".png")
	if _, err := os.Stat(assetPath); os.IsNotExist(err) {
		if err := writeFileAtomic(assetPath, data); err != nil {
			return "", err
		}
	}
	return hash, nil
}

func savePinAssetPNG(assetsDir string, img *image.NRGBA) (string, error) {
	if img == nil {
		return "", nil
	}
	data, err := EncodePNG(img)
	if err != nil {
		return "", err
	}
	return savePinAssetRawPNG(assetsDir, data)
}

func loadPinAssetPNG(assetsDir, hash string) (*image.NRGBA, error) {
	if strings.TrimSpace(hash) == "" {
		return nil, errors.New("empty asset hash")
	}
	f, err := os.Open(filepath.Join(assetsDir, hash+".png"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	return ToNRGBA(img), nil
}

// SaveBackup atomically persists image assets, annotation documents, pin instances, closed restore queue,
// and group ordering into separate files under dir (P22).
func (m *PinManager) SaveBackup(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("backup directory is empty")
	}
	assetsDir := filepath.Join(dir, "assets")
	docsDir := filepath.Join(dir, "docs")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		return err
	}

	m.mu.RLock()
	groups := append([]string(nil), m.groups...)
	activeGroup := m.activeGroup
	nextSeq := m.nextSeq
	items := make([]*PinItem, len(m.items))
	for i, it := range m.items {
		cp := *it
		items[i] = &cp
	}
	closed := make([]*PinItem, len(m.closedQueue))
	for i, it := range m.closedQueue {
		cp := *it
		closed[i] = &cp
	}
	m.mu.RUnlock()

	encodeItem := func(it *PinItem) (persistedPinRecord, error) {
		rec := persistedPinRecord{
			ID:            it.ID,
			Kind:          it.Kind,
			Title:         it.Title,
			Group:         it.Group,
			ColorCard:     it.ColorCard,
			ColorFormat:   it.ColorFormat,
			TextContent:   it.TextContent,
			FilePaths:     append([]string(nil), it.FilePaths...),
			FrameIdx:      it.FrameIdx,
			AnimPaused:    it.AnimPaused,
			AnimSpeed:     it.AnimSpeed,
			AlwaysOnTop:   it.AlwaysOnTop,
			AllWorkspaces: it.AllWorkspaces,
			Opacity:       it.Opacity,
			ZoomPct:       it.ZoomPct,
			RotationSteps: it.RotationSteps,
			FlipH:         it.FlipH,
			FlipV:         it.FlipV,
			Grayscale:     it.Grayscale,
			Inverted:      it.Inverted,
			ClickThrough:  it.ClickThrough,
			ThumbnailMode: it.ThumbnailMode,
			ThumbnailFree: it.ThumbnailFree,
			ThumbnailW:    it.ThumbnailW,
			ThumbnailH:    it.ThumbnailH,
			FreeThumbW:    it.FreeThumbW,
			FreeThumbH:    it.FreeThumbH,
			HasPreThumb:   it.HasPreThumb,
			PreThumbX:     it.PreThumbX,
			PreThumbY:     it.PreThumbY,
			PreThumbW:     it.PreThumbW,
			PreThumbH:     it.PreThumbH,
			PreThumbZoom:  it.PreThumbZoom,
			AlphaBgMode:   it.AlphaBgMode,
			ScreenX:       it.ScreenX,
			ScreenY:       it.ScreenY,
			HasScreenPos:  it.HasScreenPos,
			LogicalW:      it.LogicalW,
			LogicalH:      it.LogicalH,
			Visible:       it.Visible,
			CreatedAt:     it.CreatedAt,
		}
		if !it.CropRect.Empty() {
			rec.CropRect = [4]int{it.CropRect.Min.X, it.CropRect.Min.Y, it.CropRect.Max.X, it.CropRect.Max.Y}
		}
		if it.Kind == PinGIF && len(it.Frames) > 0 {
			for i, fr := range it.Frames {
				h, err := savePinAssetPNG(assetsDir, fr)
				if err != nil {
					return rec, err
				}
				rec.FrameHashes = append(rec.FrameHashes, h)
				ms := 100
				if i < len(it.FrameDelays) && it.FrameDelays[i] > 0 {
					ms = int(it.FrameDelays[i] / time.Millisecond)
				}
				rec.FrameDelaysMS = append(rec.FrameDelaysMS, ms)
			}
		} else if len(it.closedPNG) > 0 {
			h, err := savePinAssetRawPNG(assetsDir, it.closedPNG)
			if err != nil {
				return rec, err
			}
			rec.AssetHash = h
		} else if it.SourceImage != nil {
			h, err := savePinAssetPNG(assetsDir, it.SourceImage)
			if err != nil {
				return rec, err
			}
			rec.AssetHash = h
		}
		var anns []Annotation
		if it.Doc != nil && len(it.Doc.Annotations) > 0 {
			anns = it.Doc.Annotations
		} else if len(it.closedAnns) > 0 {
			anns = it.closedAnns
		}
		if len(anns) > 0 {
			docData, err := json.MarshalIndent(persistedDocFile{
				Version:     1,
				Annotations: anns,
			}, "", "  ")
			if err == nil {
				_ = writeFileAtomic(filepath.Join(docsDir, it.ID+".json"), docData)
			}
		}
		return rec, nil
	}

	pf := persistedPinsFile{
		Version: 1,
		NextSeq: nextSeq,
	}
	for _, it := range items {
		rec, err := encodeItem(it)
		if err != nil {
			return err
		}
		pf.Items = append(pf.Items, rec)
	}
	for _, it := range closed {
		rec, err := encodeItem(it)
		if err != nil {
			return err
		}
		pf.Closed = append(pf.Closed, rec)
	}

	grpBytes, err := json.MarshalIndent(persistedGroupsFile{
		Version:     1,
		Groups:      groups,
		ActiveGroup: activeGroup,
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(dir, "groups.json"), grpBytes); err != nil {
		return err
	}

	pinBytes, err := json.MarshalIndent(pf, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, "pins.json"), pinBytes)
}

func clampPinToDisplays(it *PinItem, displays []image.Rectangle) {
	if !it.HasScreenPos || len(displays) == 0 {
		return
	}
	w := max(48, it.LogicalW)
	h := max(36, it.LogicalH)
	for _, d := range displays {
		if d.Empty() {
			continue
		}
		// If at least a 32x32 portion of the pin intersects any active display, keep its position.
		pinR := image.Rect(it.ScreenX, it.ScreenY, it.ScreenX+w, it.ScreenY+h)
		inter := pinR.Intersect(d)
		if inter.Dx() >= 32 && inter.Dy() >= 32 {
			return
		}
	}
	// Display was unplugged or coordinates are off-screen: clamp into primary display[0] so the pin is always recoverable.
	d0 := displays[0]
	it.ScreenX = clampInt(it.ScreenX, d0.Min.X+16, max(d0.Min.X+16, d0.Max.X-min(w, d0.Dx())-16))
	it.ScreenY = clampInt(it.ScreenY, d0.Min.Y+16, max(d0.Min.Y+16, d0.Max.Y-min(h, d0.Dy())-16))
}

// RestoreBackup loads groups, active pins, closed restore queue, assets, and annotations from dir.
// Corrupt files or missing image assets produce warnings rather than panics; off-screen pins are clamped onto displays (P22).
func (m *PinManager) RestoreBackup(dir string, displays []image.Rectangle) (restored int, warnings []string, err error) {
	if strings.TrimSpace(dir) == "" {
		return 0, nil, errors.New("backup directory is empty")
	}
	assetsDir := filepath.Join(dir, "assets")
	docsDir := filepath.Join(dir, "docs")

	groups := []string{"Default"}
	activeGroup := "Default"
	if rawGrp, readErr := os.ReadFile(filepath.Join(dir, "groups.json")); readErr == nil {
		var gf persistedGroupsFile
		if jErr := json.Unmarshal(rawGrp, &gf); jErr != nil {
			warnings = append(warnings, fmt.Sprintf("corrupt groups.json: %v", jErr))
		} else if len(gf.Groups) > 0 {
			groups = gf.Groups
			if gf.ActiveGroup != "" {
				activeGroup = gf.ActiveGroup
			}
		}
	}

	rawPins, readErr := os.ReadFile(filepath.Join(dir, "pins.json"))
	if readErr != nil {
		if os.IsNotExist(readErr) {
			m.mu.Lock()
			m.groups = groups
			m.activeGroup = activeGroup
			m.mu.Unlock()
			return 0, warnings, nil
		}
		return 0, warnings, readErr
	}
	var pf persistedPinsFile
	if jErr := json.Unmarshal(rawPins, &pf); jErr != nil {
		warnings = append(warnings, fmt.Sprintf("corrupt pins.json: %v", jErr))
		return 0, warnings, jErr
	}

	decodeRec := func(rec persistedPinRecord, isClosed bool) (*PinItem, bool) {
		it := &PinItem{
			ID:            rec.ID,
			Kind:          rec.Kind,
			Title:         rec.Title,
			Group:         rec.Group,
			ColorCard:     rec.ColorCard,
			ColorFormat:   rec.ColorFormat,
			TextContent:   rec.TextContent,
			FilePaths:     append([]string(nil), rec.FilePaths...),
			FrameIdx:      rec.FrameIdx,
			AnimPaused:    rec.AnimPaused,
			AnimSpeed:     rec.AnimSpeed,
			AlwaysOnTop:   rec.AlwaysOnTop,
			AllWorkspaces: rec.AllWorkspaces,
			Opacity:       rec.Opacity,
			ZoomPct:       rec.ZoomPct,
			RotationSteps: rec.RotationSteps,
			FlipH:         rec.FlipH,
			FlipV:         rec.FlipV,
			Grayscale:     rec.Grayscale,
			Inverted:      rec.Inverted,
			ClickThrough:  rec.ClickThrough,
			ThumbnailMode: rec.ThumbnailMode,
			ThumbnailFree: rec.ThumbnailFree,
			ThumbnailW:    rec.ThumbnailW,
			ThumbnailH:    rec.ThumbnailH,
			FreeThumbW:    rec.FreeThumbW,
			FreeThumbH:    rec.FreeThumbH,
			HasPreThumb:   rec.HasPreThumb,
			PreThumbX:     rec.PreThumbX,
			PreThumbY:     rec.PreThumbY,
			PreThumbW:     rec.PreThumbW,
			PreThumbH:     rec.PreThumbH,
			PreThumbZoom:  rec.PreThumbZoom,
			AlphaBgMode:   rec.AlphaBgMode,
			ScreenX:       rec.ScreenX,
			ScreenY:       rec.ScreenY,
			HasScreenPos:  rec.HasScreenPos,
			LogicalW:      rec.LogicalW,
			LogicalH:      rec.LogicalH,
			Visible:       rec.Visible,
			CreatedAt:     rec.CreatedAt,
		}
		if rec.CropRect[2] > rec.CropRect[0] && rec.CropRect[3] > rec.CropRect[1] {
			it.CropRect = image.Rect(rec.CropRect[0], rec.CropRect[1], rec.CropRect[2], rec.CropRect[3])
		}
		if it.Opacity < 0.10 {
			it.Opacity = 1.0
		}
		if it.ZoomPct < 10 {
			it.ZoomPct = 100
		}
		if it.Group == "" {
			it.Group = "Default"
		}
		switch it.Kind {
		case PinColorCard:
			// Rendered dynamically from ColorCard + ColorFormat.
		case PinGIF:
			for i, h := range rec.FrameHashes {
				img, lErr := loadPinAssetPNG(assetsDir, h)
				if lErr != nil {
					warnings = append(warnings, fmt.Sprintf("missing GIF frame asset %s for %s", h, it.ID))
					continue
				}
				it.Frames = append(it.Frames, img)
				ms := 100
				if i < len(rec.FrameDelaysMS) && rec.FrameDelaysMS[i] > 0 {
					ms = rec.FrameDelaysMS[i]
				}
				it.FrameDelays = append(it.FrameDelays, time.Duration(ms)*time.Millisecond)
			}
			if len(it.Frames) == 0 {
				return nil, false
			}
			it.SourceImage = CloneNRGBA(it.Frames[0])
		default:
			if rec.AssetHash != "" {
				if isClosed && it.Kind == PinImage {
					rawPNG, lErr := os.ReadFile(filepath.Join(assetsDir, rec.AssetHash+".png"))
					if lErr != nil || len(rawPNG) == 0 {
						warnings = append(warnings, fmt.Sprintf("missing image asset %s for %s", rec.AssetHash, it.ID))
						return nil, false
					}
					it.closedPNG = rawPNG
				} else {
					img, lErr := loadPinAssetPNG(assetsDir, rec.AssetHash)
					if lErr != nil {
						warnings = append(warnings, fmt.Sprintf("missing image asset %s for %s", rec.AssetHash, it.ID))
						return nil, false
					}
					it.SourceImage = img
				}
			}
		}
		if rawDoc, dErr := os.ReadFile(filepath.Join(docsDir, it.ID+".json")); dErr == nil {
			var df persistedDocFile
			if json.Unmarshal(rawDoc, &df) == nil && len(df.Annotations) > 0 {
				if isClosed && len(it.closedPNG) > 0 {
					it.closedAnns = df.Annotations
				} else {
					doc := NewDocument(it.rawBaseImage())
					doc.Annotations = df.Annotations
					it.Doc = doc
				}
			}
		}
		clampPinToDisplays(it, displays)
		return it, true
	}

	var items []*PinItem
	for _, rec := range pf.Items {
		if it, ok := decodeRec(rec, false); ok {
			items = append(items, it)
			restored++
		}
	}
	var closed []*PinItem
	for _, rec := range pf.Closed {
		if it, ok := decodeRec(rec, true); ok {
			closed = append(closed, it)
		}
	}

	m.mu.Lock()
	m.groups = groups
	m.activeGroup = activeGroup
	if pf.NextSeq > m.nextSeq {
		m.nextSeq = pf.NextSeq
	}
	m.items = items
	m.closedQueue = closed
	m.soloID = ""
	m.preSoloVis = nil
	m.allHidden = false
	m.preHideVis = nil
	m.mu.Unlock()
	m.notify()
	return restored, warnings, nil
}
