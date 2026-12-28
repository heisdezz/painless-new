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
	"painless-new/internal/features/palette"
	"painless-new/internal/features/settings"
	"painless-new/internal/lib/driveconfig"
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
	a.statsWG.Wait()
	tt.Frame()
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

func TestAppChangeAlbumLocationLoadsExistingOrCreatesEmptyDB(t *testing.T) {
	dir := t.TempDir()

	// Seed root DB with 1 item so we can prove switching leaves it behind.
	rootDB, err := storage.Open(dir, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.NewMediaRepo(rootDB).InsertBatch(context.Background(), []domain.MediaItem{
		{
			FileHash:             "hash-root",
			OriginalRelativePath: "root.jpg",
			CurrentRelativePath:  "root.jpg",
			FileSize:             1024,
			MIMEType:             "image/jpeg",
		},
	}); err != nil {
		_ = rootDB.Close()
		t.Fatal(err)
	}
	_ = rootDB.Close()

	// Seed ExistingAlbums/.media_library.db with 1 album and 1 item.
	existingDir := filepath.Join(dir, "ExistingAlbums")
	existingDB, err := storage.Open(existingDir, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	album, err := storage.NewAlbumRepo(existingDB).Create(context.Background(), domain.Album{
		Name:         "Road Trip",
		RelativePath: "ExistingAlbums/road-trip",
	})
	if err != nil {
		_ = existingDB.Close()
		t.Fatal(err)
	}
	if _, err := storage.NewMediaRepo(existingDB).InsertBatch(context.Background(), []domain.MediaItem{
		{
			FileHash:             "hash-trip",
			OriginalRelativePath: "ExistingAlbums/road-trip/trip.jpg",
			CurrentRelativePath:  "ExistingAlbums/road-trip/trip.jpg",
			FileSize:             2048,
			MIMEType:             "image/jpeg",
			AlbumID:              &album.ID,
		},
	}); err != nil {
		_ = existingDB.Close()
		t.Fatal(err)
	}
	_ = existingDB.Close()

	drv := domain.DriveInfo{
		ID:             dir,
		Name:           "SwitchDrive",
		Type:           domain.DriveTypeExternal,
		Path:           dir,
		FileSystem:     "exfat",
		TotalBytes:     50 * 1024 * 1024 * 1024,
		FreeBytes:      20 * 1024 * 1024 * 1024,
		UsedPercentage: 60,
	}
	a := New(Options{Detector: stubDetector{list: []domain.DriveInfo{drv}}})
	defer a.Close()

	catChanged := make(chan struct{}, 4)
	albChanged := make(chan struct{}, 4)
	unsub := a.Store().Bus().Subscribe(func(evt Event) {
		switch evt.Kind {
		case EventCatalogChanged:
			select {
			case catChanged <- struct{}{}:
			default:
			}
		case EventAlbumsChanged:
			select {
			case albChanged <- struct{}{}:
			default:
			}
		}
	})
	defer unsub()

	waitCatalogCount := func(want int) {
		t.Helper()
		deadline := time.NewTimer(2 * time.Second)
		defer deadline.Stop()
		for {
			snap := a.Catalog().Snapshot()
			if !snap.Loading && len(snap.Items) == want {
				return
			}
			select {
			case <-catChanged:
			case <-deadline.C:
				t.Fatalf("timed out waiting for %d catalog items, got loading=%v len=%d", want, snap.Loading, len(snap.Items))
			}
		}
	}
	waitAlbumsCount := func(want int) {
		t.Helper()
		deadline := time.NewTimer(2 * time.Second)
		defer deadline.Stop()
		for {
			snap := a.Albums().Snapshot()
			if !snap.Loading && len(snap.Summaries) == want {
				return
			}
			select {
			case <-albChanged:
			case <-deadline.C:
				t.Fatalf("timed out waiting for %d albums, got loading=%v len=%d", want, snap.Loading, len(snap.Summaries))
			}
		}
	}

	a.SelectDrive(drv)
	waitCatalogCount(1)
	if got := a.Session().LibraryRoot(); got != filepath.Clean(dir) {
		t.Fatalf("initial LibraryRoot = %q, want %q", got, dir)
	}

	// Switch to a brand-new folder with no DB yet: should create & load empty DB there.
	tt := ui.NewTester(a.View, 1024, 760)
	if err := tt.Click("Discover"); err != nil {
		t.Fatal(err)
	}
	emptyDir := filepath.Join(dir, "EmptyAlbums")
	cfgEmpty := a.Session().Config()
	cfgEmpty.AlbumLocation = "EmptyAlbums"
	if err := a.ChangeAlbumLocation(cfgEmpty); err != nil {
		t.Fatalf("ChangeAlbumLocation(EmptyAlbums): %v", err)
	}
	waitCatalogCount(0)
	waitAlbumsCount(0)
	if !storage.HasLibrary(emptyDir) {
		t.Fatalf("expected empty .media_library.db created in %s", emptyDir)
	}
	if got := a.Session().LibraryRoot(); got != filepath.Clean(emptyDir) {
		t.Fatalf("LibraryRoot = %q, want %q", got, emptyDir)
	}
	if got := a.Discover().Snapshot().CatalogCount; got != 0 {
		t.Fatalf("discover CatalogCount = %d, want 0", got)
	}
	if saved, err := driveconfig.Load(dir); err != nil || saved.AlbumLocation != "EmptyAlbums" {
		t.Fatalf("saved album_location = %+v (err=%v), want EmptyAlbums", saved.AlbumLocation, err)
	}
	a.statsWG.Wait()
	if err := tt.Click("Home"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Albums: "+emptyDir) || !tt.HasText("Library connected — no media yet") {
		t.Fatalf("expected dashboard to reflect empty EmptyAlbums DB, texts: %q", tt.Texts())
	}

	// Switch to ExistingAlbums which already has a DB: should load existing media & albums.
	cfgExisting := a.Session().Config()
	cfgExisting.AlbumLocation = "ExistingAlbums"
	if err := a.ChangeAlbumLocation(cfgExisting); err != nil {
		t.Fatalf("ChangeAlbumLocation(ExistingAlbums): %v", err)
	}
	waitCatalogCount(1)
	waitAlbumsCount(1)
	if got := a.Catalog().Snapshot().Items[0].Name(); got != "trip.jpg" {
		t.Fatalf("catalog item = %q, want trip.jpg", got)
	}
	if got := a.Albums().Snapshot().Summaries[0].Album.Name; got != "Road Trip" {
		t.Fatalf("album = %q, want Road Trip", got)
	}
	deadlineCat := time.NewTimer(2 * time.Second)
	defer deadlineCat.Stop()
	for a.Discover().Snapshot().CatalogCount != 1 {
		select {
		case <-deadlineCat.C:
			t.Fatalf("discover CatalogCount = %d, want 1", a.Discover().Snapshot().CatalogCount)
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}

	// Disconnect and re-select: must reopen ExistingAlbums/.media_library.db automatically.
	a.DisconnectDrive()
	a.SelectDrive(drv)
	waitCatalogCount(1)
	if got := a.Session().LibraryRoot(); got != filepath.Clean(existingDir) {
		t.Fatalf("reopened LibraryRoot = %q, want %q", got, existingDir)
	}
	if got := a.Catalog().Snapshot().Items[0].Name(); got != "trip.jpg" {
		t.Fatalf("reopened catalog item = %q, want trip.jpg", got)
	}

	// Switch back to default "albums" (no DB there yet): creates empty DB in albums/ and persists.
	cfgDefault := a.Session().Config()
	cfgDefault.AlbumLocation = driveconfig.DefaultAlbumLocation
	if err := a.ChangeAlbumLocation(cfgDefault); err != nil {
		t.Fatalf("ChangeAlbumLocation(albums): %v", err)
	}
	waitCatalogCount(0)
	albumsDir := filepath.Join(dir, driveconfig.DefaultAlbumLocation)
	if !storage.HasLibrary(albumsDir) {
		t.Fatalf("expected empty DB created in %s", albumsDir)
	}
	a.DisconnectDrive()
	a.SelectDrive(drv)
	waitCatalogCount(0)
	if got := a.Session().LibraryRoot(); got != filepath.Clean(albumsDir) {
		t.Fatalf("reopened default LibraryRoot = %q, want %q", got, albumsDir)
	}

	// Switching to a folder with a corrupt DB must fail without disturbing current session/settings.
	corruptDir := filepath.Join(dir, "CorruptAlbums")
	if err := os.MkdirAll(corruptDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(corruptDir, storage.LibraryDBFilename), []byte("not a sqlite db"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgCorrupt := a.Session().Config()
	cfgCorrupt.AlbumLocation = "CorruptAlbums"
	if err := a.ChangeAlbumLocation(cfgCorrupt); err == nil {
		t.Fatal("expected error switching to corrupt DB")
	}
	if got := a.Session().LibraryRoot(); got != filepath.Clean(albumsDir) {
		t.Fatalf("after failed switch LibraryRoot = %q, want %q", got, albumsDir)
	}
	if saved, err := driveconfig.Load(dir); err != nil || saved.AlbumLocation != driveconfig.DefaultAlbumLocation {
		t.Fatalf("after failed switch saved album_location = %q (err=%v), want %q", saved.AlbumLocation, err, driveconfig.DefaultAlbumLocation)
	}
}

func TestAppCommandPaletteAndGlobalShortcuts(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	album, err := storage.NewAlbumRepo(db).Create(context.Background(), domain.Album{
		Name:         "Road Trip",
		RelativePath: "albums/road-trip",
	})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	inserted, err := storage.NewMediaRepo(db).InsertBatch(context.Background(), []domain.MediaItem{
		{
			FileHash:             "hash-road",
			OriginalRelativePath: "albums/road-trip/beach.jpg",
			CurrentRelativePath:  "albums/road-trip/beach.jpg",
			FileSize:             1024,
			MIMEType:             "image/jpeg",
			AlbumID:              &album.ID,
		},
	})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()

	drv := domain.DriveInfo{
		ID:             dir,
		Name:           "PaletteDrive",
		Type:           domain.DriveTypeExternal,
		Path:           dir,
		FileSystem:     "exfat",
		TotalBytes:     50 * 1024 * 1024 * 1024,
		FreeBytes:      20 * 1024 * 1024 * 1024,
		UsedPercentage: 60,
		HasLibrary:     true,
	}
	a := New(Options{Detector: stubDetector{list: []domain.DriveInfo{drv}}})
	defer a.Close()

	albChanged := make(chan struct{}, 4)
	unsub := a.Store().Bus().Subscribe(func(evt Event) {
		if evt.Kind == EventAlbumsChanged {
			select {
			case albChanged <- struct{}{}:
			default:
			}
		}
	})
	defer unsub()

	if _, err := a.monitor.RefreshNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.SelectDrive(drv)

	// Wait for album summary to index so the palette includes "Road Trip".
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for {
		snap := a.Albums().Snapshot()
		if !snap.Loading && len(snap.Summaries) == 1 {
			break
		}
		select {
		case <-albChanged:
		case <-deadline.C:
			t.Fatalf("timed out waiting for album summary, snap=%+v", snap)
		}
	}

	tt := ui.NewTester(a.View, 1024, 760)

	// Global navigation shortcuts: Cmd/Ctrl+2/3/4/,/1
	tt.Key(ui.Cmd, ui.Key2)
	if got := a.Store().Snapshot().Screen; got != domain.ScreenCatalog {
		t.Fatalf("Cmd+2 screen = %v, want Catalog", got)
	}
	tt.Key(ui.Cmd, ui.Key3)
	if got := a.Store().Snapshot().Screen; got != domain.ScreenAlbums {
		t.Fatalf("Cmd+3 screen = %v, want Albums", got)
	}
	tt.Key(ui.Cmd, ui.Key4)
	if got := a.Store().Snapshot().Screen; got != domain.ScreenDiscover {
		t.Fatalf("Cmd+4 screen = %v, want Discover", got)
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	if got := a.Store().Snapshot().Screen; got != domain.ScreenSettings {
		t.Fatalf("Cmd+, screen = %v, want Settings", got)
	}
	tt.Key(ui.Cmd, ui.Key1)
	if got := a.Store().Snapshot().Screen; got != domain.ScreenDashboard {
		t.Fatalf("Cmd+1 screen = %v, want Dashboard", got)
	}

	// Open palette with Cmd/Ctrl+K and toggle closed with Cmd/Ctrl+K.
	tt.Key(ui.Cmd, ui.KeyK)
	if !a.Palette().IsOpen() {
		t.Fatal("expected palette open after Cmd+K")
	}
	if !tt.HasText("Navigation") || !tt.HasText("Create Backup") {
		t.Fatalf("expected groups and quick actions in palette, texts: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyK)
	if a.Palette().IsOpen() {
		t.Fatal("expected palette closed after second Cmd+K")
	}

	// Sidebar toolbar search button opens palette.
	if err := tt.Click("Command Palette (" + palette.ShortcutLabel("K") + ")"); err != nil {
		t.Fatal(err)
	}
	if !a.Palette().IsOpen() {
		t.Fatal("expected palette open after toolbar button click")
	}

	// Search and activate Toggle Theme.
	tt.Type("toggle theme")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := a.Store().Snapshot().Appearance; got != mygo.ThemeDark {
		t.Fatalf("appearance after Toggle Theme = %v, want Dark", got)
	}

	// Jump straight to an album via palette.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("road trip")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := a.Store().Snapshot().Screen; got != domain.ScreenAlbums {
		t.Fatalf("screen after album jump = %v, want Albums", got)
	}
	if got := a.Albums().Snapshot().SelectedAlbum; got == nil || got.ID != album.ID {
		deadline2 := time.NewTimer(2 * time.Second)
		defer deadline2.Stop()
		for {
			if sel := a.Albums().Snapshot().SelectedAlbum; sel != nil && sel.ID == album.ID {
				break
			}
			select {
			case <-albChanged:
			case <-deadline2.C:
				t.Fatalf("timed out waiting for album %d detail load", album.ID)
			}
		}
	}

	// Open viewer: first Escape closes Command Palette without exiting viewer; second Escape exits viewer.
	a.openViewer(inserted[0], inserted)
	tt.Frame()
	if a.Store().Snapshot().Screen != domain.ScreenViewer {
		t.Fatalf("expected ScreenViewer, got %v", a.Store().Snapshot().Screen)
	}
	tt.Key(ui.Cmd, ui.KeyK)
	if !a.Palette().IsOpen() {
		t.Fatal("expected palette open over viewer")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.Palette().IsOpen() {
		t.Fatal("expected Escape to close palette")
	}
	if a.Store().Snapshot().Screen != domain.ScreenViewer {
		t.Fatalf("expected Escape to keep viewer open while closing palette, got %v", a.Store().Snapshot().Screen)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.Store().Snapshot().Screen == domain.ScreenViewer {
		t.Fatal("expected second Escape to exit viewer")
	}

	// Disconnect Drive quick action via palette.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("disconnect")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.Session().Active() != nil {
		t.Fatal("expected active session cleared after Disconnect Drive command")
	}
}

func TestAppSettingsBackupRestoreAndLogs(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.NewMediaRepo(db).InsertBatch(context.Background(), []domain.MediaItem{
		{
			FileHash:             "hash-orig",
			OriginalRelativePath: "photos/original.jpg",
			CurrentRelativePath:  "photos/original.jpg",
			FileSize:             1024,
			MIMEType:             "image/jpeg",
		},
	}); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()

	drv := domain.DriveInfo{
		ID:             dir,
		Name:           "BackupDrive",
		Type:           domain.DriveTypeExternal,
		Path:           dir,
		FileSystem:     "exfat",
		TotalBytes:     50 * 1024 * 1024 * 1024,
		FreeBytes:      20 * 1024 * 1024 * 1024,
		UsedPercentage: 60,
		HasLibrary:     true,
	}
	a := New(Options{Detector: stubDetector{list: []domain.DriveInfo{drv}}})
	defer a.Close()

	catChanged := make(chan struct{}, 4)
	unsub := a.Store().Bus().Subscribe(func(evt Event) {
		if evt.Kind == EventCatalogChanged {
			select {
			case catChanged <- struct{}{}:
			default:
			}
		}
	})
	defer unsub()

	waitCatalogCount := func(want int) {
		t.Helper()
		deadline := time.NewTimer(2 * time.Second)
		defer deadline.Stop()
		for {
			snap := a.Catalog().Snapshot()
			if !snap.Loading && len(snap.Items) == want {
				return
			}
			select {
			case <-catChanged:
			case <-deadline.C:
				t.Fatalf("timed out waiting for %d catalog items, got loading=%v len=%d", want, snap.Loading, len(snap.Items))
			}
		}
	}

	a.SelectDrive(drv)
	waitCatalogCount(1)

	// Open Settings -> Backups and create an online VACUUM INTO snapshot.
	a.Settings().SetCategory(settings.CategoryBackups)
	a.navigateTo(domain.ScreenSettings)
	a.Settings().CreateBackup()
	a.Settings().Wait()

	backups := a.Settings().Snapshot().Backups
	if len(backups) != 1 {
		t.Fatalf("expected 1 backup snapshot, got %d", len(backups))
	}

	// Add a second item after the snapshot.
	if _, err := storage.NewMediaRepo(a.Session().DB()).InsertBatch(context.Background(), []domain.MediaItem{
		{
			FileHash:             "hash-later",
			OriginalRelativePath: "photos/later.jpg",
			CurrentRelativePath:  "photos/later.jpg",
			FileSize:             2048,
			MIMEType:             "image/jpeg",
		},
	}); err != nil {
		t.Fatal(err)
	}
	a.Catalog().Refresh()
	waitCatalogCount(2)

	// Corrupt backup must fail restore without touching the live 2-item DB.
	corruptPath := filepath.Join(storage.BackupDir(dir), "bad.db")
	if err := os.WriteFile(corruptPath, []byte("not sqlite"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Session().RestoreBackup(corruptPath); err == nil {
		t.Fatal("expected error restoring corrupt backup")
	}
	a.Catalog().Refresh()
	waitCatalogCount(2)

	// Valid restore reopens cleanly with 1 item and keeps a .pre-restore safety copy.
	a.Settings().OpenRestoreDialog(backups[0])
	a.Settings().ConfirmRestore()
	a.Settings().Wait()
	waitCatalogCount(1)

	if got := a.Catalog().Snapshot().Items[0].Name(); got != "original.jpg" {
		t.Fatalf("restored catalog item = %q, want original.jpg", got)
	}
	if _, err := os.Stat(filepath.Join(dir, storage.LibraryDBFilename+".pre-restore")); err != nil {
		t.Fatalf("expected .pre-restore safety copy: %v", err)
	}

	// Lifecycle events were recorded in the ring-buffer logger.
	if got := a.Logs().Filter("backup", domain.LogLevelInfo); len(got) < 2 {
		t.Fatalf("expected backup lifecycle log entries, got %+v", got)
	}

	// Verify the Settings UI renders cleanly in headless mode.
	tt := ui.NewTester(a.View, 1024, 760)
	if !tt.HasText("Database Health") || !tt.HasText(backups[0].Name) {
		t.Fatalf("expected Settings Backups UI, texts: %q", tt.Texts())
	}
}
