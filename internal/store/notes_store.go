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
	mu   sync.RWMutex
	path string
	tabs []NoteTab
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
	snap, _ := json.MarshalIndent(s.tabs, "", "  ")
	path := s.path
	s.mu.Unlock()

	if path != "" && len(snap) > 0 {
		go func() { _ = WriteFileAtomic(path, snap) }()
	}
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
	snap, _ := json.MarshalIndent(s.tabs, "", "  ")
	path := s.path
	s.mu.Unlock()

	if path != "" && len(snap) > 0 {
		go func() { _ = WriteFileAtomic(path, snap) }()
	}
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
	snap, _ := json.MarshalIndent(s.tabs, "", "  ")
	path := s.path
	s.mu.Unlock()

	if path != "" && len(snap) > 0 {
		go func() { _ = WriteFileAtomic(path, snap) }()
	}
	return out
}
