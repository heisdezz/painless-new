package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"painless-new/internal/domain"
	"painless-new/internal/storage"
)

type stubDetector struct {
	list []domain.DriveInfo
}

func (s stubDetector) Detect(_ context.Context) ([]domain.DriveInfo, error) {
	return s.list, nil
}

func TestAppSelectNavigateAndDisconnect(t *testing.T) {
	dir := t.TempDir()
	a := New(Options{
		Detector: stubDetector{
			list: []domain.DriveInfo{
				{
					ID:             dir,
					Name:           "VentoyTest",
					Type:           domain.DriveTypeExternal,
					Path:           dir,
					FileSystem:     "exfat",
					TotalBytes:     50 * 1024 * 1024 * 1024,
					FreeBytes:      20 * 1024 * 1024 * 1024,
					UsedPercentage: 60,
				},
			},
		},
	})
	defer a.Close()

	// Seed drives synchronously
	if _, err := a.monitor.RefreshNow(context.Background()); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.View, 1024, 740)
	if !tt.HasText("VentoyTest") {
		t.Fatalf("expected drive card for VentoyTest, texts: %q", tt.Texts())
	}

	// Open the drive
	if err := tt.Click("Open drive VentoyTest at " + dir); err != nil {
		t.Fatal(err)
	}
	if a.Session().Active() == nil || a.Session().Active().ID != dir {
		t.Fatalf("expected active session for %q, got %+v", dir, a.Session().Active())
	}
	if !tt.HasText("Library connected — no media yet") {
		t.Fatalf("expected dashboard empty-library state, texts: %q", tt.Texts())
	}
	if a.Session().DB() == nil {
		t.Fatal("expected portable SQLite catalog opened on drive select")
	}
	if _, err := os.Stat(filepath.Join(dir, ".media_library.db")); err != nil {
		t.Fatalf("expected catalog file on drive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".painless", "settings.json")); err != nil {
		t.Fatalf("expected per-drive settings on drive: %v", err)
	}

	// Navigate to Catalog via sidebar
	if err := tt.Click("Catalog"); err != nil {
		t.Fatal(err)
	}
	if a.Store().Snapshot().Screen != domain.ScreenCatalog {
		t.Fatalf("expected ScreenCatalog, got %v", a.Store().Snapshot().Screen)
	}

	// Track teardown hook order (LIFO)
	var closed []int
	a.Session().OnClose(func() { closed = append(closed, 1) })
	a.Session().OnClose(func() { closed = append(closed, 2) })

	// Disconnect via sidebar button
	if err := tt.Click("Disconnect"); err != nil {
		t.Fatal(err)
	}
	if a.Session().Active() != nil {
		t.Fatal("expected nil active session after disconnect")
	}
	if len(closed) != 2 || closed[0] != 2 || closed[1] != 1 {
		t.Fatalf("expected LIFO teardown [2 1], got %v", closed)
	}
	if a.Store().Snapshot().Screen != domain.ScreenDashboard {
		t.Fatalf("expected return to Dashboard after disconnect, got %v", a.Store().Snapshot().Screen)
	}
}

func TestAppHotUnplugClosesActiveSession(t *testing.T) {
	a := New(Options{})
	defer a.Close()

	d := domain.DriveInfo{ID: "/media/usb1", Name: "USB1", Type: domain.DriveTypeExternal, Path: "/media/usb1", ReadOnly: true}
	a.SelectDrive(d)
	if a.Session().Active() == nil {
		t.Fatal("expected active session")
	}

	a.handleDrivesUpdate(nil, []domain.DriveEvent{
		{Type: domain.DriveEventUnmounted, Drive: d},
	})
	if a.Session().Active() != nil {
		t.Fatal("expected hot-unplug to close active session")
	}
	if a.Store().Snapshot().ActiveDrive != nil {
		t.Fatal("expected active drive cleared in store")
	}
}

func TestStoreConcurrencyAndAppearanceCycle(t *testing.T) {
	s := NewStore()
	if got := s.CycleAppearance(); got != mygo.ThemeDark {
		t.Fatalf("got %v, want dark", got)
	}
	if got := s.CycleAppearance(); got != mygo.ThemeLight {
		t.Fatalf("got %v, want light", got)
	}
	if got := s.CycleAppearance(); got != mygo.ThemeSystem {
		t.Fatalf("got %v, want system", got)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				s.SetDrives([]domain.DriveInfo{{ID: "/d", Name: "D"}})
				_ = s.Snapshot()
				s.Navigate(domain.ScreenCatalog)
				s.Navigate(domain.ScreenDashboard)
			}
		}(i)
	}
	wg.Wait()
}

