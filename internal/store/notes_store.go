package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/pbkdf2"
)

const (
	encryptedNoteMagic     = "MYL4NOTE1"
	encryptedNoteVersion   = 1
	encryptedNoteKDF       = "pbkdf2-sha256"
	encryptedNoteKDFIters  = 210000
	encryptedNoteSaltBytes = 16
	encryptedNoteExt       = ".md.enc"
	markdownNoteExt        = ".md"
)

type encryptedNoteEnvelope struct {
	Magic      string `json:"magic"`
	Version    int    `json:"version"`
	KDF        string `json:"kdf"`
	Iterations int    `json:"iterations"`
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// NoteItem represents a Markdown or encrypted Markdown note file inside the hierarchical notes directory.
type NoteItem struct {
	RelPath   string `json:"rel_path"` // slash-normalized path relative to rootDir (e.g. "Work/weekly.md" or "Secret/keys.md.enc")
	Folder    string `json:"folder"`   // slash-normalized parent folder ("" for root)
	Title     string `json:"title"`    // base filename without .md or .md.enc
	Content   string `json:"content"`  // loaded Markdown plaintext (empty while Encrypted && !Unlocked)
	Encrypted bool   `json:"encrypted"`
	Unlocked  bool   `json:"unlocked"`
	UpdatedAt int64  `json:"updated_at"`
}

// NoteTab preserves legacy API compatibility while backing onto native Markdown files.
type NoteTab struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Language  string `json:"language"`
	UpdatedAt int64  `json:"updated_at"`
}

type unlockedNoteSession struct {
	key       [32]byte
	salt      []byte
	iters     int
	plaintext string
}

// NotesStore manages native hierarchical Markdown (.md) and encrypted (.md.enc) notes on disk,
// with category folders, per-note AES-256-GCM encryption, and reserved OSS synchronization hooks.
type NotesStore struct {
	mu          sync.RWMutex
	writeMu     sync.Mutex
	wg          sync.WaitGroup
	rootDir     string
	legacyJSON  string
	folders     []string // sorted slash-normalized relative folder paths (e.g. "Work", "Work/Projects")
	notes       []NoteItem
	unlocked    map[string]unlockedNoteSession // relPath -> unlocked session key + plaintext
	ossDriver   NotesOSSSyncDriver
	lastSyncMsg string
}

// NewNotesStore initializes a native file-tree Markdown notes store.
// If rootOrLegacyPath ends in ".json", native notes are stored in a sibling "notes" directory
// and any legacy notes.json tabs are migrated automatically on first launch.
func NewNotesStore(rootOrLegacyPath string) *NotesStore {
	var rootDir, legacyJSON string
	trimmed := strings.TrimSpace(rootOrLegacyPath)
	if trimmed != "" {
		if strings.HasSuffix(strings.ToLower(trimmed), ".json") {
			legacyJSON = trimmed
			rootDir = filepath.Join(filepath.Dir(trimmed), "notes")
		} else {
			rootDir = trimmed
		}
	}

	ns := &NotesStore{
		rootDir:    rootDir,
		legacyJSON: legacyJSON,
		unlocked:   map[string]unlockedNoteSession{},
	}

	if rootDir != "" {
		_ = os.MkdirAll(rootDir, 0o755)
		ns.migrateLegacyJSONIfNeeded()
		ns.Rescan()
	}

	ns.mu.Lock()
	empty := len(ns.notes) == 0
	ns.mu.Unlock()

	if empty {
		welcome := "# 随手记 (Markdown Notes)\n\n" +
			"- 左侧支持多级分类文件夹树管理，所有笔记以原生 `.md` 文件直接落盘。\n" +
			"- 编辑器已禁用括号与反引号自动补全，可直接顺畅输入 ```` ``` ```` 代码块。\n" +
			"- 支持单篇笔记 **AES-256-GCM 密码加密存储**（`.md.enc`）以及窗口自由缩放与 **常显示（置顶）**。\n"
		_, _ = ns.CreateNote("", "Scratchpad", welcome)
	}
	return ns
}

// RootDir returns the active local directory where native .md and .md.enc files are stored.
func (s *NotesStore) RootDir() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rootDir
}

