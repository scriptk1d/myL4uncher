package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// ClipKind identifies the stored clipboard item representation.
type ClipKind string

const (
	ClipText  ClipKind = "text"
	ClipImage ClipKind = "image"
	ClipFiles ClipKind = "files"
)

// ClipEntry represents a single entry in the clipboard history ring.
type ClipEntry struct {
	ID        string   `json:"id"` // SHA-256 hex digest
	Kind      ClipKind `json:"kind"`
	Text      string   `json:"text,omitempty"`
	Files     []string `json:"files,omitempty"`
	BlobName  string   `json:"blob_name,omitempty"`
	Summary   string   `json:"summary"`
	Width     int      `json:"width,omitempty"`
	Height    int      `json:"height,omitempty"`
	ByteSize  int      `json:"byte_size"`
	Pinned    bool     `json:"pinned"`
	UpdatedAt int64    `json:"updated_at"`
}

// ClipboardStore persists bounded clipboard history and content-addressed image blobs.
type ClipboardStore struct {
	mu           sync.RWMutex
	writeMu      sync.Mutex
	wg           sync.WaitGroup
	baseDir      string
	maxItems     int
	items        []ClipEntry // Ordered newest first
	nextListenID uint64
	listeners    map[uint64]func()
}

// NewClipboardStore initializes or loads a ClipboardStore rooted at baseDir.
// Pass empty baseDir for an in-memory store.
func NewClipboardStore(baseDir string, maxItems int) *ClipboardStore {
	if maxItems <= 0 {
		maxItems = 200
	}
	cs := &ClipboardStore{
		baseDir:   baseDir,
		maxItems:  maxItems,
		listeners: make(map[uint64]func()),
	}
	if baseDir != "" {
		if data, err := os.ReadFile(filepath.Join(baseDir, "index.json")); err == nil {
			_ = json.Unmarshal(data, &cs.items)
		}
	}
	return cs
}

// SetMaxItems updates the retention capacity and trims unpinned overflow entries.
func (s *ClipboardStore) SetMaxItems(maxItems int) {
	if maxItems <= 0 {
		maxItems = 200
	}
	s.mu.Lock()
	s.maxItems = maxItems
	evicted := s.trimLocked()
	s.persistAsyncLocked(evicted)
	listeners := s.snapshotListenersLocked()
	s.mu.Unlock()
	for _, fn := range listeners {
		fn()
	}
}

// AddText inserts or bumps a plain-text clipboard item.
func (s *ClipboardStore) AddText(text string) (ClipEntry, bool) {
	if strings.TrimSpace(text) == "" {
		return ClipEntry{}, false
	}
	sum := sha256.Sum256([]byte("text:" + text))
	id := hex.EncodeToString(sum[:16])
	firstLine := firstNonEmptyLine(text, 96)
	entry := ClipEntry{
		ID:        id,
		Kind:      ClipText,
		Text:      text,
		Summary:   firstLine,
		ByteSize:  len(text),
		UpdatedAt: time.Now().Unix(),
	}
	return s.upsert(entry, nil, false), true
}

// AddFiles inserts or bumps a file-list clipboard item.
func (s *ClipboardStore) AddFiles(paths []string) (ClipEntry, bool) {
	var cleaned []string
	for _, p := range paths {
		if p = strings.TrimSpace(p); p != "" {
			cleaned = append(cleaned, p)
		}
	}
	if len(cleaned) == 0 {
		return ClipEntry{}, false
	}
	joined := strings.Join(cleaned, "\n")
	sum := sha256.Sum256([]byte("files:" + joined))
	id := hex.EncodeToString(sum[:16])
	summary := filepath.Base(cleaned[0])
	if len(cleaned) > 1 {
		summary = fmt.Sprintf("%s (+%d more files)", summary, len(cleaned)-1)
	}
	entry := ClipEntry{
		ID:        id,
		Kind:      ClipFiles,
		Files:     cleaned,
		Summary:   summary,
		ByteSize:  len(joined),
		UpdatedAt: time.Now().Unix(),
	}
	return s.upsert(entry, nil, false), true
}

