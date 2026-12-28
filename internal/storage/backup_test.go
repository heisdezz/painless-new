package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"painless-new/internal/domain"
)

func TestCreateListIntegrityAndCheckpointBackup(t *testing.T) {
	drive := t.TempDir()
	db, err := Open(drive, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	if _, err := NewMediaRepo(db).InsertBatch(context.Background(), []domain.MediaItem{
		{
			FileHash:             "hash-bkp",
			OriginalRelativePath: "photos/bkp.jpg",
			CurrentRelativePath:  "photos/bkp.jpg",
			FileSize:             4096,
			MIMEType:             "image/jpeg",
		},
	}); err != nil {
		t.Fatal(err)
	}

	if list, err := ListBackups(drive); err != nil || len(list) != 0 {
		t.Fatalf("expected empty list before first backup, got %+v (err=%v)", list, err)
	}

	report, ok := db.IntegrityCheck(context.Background())
	if !ok || report != "ok" {
		t.Fatalf("live IntegrityCheck = (%q, %v), want (ok, true)", report, ok)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b1, err := db.CreateBackup(ctx, drive)
	if err != nil {
		t.Fatalf("CreateBackup 1: %v", err)
	}
	if b1.SizeBytes <= 0 {
		t.Fatalf("expected non-empty backup file, got %+v", b1)
	}
	b2, err := db.CreateBackup(ctx, drive)
	if err != nil {
		t.Fatalf("CreateBackup 2: %v", err)
	}
	if b1.Path == b2.Path {
		t.Fatalf("expected unique backup paths, both were %q", b1.Path)
	}

	if r, ok := CheckFileIntegrity(ctx, b1.Path); !ok || r != "ok" {
		t.Fatalf("CheckFileIntegrity(backup) = (%q, %v), want (ok, true)", r, ok)
	}

	// Corrupt file must fail integrity check.
	corruptPath := filepath.Join(BackupDir(drive), "corrupt.db")
	if err := os.WriteFile(corruptPath, []byte("not sqlite"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := CheckFileIntegrity(ctx, corruptPath); ok {
		t.Fatal("expected corrupt backup to fail CheckFileIntegrity")
	}

	list, err := ListBackups(drive)
	if err != nil {
		t.Fatalf("ListBackups: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("expected 3 .db files listed, got %d", len(list))
	}

	if err := db.Checkpoint(ctx); err != nil {
		t.Fatalf("Checkpoint: %v", err)
	}
}