// SetRootDir switches the active notes root directory and rescans its folder/file tree.
func (s *NotesStore) SetRootDir(dir string) error {
	clean := strings.TrimSpace(dir)
	if clean == "" {
		return errors.New("notes directory cannot be empty")
	}
	if err := os.MkdirAll(clean, 0o755); err != nil {
		return err
	}
	s.mu.Lock()
	s.rootDir = clean
	s.unlocked = map[string]unlockedNoteSession{}
	s.mu.Unlock()
	s.Rescan()
	return nil
}

func (s *NotesStore) migrateLegacyJSONIfNeeded() {
	if s.legacyJSON == "" || s.rootDir == "" {
		return
	}
	entries, err := os.ReadDir(s.rootDir)
	if err == nil && len(entries) > 0 {
		return
	}
	raw, err := os.ReadFile(s.legacyJSON)
	if err != nil || len(raw) == 0 {
		return
	}
	var legacyTabs []NoteTab
	if err := json.Unmarshal(raw, &legacyTabs); err != nil || len(legacyTabs) == 0 {
		return
	}
	used := map[string]bool{}
	for i, t := range legacyTabs {
		title := sanitizeNoteSegment(t.Title)
		if title == "" {
			title = fmt.Sprintf("Note-%d", i+1)
		}
		candidate := title
		for seq := 2; used[strings.ToLower(candidate)]; seq++ {
			candidate = fmt.Sprintf("%s-%d", title, seq)
		}
		used[strings.ToLower(candidate)] = true
		full := filepath.Join(s.rootDir, candidate+markdownNoteExt)
		_ = WriteFileAtomic(full, []byte(t.Content))
	}
}

// Rescan walks rootDir and refreshes all category folders and .md / .md.enc notes.
func (s *NotesStore) Rescan() {
	s.mu.RLock()
	root := s.rootDir
	s.mu.RUnlock()
	if root == "" {
		return
	}

	var folders []string
	var notes []NoteItem

	_ = filepath.WalkDir(root, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if fullPath == root {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		relOS, err := filepath.Rel(root, fullPath)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(relOS)

		if d.IsDir() {
			folders = append(folders, relSlash)
			return nil
		}

		lower := strings.ToLower(name)
		isEnc := strings.HasSuffix(lower, encryptedNoteExt)
		isMD := !isEnc && strings.HasSuffix(lower, markdownNoteExt)
		if !isEnc && !isMD {
			return nil
		}

		info, err := d.Info()
		var modUnix int64
		if err == nil {
			modUnix = info.ModTime().Unix()
		} else {
			modUnix = time.Now().Unix()
		}

		folderSlash := path.Dir(relSlash)
		if folderSlash == "." {
			folderSlash = ""
		}

		var title, content string
		if isEnc {
			title = name[:len(name)-len(encryptedNoteExt)]
		} else {
			title = name[:len(name)-len(markdownNoteExt)]
			if data, rErr := os.ReadFile(fullPath); rErr == nil {
				content = string(data)
			}
		}

		notes = append(notes, NoteItem{
			RelPath:   relSlash,
			Folder:    folderSlash,
			Title:     title,
			Content:   content,
			Encrypted: isEnc,
			UpdatedAt: modUnix,
		})
		return nil
	})

	slices.SortFunc(folders, func(a, b string) int {
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	slices.SortFunc(notes, func(a, b NoteItem) int {
		if c := strings.Compare(strings.ToLower(a.Folder), strings.ToLower(b.Folder)); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})

	s.mu.Lock()
	for i := range notes {
		if notes[i].Encrypted {
			if sess, ok := s.unlocked[notes[i].RelPath]; ok {
				notes[i].Unlocked = true
				notes[i].Content = sess.plaintext
			}
		}
	}
	s.folders = folders
	s.notes = notes
	s.mu.Unlock()
}

// Folders returns sorted slash-normalized category folder paths relative to RootDir.
func (s *NotesStore) Folders() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.folders)
}

// Notes returns all indexed NoteItems sorted by folder and title.
func (s *NotesStore) Notes() []NoteItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.notes)
}

// GetNote looks up a single NoteItem by its slash-normalized relative path.
func (s *NotesStore) GetNote(relPath string) (NoteItem, bool) {
	norm := normalizeRelSlash(relPath)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, n := range s.notes {
		if n.RelPath == norm {
			return n, true
		}
	}
	return NoteItem{}, false
}