// AddImage inserts or bumps a PNG image clipboard item.
func (s *ClipboardStore) AddImage(pngBytes []byte) (ClipEntry, bool) {
	if len(pngBytes) == 0 {
		return ClipEntry{}, false
	}
	sum := sha256.Sum256(pngBytes)
	id := hex.EncodeToString(sum[:16])
	w, h := 0, 0
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(pngBytes)); err == nil {
		w, h = cfg.Width, cfg.Height
	}
	summary := fmt.Sprintf("Image (%d KB)", max(1, len(pngBytes)/1024))
	if w > 0 && h > 0 {
		summary = fmt.Sprintf("Image %dx%d (%d KB)", w, h, max(1, len(pngBytes)/1024))
	}
	blobName := id + ".png"
	entry := ClipEntry{
		ID:        id,
		Kind:      ClipImage,
		BlobName:  blobName,
		Summary:   summary,
		Width:     w,
		Height:    h,
		ByteSize:  len(pngBytes),
		UpdatedAt: time.Now().Unix(),
	}
	return s.upsert(entry, pngBytes, false), true
}

// RestoreEntry re-inserts a previously deleted entry (including its pinned flag and optional image blob) for Undo recovery.
func (s *ClipboardStore) RestoreEntry(entry ClipEntry, blob []byte) ClipEntry {
	if entry.ID == "" {
		return ClipEntry{}
	}
	if entry.UpdatedAt <= 0 {
		entry.UpdatedAt = time.Now().Unix()
	}
	return s.upsert(entry, blob, true)
}

