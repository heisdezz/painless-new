package dashboard

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/ui/theme"
)

func TestDashboardRendersStatsAndRecent(t *testing.T) {
	c := NewController()
	drive := domain.DriveInfo{
		ID: "/media/usb", Name: "USB1", Path: "/media/usb", FileSystem: "exfat",
		TotalBytes: 100 << 30, FreeBytes: 40 << 30, UsedPercentage: 60, HasLibrary: true,
	}
	stats := domain.LibraryStats{
		TotalItems: 2, TotalAlbums: 1, LibraryBytes: 6144,
		ByKind: []domain.KindBreakdown{
			{Kind: domain.MediaKindImage, Count: 1, Bytes: 2048},
			{Kind: domain.MediaKindVideo, Count: 1, Bytes: 4096},
		},
		TopFolders: []domain.FolderSize{{Name: "DCIM", Count: 1, Bytes: 2048}, {Name: "Videos", Count: 1, Bytes: 4096}},
		Recent: []domain.MediaItem{
			{ID: 1, CurrentRelativePath: "DCIM/a.jpg", FileSize: 2048, MIMEType: "image/jpeg"},
		},
		RecentAlbums: []domain.Album{{ID: 1, Name: "Trips", RelativePath: "albums/trips"}},
	}
	c.Set(&drive, driveconfig.Defaults(), stats)

	view := func(ctx *ui.Context) {
		theme.Apply(ctx)
		c.View(ctx, 0)
	}
	tt := ui.NewTester(view, 1024, 900)
	tt.Frame()
	for _, want := range []string{"USB1", "Media items", "a.jpg", "Trips", "Recent media"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in dashboard, texts: %q", want, tt.Texts())
		}
	}
	if len(TreeNodes(stats)) != 2 || len(KindSlices(stats)) != 2 {
		t.Fatalf("unexpected chart data: %v %v", TreeNodes(stats), KindSlices(stats))
	}
}

func TestDashboardEmptyLibrary(t *testing.T) {
	c := NewController()
	drive := domain.DriveInfo{ID: "/media/usb", Name: "USB1", Path: "/media/usb"}
	c.Set(&drive, driveconfig.Defaults(), domain.LibraryStats{})
	view := func(ctx *ui.Context) {
		theme.Apply(ctx)
		c.View(ctx, 0)
	}
	tt := ui.NewTester(view, 1024, 740)
	tt.Frame()
	if !tt.HasText("Library connected — no media yet") {
		t.Fatalf("expected empty state, texts: %q", tt.Texts())
	}
}
