package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"painless-new/internal/domain"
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