func isSafeBlobName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, `/\`) {
		return false
	}
	return filepath.Base(name) == name
}

func (s *ClipboardStore) upsert(entry ClipEntry, blob []byte, keepEntryPinned bool) ClipEntry {
	if len(blob) > 0 && s.baseDir != "" {
		if !isSafeBlobName(entry.BlobName) {
			return ClipEntry{}
		}
		blobPath := filepath.Join(s.baseDir, "blobs", entry.BlobName)
		s.writeMu.Lock()
		err := WriteFileAtomic(blobPath, blob)
		s.writeMu.Unlock()
		if err != nil {
			return ClipEntry{}
		}
	}

	s.mu.Lock()
	if idx := slices.IndexFunc(s.items, func(e ClipEntry) bool { return e.ID == entry.ID }); idx >= 0 {
		if !keepEntryPinned {
			entry.Pinned = s.items[idx].Pinned
		}
		s.items = slices.Delete(s.items, idx, idx+1)
	}
	s.items = slices.Insert(s.items, 0, entry)
	evicted := s.trimLocked()
	s.persistAsyncLocked(evicted)
	listeners := s.snapshotListenersLocked()
	s.mu.Unlock()

	for _, fn := range listeners {
		fn()
	}
	return entry
}

// List returns a snapshot of stored clipboard items ordered newest first.
func (s *ClipboardStore) List() []ClipEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.items)
}

// UnpinnedCount returns the number of unpinned items currently stored.
func (s *ClipboardStore) UnpinnedCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, it := range s.items {
		if !it.Pinned {
			n++
		}
	}
	return n
}

// ReadBlob loads the raw PNG bytes for an image entry.
func (s *ClipboardStore) ReadBlob(entry ClipEntry) ([]byte, error) {
	if !isSafeBlobName(entry.BlobName) || s.baseDir == "" {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(filepath.Join(s.baseDir, "blobs", entry.BlobName))
}

// TogglePin flips the pinned state of id.
func (s *ClipboardStore) TogglePin(id string) bool {
	s.mu.Lock()
	pinned := false
	for i := range s.items {
		if s.items[i].ID == id {
			s.items[i].Pinned = !s.items[i].Pinned
			pinned = s.items[i].Pinned
			break
		}
	}
	s.persistAsyncLocked(nil)
	listeners := s.snapshotListenersLocked()
	s.mu.Unlock()
	for _, fn := range listeners {
		fn()
	}
	return pinned
}

// Delete removes id from history and cleans up its blob if any.
func (s *ClipboardStore) Delete(id string) {
	s.mu.Lock()
	var evicted []ClipEntry
	if idx := slices.IndexFunc(s.items, func(e ClipEntry) bool { return e.ID == id }); idx >= 0 {
		evicted = append(evicted, s.items[idx])
		s.items = slices.Delete(s.items, idx, idx+1)
	}
	s.persistAsyncLocked(evicted)
	listeners := s.snapshotListenersLocked()
	s.mu.Unlock()
	for _, fn := range listeners {
		fn()
	}
}

// ClearUnpinned removes all unpinned entries while keeping pinned entries intact.
func (s *ClipboardStore) ClearUnpinned() {
	s.mu.Lock()
	var kept, evicted []ClipEntry
	for _, it := range s.items {
		if it.Pinned {
			kept = append(kept, it)
		} else {
			evicted = append(evicted, it)
		}
	}
	s.items = kept
	s.persistAsyncLocked(evicted)
	listeners := s.snapshotListenersLocked()
	s.mu.Unlock()
	for _, fn := range listeners {
		fn()
	}
}

// OnChange subscribes to history mutations and returns an unsubscribe function.
func (s *ClipboardStore) OnChange(fn func()) func() {
	s.mu.Lock()
	s.nextListenID++
	id := s.nextListenID
	s.listeners[id] = fn
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.listeners, id)
		s.mu.Unlock()
	}
}

func (s *ClipboardStore) snapshotListenersLocked() []func() {
	out := make([]func(), 0, len(s.listeners))
	for _, fn := range s.listeners {
		out = append(out, fn)
	}
	return out
}

func (s *ClipboardStore) trimLocked() []ClipEntry {
	unpinnedCount := 0
	for _, it := range s.items {
		if !it.Pinned {
			unpinnedCount++
		}
	}
	if unpinnedCount <= s.maxItems {
		return nil
	}
	var kept, evicted []ClipEntry
	keptUnpinned := 0
	for _, it := range s.items {
		if it.Pinned {
			kept = append(kept, it)
			continue
		}
		if keptUnpinned < s.maxItems {
			kept = append(kept, it)
			keptUnpinned++
		} else {
			evicted = append(evicted, it)
		}
	}
	s.items = kept
	return evicted
}

func (s *ClipboardStore) persistAsyncLocked(evicted []ClipEntry) {
	if s.baseDir == "" {
		return
	}
	baseDir := s.baseDir
	evictedNames := make([]string, 0, len(evicted))
	for _, ev := range evicted {
		if isSafeBlobName(ev.BlobName) {
			evictedNames = append(evictedNames, ev.BlobName)
		}
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		s.mu.RLock()
		stillUsed := make(map[string]bool, len(s.items))
		for _, it := range s.items {
			if it.BlobName != "" {
				stillUsed[it.BlobName] = true
			}
		}
		snap, err := json.MarshalIndent(s.items, "", "  ")
		s.mu.RUnlock()
		if err == nil {
			_ = WriteFileAtomic(filepath.Join(baseDir, "index.json"), snap)
		}
		for _, name := range evictedNames {
			if !stillUsed[name] {
				_ = os.Remove(filepath.Join(baseDir, "blobs", name))
			}
		}
	}()
}

func firstNonEmptyLine(s string, limit int) string {
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			runes := []rune(trimmed)
			if len(runes) > limit {
				return string(runes[:limit]) + "…"
			}
			return trimmed
		}
	}
	return "(whitespace)"
}

// Flush waits for any in-flight asynchronous clipboard index saves to complete.
func (s *ClipboardStore) Flush() {
	if s != nil {
		s.wg.Wait()
	}
}
