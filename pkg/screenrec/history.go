package screenrec

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// RecordingEntry describes one completed screen recording saved on disk.
type RecordingEntry struct {
	ID         string       `json:"id"`
	FilePath   string       `json:"file_path"`
	Format     OutputFormat `json:"format"`
	Width      int          `json:"width"`
	Height     int          `json:"height"`
	FPS        int          `json:"fps"`
	DurationMS int64        `json:"duration_ms"`
	SizeBytes  int64        `json:"size_bytes"`
	Backend    string       `json:"backend"`
	CreatedAt  time.Time    `json:"created_at"`
}

// HistoryStore persists completed screen recordings metadata under a data directory.
type HistoryStore struct {
	mu       sync.RWMutex
	path     string
	maxItems int
	entries  []RecordingEntry
}

// NewHistoryStore initializes a recording history store at dir/history.json.
func NewHistoryStore(dir string, maxItems int) *HistoryStore {
	if maxItems <= 0 {
		maxItems = 50
	}
	hs := &HistoryStore{
		path:     filepath.Join(dir, "history.json"),
		maxItems: maxItems,
	}
	hs.load()
	return hs
}

func (h *HistoryStore) load() {
	if h.path == "" {
		return
	}
	data, err := os.ReadFile(h.path)
	if err != nil {
		return
	}
	var list []RecordingEntry
	if json.Unmarshal(data, &list) == nil {
		sort.Slice(list, func(i, j int) bool {
			return list[i].CreatedAt.After(list[j].CreatedAt)
		})
		h.entries = list
	}
}

func (h *HistoryStore) saveLocked() {
	if h.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(h.path), 0o755)
	if data, err := json.MarshalIndent(h.entries, "", "  "); err == nil {
		_ = os.WriteFile(h.path, data, 0o600)
	}
}

// Add prepends entry to history and persists it.
func (h *HistoryStore) Add(entry RecordingEntry) {
	h.mu.Lock()
	h.entries = append([]RecordingEntry{entry}, h.entries...)
	if len(h.entries) > h.maxItems {
		h.entries = h.entries[:h.maxItems]
	}
	h.saveLocked()
	h.mu.Unlock()
}

// List returns all recorded entries newest-first.
func (h *HistoryStore) List() []RecordingEntry {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]RecordingEntry, len(h.entries))
	copy(out, h.entries)
	return out
}

// Delete removes one history entry and optionally deletes its media file from disk.
func (h *HistoryStore) Delete(id string, removeFile bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, e := range h.entries {
		if e.ID == id {
			if removeFile && e.FilePath != "" {
				_ = os.Remove(e.FilePath)
			}
			h.entries = append(h.entries[:i], h.entries[i+1:]...)
			h.saveLocked()
			return true
		}
	}
	return false
}
