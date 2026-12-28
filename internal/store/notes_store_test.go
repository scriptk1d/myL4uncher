package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNotesStoreHierarchicalFoldersMarkdownDiskAndAESEncryption(t *testing.T) {
	tmp := t.TempDir()
	legacyPath := filepath.Join(tmp, "notes.json")
	legacyData := `[{"id":"n1","title":"Legacy Memo","content":"# Legacy\nMigrated body","language":"markdown","updated_at":1700000000}]`
	if err := os.WriteFile(legacyPath, []byte(legacyData), 0o644); err != nil {
		t.Fatal(err)
	}

	ns := NewNotesStore(legacyPath)
	t.Cleanup(ns.Flush)

	// 1. Legacy notes.json migrates automatically into sibling notes/Legacy Memo.md
	migratedFile := filepath.Join(ns.RootDir(), "Legacy Memo.md")
	rawMigrated, err := os.ReadFile(migratedFile)
	if err != nil {
		t.Fatalf("expected migrated native .md file %s: %v", migratedFile, err)
	}
	if !strings.Contains(string(rawMigrated), "Migrated body") {
		t.Fatalf("unexpected migrated markdown content: %q", string(rawMigrated))
	}

	// 2. Hierarchical category folders + native .md persistence
	if _, err := ns.CreateFolder("Work/Projects"); err != nil {
		t.Fatalf("CreateFolder failed: %v", err)
	}
	created, err := ns.CreateNote("Work/Projects", "Architecture", "## Spec\n```go\nfmt.Println(1)\n```\n")
	if err != nil {
		t.Fatalf("CreateNote failed: %v", err)
	}
	if created.RelPath != "Work/Projects/Architecture.md" {
		t.Fatalf("unexpected RelPath: %q", created.RelPath)
	}
	diskPath := filepath.Join(ns.RootDir(), filepath.FromSlash(created.RelPath))
	rawDisk, err := os.ReadFile(diskPath)
	if err != nil || !strings.Contains(string(rawDisk), "fmt.Println(1)") {
		t.Fatalf("expected native markdown on disk at %s, err=%v", diskPath, err)
	}

	// 3. Per-note AES-256-GCM encryption (.md.enc), lock, wrong-password rejection, unlock, and decrypt back to .md
	secretPlain := "TOP_SECRET_API_TOKEN_994812"
	if err := ns.SaveNoteContent(created.RelPath, secretPlain); err != nil {
		t.Fatalf("SaveNoteContent failed: %v", err)
	}
	ns.Flush()

	encItem, err := ns.EncryptNote(created.RelPath, "CorrectHorseBatteryStaple!")
	if err != nil {
		t.Fatalf("EncryptNote failed: %v", err)
	}
	if !encItem.Encrypted || !strings.HasSuffix(encItem.RelPath, ".md.enc") {
		t.Fatalf("expected encrypted .md.enc item, got %+v", encItem)
	}
	if _, statErr := os.Stat(diskPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected plaintext .md file to be removed after encryption")
	}

	encDiskPath := filepath.Join(ns.RootDir(), filepath.FromSlash(encItem.RelPath))
	encBytes, err := os.ReadFile(encDiskPath)
	if err != nil {
		t.Fatalf("expected .md.enc file on disk: %v", err)
	}
	if strings.Contains(string(encBytes), secretPlain) {
		t.Fatalf("SECURITY FAILURE: .md.enc on disk leaked plaintext!")
	}

	ns.LockNote(encItem.RelPath)
	if item, ok := ns.GetNote(encItem.RelPath); !ok || item.Unlocked || item.Content != "" {
		t.Fatalf("expected locked note to hide plaintext in memory, got %+v", item)
	}

	if _, badErr := ns.UnlockNote(encItem.RelPath, "wrong-password"); badErr == nil {
		t.Fatalf("expected wrong password to fail AES-256-GCM authentication")
	}

	unlockedItem, err := ns.UnlockNote(encItem.RelPath, "CorrectHorseBatteryStaple!")
	if err != nil || unlockedItem.Content != secretPlain {
		t.Fatalf("UnlockNote failed: err=%v content=%q", err, unlockedItem.Content)
	}

	decItem, err := ns.DecryptNoteToPlain(encItem.RelPath, "CorrectHorseBatteryStaple!")
	if err != nil || decItem.Encrypted || !strings.HasSuffix(decItem.RelPath, ".md") {
		t.Fatalf("DecryptNoteToPlain failed: err=%v item=%+v", err, decItem)
	}

	// 4. Reserved OSS sync interface config validation & unbound driver sentinel
	ossCfg := DefaultOSSSyncConfig()
	ossCfg.Enabled = true
	if vErr := ValidateOSSSyncConfig(ossCfg); vErr == nil {
		t.Fatalf("expected incomplete OSSSyncConfig to fail validation")
	}
	ossCfg.Endpoint = "https://s3.ap-southeast-1.amazonaws.com"
	ossCfg.Bucket = "myl4uncher-notes"
	ossCfg.AccessKeyID = "AKIAIOSFODNN7EXAMPLE"
	ossCfg.SecretAccessKey = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	if vErr := ValidateOSSSyncConfig(ossCfg); vErr != nil {
		t.Fatalf("expected complete OSSSyncConfig to validate, got %v", vErr)
	}
	if _, sErr := ns.SyncWithOSS(context.Background(), ossCfg); !errors.Is(sErr, ErrOSSDriverNotBound) {
		t.Fatalf("expected ErrOSSDriverNotBound when no concrete driver is mounted, got %v", sErr)
	}
}
