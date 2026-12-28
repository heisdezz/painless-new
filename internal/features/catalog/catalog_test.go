package catalog

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/storage"
	"painless-new/internal/ui/components/mediacard"
	"painless-new/internal/ui/theme"
)

func waitFor(t *testing.T, msg string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", msg)
}

func disableFFmpeg(ctrl *Controller) {
	ctrl.mu.Lock()
	if ctrl.thumbs != nil {
		ctrl.thumbs.ffmpeg = "/nonexistent-ffmpeg-test"
		ctrl.thumbs.ffmpegFound = false
	}
	ctrl.mu.Unlock()
}

func TestCatalogFiltersSelectionAndFavorite(t *testing.T) {
	drive := t.TempDir()
	imgRel := filepath.Join("photos", "beach.jpg")
	favRel := filepath.Join("photos", "mountain.jpg")
	vidRel := filepath.Join("videos", "clip.mp4")

	writeTestJPEG(t, filepath.Join(drive, imgRel), 16, 12)
	writeTestJPEG(t, filepath.Join(drive, favRel), 16, 12)
	vidPath := filepath.Join(drive, vidRel)
	if err := os.MkdirAll(filepath.Dir(vidPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vidPath, []byte("not a real video"), 0o644); err != nil {
		t.Fatal(err)
	}

	db, err := storage.Open(drive, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	ctx := context.Background()
	repo := storage.NewMediaRepo(db)
	dur := 65
	inserted, err := repo.InsertBatch(ctx, []domain.MediaItem{
		{
			FileHash:             "hash-beach",
			OriginalRelativePath: filepath.ToSlash(imgRel),
			CurrentRelativePath:  filepath.ToSlash(imgRel),
			FileSize:             1024,
			MIMEType:             "image/jpeg",
		},
		{
			FileHash:             "hash-mountain",
			OriginalRelativePath: filepath.ToSlash(favRel),
			CurrentRelativePath:  filepath.ToSlash(favRel),
			FileSize:             2048,
			MIMEType:             "image/jpeg",
		},
		{
			FileHash:             "hash-clip",
			OriginalRelativePath: filepath.ToSlash(vidRel),
			CurrentRelativePath:  filepath.ToSlash(vidRel),
			FileSize:             4096,
			MIMEType:             "video/mp4",
			DurationSeconds:      &dur,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	beachID, mountainID, clipID := inserted[0].ID, inserted[1].ID, inserted[2].ID

	if err := repo.SetFavoriteBatch(ctx, []int64{mountainID}, true); err != nil {
		t.Fatal(err)
	}
	tagRes, err := db.Raw().ExecContext(ctx, `INSERT INTO tags(name, color_hex, category) VALUES ('trip', '#00aa55', 'travel')`)
	if err != nil {
		t.Fatal(err)
	}
	tagID, err := tagRes.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Raw().ExecContext(ctx, `INSERT INTO media_tags(media_id, tag_id) VALUES (?, ?)`, beachID, tagID); err != nil {
		t.Fatal(err)
	}

	ctrl := NewController()
	defer ctrl.CancelAndWait()

	drv := domain.DriveInfo{ID: drive, Name: "CatalogDrive", Path: drive, Type: domain.DriveTypeExternal}
	ctrl.Attach(&drv, db, driveconfig.Defaults())
	disableFFmpeg(ctrl)

	waitFor(t, "initial catalog load", func() bool {
		snap := ctrl.Snapshot()
		return !snap.Loading && len(snap.Items) == 3
	})

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ctrl.View(c, 0)
	}, 922, 700)

	for _, tab := range []string{"All", "Images", "Videos", "Favorites"} {
		if !tt.HasText(tab) {
			t.Fatalf("missing tab %q, texts: %q", tab, tt.Texts())
		}
	}
	if !tt.HasText("3 items") {
		t.Fatalf("missing count '3 items', texts: %q", tt.Texts())
	}
	for _, name := range []string{"beach.jpg", "mountain.jpg", "clip.mp4"} {
		if !tt.HasText(name) {
			t.Fatalf("missing media item %q, texts: %q", name, tt.Texts())
		}
	}

	// Thumbnail pipeline: image reaches ThumbReady, video reaches ThumbFailed when ffmpeg is absent.
	waitFor(t, "thumbnail results", func() bool {
		ctrl.mu.RLock()
		defer ctrl.mu.RUnlock()
		return ctrl.thumbState[beachID] == mediacard.ThumbReady &&
			ctrl.thumbState[clipID] == mediacard.ThumbFailed
	})

	// Click Favorites tab and verify only favorited item remains.
	if err := tt.Click("Favorites"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitFor(t, "favorites reload", func() bool {
		snap := ctrl.Snapshot()
		return !snap.Loading && snap.Total == 1
	})
	tt.Frame()
	if !tt.HasText("mountain.jpg") || tt.HasText("beach.jpg") || tt.HasText("clip.mp4") {
		t.Fatalf("expected only mountain.jpg under Favorites, texts: %q", tt.Texts())
	}

	// Clear filters and verify all 3 items return.
	ctrl.ClearFilters()
	waitFor(t, "clear filters reload", func() bool {
		snap := ctrl.Snapshot()
		return !snap.Loading && len(snap.Items) == 3
	})
	tt.Frame()
	for _, name := range []string{"beach.jpg", "mountain.jpg", "clip.mp4"} {
		if !tt.HasText(name) {
			t.Fatalf("expected %q after ClearFilters, texts: %q", name, tt.Texts())
		}
	}

	// Select non-favorited item and verify floating selection bar.
	ctrl.selection.Add(beachID)
	tt.Frame()
	if !tt.HasText("1 selected") || !tt.HasText("Favorite") {
		t.Fatalf("expected selection bar with '1 selected' and 'Favorite', texts: %q", tt.Texts())
	}

	// Toggle favorite on selected item.
	ctrl.ToggleFavoriteSelected()
	waitFor(t, "beach.jpg favorited", func() bool {
		for _, item := range ctrl.Snapshot().Items {
			if item.ID == beachID {
				return item.IsFavorite
			}
		}
		return false
	})

	// Clear selection and verify overlay disappears.
	ctrl.ClearSelection()
	tt.Frame()
	if tt.HasText("1 selected") {
		t.Fatalf("expected selection bar hidden after ClearSelection, texts: %q", tt.Texts())
	}
}

func TestCatalogReadOnlyRejectsFavoriteAndLoadThumbsOff(t *testing.T) {
	drive := t.TempDir()
	imgRel := filepath.Join("photos", "ro.jpg")
	writeTestJPEG(t, filepath.Join(drive, imgRel), 16, 12)

	rwDB, err := storage.Open(drive, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	inserted, err := storage.NewMediaRepo(rwDB).InsertBatch(context.Background(), []domain.MediaItem{
		{
			FileHash:             "hash-ro",
			OriginalRelativePath: filepath.ToSlash(imgRel),
			CurrentRelativePath:  filepath.ToSlash(imgRel),
			FileSize:             512,
			MIMEType:             "image/jpeg",
		},
	})
	if err != nil {
		_ = rwDB.Close()
		t.Fatal(err)
	}
	itemID := inserted[0].ID
	if err := rwDB.Close(); err != nil {
		t.Fatal(err)
	}

	roDB, err := storage.Open(drive, storage.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = roDB.Close() }()

	var lastToastText, lastToastType string
	ctrl := NewController()
	defer ctrl.CancelAndWait()
	ctrl.OnNotify = func(text, toastType string) {
		lastToastText = text
		lastToastType = toastType
	}

	cfg := driveconfig.Defaults()
	cfg.LoadThumbs = false
	drv := domain.DriveInfo{ID: drive, Name: "RODrive", Path: drive, Type: domain.DriveTypeExternal, ReadOnly: true}
	ctrl.Attach(&drv, roDB, cfg)

	waitFor(t, "read-only catalog load", func() bool {
		snap := ctrl.Snapshot()
		return !snap.Loading && len(snap.Items) == 1
	})

	ctrl.selection.Add(itemID)
	ctrl.ToggleFavoriteSelected()

	if lastToastType != components.ToastWarning || lastToastText == "" {
		t.Fatalf("expected warning notification, got type=%q text=%q", lastToastType, lastToastText)
	}
	for _, item := range ctrl.Snapshot().Items {
		if item.ID == itemID && item.IsFavorite {
			t.Fatal("read-only item unexpectedly became favorited")
		}
	}

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ctrl.View(c, 0)
	}, 922, 700)
	tt.Frame()

	ctrl.mu.RLock()
	thumbCount := len(ctrl.thumbState)
	ctrl.mu.RUnlock()
	if thumbCount != 0 {
		t.Fatalf("expected empty thumbState when LoadThumbs=false, got %d entries", thumbCount)
	}
}

func TestCatalogEmptyStates(t *testing.T) {
	drive := t.TempDir()
	db, err := storage.Open(drive, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	discoverCalled := false
	ctrl := NewController()
	defer ctrl.CancelAndWait()
	ctrl.OnDiscover = func() { discoverCalled = true }

	drv := domain.DriveInfo{ID: drive, Name: "EmptyDrive", Path: drive, Type: domain.DriveTypeExternal}
	ctrl.Attach(&drv, db, driveconfig.Defaults())

	waitFor(t, "empty catalog load", func() bool {
		return !ctrl.Snapshot().Loading
	})

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ctrl.View(c, 0)
	}, 922, 700)

	if !tt.HasText("No media in this library") || !tt.HasText("Go to Discover") {
		t.Fatalf("missing empty-library state, texts: %q", tt.Texts())
	}
	if err := tt.Click("Go to Discover"); err != nil {
		t.Fatal(err)
	}
	if !discoverCalled {
		t.Fatal("expected Go to Discover button to invoke OnDiscover")
	}

	// Seed 1 item, attach, and search for a non-matching term.
	if _, err := storage.NewMediaRepo(db).InsertBatch(context.Background(), []domain.MediaItem{
		{
			FileHash:             "hash-one",
			OriginalRelativePath: "photos/one.jpg",
			CurrentRelativePath:  "photos/one.jpg",
			FileSize:             128,
			MIMEType:             "image/jpeg",
		},
	}); err != nil {
		t.Fatal(err)
	}

	ctrl.Attach(&drv, db, driveconfig.Defaults())
	waitFor(t, "seeded catalog load", func() bool {
		snap := ctrl.Snapshot()
		return !snap.Loading && snap.TotalAll == 1
	})

	ctrl.mu.Lock()
	ctrl.search = "zzznomatch"
	ctrl.appliedSearch = "zzznomatch" // simulate the debounce having elapsed
	ctrl.mu.Unlock()
	ctrl.Reload()

	waitFor(t, "unmatched search reload", func() bool {
		snap := ctrl.Snapshot()
		return !snap.Loading && snap.TotalAll == 1 && len(snap.Items) == 0
	})
	tt.Frame()

	if !tt.HasText("No matching media") || !tt.HasText("Clear Filters") {
		t.Fatalf("missing no-matching-media state, texts: %q", tt.Texts())
	}
}

func TestCatalogSortDefaultsFromDriveConfig(t *testing.T) {
	drive := t.TempDir()
	db, err := storage.Open(drive, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	cfg := driveconfig.Defaults()
	cfg.DefaultSort = "name"
	cfg.DefaultSortOrder = "asc"

	ctrl := NewController()
	defer ctrl.CancelAndWait()

	drv := domain.DriveInfo{ID: drive, Name: "SortDrive", Path: drive, Type: domain.DriveTypeExternal}
	ctrl.Attach(&drv, db, cfg)
	waitFor(t, "sort defaults load", func() bool {
		return !ctrl.Snapshot().Loading
	})

	ctrl.mu.RLock()
	gotSort := ctrl.sortChoice
	gotAsc := ctrl.asc
	ctrl.mu.RUnlock()

	if gotSort != "Name" || !gotAsc {
		t.Fatalf("got sortChoice=%q asc=%t, want Name / true", gotSort, gotAsc)
	}
}

func TestCatalogPagination(t *testing.T) {
	drive := t.TempDir()
	db, err := storage.Open(drive, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	const totalItems = 130
	batch := make([]domain.MediaItem, totalItems)
	for i := range totalItems {
		rel := fmt.Sprintf("photos/item-%03d.jpg", i+1)
		batch[i] = domain.MediaItem{
			FileHash:             fmt.Sprintf("hash-page-%03d", i+1),
			OriginalRelativePath: rel,
			CurrentRelativePath:  rel,
			FileSize:             int64(1000 + i),
			MIMEType:             "image/jpeg",
		}
	}

	ctx := context.Background()
	repo := storage.NewMediaRepo(db)
	inserted, err := repo.InsertBatch(ctx, batch)
	if err != nil {
		t.Fatal(err)
	}

	favIDs := make([]int64, 61)
	for i := range favIDs {
		favIDs[i] = inserted[i].ID
	}
	if err := repo.SetFavoriteBatch(ctx, favIDs, true); err != nil {
		t.Fatal(err)
	}

	cfg := driveconfig.Defaults()
	cfg.LoadThumbs = false
	ctrl := NewController()
	defer ctrl.CancelAndWait()

	drv := domain.DriveInfo{ID: drive, Name: "PageDrive", Path: drive, Type: domain.DriveTypeExternal}
	ctrl.Attach(&drv, db, cfg)

	waitFor(t, "initial paged load", func() bool {
		snap := ctrl.Snapshot()
		return !snap.Loading && snap.Total == totalItems && len(snap.Items) == 60
	})

	snap := ctrl.Snapshot()
	if snap.Page != 1 || snap.PageSize != 60 || snap.TotalPages != 3 {
		t.Fatalf("initial snapshot = page:%d size:%d pages:%d, want 1/60/3", snap.Page, snap.PageSize, snap.TotalPages)
	}
	page1IDs := make(map[int64]struct{}, len(snap.Items))
	for _, item := range snap.Items {
		page1IDs[item.ID] = struct{}{}
	}

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ctrl.View(c, 0)
	}, 922, 700)

	if !tt.HasText("1–60 of 130") || !tt.HasText("Page 1 of 3") {
		t.Fatalf("missing initial pagination labels, texts: %q", tt.Texts())
	}

	// Next page loads 60 distinct items.
	if err := tt.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "page 2 load", func() bool {
		s := ctrl.Snapshot()
		return !s.Loading && s.Page == 2 && len(s.Items) == 60
	})
	tt.Frame()
	if !tt.HasText("61–120 of 130") || !tt.HasText("Page 2 of 3") {
		t.Fatalf("missing page 2 pagination labels, texts: %q", tt.Texts())
	}
	for _, item := range ctrl.Snapshot().Items {
		if _, dup := page1IDs[item.ID]; dup {
			t.Fatalf("item ID %d appeared on both page 1 and page 2", item.ID)
		}
	}

	// Last page loads the remaining 10 items.
	if err := tt.Click("Last page"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "page 3 load", func() bool {
		s := ctrl.Snapshot()
		return !s.Loading && s.Page == 3 && len(s.Items) == 10
	})
	tt.Frame()
	if !tt.HasText("121–130 of 130") || !tt.HasText("Page 3 of 3") {
		t.Fatalf("missing page 3 pagination labels, texts: %q", tt.Texts())
	}

	// Changing page size resets to page 1.
	ctrl.SetPageSize(120)
	waitFor(t, "page size 120 reload", func() bool {
		s := ctrl.Snapshot()
		return !s.Loading && s.Page == 1 && s.PageSize == 120 && len(s.Items) == 120 && s.TotalPages == 2
	})
	tt.Frame()
	if !tt.HasText("1–120 of 130") {
		t.Fatalf("expected '1–120 of 130' after SetPageSize(120), texts: %q", tt.Texts())
	}

	ctrl.SetPageSize(60)
	waitFor(t, "page size 60 reload", func() bool {
		s := ctrl.Snapshot()
		return !s.Loading && s.Page == 1 && s.PageSize == 60 && len(s.Items) == 60
	})

	// Navigating to page 2 then switching to Favorites resets to page 1.
	ctrl.SetPage(2)
	waitFor(t, "back to page 2", func() bool {
		s := ctrl.Snapshot()
		return !s.Loading && s.Page == 2 && len(s.Items) == 60
	})
	tt.Frame()
	if err := tt.Click("Favorites"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitFor(t, "favorites page 1 reload", func() bool {
		s := ctrl.Snapshot()
		return !s.Loading && s.Page == 1 && s.Total == 61 && len(s.Items) == 60
	})

	// Unfavoriting the sole item on Favorites page 2 clamps back to page 1.
	ctrl.SetPage(2)
	waitFor(t, "favorites page 2 load", func() bool {
		s := ctrl.Snapshot()
		return !s.Loading && s.Page == 2 && len(s.Items) == 1
	})
	lastFavID := ctrl.Snapshot().Items[0].ID
	ctrl.selection.Add(lastFavID)
	ctrl.ToggleFavoriteSelected()
	waitFor(t, "clamp after unfavoriting last item on page 2", func() bool {
		s := ctrl.Snapshot()
		return !s.Loading && s.Page == 1 && s.Total == 60 && len(s.Items) == 60
	})
}

func TestCatalogSearchDebounceAppliesAfterPause(t *testing.T) {
	drive := t.TempDir()
	db, err := storage.Open(drive, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := storage.NewMediaRepo(db).InsertBatch(context.Background(), []domain.MediaItem{
		{FileHash: "hash-a", OriginalRelativePath: "photos/alpha.jpg", CurrentRelativePath: "photos/alpha.jpg", FileSize: 128, MIMEType: "image/jpeg"},
		{FileHash: "hash-b", OriginalRelativePath: "photos/beta.jpg", CurrentRelativePath: "photos/beta.jpg", FileSize: 128, MIMEType: "image/jpeg"},
	}); err != nil {
		t.Fatal(err)
	}
	drv := domain.DriveInfo{ID: drive, Name: "DebounceDrive", Path: drive, Type: domain.DriveTypeExternal}
	ctrl := NewController()
	defer ctrl.CancelAndWait()
	ctrl.Attach(&drv, db, driveconfig.Defaults())
	waitFor(t, "initial load", func() bool {
		snap := ctrl.Snapshot()
		return !snap.Loading && len(snap.Items) == 2
	})

	// Typing only changes the draft; checkFilterChange schedules the
	// debounce but must not reload with the new term yet.
	ctrl.mu.Lock()
	ctrl.search = "alpha"
	ctrl.mu.Unlock()
	ctrl.checkFilterChange()
	ctrl.mu.RLock()
	applied := ctrl.appliedSearch
	ctrl.mu.RUnlock()
	if applied != "" {
		t.Fatalf("search applied immediately (%q); want debounced", applied)
	}
	if snap := ctrl.Snapshot(); len(snap.Items) != 2 {
		t.Fatalf("items filtered before debounce elapsed: %d", len(snap.Items))
	}

	// After the pause the term applies; the next checkFilterChange (as in
	// the app's redraw-after-emitChange View pass) reloads with it.
	waitFor(t, "debounced search applied", func() bool {
		ctrl.mu.RLock()
		defer ctrl.mu.RUnlock()
		return ctrl.appliedSearch == "alpha"
	})
	ctrl.checkFilterChange()
	waitFor(t, "filtered reload", func() bool {
		snap := ctrl.Snapshot()
		return !snap.Loading && len(snap.Items) == 1 && snap.Items[0].Name() == "alpha.jpg"
	})

	// ClearFilters applies immediately and cancels any pending debounce.
	ctrl.ClearFilters()
	waitFor(t, "cleared reload", func() bool {
		snap := ctrl.Snapshot()
		return !snap.Loading && len(snap.Items) == 2
	})
}
