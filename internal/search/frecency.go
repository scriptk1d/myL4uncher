package search

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// FrecencyEntry stores usage count and last activation timestamp for an item.
type FrecencyEntry struct {
	Count    int     `json:"count"`
	Score    float64 `json:"score"`
	LastUnix int64   `json:"last_unix"`
}

// FrecencyTracker tracks exponentially time-decayed usage frequency so the
// items a user launches most recently and frequently rank higher.
type FrecencyTracker struct {
	mu       sync.RWMutex
	writeMu  sync.Mutex
	wg       sync.WaitGroup
	hasItems atomic.Bool
	path     string
	entries  map[string]FrecencyEntry
}

const halfLifeSeconds = 72 * 3600.0 // 3-day half-life

// NewFrecencyTracker loads or initializes a frecency store at filePath.
// Pass an empty filePath for an in-memory tracker (e.g. unit tests).
func NewFrecencyTracker(filePath string) *FrecencyTracker {
	ft := &FrecencyTracker{
		path:    filePath,
		entries: make(map[string]FrecencyEntry),
	}
	if filePath != "" {
		if data, err := os.ReadFile(filePath); err == nil {
			_ = json.Unmarshal(data, &ft.entries)
		}
	}
	ft.hasItems.Store(len(ft.entries) > 0)
	return ft
}

// Record updates the decayed usage weight of id and persists asynchronously.
func (f *FrecencyTracker) Record(id string) {
	if id == "" {
		return
	}
	now := time.Now().Unix()
	f.mu.Lock()
	cur := f.entries[id]
	decayed := decayedScore(cur, now) + 1.0
	f.entries[id] = FrecencyEntry{
		Count:    cur.Count + 1,
		Score:    decayed,
		LastUnix: now,
	}
	f.hasItems.Store(true)
	path := f.path
	f.mu.Unlock()

	if path != "" {
		f.wg.Add(1)
		go func() {
			defer f.wg.Done()
			f.writeMu.Lock()
			defer f.writeMu.Unlock()
			f.mu.RLock()
			snap := f.snapshotBytesLocked()
			f.mu.RUnlock()
			if len(snap) > 0 {
				_ = atomicWrite(path, snap)
			}
		}()
	}
}

// Boost returns an additive score bonus in [0..140] for id at the current time.
func (f *FrecencyTracker) Boost(id string) int {
	if f == nil || id == "" || !f.hasItems.Load() {
		return 0
	}
	return f.BoostAt(id, time.Now().Unix())
}

// BoostAt evaluates the additive score bonus in [0..140] for id at a caller-supplied Unix timestamp,
// avoiding repeated time.Now() calls across hundreds of candidates in a single search pass.
func (f *FrecencyTracker) BoostAt(id string, nowUnix int64) int {
	if f == nil || id == "" || !f.hasItems.Load() {
		return 0
	}
	f.mu.RLock()
	entry, ok := f.entries[id]
	f.mu.RUnlock()
	if !ok {
		return 0
	}
	s := decayedScore(entry, nowUnix)
	if s <= 0 {
		return 0
	}
	boost := int(math.Round(36.0 * math.Log1p(s)))
	return min(140, max(0, boost))
}

// RecentIDs returns up to limit item IDs ordered by highest current decayed score.
func (f *FrecencyTracker) RecentIDs(limit int) []string {
	if f == nil || limit <= 0 || !f.hasItems.Load() {
		return nil
	}
	now := time.Now().Unix()
	type pair struct {
		id    string
		score float64
	}
	f.mu.RLock()
	list := make([]pair, 0, len(f.entries))
	for k, v := range f.entries {
		if s := decayedScore(v, now); s > 0.05 {
			list = append(list, pair{id: k, score: s})
		}
	}
	f.mu.RUnlock()

	slices.SortFunc(list, func(a, b pair) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})
	if len(list) > limit {
		list = list[:limit]
	}
	out := make([]string, len(list))
	for i, p := range list {
		out[i] = p.id
	}
	return out
}

// Flush waits for any in-flight asynchronous persistence writes to complete.
func (f *FrecencyTracker) Flush() {
	if f != nil {
		f.wg.Wait()
	}
}

// Reset clears all recorded frecency history.
func (f *FrecencyTracker) Reset() error {
	f.writeMu.Lock()
	defer f.writeMu.Unlock()
	f.mu.Lock()
	f.entries = make(map[string]FrecencyEntry)
	f.hasItems.Store(false)
	path := f.path
	f.mu.Unlock()
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func decayedScore(e FrecencyEntry, nowUnix int64) float64 {
	if e.Score <= 0 || e.LastUnix <= 0 {
		return 0
	}
	age := float64(max(0, nowUnix-e.LastUnix))
	factor := math.Exp(-math.Ln2 * age / halfLifeSeconds)
	return e.Score * factor
}

func (f *FrecencyTracker) snapshotBytesLocked() []byte {
	data, err := json.MarshalIndent(f.entries, "", "  ")
	if err != nil {
		return nil
	}
	return data
}

func atomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".frecency-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
