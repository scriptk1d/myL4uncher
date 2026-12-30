package keepass

import (
	"bytes"
	"fmt"
	"testing"
)

func BenchmarkArgon2dPureGo(b *testing.B) {
	pw := []byte("correct-horse-battery-staple-2026")
	salt := []byte("0123456789abcdef0123456789abcdef")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key, err := deriveArgon2KeyPureGo(argon2d, argon2Version13, pw, salt, nil, nil, 3, 4096, 2, 32)
		if err != nil || len(key) != 32 {
			b.Fatalf("deriveArgon2KeyPureGo failed: %v", err)
		}
	}
}

func BenchmarkAESKDF60kRounds(b *testing.B) {
	var compKey [32]byte
	seed := make([]byte, 32)
	for i := range compKey {
		compKey[i] = byte(i * 7)
		seed[i] = byte(255 - i*3)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := deriveAESKDF(compKey, seed, 60_000)
		if err != nil || out == [32]byte{} {
			b.Fatalf("deriveAESKDF failed: %v", err)
		}
	}
}

func BenchmarkKDBXOpenSave300Entries(b *testing.B) {
	db := NewDatabase("Benchmark Vault")
	for gIdx := 0; gIdx < 6; gIdx++ {
		grp := &Group{UUID: NewUUID(), Name: fmt.Sprintf("Group-%d", gIdx), IsExpanded: true}
		for eIdx := 0; eIdx < 50; eIdx++ {
			ent := NewEntry(fmt.Sprintf("Service-%d-%d", gIdx, eIdx))
			ent.SetField("UserName", fmt.Sprintf("user%d@example.com", eIdx), false)
			ent.SetField("Password", fmt.Sprintf("S3cr3t!Pass#%03d-%03d-XyZ987", gIdx, eIdx), true)
			ent.SetField("URL", fmt.Sprintf("https://service-%d.example.com/login", eIdx), false)
			ent.SetField("Notes", "Production service account rotated monthly.", false)
			grp.Entries = append(grp.Entries, ent)
		}
		db.Root.Groups = append(db.Root.Groups, grp)
	}
	creds := NewPasswordCredentials("BenchVaultMasterKey!2026")
	opts := SaveOptions{
		MinorVersion:   1,
		KDF:            KDFArgon2id,
		Cipher:         CipherChaCha20,
		Compression:    true,
		Argon2Iters:    1,
		Argon2Memory:   64 * 1024,
		Argon2Parallel: 1,
	}
	var initialBuf bytes.Buffer
	if err := Save(&initialBuf, db, creds, opts); err != nil {
		b.Fatalf("initial Save: %v", err)
	}
	vaultBytes := initialBuf.Bytes()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		opened, err := Open(bytes.NewReader(vaultBytes), creds)
		if err != nil || len(opened.Root.Groups) != 6 {
			b.Fatalf("Open failed: %v", err)
		}
		var out bytes.Buffer
		out.Grow(len(vaultBytes))
		if err := Save(&out, opened, creds, opts); err != nil {
			b.Fatalf("Save failed: %v", err)
		}
	}
}