// CreateFolder creates a new category directory (supports nested paths like "Work/FPGA").
func (s *NotesStore) CreateFolder(relFolder string) (string, error) {
	cleanRel, err := sanitizeRelFolderPath(relFolder)
	if err != nil || cleanRel == "" {
		return "", errors.New("invalid folder name")
	}
	s.mu.Lock()
	root := s.rootDir
	if root != "" {
		full, cErr := s.confineOSPathLocked(cleanRel)
		if cErr != nil {
			s.mu.Unlock()
			return "", cErr
		}
		if mErr := os.MkdirAll(full, 0o755); mErr != nil {
			s.mu.Unlock()
			return "", mErr
		}
	}
	if !slices.Contains(s.folders, cleanRel) {
		// Also register any intermediate parent folders.
		parts := strings.Split(cleanRel, "/")
		for i := 1; i <= len(parts); i++ {
			sub := strings.Join(parts[:i], "/")
			if !slices.Contains(s.folders, sub) {
				s.folders = append(s.folders, sub)
			}
		}
		slices.SortFunc(s.folders, func(a, b string) int {
			return strings.Compare(strings.ToLower(a), strings.ToLower(b))
		})
	}
	s.mu.Unlock()
	return cleanRel, nil
}

// RenameFolder renames a category folder and updates all descendant folder/note paths.
func (s *NotesStore) RenameFolder(oldRel, newName string) (string, error) {
	cleanOld, err := sanitizeRelFolderPath(oldRel)
	if err != nil || cleanOld == "" {
		return "", errors.New("invalid source folder")
	}
	seg := sanitizeNoteSegment(newName)
	if seg == "" {
		return "", errors.New("invalid new folder name")
	}
	parent := path.Dir(cleanOld)
	var cleanNew string
	if parent == "." || parent == "" {
		cleanNew = seg
	} else {
		cleanNew = parent + "/" + seg
	}
	if cleanNew == cleanOld {
		return cleanOld, nil
	}

	s.mu.Lock()
	if s.rootDir != "" {
		srcOS, err1 := s.confineOSPathLocked(cleanOld)
		dstOS, err2 := s.confineOSPathLocked(cleanNew)
		if err1 != nil || err2 != nil {
			s.mu.Unlock()
			return "", errors.New("invalid folder path")
		}
		if _, statErr := os.Stat(dstOS); statErr == nil {
			s.mu.Unlock()
			return "", errors.New("target folder already exists")
		}
		if rErr := os.Rename(srcOS, dstOS); rErr != nil {
			s.mu.Unlock()
			return "", rErr
		}
	}
	// Remap unlocked session keys under cleanOld.
	nextUnlocked := make(map[string]unlockedNoteSession, len(s.unlocked))
	for k, v := range s.unlocked {
		if strings.HasPrefix(k, cleanOld+"/") {
			nextUnlocked[cleanNew+k[len(cleanOld):]] = v
		} else {
			nextUnlocked[k] = v
		}
	}
	s.unlocked = nextUnlocked
	s.mu.Unlock()

	s.Rescan()
	return cleanNew, nil
}

// DeleteFolder removes a category folder and any notes inside it.
func (s *NotesStore) DeleteFolder(relFolder string) error {
	cleanRel, err := sanitizeRelFolderPath(relFolder)
	if err != nil || cleanRel == "" {
		return errors.New("cannot delete root folder")
	}
	s.mu.Lock()
	if s.rootDir != "" {
		full, cErr := s.confineOSPathLocked(cleanRel)
		if cErr != nil {
			s.mu.Unlock()
			return cErr
		}
		if rErr := os.RemoveAll(full); rErr != nil {
			s.mu.Unlock()
			return rErr
		}
	}
	for k := range s.unlocked {
		if strings.HasPrefix(k, cleanRel+"/") {
			delete(s.unlocked, k)
		}
	}
	s.mu.Unlock()
	s.Rescan()
	s.ensureAtLeastOneNote()
	return nil
}

