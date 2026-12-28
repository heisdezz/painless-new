package discover

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"painless-new/internal/storage"
)

func writeTestPNG(t *testing.T, path string, c color.RGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 12, 8))
	img.Set(0, 0, c)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIgnoreRules(t *testing.T) {
	if !ShouldIgnoreDir(".painless", nil) || !ShouldIgnoreDir("node_modules", nil) || !ShouldIgnoreDir(".git", nil) {
		t.Error("expected protected dirs to be ignored")
	}
	if !ShouldIgnoreDir("exports", []string{"exports/"}) {
		t.Error("expected trailing slash pattern to match exact dir name")
	}
	if ShouldIgnoreDir("my-exports", []string{"exports/"}) {
		t.Error("expected trailing slash pattern not to match substring dir")
	}
	if !ShouldIgnoreDir("2026/temp_cache", []string{"temp"}) {
		t.Error("expected substring pattern to match")
	}
	if !ShouldIgnoreDir("DCIM/raw", []string{"DCIM/raw/"}) || !ShouldIgnoreDir("DCIM/raw/burst", []string{"DCIM/raw/"}) {
		t.Error("expected nested trailing-slash pattern to match directory and descendants")
	}
	if ShouldIgnoreDir("Trips/raw", []string{"DCIM/raw/"}) {
		t.Error("expected nested trailing-slash pattern not to match sibling dir")
	}
	if !ShouldIgnoreFile("DCIM/._IMG_001.JPG", nil) || !ShouldIgnoreFile(".media_library.db-wal", nil) {
		t.Error("expected AppleDouble and DB WAL files to be ignored")
	}
	if ShouldIgnoreFile("DCIM/IMG_001.JPG", nil) {
		t.Error("expected normal photo not to be ignored")
	}
}

func TestValidateScanRootGuardsTraversal(t *testing.T) {
	root := t.TempDir()
	if _, err := ValidateScanRoot(root, filepath.Join(root, "..", "outside")); err == nil {
		t.Fatal("expected traversal path outside drive root to be rejected")
	}
	got, err := ValidateScanRoot(root, "DCIM")
	if err != nil {
		t.Fatalf("unexpected error for valid subfolder: %v", err)
	}
	if got != filepath.Join(root, "DCIM") {
		t.Fatalf("got %q, want %q", got, filepath.Join(root, "DCIM"))
	}
}

func TestMIMEHashAndMP4Duration(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sample.png")
	writeTestPNG(t, imgPath, color.RGBA{R: 255, A: 255})

	mime, ok := DetectMediaMIME(imgPath)
	if !ok || mime != "image/png" {
		t.Fatalf("DetectMediaMIME = (%q, %v), want (image/png, true)", mime, ok)
	}
	if _, ok := DetectMediaMIME(filepath.Join(dir, "notes.txt")); ok {
		t.Fatal("expected .txt to be rejected")
	}
	meta, _, _ := ExtractMetadata(imgPath, mime)
	if meta.Width != 12 || meta.Height != 8 {
		t.Fatalf("dimensions = %dx%d, want 12x8", meta.Width, meta.Height)
	}

	h1, err := ComputeFullSHA256(imgPath)
	if err != nil || len(h1) != 64 {
		t.Fatalf("ComputeFullSHA256 = (%q, %v)", h1, err)
	}
	h2, err := ComputeSparseHash(imgPath, 100)
	if err != nil || h1 != h2 {
		t.Fatalf("expected small file sparse hash to match full hash")
	}

	// Minimal MP4 with moov/mvhd v0: timescale=1000, duration=5500 -> 5.5s
	mvhd := make([]byte, 28)
	binary.BigEndian.PutUint32(mvhd[0:4], uint32(len(mvhd)))
	copy(mvhd[4:8], "mvhd")
	binary.BigEndian.PutUint32(mvhd[20:24], 1000)
	binary.BigEndian.PutUint32(mvhd[24:28], 5500)
	moov := make([]byte, 8+len(mvhd))
	binary.BigEndian.PutUint32(moov[0:4], uint32(len(moov)))
	copy(moov[4:8], "moov")
	copy(moov[8:], mvhd)
	vidPath := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(vidPath, moov, 0o644); err != nil {
		t.Fatal(err)
	}
	secs, ok := extractMP4Duration(vidPath)
	if !ok || secs < 5.4 || secs > 5.6 {
		t.Fatalf("extractMP4Duration = (%v, %v), want ~5.5", secs, ok)
	}
}

