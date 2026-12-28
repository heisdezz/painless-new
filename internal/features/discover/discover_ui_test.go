package discover

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/storage"
	"painless-new/internal/ui/theme"
)

func TestDiscoverViewAndPresets(t *testing.T) {
	drive := t.TempDir()
	db, err := storage.Open(drive, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	ctrl := NewController()
	drv := domain.DriveInfo{ID: drive, Name: "TestDrive", Path: drive, Type: domain.DriveTypeExternal}
	ctrl.Attach(&drv, db, driveconfig.Defaults())

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ctrl.View(c, 0)
	}, 1024, 760)

	if !tt.HasText("Discover & Staging") || !tt.HasText("SCANNER STATUS") {
		t.Fatalf("missing discover headings, texts: %q", tt.Texts())
	}

	// Toggle preset ignore rule and verify persistence on drive.
	if err := tt.Click("+ raw"); err != nil {
		t.Fatal(err)
	}
	cfg, err := driveconfig.Load(drive)
	if err != nil || len(cfg.IgnorePatterns) != 1 || cfg.IgnorePatterns[0] != "raw" {
		t.Fatalf("expected raw saved to settings.json, got %+v (err=%v)", cfg.IgnorePatterns, err)
	}

	// Stage a duplicate and verify TableVirtualized row renders cleanly.
	ctrl.staging.Stage(domain.StagedOperation{
		ID:               "dup:1",
		SourceRelPath:    "DCIM/dup.png",
		Action:           domain.StagedActionIgnore,
		Status:           domain.StagedStatusPending,
		IsDuplicate:      true,
		DuplicateRelPath: "albums/Trip/dup.png",
		FileSize:         4096,
	})
	tt.Frame()
	if !tt.HasText("DCIM/dup.png") || !tt.HasText("duplicate") {
		t.Fatalf("expected staged duplicate row, texts: %q", tt.Texts())
	}
}

func TestDiscoverPickersAndRemoveRule(t *testing.T) {
	drive := t.TempDir()
	db, err := storage.Open(drive, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	done := make(chan struct{}, 4)
	ctrl := NewController()
	ctrl.OnStateChanged = func() {
		select {
		case done <- struct{}{}:
		default:
		}
	}
	ctrl.DirectoryPicker = func(title, _ string) (string, error) {
		if title == "Choose Album Folder" {
			return filepath.Join(drive, "LibraryAlbums"), nil
		}
		return filepath.Join(drive, "DCIM"), nil
	}
	ctrl.IgnorePathPicker = func(_ string, _ string, directory bool) ([]string, error) {
		if directory {
			return []string{filepath.Join(drive, "DCIM", "raw"), filepath.Join(drive, "..", "outside")}, nil
		}
		return []string{filepath.Join(drive, "DCIM", "skip.jpg")}, nil
	}

	drv := domain.DriveInfo{ID: drive, Name: "PickerDrive", Path: drive, Type: domain.DriveTypeExternal}
	ctrl.Attach(&drv, db, driveconfig.Defaults())
	// Drain initial Attach notification.
	select {
	case <-done:
	default:
	}

	waitChange := func() {
		t.Helper()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for picker update")
		}
	}

	waitUntil := func(desc string, pred func() bool) {
		t.Helper()
		dl := time.Now().Add(2 * time.Second)
		for !pred() {
			if time.Now().After(dl) {
				t.Fatalf("timed out waiting for %s", desc)
			}
			waitChange()
		}
	}

	ctrl.PickAlbumFolder()
	waitUntil("album_location == LibraryAlbums", func() bool {
		return ctrl.Snapshot().Config.AlbumLocation == "LibraryAlbums"
	})

	ctrl.PickScanSubfolder()
	waitUntil("scanSubfolder == DCIM", func() bool {
		ctrl.mu.RLock()
		defer ctrl.mu.RUnlock()
		return ctrl.scanSubfolder == "DCIM"
	})

	ctrl.PickIgnorePaths(true)
	waitUntil("DCIM/raw/ ignore rule", func() bool {
		return len(ctrl.Snapshot().Config.IgnorePatterns) >= 1
	})
	ctrl.PickIgnorePaths(false)
	waitUntil("DCIM/skip.jpg ignore rule", func() bool {
		return len(ctrl.Snapshot().Config.IgnorePatterns) >= 2
	})

	cfg, err := driveconfig.Load(drive)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.IgnorePatterns) != 2 || cfg.IgnorePatterns[0] != "DCIM/raw/" || cfg.IgnorePatterns[1] != "DCIM/skip.jpg" {
		t.Fatalf("unexpected ignore_patterns: %+v", cfg.IgnorePatterns)
	}

	// Remove a rule via its chip button in the UI.
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ctrl.View(c, 0)
	}, 1024, 760)
	if err := tt.Click("Remove ignore rule DCIM/raw/"); err != nil {
		t.Fatal(err)
	}
	cfg2, err := driveconfig.Load(drive)
	if err != nil || len(cfg2.IgnorePatterns) != 1 || cfg2.IgnorePatterns[0] != "DCIM/skip.jpg" {
		t.Fatalf("expected DCIM/raw/ removed, got %+v (err=%v)", cfg2.IgnorePatterns, err)
	}
}

func TestDiscoverSaveAlbumLocationNormalizesAndRevertsOnError(t *testing.T) {
	drive := t.TempDir()
	db, err := storage.Open(drive, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	ctrl := NewController()
	drv := domain.DriveInfo{ID: drive, Name: "NormDrive", Path: drive, Type: domain.DriveTypeExternal}
	ctrl.Attach(&drv, db, driveconfig.Defaults())

	var gotLocations []string
	var failNext bool
	ctrl.OnAlbumLocationChanged = func(cfg driveconfig.Settings) error {
		gotLocations = append(gotLocations, cfg.AlbumLocation)
		if failNext {
			return errors.New("corrupt db")
		}
		ctrl.mu.Lock()
		ctrl.config = cfg
		ctrl.albumInput = cfg.AlbumLocation
		ctrl.mu.Unlock()
		return nil
	}

	// In-drive absolute path normalizes to drive-relative slash path.
	ctrl.mu.Lock()
	ctrl.albumInput = filepath.Join(drive, "media", "photos")
	ctrl.mu.Unlock()
	ctrl.SaveAlbumLocation()
	if len(gotLocations) != 1 || gotLocations[0] != "media/photos" {
		t.Fatalf("got locations %+v, want [media/photos]", gotLocations)
	}

	// Drive root itself is rejected without invoking callback.
	ctrl.mu.Lock()
	ctrl.albumInput = drive
	ctrl.mu.Unlock()
	ctrl.SaveAlbumLocation()
	if len(gotLocations) != 1 {
		t.Fatalf("expected drive root rejected, got locations %+v", gotLocations)
	}

	// Failed switch reverts albumInput to the previous active location.
	failNext = true
	ctrl.mu.Lock()
	ctrl.albumInput = "broken"
	ctrl.mu.Unlock()
	ctrl.SaveAlbumLocation()
	ctrl.mu.RLock()
	input := ctrl.albumInput
	ctrl.mu.RUnlock()
	if input != "media/photos" {
		t.Fatalf("albumInput after failed switch = %q, want media/photos", input)
	}
}