// CreateNote creates a new native .md file in folder ("" for root) with unique naming.
func (s *NotesStore) CreateNote(folder, title, content string) (NoteItem, error) {
	var cleanFolder string
	if strings.TrimSpace(folder) != "" {
		var err error
		cleanFolder, err = sanitizeRelFolderPath(folder)
		if err != nil {
			return NoteItem{}, err
		}
	}
	baseTitle := sanitizeNoteSegment(title)
	s.mu.Lock()
	if baseTitle == "" {
		baseTitle = fmt.Sprintf("Note-%d", len(s.notes)+1)
	}
	finalTitle := baseTitle
	for seq := 2; s.noteExistsLocked(cleanFolder, finalTitle); seq++ {
		finalTitle = fmt.Sprintf("%s-%d", baseTitle, seq)
	}

	relSlash := finalTitle + markdownNoteExt
	if cleanFolder != "" {
		relSlash = cleanFolder + "/" + relSlash
		if !slices.Contains(s.folders, cleanFolder) {
			s.folders = append(s.folders, cleanFolder)
			slices.SortFunc(s.folders, func(a, b string) int {
				return strings.Compare(strings.ToLower(a), strings.ToLower(b))
			})
		}
	}

	now := time.Now().Unix()
	item := NoteItem{
		RelPath:   relSlash,
		Folder:    cleanFolder,
		Title:     finalTitle,
		Content:   content,
		Encrypted: false,
		Unlocked:  false,
		UpdatedAt: now,
	}

	if s.rootDir != "" {
		full, err := s.confineOSPathLocked(relSlash)
		if err != nil {
			s.mu.Unlock()
			return NoteItem{}, err
		}
		if wErr := WriteFileAtomic(full, []byte(content)); wErr != nil {
			s.mu.Unlock()
			return NoteItem{}, wErr
		}
	}

	s.notes = append(s.notes, item)
	s.sortNotesLocked()
	s.mu.Unlock()
	return item, nil
}

// SaveNoteContent updates a note's Markdown text and persists it atomically (.md or encrypted .md.enc).
func (s *NotesStore) SaveNoteContent(relPath, content string) error {
	norm := normalizeRelSlash(relPath)
	s.mu.Lock()
	idx := slices.IndexFunc(s.notes, func(n NoteItem) bool { return n.RelPath == norm })
	if idx < 0 {
		s.mu.Unlock()
		return errors.New("note not found")
	}
	item := s.notes[idx]
	if item.Encrypted {
		sess, ok := s.unlocked[norm]
		if !ok {
			s.mu.Unlock()
			return errors.New("encrypted note is locked")
		}
		sess.plaintext = content
		s.unlocked[norm] = sess
		item.Content = content
		item.Unlocked = true
		item.UpdatedAt = time.Now().Unix()
		s.notes[idx] = item
		root := s.rootDir
		s.mu.Unlock()

		if root != "" {
			envBytes, err := sealNoteWithKey(sess.key, sess.salt, sess.iters, []byte(content))
			if err != nil {
				return err
			}
			s.scheduleDiskWrite(norm, envBytes)
		}
		return nil
	}

	item.Content = content
	item.UpdatedAt = time.Now().Unix()
	s.notes[idx] = item
	root := s.rootDir
	s.mu.Unlock()

	if root != "" {
		s.scheduleDiskWrite(norm, []byte(content))
	}
	return nil
}

func (s *NotesStore) scheduleDiskWrite(relSlash string, payload []byte) {
	s.mu.RLock()
	full, err := s.confineOSPathLocked(relSlash)
	s.mu.RUnlock()
	if err != nil || full == "" {
		return
	}
	dataCopy := append([]byte(nil), payload...)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		s.mu.RLock()
		exists := slices.IndexFunc(s.notes, func(n NoteItem) bool { return n.RelPath == relSlash }) >= 0
		curFull, cErr := s.confineOSPathLocked(relSlash)
		s.mu.RUnlock()
		if !exists || cErr != nil || curFull != full {
			return
		}
		_ = WriteFileAtomic(full, dataCopy)
	}()
}

