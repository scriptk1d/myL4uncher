package screencap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	_ "image/png"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// HistoryEntry records one captured screenshot and its editable annotation state for replay.
type HistoryEntry struct {
	ID          string          `json:"id"`
	CapturedAt  time.Time       `json:"captured_at"`
	Width       int             `json:"width"`
	Height      int             `json:"height"`
	Mode        CaptureMode     `json:"mode"`
	Backend     string          `json:"backend"`
	ImagePath   string          `json:"image_path"`
	Region      image.Rectangle `json:"region,omitempty"`
	Annotations []Annotation    `json:"annotations,omitempty"`
}

// HistoryStore persists recent captures on disk for non-destructive history replay.
type HistoryStore struct {
	mu       sync.RWMutex
	dir      string
	maxItems int
	entries  []HistoryEntry
}

// NewHistoryStore initializes a capture history store under dir.
func NewHistoryStore(dir string, maxItems int) *HistoryStore {
	if maxItems <= 0 {
		maxItems = 40
	}
	hs := &HistoryStore{
		dir:      dir,
		maxItems: maxItems,
	}
	hs.load()
	return hs
}

func (h *HistoryStore) indexPath() string {
	return filepath.Join(h.dir, "history.json")
}

func (h *HistoryStore) load() {
	if h.dir == "" {
		return
	}
	data, err := os.ReadFile(h.indexPath())
	if err != nil {
		return
	}
	var list []HistoryEntry
	if json.Unmarshal(data, &list) == nil {
		sort.Slice(list, func(i, j int) bool {
			return list[i].CapturedAt.After(list[j].CapturedAt)
		})
		h.entries = list
	}
}

func (h *HistoryStore) saveLocked() {
	if h.dir == "" {
		return
	}
	_ = os.MkdirAll(h.dir, 0o755)
	data, err := json.MarshalIndent(h.entries, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(h.indexPath(), data, 0o600)
}

// Record stores a captured base image and its current annotations into history.
func (h *HistoryStore) Record(base *image.NRGBA, mode CaptureMode, backend string, anns []Annotation) (HistoryEntry, error) {
	if base == nil {
		return HistoryEntry{}, fmt.Errorf("nil image")
	}
	now := time.Now()
	id := fmt.Sprintf("cap-%d", now.UnixNano())
	var imgPath string
	if h.dir != "" {
		if err := os.MkdirAll(h.dir, 0o755); err != nil {
			return HistoryEntry{}, err
		}
		imgPath = filepath.Join(h.dir, id+".png")
		data, err := EncodePNG(base)
		if err != nil {
			return HistoryEntry{}, err
		}
		if err := os.WriteFile(imgPath, data, 0o600); err != nil {
			return HistoryEntry{}, err
		}
	}
	entry := HistoryEntry{
		ID:          id,
		CapturedAt:  now,
		Width:       base.Bounds().Dx(),
		Height:      base.Bounds().Dy(),
		Mode:        mode,
		Backend:     backend,
		ImagePath:   imgPath,
		Annotations: cloneAnnotations(anns),
	}
	h.mu.Lock()
	h.entries = append([]HistoryEntry{entry}, h.entries...)
	if len(h.entries) > h.maxItems {
		for _, drop := range h.entries[h.maxItems:] {
			if drop.ImagePath != "" {
				_ = os.Remove(drop.ImagePath)
			}
		}
		h.entries = h.entries[:h.maxItems]
	}
	h.saveLocked()
	h.mu.Unlock()
	return entry, nil
}

// List returns a copy of stored history entries newest-first.
func (h *HistoryStore) List() []HistoryEntry {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]HistoryEntry, len(h.entries))
	copy(out, h.entries)
	return out
}

// LoadImage decodes the saved base image for entry.
func (h *HistoryStore) LoadImage(entry HistoryEntry) (*image.NRGBA, error) {
	if entry.ImagePath == "" {
		return nil, fmt.Errorf("entry has no image file")
	}
	data, err := os.ReadFile(entry.ImagePath)
	if err != nil {
		return nil, err
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return ToNRGBA(src), nil
}

// Delete removes one history entry and its image file.
func (h *HistoryStore) Delete(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, e := range h.entries {
		if e.ID == id {
			if e.ImagePath != "" {
				_ = os.Remove(e.ImagePath)
			}
			h.entries = append(h.entries[:i], h.entries[i+1:]...)
			h.saveLocked()
			return true
		}
	}
	return false
}
