package store

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// NoteTab represents one persistent scratchpad document.
type NoteTab struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Language  string `json:"language"` // e.g. "markdown", "json", "go", "plain"
	UpdatedAt int64  `json:"updated_at"`
}

// NotesStore manages persistent multi-tab scratchpad notes.
type NotesStore struct {
	mu      sync.RWMutex
	writeMu sync.Mutex
	wg      sync.WaitGroup
	path    string
	tabs    []NoteTab
}

// NewNotesStore loads notes from filePath or seeds a default welcome scratchpad.
func NewNotesStore(filePath string) *NotesStore {
	ns := &NotesStore{path: filePath}
	if filePath != "" {
		if data, err := os.ReadFile(filePath); err == nil {
			_ = json.Unmarshal(data, &ns.tabs)
		}
	}
	if len(ns.tabs) == 0 {
		ns.tabs = []NoteTab{
			{
				ID:       "note-1",
				Title:    "Scratchpad",
				Language: "markdown",
				Content: "# Quick Scratchpad\n\n" +
					"- Press **Cmd/Ctrl + D** in the launcher to detach this scratchpad as a standalone sticky window.\n" +
					"- Edits are saved automatically to your local user data directory.\n" +
					"- Switch between Markdown preview and code editing at any time.\n",
				UpdatedAt: time.Now().Unix(),
			},
		}
	}
	return ns
}

// Tabs returns a copy of all scratchpad tabs.
func (s *NotesStore) Tabs() []NoteTab {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.tabs)
}

func (s *NotesStore) persistAsync() {
	if s.path == "" {
		return
	}
	path := s.path
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		s.mu.RLock()
		snap, err := json.MarshalIndent(s.tabs, "", "  ")
		s.mu.RUnlock()
		if err == nil && len(snap) > 0 {
			_ = WriteFileAtomic(path, snap)
		}
	}()
}

// SaveTab updates or appends tab and persists to disk.
func (s *NotesStore) SaveTab(tab NoteTab) {
	tab.UpdatedAt = time.Now().Unix()
	if strings.TrimSpace(tab.Title) == "" {
		tab.Title = "Untitled"
	}
	s.mu.Lock()
	idx := slices.IndexFunc(s.tabs, func(t NoteTab) bool { return t.ID == tab.ID })
	if idx >= 0 {
		s.tabs[idx] = tab
	} else {
		s.tabs = append(s.tabs, tab)
	}
	s.mu.Unlock()
	s.persistAsync()
}

// CreateTab creates and persists a new scratchpad tab with optional initial text.
func (s *NotesStore) CreateTab(title, content string) NoteTab {
	s.mu.Lock()
	id := fmt.Sprintf("note-%d", time.Now().UnixNano())
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("Note %d", len(s.tabs)+1)
	}
	tab := NoteTab{
		ID:        id,
		Title:     title,
		Content:   content,
		Language:  "markdown",
		UpdatedAt: time.Now().Unix(),
	}
	s.tabs = append(s.tabs, tab)
	s.mu.Unlock()
	s.persistAsync()
	return tab
}

// DeleteTab removes a tab by id, keeping at least one scratchpad tab alive.
func (s *NotesStore) DeleteTab(id string) []NoteTab {
	s.mu.Lock()
	if idx := slices.IndexFunc(s.tabs, func(t NoteTab) bool { return t.ID == id }); idx >= 0 {
		s.tabs = slices.Delete(s.tabs, idx, idx+1)
	}
	if len(s.tabs) == 0 {
		s.tabs = []NoteTab{{
			ID:        fmt.Sprintf("note-%d", time.Now().UnixNano()),
			Title:     "Scratchpad",
			Language:  "markdown",
			UpdatedAt: time.Now().Unix(),
		}}
	}
	out := slices.Clone(s.tabs)
	s.mu.Unlock()
	s.persistAsync()
	return out
}

// Flush waits for any in-flight asynchronous note saves to complete.
func (s *NotesStore) Flush() {
	if s != nil {
		s.wg.Wait()
	}
}
