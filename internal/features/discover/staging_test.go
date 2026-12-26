package discover

import (
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"painless-new/internal/domain"
	"painless-new/internal/storage"
)

func TestSanitizeAndCollision(t *testing.T) {
	if got := SanitizePathSegment("CON"); got != "_CON" {
		t.Fatalf("CON -> %q, want _CON", got)
	}
	if got := SanitizePathSegment("  .."); got != "unnamed_album" {
		t.Fatalf(".. -> %q, want unnamed_album", got)
	}
	if got := SanitizeFilename(`a:b/c?.jpg`); got == "" {
		t.Fatal("expected sanitized filename")
	}

	dir := t.TempDir()
	dst := filepath.Join(dir, "photo.png")
	writeTestPNG(t, dst, color.RGBA{R: 123, A: 255})
	hash, _ := ComputeFullSHA256(dst)
	info, _ := os.Stat(dst)

	// Same hash -> duplicate detected
	got, isDup, err := ResolveCollision(dst, hash, info.Size())
	if err != nil || !isDup || got != dst {
		t.Fatalf("dup check = (%q, %v, %v)", got, isDup, err)
	}

	// Different size/hash -> _1 suffix
	got2, isDup2, err := ResolveCollision(dst, "deadbeef", info.Size()+1)
	if err != nil || isDup2 || filepath.Base(got2) != "photo_1.png" {
		t.Fatalf("collision suffix = (%q, %v, %v)", got2, isDup2, err)
	}
}

func TestMoveFileNoReplaceRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.png")
	dst := filepath.Join(dir, "dst.png")
	writeTestPNG(t, src, color.RGBA{R: 1, A: 255})
	writeTestPNG(t, dst, color.RGBA{R: 2, A: 255})

	if err := MoveFileNoReplace(src, dst); !errors.Is(err, ErrDestinationExists) {
		t.Fatalf("expected ErrDestinationExists, got %v", err)
	}
	free := filepath.Join(dir, "free.png")
	if err := MoveFileNoReplace(src, free); err != nil {
		t.Fatalf("move to free path failed: %v", err)
	}
	if _, err := os.Stat(free); err != nil {
		t.Fatal("expected destination file to exist")
	}
}

func TestStagingExecuteJournalAndRollback(t *testing.T) {
	drive := t.TempDir()
	srcRel := "DCIM/holiday.png"
	srcAbs := filepath.Join(drive, filepath.FromSlash(srcRel))
	writeTestPNG(t, srcAbs, color.RGBA{G: 255, A: 255})
	hash, _ := ComputeFullSHA256(srcAbs)
	info, _ := os.Stat(srcAbs)

	db, err := storage.Open(drive, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	mediaRepo := storage.NewMediaRepo(db)
	albumRepo := storage.NewAlbumRepo(db)

	inserted, err := mediaRepo.InsertBatch(context.Background(), []domain.MediaItem{{
		FileHash:             hash,
		OriginalRelativePath: srcRel,
		CurrentRelativePath:  srcRel,
		FileSize:             info.Size(),
		MIMEType:             "image/png",
	}})
	if err != nil || len(inserted) != 1 {
		t.Fatalf("insert failed: %v", err)
	}

	eng := NewStagingEngine()
	eng.Stage(domain.StagedOperation{
		MediaID:         inserted[0].ID,
		FileHash:        hash,
		SourceRelPath:   srcRel,
		TargetAlbumName: "Summer",
		Action:          domain.StagedActionMove,
		FileSize:        info.Size(),
	})

	report, err := eng.Execute(context.Background(), drive, "albums", mediaRepo, albumRepo, nil)
	if err != nil || report.Succeeded != 1 || report.Failed != 0 {
		t.Fatalf("execute = (%+v, %v)", report, err)
	}
	movedAbs := filepath.Join(drive, "albums", "Summer", "holiday.png")
	if _, err := os.Stat(movedAbs); err != nil {
		t.Fatalf("expected moved file at %s", movedAbs)
	}

	// Reload journal into a fresh engine to prove on-disk persistence.
	eng2 := NewStagingEngine()
	if err := eng2.LoadJournal(drive); err != nil {
		t.Fatal(err)
	}
	if len(eng2.Journal()) != 1 {
		t.Fatalf("expected 1 journal entry on disk, got %d", len(eng2.Journal()))
	}

	reverted, errs := eng2.Rollback(context.Background(), drive, mediaRepo)
	if reverted != 1 || len(errs) != 0 {
		t.Fatalf("rollback = (%d, %v)", reverted, errs)
	}
	if _, err := os.Stat(srcAbs); err != nil {
		t.Fatalf("expected original file restored at %s", srcAbs)
	}
	item, err := mediaRepo.GetByID(context.Background(), inserted[0].ID)
	if err != nil || item.CurrentRelativePath != srcRel || item.AlbumID != nil {
		t.Fatalf("expected catalog restored, got %+v (err=%v)", item, err)
	}
}

func TestStagingDuplicateRefusesSilentDelete(t *testing.T) {
	drive := t.TempDir()
	srcAbs := filepath.Join(drive, "DCIM", "dup.png")
	dstAbs := filepath.Join(drive, "albums", "Summer", "dup.png")
	writeTestPNG(t, srcAbs, color.RGBA{B: 200, A: 255})
	writeTestPNG(t, dstAbs, color.RGBA{B: 200, A: 255})
	hash, _ := ComputeFullSHA256(srcAbs)
	info, _ := os.Stat(srcAbs)

	eng := NewStagingEngine()
	eng.Stage(domain.StagedOperation{
		ID:              "op1",
		FileHash:        hash,
		SourceRelPath:   "DCIM/dup.png",
		TargetAlbumName: "Summer",
		Action:          domain.StagedActionMove,
		FileSize:        info.Size(),
	})

	report, err := eng.Execute(context.Background(), drive, "albums", nil, nil, nil)
	if err != nil || report.Failed != 1 {
		t.Fatalf("expected duplicate move to fail safely, got (%+v, %v)", report, err)
	}
	if _, err := os.Stat(srcAbs); err != nil {
		t.Fatal("duplicate source must NOT be silently deleted")
	}
	if len(eng.List()) != 1 || !eng.List()[0].IsDuplicate {
		t.Fatalf("expected duplicate flag on failed op: %+v", eng.List())
	}
}
