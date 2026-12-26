package drives

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"painless-new/internal/domain"
	"painless-new/internal/ui/theme"
)

type fakeDetector struct {
	mu     sync.Mutex
	drives []domain.DriveInfo
	err    error
}

func (f *fakeDetector) Detect(_ context.Context) ([]domain.DriveInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	out := make([]domain.DriveInfo, len(f.drives))
	copy(out, f.drives)
	return out, nil
}

func (f *fakeDetector) set(list []domain.DriveInfo) {
	f.mu.Lock()
	f.drives = list
	f.mu.Unlock()
}

func TestServiceSortsExternalAndLibraryFirst(t *testing.T) {
	fd := &fakeDetector{drives: []domain.DriveInfo{
		{ID: "/", Name: "System", Type: domain.DriveTypeInternal, Path: "/"},
		{ID: "/run/media/b", Name: "Backup", Type: domain.DriveTypeExternal, Path: "/run/media/b", HasLibrary: false},
		{ID: "/run/media/a", Name: "Photos", Type: domain.DriveTypeExternal, Path: "/run/media/a", HasLibrary: true},
	}}
	svc := NewService(fd)
	list, err := svc.ListDrives(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("len(list) = %d, want 3", len(list))
	}
	if list[0].ID != "/run/media/a" || list[1].ID != "/run/media/b" || list[2].ID != "/" {
		t.Fatalf("unexpected order: %+v", list)
	}
}

func TestHasLibraryAndIsReadOnly(t *testing.T) {
	dir := t.TempDir()
	if HasLibrary(dir) {
		t.Error("expected empty dir to not have library")
	}
	if IsReadOnly(dir) {
		t.Error("expected temp dir to be writable")
	}
	if err := os.WriteFile(filepath.Join(dir, LibraryDBFilename), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !HasLibrary(dir) {
		t.Error("expected dir with .media_library.db to report HasLibrary=true")
	}
}

func TestMonitorEmitsMountAndUnmount(t *testing.T) {
	fd := &fakeDetector{}
	svc := NewService(fd)

	var mu sync.Mutex
	var gotEvents []domain.DriveEvent
	mon := NewMonitor(svc, 20*time.Millisecond, func(_ []domain.DriveInfo, events []domain.DriveEvent) {
		mu.Lock()
		gotEvents = append(gotEvents, events...)
		mu.Unlock()
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Seed empty
	if _, err := mon.RefreshNow(ctx); err != nil {
		t.Fatal(err)
	}

	// Mount
	fd.set([]domain.DriveInfo{{ID: "/media/usb", Name: "USB", Type: domain.DriveTypeExternal, Path: "/media/usb"}})
	if _, err := mon.RefreshNow(ctx); err != nil {
		t.Fatal(err)
	}

	// Unmount
	fd.set(nil)
	if _, err := mon.RefreshNow(ctx); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	if len(gotEvents) != 2 {
		mu.Unlock()
		t.Fatalf("got %d events, want 2: %+v", len(gotEvents), gotEvents)
	}
	if gotEvents[0].Type != domain.DriveEventMounted || gotEvents[1].Type != domain.DriveEventUnmounted {
		mu.Unlock()
		t.Fatalf("unexpected events: %+v", gotEvents)
	}
	mu.Unlock()

	// Start/Stop cleanly without leaking
	mon.Start(ctx)
	time.Sleep(35 * time.Millisecond)
	mon.Stop()
}

func TestPickerViewEmptyAndSelection(t *testing.T) {
	refreshed := false
	emptyTT := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		PickerView(c, PickerOptions{
			OnRefresh: func() { refreshed = true },
		})
	}, 820, 740)

	if !emptyTT.HasText("No drives detected") {
		t.Fatalf("expected empty state, texts: %q", emptyTT.Texts())
	}
	if err := emptyTT.Click("Refresh Drives"); err != nil {
		t.Fatal(err)
	}
	if !refreshed {
		t.Error("expected refresh callback to run")
	}

	var selected domain.DriveInfo
	sample := []domain.DriveInfo{
		{
			ID:             "/run/media/user/Photos",
			Name:           "Photos",
			Type:           domain.DriveTypeExternal,
			Path:           "/run/media/user/Photos",
			FileSystem:     "exfat",
			TotalBytes:     100 * 1024 * 1024 * 1024,
			FreeBytes:      40 * 1024 * 1024 * 1024,
			UsedPercentage: 60,
			HasLibrary:     true,
		},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		PickerView(c, PickerOptions{
			Drives:   sample,
			OnSelect: func(d domain.DriveInfo) { selected = d },
		})
	}, 820, 740)

	if !tt.HasText("Photos") || !tt.HasText("Library") {
		t.Fatalf("expected drive card and library badge, texts: %q", tt.Texts())
	}
	if err := tt.Click("Open drive Photos at /run/media/user/Photos"); err != nil {
		t.Fatal(err)
	}
	if selected.ID != "/run/media/user/Photos" {
		t.Fatalf("selected = %q, want /run/media/user/Photos", selected.ID)
	}
}