// RenameOrMoveNote renames a note and/or moves it into targetFolder ("" for root).
func (s *NotesStore) RenameOrMoveNote(oldRelPath, targetFolder, newTitle string) (NoteItem, error) {
	s.Flush()
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	normOld := normalizeRelSlash(oldRelPath)
	var cleanFolder string
	if strings.TrimSpace(targetFolder) != "" {
		var err error
		cleanFolder, err = sanitizeRelFolderPath(targetFolder)
		if err != nil {
			return NoteItem{}, err
		}
	}

	s.mu.Lock()
	idx := slices.IndexFunc(s.notes, func(n NoteItem) bool { return n.RelPath == normOld })
	if idx < 0 {
		s.mu.Unlock()
		return NoteItem{}, errors.New("note not found")
	}
	cur := s.notes[idx]
	cleanTitle := sanitizeNoteSegment(newTitle)
	if cleanTitle == "" {
		cleanTitle = cur.Title
	}
	ext := markdownNoteExt
	if cur.Encrypted {
		ext = encryptedNoteExt
	}
	newRel := cleanTitle + ext
	if cleanFolder != "" {
		newRel = cleanFolder + "/" + newRel
	}
	if newRel == normOld {
		s.mu.Unlock()
		return cur, nil
	}
	if !strings.EqualFold(newRel, normOld) && s.relExistsLocked(newRel) {
		s.mu.Unlock()
		return NoteItem{}, errors.New("a note with that name already exists in target folder")
	}

	if s.rootDir != "" {
		srcOS, err1 := s.confineOSPathLocked(normOld)
		dstOS, err2 := s.confineOSPathLocked(newRel)
		if err1 != nil || err2 != nil {
			s.mu.Unlock()
			return NoteItem{}, errors.New("invalid note path")
		}
		if err := os.MkdirAll(filepath.Dir(dstOS), 0o755); err != nil {
			s.mu.Unlock()
			return NoteItem{}, err
		}
		if err := os.Rename(srcOS, dstOS); err != nil {
			s.mu.Unlock()
			return NoteItem{}, err
		}
	}

	if cleanFolder != "" && !slices.Contains(s.folders, cleanFolder) {
		s.folders = append(s.folders, cleanFolder)
		slices.SortFunc(s.folders, func(a, b string) int {
			return strings.Compare(strings.ToLower(a), strings.ToLower(b))
		})
	}
	if sess, ok := s.unlocked[normOld]; ok {
		delete(s.unlocked, normOld)
		s.unlocked[newRel] = sess
	}

	cur.RelPath = newRel
	cur.Folder = cleanFolder
	cur.Title = cleanTitle
	cur.UpdatedAt = time.Now().Unix()
	s.notes[idx] = cur
	s.sortNotesLocked()
	s.mu.Unlock()
	return cur, nil
}

// DeleteNote deletes a note from disk and ensures at least one note remains available.
func (s *NotesStore) DeleteNote(relPath string) []NoteItem {
	s.Flush()
	s.writeMu.Lock()
	norm := normalizeRelSlash(relPath)
	s.mu.Lock()
	if idx := slices.IndexFunc(s.notes, func(n NoteItem) bool { return n.RelPath == norm }); idx >= 0 {
		if s.rootDir != "" {
			if full, err := s.confineOSPathLocked(norm); err == nil {
				_ = os.Remove(full)
			}
		}
		delete(s.unlocked, norm)
		s.notes = slices.Delete(s.notes, idx, idx+1)
	}
	s.mu.Unlock()
	s.writeMu.Unlock()
	s.ensureAtLeastOneNote()
	return s.Notes()
}

func (s *NotesStore) ensureAtLeastOneNote() {
	s.mu.RLock()
	n := len(s.notes)
	s.mu.RUnlock()
	if n == 0 {
		_, _ = s.CreateNote("", "Scratchpad", "")
	}
}

// EncryptNote converts a plaintext .md note into an AES-256-GCM encrypted .md.enc note and removes the plaintext file.
func (s *NotesStore) EncryptNote(relPath, password string) (NoteItem, error) {
	s.Flush()
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if len(password) == 0 {
		return NoteItem{}, errors.New("encryption password cannot be empty")
	}
	norm := normalizeRelSlash(relPath)

	s.mu.Lock()
	idx := slices.IndexFunc(s.notes, func(n NoteItem) bool { return n.RelPath == norm })
	if idx < 0 {
		s.mu.Unlock()
		return NoteItem{}, errors.New("note not found")
	}
	cur := s.notes[idx]
	if cur.Encrypted && !cur.Unlocked {
		s.mu.Unlock()
		return NoteItem{}, errors.New("unlock note before changing password")
	}

	plaintext := cur.Content
	salt := make([]byte, encryptedNoteSaltBytes)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		s.mu.Unlock()
		return NoteItem{}, err
	}
	key := deriveNoteKey(password, salt, encryptedNoteKDFIters)
	envBytes, err := sealNoteWithKey(key, salt, encryptedNoteKDFIters, []byte(plaintext))
	if err != nil {
		s.mu.Unlock()
		return NoteItem{}, err
	}

	newRel := cur.Title + encryptedNoteExt
	if cur.Folder != "" {
		newRel = cur.Folder + "/" + newRel
	}

	if s.rootDir != "" {
		newFull, cErr := s.confineOSPathLocked(newRel)
		if cErr != nil {
			s.mu.Unlock()
			return NoteItem{}, cErr
		}
		if wErr := WriteFileAtomic(newFull, envBytes); wErr != nil {
			s.mu.Unlock()
			return NoteItem{}, wErr
		}
		if newRel != norm {
			if oldFull, oErr := s.confineOSPathLocked(norm); oErr == nil {
				_ = os.Remove(oldFull)
			}
		}
	}

	delete(s.unlocked, norm)
	s.unlocked[newRel] = unlockedNoteSession{
		key:       key,
		salt:      salt,
		iters:     encryptedNoteKDFIters,
		plaintext: plaintext,
	}

	cur.RelPath = newRel
	cur.Encrypted = true
	cur.Unlocked = true
	cur.UpdatedAt = time.Now().Unix()
	s.notes[idx] = cur
	s.sortNotesLocked()
	s.mu.Unlock()
	return cur, nil
}

