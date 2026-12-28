package app

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"painless-new/internal/domain"
	"painless-new/internal/storage"
)

func writeTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAppViewerOpenBackAndHotUnplug(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.NewMediaRepo(db).InsertBatch(context.Background(), []domain.MediaItem{
		{FileHash: "hash-sunset", OriginalRelativePath: "photos/sunset.png", CurrentRelativePath: "photos/sunset.png", FileSize: 2048, MIMEType: "image/png"},
	}); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()
	writeTestPNG(t, filepath.Join(dir, "photos/sunset.png"))

	drv := domain.DriveInfo{ID: dir, Name: "ViewerDrive", Type: domain.DriveTypeExternal, Path: dir, FileSystem: "exfat", TotalBytes: 50 * 1024 * 1024 * 1024, FreeBytes: 20 * 1024 * 1024 * 1024, UsedPercentage: 60}
	a := New(Options{Detector: stubDetector{list: []domain.DriveInfo{drv}}})
	defer a.Close()
	a.SelectDrive(drv)
	if a.Session().Active() == nil {
		t.Fatal("expected active session")
	}

	changed := make(chan struct{}, 8)
	unsub := a.Store().Bus().Subscribe(func(evt Event) {
		if evt.Kind == EventCatalogChanged || evt.Kind == EventViewerChanged {
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	})
	defer unsub()

	tt := ui.NewTester(a.View, 1280, 800)
	if err := tt.Click("Catalog"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		snap := a.Catalog().Snapshot()
		if !snap.Loading && len(snap.Items) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("catalog load timeout: %+v", snap)
		}
		select {
		case <-changed:
		case <-time.After(50 * time.Millisecond):
		}
	}
	tt.Frame()
	rect, ok := tt.Find("sunset.png")
	if !ok {
		t.Fatalf("sunset tile not found, texts %q", tt.Texts())
	}
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	if a.Store().Snapshot().Screen != domain.ScreenViewer {
		t.Fatalf("expected ScreenViewer after catalog open, got %v texts %q", a.Store().Snapshot().Screen, tt.Texts())
	}
	waitDeadline := time.Now().Add(3 * time.Second)
	for a.Viewer().Snapshot().Image == nil && time.Now().Before(waitDeadline) {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	if a.Viewer().Snapshot().Image == nil {
		t.Fatalf("viewer image not loaded, texts %q", tt.Texts())
	}
	if !tt.HasText("1 of 1") {
		t.Fatalf("expected counter in viewer, texts %q", tt.Texts())
	}

	// Back restores Catalog.
	if err := tt.Click("Back"); err != nil {
		t.Fatalf("click Back: %v texts %q", err, tt.Texts())
	}
	tt.Frame()
	if a.Store().Snapshot().Screen != domain.ScreenCatalog {
		t.Fatalf("expected return to Catalog, got %v", a.Store().Snapshot().Screen)
	}
	if a.store.Snapshot().PrevScreen != domain.ScreenCatalog {
		t.Fatalf("PrevScreen = %v, want catalog", a.store.Snapshot().PrevScreen)
	}

	// Reopen programmatically, then hot-unplug while viewing.
	items := a.Catalog().Snapshot().Items
	a.openViewer(items[0], items)
	if a.Store().Snapshot().Screen != domain.ScreenViewer {
		t.Fatalf("expected viewer after reopen, got %v", a.Store().Snapshot().Screen)
	}
	a.handleDrivesUpdate(nil, []domain.DriveEvent{{Type: domain.DriveEventUnmounted, Drive: drv}})
	if a.Session().Active() != nil {
		t.Fatal("expected session closed after hot-unplug")
	}
	if a.Viewer().HasItem() {
		t.Fatal("expected viewer cleared after hot-unplug")
	}
	if a.Store().Snapshot().Screen != domain.ScreenDashboard {
		t.Fatalf("expected Drive Picker (Dashboard) after hot-unplug, got %v", a.Store().Snapshot().Screen)
	}
}