func TestScannerIndexesDeduplicatesAndExcludesAlbums(t *testing.T) {
	drive := t.TempDir()
	writeTestPNG(t, filepath.Join(drive, "DCIM", "a.png"), color.RGBA{R: 10, A: 255})
	writeTestPNG(t, filepath.Join(drive, "DCIM", "a_dup.png"), color.RGBA{R: 10, A: 255})
	writeTestPNG(t, filepath.Join(drive, "DCIM", "b.png"), color.RGBA{G: 200, A: 255})
	writeTestPNG(t, filepath.Join(drive, "temp", "skip.png"), color.RGBA{B: 100, A: 255})
	writeTestPNG(t, filepath.Join(drive, "albums", "Trip", "in_album.png"), color.RGBA{R: 50, G: 50, A: 255})

	db, err := storage.Open(drive, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	sc := NewScanner()
	res, err := sc.Scan(context.Background(), ScanConfig{
		DriveRoot:      drive,
		AlbumsRelDir:   "albums",
		IgnorePatterns: []string{"temp"},
		Media:          storage.NewMediaRepo(db),
		Albums:         storage.NewAlbumRepo(db),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.State != ScanCompleted || res.Inserted != 2 || res.Duplicates != 1 {
		t.Fatalf("unexpected scan result: %+v", res)
	}

	// Rescan album folder should discover the file in albums/Trip and create Trip album.
	res2, err := sc.Scan(context.Background(), ScanConfig{
		DriveRoot:     drive,
		ScanRoot:      filepath.Join(drive, "albums"),
		AlbumsRelDir:  "albums",
		IncludeAlbums: true,
		Media:         storage.NewMediaRepo(db),
		Albums:        storage.NewAlbumRepo(db),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res2.Inserted != 1 {
		t.Fatalf("album rescan inserted %d, want 1", res2.Inserted)
	}
	albums, err := storage.NewAlbumRepo(db).List(context.Background())
	if err != nil || len(albums) != 1 || albums[0].Name != "Trip" {
		t.Fatalf("expected Trip album, got %+v (err=%v)", albums, err)
	}

	// Re-scanning skips already-indexed a.png and b.png; only the unindexed duplicate a_dup.png is reported.
	res3, err := sc.Scan(context.Background(), ScanConfig{
		DriveRoot:      drive,
		AlbumsRelDir:   "albums",
		IgnorePatterns: []string{"temp"},
		Media:          storage.NewMediaRepo(db),
		Albums:         storage.NewAlbumRepo(db),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res3.Inserted != 0 || res3.Duplicates != 1 {
		t.Fatalf("expected only unindexed a_dup.png reported on rescan, got inserted=%d duplicates=%d", res3.Inserted, res3.Duplicates)
	}

	// Adding a duplicate copy at a new path is still detected via preloaded knownHashes,
	// while non-media files are skipped before stat/open.
	writeTestPNG(t, filepath.Join(drive, "DCIM", "b_copy.png"), color.RGBA{G: 200, A: 255})
	if err := os.WriteFile(filepath.Join(drive, "DCIM", "readme.txt"), []byte("ignore me"), 0o644); err != nil {
		t.Fatal(err)
	}
	res4, err := sc.Scan(context.Background(), ScanConfig{
		DriveRoot:      drive,
		AlbumsRelDir:   "albums",
		IgnorePatterns: []string{"temp"},
		Media:          storage.NewMediaRepo(db),
		Albums:         storage.NewAlbumRepo(db),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res4.Inserted != 0 || res4.Duplicates != 2 || res4.Errors != 0 {
		t.Fatalf("expected 2 duplicates (a_dup.png + b_copy.png) with 0 errors, got %+v", res4)
	}
}

func TestScannerCancelWhilePaused(t *testing.T) {
	drive := t.TempDir()
	for i := 0; i < 5; i++ {
		writeTestPNG(t, filepath.Join(drive, "f", string(rune('a'+i))+".png"), color.RGBA{R: uint8(i * 40), A: 255})
	}
	sc := NewScanner()
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan ScanProgress, 1)
	go func() {
		p, _ := sc.Scan(ctx, ScanConfig{DriveRoot: drive, WorkerCount: 1})
		done <- p
	}()

	time.Sleep(5 * time.Millisecond)
	sc.Pause()
	cancel()

	select {
	case p := <-done:
		if p.State != ScanCanceled && p.State != ScanCompleted {
			t.Fatalf("unexpected final state %v", p.State)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("scanner deadlocked when canceled while paused")
	}
}
