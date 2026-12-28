package settings

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/lib/logging"
	"painless-new/internal/storage"
	"painless-new/internal/ui/theme"
)

type stubBackups struct {
	dbPath   string
	size     int64
	report   string
	ok       bool
	list     []BackupInfo
	restored string
}

func (s *stubBackups) DBPath() string { return s.dbPath }
func (s *stubBackups) DBSizeBytes() int64 {
	return s.size
}
func (s *stubBackups) IntegrityCheck(_ context.Context) (string, bool) {
	return s.report, s.ok
}
func (s *stubBackups) CreateBackup(_ context.Context) (BackupInfo, error) {
	b := BackupInfo{Name: "media_library-test.db", Path: "/drv/.painless/backups/media_library-test.db", SizeBytes: 4096}
	s.list = append([]BackupInfo{b}, s.list...)
	return b, nil
}
func (s *stubBackups) ListBackups() ([]BackupInfo, error) {
	return s.list, nil
}
func (s *stubBackups) RestoreBackup(path string) error {
	s.restored = path
	return nil
}

func TestSettingsGeneralBackupsAndLogsUI(t *testing.T) {
	drive := t.TempDir()
	logger := logging.New(50)
	logger.Info("drive", "opened test drive")
	logger.Warn("scan", "skipped corrupt file")

	bkp := &stubBackups{
		dbPath: filepath.Join(drive, storage.LibraryDBFilename),
		size:   8192,
		report: "ok",
		ok:     true,
	}

	var savedCfg driveconfig.Settings
	var gotAppearance mygo.ThemeSource
	ctrl := NewController(Options{
		Backups: bkp,
		Logger:  logger,
		OnSaveConfig: func(cfg driveconfig.Settings) error {
			savedCfg = cfg
			return nil
		},
		OnSetAppearance: func(src mygo.ThemeSource) {
			gotAppearance = src
		},
	})
	drv := domain.DriveInfo{ID: drive, Name: "TestUSB", Path: drive, Type: domain.DriveTypeExternal}
	ctrl.Attach(&drv, driveconfig.Defaults())
	ctrl.Wait()

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ctrl.View(c, 0)
	}, 1024, 760)

	if !tt.HasText("General") || !tt.HasText("Backups") || !tt.HasText("Logs") {
		t.Fatalf("expected Settings categories, texts: %q", tt.Texts())
	}

	// Toggle switch persists preference.
	ctrl.mu.Lock()
	ctrl.loadThumbs = false
	ctrl.mu.Unlock()
	ctrl.SavePreferences()
	if savedCfg.LoadThumbs {
		t.Fatal("expected load_thumbs saved as false")
	}

	// Theme update invokes callback.
	ctrl.mu.Lock()
	ctrl.themeChoice = "Dark"
	ctrl.mu.Unlock()
	ctrl.ApplyThemeChoice()
	if gotAppearance != mygo.ThemeDark {
		t.Fatalf("got appearance %v, want Dark", gotAppearance)
	}

	// Switch to Backups category, check integrity, create backup, open restore dialog.
	ctrl.SetCategory(CategoryBackups)
	tt.Frame()
	if err := tt.Click("Check Integrity"); err != nil {
		t.Fatal(err)
	}
	ctrl.Wait()
	tt.Frame()
	if !tt.HasText("Integrity OK") {
		t.Fatalf("expected Integrity OK badge, texts: %q", tt.Texts())
	}
	if err := tt.Click("Create Backup"); err != nil {
		t.Fatal(err)
	}
	ctrl.Wait()
	tt.Frame()
	if !tt.HasText("media_library-test.db") {
		t.Fatalf("expected created snapshot in list, texts: %q", tt.Texts())
	}
	if err := tt.Click("Restore media_library-test.db"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !ctrl.Snapshot().RestoreOpen {
		t.Fatal("expected restore dialog open")
	}
	ctrl.ConfirmRestore()
	ctrl.Wait()
	if bkp.restored != "/drv/.painless/backups/media_library-test.db" {
		t.Fatalf("restored = %q, want snapshot path", bkp.restored)
	}

	// Switch to Logs category, verify entries render, export, and clear.
	ctrl.SetCategory(CategoryLogs)
	tt.Frame()
	if !tt.HasText("opened test drive") || !tt.HasText("skipped corrupt file") {
		t.Fatalf("expected log entries rendered, texts: %q", tt.Texts())
	}

	exportPath := filepath.Join(drive, "exported-logs.txt")
	ctrl.SetExportLogPicker(func(_, _ string) (string, error) { return exportPath, nil })
	ctrl.ExportLogs()
	ctrl.Wait()
	data, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("read exported logs: %v", err)
	}
	if !strings.Contains(string(data), "opened test drive") {
		t.Fatalf("exported logs missing entry: %q", string(data))
	}

	if err := tt.Click("Clear"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(ctrl.FilteredLogs()) != 0 {
		t.Fatalf("expected logs cleared, got %d", len(ctrl.FilteredLogs()))
	}
}
