package discover

import (
	"testing"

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