// UnlockNote decrypts an encrypted .md.enc note in memory using password.
func (s *NotesStore) UnlockNote(relPath, password string) (NoteItem, error) {
	norm := normalizeRelSlash(relPath)
	s.mu.Lock()
	idx := slices.IndexFunc(s.notes, func(n NoteItem) bool { return n.RelPath == norm })
	if idx < 0 {
		s.mu.Unlock()
		return NoteItem{}, errors.New("note not found")
	}
	cur := s.notes[idx]
	if !cur.Encrypted {
		s.mu.Unlock()
		return cur, nil
	}
	if s.rootDir == "" {
		s.mu.Unlock()
		return NoteItem{}, errors.New("notes directory unavailable")
	}
	full, err := s.confineOSPathLocked(norm)
	s.mu.Unlock()
	if err != nil {
		return NoteItem{}, err
	}

	raw, err := os.ReadFile(full)
	if err != nil {
		return NoteItem{}, err
	}
	plainBytes, key, salt, iters, err := openEncryptedNoteEnvelope(raw, password)
	if err != nil {
		return NoteItem{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	idx = slices.IndexFunc(s.notes, func(n NoteItem) bool { return n.RelPath == norm })
	if idx < 0 {
		return NoteItem{}, errors.New("note not found")
	}
	plainStr := string(plainBytes)
	s.unlocked[norm] = unlockedNoteSession{
		key:       key,
		salt:      salt,
		iters:     iters,
		plaintext: plainStr,
	}
	s.notes[idx].Unlocked = true
	s.notes[idx].Content = plainStr
	return s.notes[idx], nil
}

// LockNote clears the in-memory decrypted plaintext and key for an encrypted note.
func (s *NotesStore) LockNote(relPath string) (NoteItem, bool) {
	s.Flush()
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	norm := normalizeRelSlash(relPath)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.unlocked, norm)
	idx := slices.IndexFunc(s.notes, func(n NoteItem) bool { return n.RelPath == norm })
	if idx < 0 {
		return NoteItem{}, false
	}
	if s.notes[idx].Encrypted {
		s.notes[idx].Unlocked = false
		s.notes[idx].Content = ""
	}
	return s.notes[idx], true
}

// DecryptNoteToPlain removes encryption from an unlocked (or password-verified) .md.enc note and writes a native .md file.
func (s *NotesStore) DecryptNoteToPlain(relPath, password string) (NoteItem, error) {
	s.Flush()
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	norm := normalizeRelSlash(relPath)
	item, ok := s.GetNote(norm)
	if !ok {
		return NoteItem{}, errors.New("note not found")
	}
	if !item.Encrypted {
		return item, nil
	}
	if !item.Unlocked {
		var err error
		item, err = s.UnlockNote(norm, password)
		if err != nil {
			return NoteItem{}, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	idx := slices.IndexFunc(s.notes, func(n NoteItem) bool { return n.RelPath == norm })
	if idx < 0 {
		return NoteItem{}, errors.New("note not found")
	}
	cur := s.notes[idx]
	plainRel := cur.Title + markdownNoteExt
	if cur.Folder != "" {
		plainRel = cur.Folder + "/" + plainRel
	}
	if s.rootDir != "" {
		plainFull, cErr := s.confineOSPathLocked(plainRel)
		if cErr != nil {
			return NoteItem{}, cErr
		}
		if wErr := WriteFileAtomic(plainFull, []byte(cur.Content)); wErr != nil {
			return NoteItem{}, wErr
		}
		if oldFull, oErr := s.confineOSPathLocked(norm); oErr == nil && plainRel != norm {
			_ = os.Remove(oldFull)
		}
	}
	delete(s.unlocked, norm)
	cur.RelPath = plainRel
	cur.Encrypted = false
	cur.Unlocked = false
	cur.UpdatedAt = time.Now().Unix()
	s.notes[idx] = cur
	s.sortNotesLocked()
	return cur, nil
}

// SyncWithOSS invokes the configured NotesOSSSyncDriver against RootDir and rescans local files.
func (s *NotesStore) SyncWithOSS(ctx context.Context, cfg OSSSyncConfig) (OSSSyncReport, error) {
	s.Flush()
	if err := ValidateOSSSyncConfig(cfg); err != nil {
		return OSSSyncReport{}, err
	}
	s.mu.RLock()
	drv := s.ossDriver
	root := s.rootDir
	s.mu.RUnlock()
	if drv == nil {
		drv = CurrentOSSSyncDriver()
	}
	if drv == nil {
		return OSSSyncReport{}, ErrOSSDriverNotBound
	}
	rep, err := drv.SyncNotes(ctx, cfg, root)
	if err == nil {
		s.Rescan()
	}
	return rep, err
}

// SetOSSSyncDriver attaches a store-specific NotesOSSSyncDriver override.
func (s *NotesStore) SetOSSSyncDriver(drv NotesOSSSyncDriver) {
	s.mu.Lock()
	s.ossDriver = drv
	s.mu.Unlock()
}

// Legacy adapter methods (Tabs / CreateTab / SaveTab / DeleteTab) for backward compatibility.

func (s *NotesStore) Tabs() []NoteTab {
	items := s.Notes()
	out := make([]NoteTab, 0, len(items))
	for _, it := range items {
		out = append(out, NoteTab{
			ID:        it.RelPath,
			Title:     it.Title,
			Content:   it.Content,
			Language:  "markdown",
			UpdatedAt: it.UpdatedAt,
		})
	}
	return out
}

func (s *NotesStore) CreateTab(title, content string) NoteTab {
	it, _ := s.CreateNote("", title, content)
	return NoteTab{
		ID:        it.RelPath,
		Title:     it.Title,
		Content:   it.Content,
		Language:  "markdown",
		UpdatedAt: it.UpdatedAt,
	}
}

func (s *NotesStore) SaveTab(tab NoteTab) {
	if tab.ID != "" {
		_ = s.SaveNoteContent(tab.ID, tab.Content)
	}
}

func (s *NotesStore) DeleteTab(id string) []NoteTab {
	_ = s.DeleteNote(id)
	return s.Tabs()
}

// Flush waits for any in-flight asynchronous note writes to finish.
func (s *NotesStore) Flush() {
	if s != nil {
		s.wg.Wait()
	}
}

// Cryptographic helpers (AES-256-GCM + PBKDF2-SHA256 with authenticated envelope header).

func noteEnvelopeAAD(version int, kdf string, iters int) []byte {
	return []byte(fmt.Sprintf("%s:v%d:%s:%d", encryptedNoteMagic, version, kdf, iters))
}

func deriveNoteKey(password string, salt []byte, iters int) [32]byte {
	dk := pbkdf2.Key([]byte(password), salt, iters, 32, sha256.New)
	var out [32]byte
	copy(out[:], dk)
	return out
}

func sealNoteWithKey(key [32]byte, salt []byte, iters int, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	aad := noteEnvelopeAAD(encryptedNoteVersion, encryptedNoteKDF, iters)
	ct := gcm.Seal(nil, nonce, plaintext, aad)
	env := encryptedNoteEnvelope{
		Magic:      encryptedNoteMagic,
		Version:    encryptedNoteVersion,
		KDF:        encryptedNoteKDF,
		Iterations: iters,
		Salt:       base64.StdEncoding.EncodeToString(salt),
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ct),
	}
	return json.MarshalIndent(env, "", "  ")
}

func openEncryptedNoteEnvelope(raw []byte, password string) (plaintext []byte, key [32]byte, salt []byte, iters int, err error) {
	var env encryptedNoteEnvelope
	if uErr := json.Unmarshal(raw, &env); uErr != nil {
		return nil, key, nil, 0, errors.New("corrupted encrypted note envelope")
	}
	if env.Magic != encryptedNoteMagic || env.Version != encryptedNoteVersion || env.KDF != encryptedNoteKDF {
		return nil, key, nil, 0, errors.New("unsupported encrypted note format")
	}
	if env.Iterations < 10000 || env.Iterations > 5000000 {
		return nil, key, nil, 0, errors.New("invalid KDF iteration count")
	}
	salt, err = base64.StdEncoding.DecodeString(env.Salt)
	if err != nil || len(salt) < 8 {
		return nil, key, nil, 0, errors.New("invalid encrypted note salt")
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil {
		return nil, key, nil, 0, errors.New("invalid encrypted note nonce")
	}
	ct, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return nil, key, nil, 0, errors.New("invalid encrypted note payload")
	}
	key = deriveNoteKey(password, salt, env.Iterations)
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, key, nil, 0, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(nonce) != gcm.NonceSize() {
		return nil, key, nil, 0, errors.New("invalid cipher parameters")
	}
	aad := noteEnvelopeAAD(env.Version, env.KDF, env.Iterations)
	plaintext, err = gcm.Open(nil, nonce, ct, aad)
	if err != nil {
		return nil, [32]byte{}, nil, 0, errors.New("invalid password or tampered ciphertext")
	}
	return plaintext, key, salt, env.Iterations, nil
}

// Path confinement & sanitization helpers.

func sanitizeNoteSegment(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, encryptedNoteExt)
	s = strings.TrimSuffix(s, markdownNoteExt)
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', 0:
			b.WriteByte('_')
		default:
			if r >= 0x20 {
				b.WriteRune(r)
			}
		}
	}
	out := strings.Trim(b.String(), " .")
	return out
}

