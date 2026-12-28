package palette

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"painless-new/internal/domain"
	"painless-new/internal/ui/theme"
)

func TestBuildItemsAndGroups(t *testing.T) {
	// No active drive: drive-bound nav & scan disabled; Disconnect hidden; Albums hidden.
	emptyItems := BuildItems(Context{
		Drives: []domain.DriveInfo{
			{ID: "/mnt/a", Name: "USB-A", Path: "/mnt/a", Type: domain.DriveTypeExternal, HasLibrary: true},
		},
		Appearance: "System",
	})

	byID := make(map[string]int, len(emptyItems))
	for i, it := range emptyItems {
		byID[it.ID] = i
	}
	if !emptyItems[byID[ScreenID(domain.ScreenCatalog)]].Disabled {
		t.Fatal("expected Catalog disabled without active drive")
	}
	if !emptyItems[byID[IDActionScan]].Disabled {
		t.Fatal("expected Start Scan disabled without active drive")
	}
	if emptyItems[byID[ScreenID(domain.ScreenSettings)]].Disabled {
		t.Fatal("expected Settings enabled without active drive")
	}
	if _, ok := byID[IDActionDisconnect]; ok {
		t.Fatal("expected Disconnect hidden without active drive")
	}
	if got := emptyItems[byID[DriveID("/mnt/a")]].Description; got == "" {
		t.Fatal("expected drive description populated")
	}

	// Read-only active drive with albums: nav enabled, Disconnect shown, Start Scan disabled.
	ro := domain.DriveInfo{ID: "/mnt/ro", Name: "Backup", Path: "/mnt/ro", Type: domain.DriveTypeExternal, ReadOnly: true}
	items := BuildItems(Context{
		Drives:      []domain.DriveInfo{ro},
		ActiveDrive: &ro,
		Screen:      domain.ScreenDashboard,
		Albums: []AlbumEntry{
			{ID: 1, Name: "Empty", MediaCount: 0},
			{ID: 2, Name: "Solo", MediaCount: 1},
			{ID: 3, Name: "Trip", MediaCount: 12},
		},
		Appearance: "Dark",
	})

	byID = make(map[string]int, len(items))
	for i, it := range items {
		byID[it.ID] = i
	}
	if items[byID[ScreenID(domain.ScreenCatalog)]].Disabled {
		t.Fatal("expected Catalog enabled with active drive")
	}
	if !items[byID[IDActionScan]].Disabled {
		t.Fatal("expected Start Scan disabled on read-only drive")
	}
	if _, ok := byID[IDActionDisconnect]; !ok {
		t.Fatal("expected Disconnect visible with active drive")
	}
	if got := items[byID[AlbumID(1)]].Description; got != "Empty album" {
		t.Fatalf("album 1 desc = %q, want 'Empty album'", got)
	}
	if got := items[byID[AlbumID(2)]].Description; got != "1 item" {
		t.Fatalf("album 2 desc = %q, want '1 item'", got)
	}
	if got := items[byID[AlbumID(3)]].Description; got != "12 items" {
		t.Fatalf("album 3 desc = %q, want '12 items'", got)
	}
}

func TestParseID(t *testing.T) {
	cases := []struct {
		id      string
		want    ActionKind
		screen  domain.Screen
		driveID string
		albumID int64
	}{
		{id: ScreenID(domain.ScreenCatalog), want: ActionScreen, screen: domain.ScreenCatalog},
		{id: "screen:bogus", want: ActionUnknown},
		{id: DriveID("/mnt/usb"), want: ActionDrive, driveID: "/mnt/usb"},
		{id: "drive:", want: ActionUnknown},
		{id: AlbumID(42), want: ActionAlbum, albumID: 42},
		{id: "album:0", want: ActionUnknown},
		{id: "album:notanumber", want: ActionUnknown},
		{id: IDActionToggleTheme, want: ActionQuick},
		{id: "action:unknown", want: ActionUnknown},
	}

	for _, tc := range cases {
		got := ParseID(tc.id)
		if got.Kind != tc.want {
			t.Fatalf("ParseID(%q).Kind = %v, want %v", tc.id, got.Kind, tc.want)
		}
		if got.Screen != tc.screen || got.DriveID != tc.driveID || got.AlbumID != tc.albumID {
			t.Fatalf("ParseID(%q) = %+v, unexpected fields", tc.id, got)
		}
	}
}

func TestControllerOpenFilterActivateAndEscape(t *testing.T) {
	drv := domain.DriveInfo{ID: "/d1", Name: "MediaDrive", Path: "/d1", Type: domain.DriveTypeExternal}
	var activated []string

	ctrl := NewController(Options{
		BuildContext: func() Context {
			return Context{
				Drives:      []domain.DriveInfo{drv},
				ActiveDrive: &drv,
				Screen:      domain.ScreenDashboard,
				Albums:      []AlbumEntry{{ID: 7, Name: "Japan Trip", MediaCount: 4}},
				Appearance:  "System",
			}
		},
		OnExecute: func(id string) { activated = append(activated, id) },
	})

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ui.Box(c).Fill().Children(func() {
			ctrl.View(c)
		})
	}, 960, 720)

	if ctrl.IsOpen() {
		t.Fatal("expected palette closed initially")
	}

	ctrl.Open()
	tt.Frame()
	if !tt.HasText("Navigation") || !tt.HasText("Quick Actions") {
		t.Fatalf("expected palette groups in dialog, texts: %q", tt.Texts())
	}

	// Filter to album (virtualized below the fold until matched) and activate with Enter.
	tt.Type("japan")
	tt.Frame()
	if !tt.HasText("Japan Trip") {
		t.Fatalf("expected filtered album 'Japan Trip' in dialog, texts: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if ctrl.IsOpen() {
		t.Fatal("expected palette closed after activating item")
	}
	if len(activated) != 1 || activated[0] != AlbumID(7) {
		t.Fatalf("activated = %v, want [%s]", activated, AlbumID(7))
	}

	// Reopen resets query; Escape closes without activating.
	ctrl.Open()
	tt.Frame()
	if ctrl.state.Query != "" {
		t.Fatalf("expected query cleared on reopen, got %q", ctrl.state.Query)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ctrl.IsOpen() {
		t.Fatal("expected palette closed after Escape")
	}
	if len(activated) != 1 {
		t.Fatalf("Escape should not activate commands, got %v", activated)
	}
}