func TestAppCatalogNavigationAndLifecycle(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = storage.NewMediaRepo(db).InsertBatch(context.Background(), []domain.MediaItem{
		{
			FileHash:             "hash-sunset",
			OriginalRelativePath: "photos/sunset.jpg",
			CurrentRelativePath:  "photos/sunset.jpg",
			FileSize:             2048,
			MIMEType:             "image/jpeg",
		},
	})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	drv := domain.DriveInfo{
		ID:             dir,
		Name:           "CatalogDrive",
		Type:           domain.DriveTypeExternal,
		Path:           dir,
		FileSystem:     "exfat",
		TotalBytes:     50 * 1024 * 1024 * 1024,
		FreeBytes:      20 * 1024 * 1024 * 1024,
		UsedPercentage: 60,
	}
	a := New(Options{Detector: stubDetector{list: []domain.DriveInfo{drv}}})
	defer a.Close()

	changed := make(chan struct{}, 1)
	unsub := a.Store().Bus().Subscribe(func(evt Event) {
		if evt.Kind == EventCatalogChanged {
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	})
	defer unsub()

	a.SelectDrive(drv)
	if a.Session().Active() == nil {
		t.Fatal("expected active session after SelectDrive")
	}

	tt := ui.NewTester(a.View, 1024, 760)
	if err := tt.Click("Catalog"); err != nil {
		t.Fatal(err)
	}
	if a.Store().Snapshot().Screen != domain.ScreenCatalog {
		t.Fatalf("expected ScreenCatalog, got %v", a.Store().Snapshot().Screen)
	}

	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for {
		snap := a.Catalog().Snapshot()
		if !snap.Loading && len(snap.Items) == 1 {
			break
		}
		select {
		case <-changed:
		case <-deadline.C:
			t.Fatalf("timed out waiting for catalog item load, snap=%+v", snap)
		}
	}

	tt.Frame()
	if !tt.HasText("sunset.jpg") {
		t.Fatalf("expected sunset.jpg in catalog view, texts: %q", tt.Texts())
	}
	if !tt.HasText("1 items") {
		t.Fatalf("expected '1 items' in catalog view, texts: %q", tt.Texts())
	}

	a.DisconnectDrive()
	snap := a.Catalog().Snapshot()
	if snap.Drive != nil || len(snap.Items) != 0 {
		t.Fatalf("expected catalog detached after DisconnectDrive, got drive=%+v items=%d", snap.Drive, len(snap.Items))
	}
}

func TestAppAlbumsNavigationAndLifecycle(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	album, err := storage.NewAlbumRepo(db).Create(context.Background(), domain.Album{
		Name:         "Summer Trip",
		RelativePath: "albums/summer-trip",
		Description:  "Coastal memories",
	})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_, err = storage.NewMediaRepo(db).InsertBatch(context.Background(), []domain.MediaItem{
		{
			FileHash:             "hash-beach",
			OriginalRelativePath: "albums/summer-trip/beach.jpg",
			CurrentRelativePath:  "albums/summer-trip/beach.jpg",
			FileSize:             4096,
			MIMEType:             "image/jpeg",
			AlbumID:              &album.ID,
		},
	})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	drv := domain.DriveInfo{
		ID:             dir,
		Name:           "AlbumsDrive",
		Type:           domain.DriveTypeExternal,
		Path:           dir,
		FileSystem:     "exfat",
		TotalBytes:     50 * 1024 * 1024 * 1024,
		FreeBytes:      20 * 1024 * 1024 * 1024,
		UsedPercentage: 60,
	}
	a := New(Options{Detector: stubDetector{list: []domain.DriveInfo{drv}}})
	defer a.Close()

	changed := make(chan struct{}, 1)
	unsub := a.Store().Bus().Subscribe(func(evt Event) {
		if evt.Kind == EventAlbumsChanged {
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	})
	defer unsub()

	waitAlbumsLoaded := func(stage string) {
		t.Helper()
		deadline := time.NewTimer(2 * time.Second)
		defer deadline.Stop()
		for {
			snap := a.Albums().Snapshot()
			if !snap.Loading && len(snap.Summaries) == 1 {
				return
			}
			select {
			case <-changed:
			case <-deadline.C:
				t.Fatalf("%s: timed out waiting for album summary load, snap=%+v", stage, snap)
			}
		}
	}

	a.SelectDrive(drv)
	if a.Session().Active() == nil {
		t.Fatal("expected active session after SelectDrive")
	}

	tt := ui.NewTester(a.View, 1024, 760)
	if err := tt.Click("Albums"); err != nil {
		t.Fatal(err)
	}
	if a.Store().Snapshot().Screen != domain.ScreenAlbums {
		t.Fatalf("expected ScreenAlbums, got %v", a.Store().Snapshot().Screen)
	}

	waitAlbumsLoaded("initial select")

	tt.Frame()
	if !tt.HasText("Summer Trip") {
		t.Fatalf("expected 'Summer Trip' in albums view, texts: %q", tt.Texts())
	}

	a.DisconnectDrive()
	snap := a.Albums().Snapshot()
	if snap.Drive != nil || len(snap.Summaries) != 0 {
		t.Fatalf("expected albums detached after DisconnectDrive, got drive=%+v summaries=%d", snap.Drive, len(snap.Summaries))
	}

	// Verify hot-unplug detaches albums and cancels in-flight work cleanly.
	a.SelectDrive(drv)
	waitAlbumsLoaded("re-select before unplug")

	a.handleDrivesUpdate(nil, []domain.DriveEvent{
		{Type: domain.DriveEventUnmounted, Drive: drv},
	})
	unplugSnap := a.Albums().Snapshot()
	if unplugSnap.Drive != nil || len(unplugSnap.Summaries) != 0 {
		t.Fatalf("expected albums detached after hot-unplug, got drive=%+v summaries=%d", unplugSnap.Drive, len(unplugSnap.Summaries))
	}
}