func sanitizeRelFolderPath(raw string) (string, error) {
	norm := strings.ReplaceAll(strings.TrimSpace(raw), `\`, `/`)
	norm = strings.Trim(norm, "/")
	if norm == "" {
		return "", nil
	}
	rawParts := strings.Split(norm, "/")
	cleanParts := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if p == "" || p == "." || p == ".." {
			return "", errors.New("invalid folder path segment")
		}
		seg := sanitizeNoteSegment(p)
		if seg == "" || seg == "." || seg == ".." {
			return "", errors.New("invalid folder path segment")
		}
		cleanParts = append(cleanParts, seg)
	}
	return strings.Join(cleanParts, "/"), nil
}

func normalizeRelSlash(raw string) string {
	return strings.Trim(strings.ReplaceAll(strings.TrimSpace(raw), `\`, `/`), "/")
}

func (s *NotesStore) confineOSPathLocked(relSlash string) (string, error) {
	if s.rootDir == "" {
		return "", errors.New("empty rootDir")
	}
	norm := normalizeRelSlash(relSlash)
	if norm == "" {
		return "", errors.New("path escapes notes root")
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", errors.New("path escapes notes root")
		}
	}
	absRoot, err := filepath.Abs(s.rootDir)
	if err != nil {
		return "", err
	}
	joined := filepath.Join(absRoot, filepath.FromSlash(norm))
	relCheck, err := filepath.Rel(absRoot, joined)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", errors.New("path escapes notes root")
	}
	return joined, nil
}

func (s *NotesStore) noteExistsLocked(folder, title string) bool {
	candPlain := title + markdownNoteExt
	candEnc := title + encryptedNoteExt
	if folder != "" {
		candPlain = folder + "/" + candPlain
		candEnc = folder + "/" + candEnc
	}
	return s.relExistsLocked(candPlain) || s.relExistsLocked(candEnc)
}

func (s *NotesStore) relExistsLocked(relSlash string) bool {
	for _, n := range s.notes {
		if strings.EqualFold(n.RelPath, relSlash) {
			return true
		}
	}
	return false
}

func (s *NotesStore) sortNotesLocked() {
	slices.SortFunc(s.notes, func(a, b NoteItem) int {
		if c := strings.Compare(strings.ToLower(a.Folder), strings.ToLower(b.Folder)); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
}
