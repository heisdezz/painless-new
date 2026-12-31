package albums

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/ui/theme"
)

func TestFilterAndSortAlbumMedia(t *testing.T) {
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	media := []domain.MediaItem{
		{ID: 1, CurrentRelativePath: "albums/A/bravo.jpg", MIMEType: "image/jpeg", FileSize: 300, CreatedAt: base.Add(1 * time.Hour), MetadataJSON: `{"camera":"Fujifilm"}`},
		{ID: 2, CurrentRelativePath: "albums/A/Alpha.png", MIMEType: "image/png", FileSize: 100, CreatedAt: base.Add(3 * time.Hour), IsFavorite: true},
		{ID: 3, CurrentRelativePath: "albums/A/clip.mp4", MIMEType: "video/mp4", FileSize: 500, CreatedAt: base.Add(2 * time.Hour), IsFavorite: true},
		{ID: 4, CurrentRelativePath: "albums/A/echo.jpg", MIMEType: "image/jpeg", FileSize: 300, CreatedAt: base.Add(1 * time.Hour)},
	}
	origIDs := []int64{1, 2, 3, 4}
	tags := map[int64][]domain.Tag{
		1: {{Name: "Beach"}, {Name: "Summer"}},
		2: {{Name: "beach"}},
		3: {{Name: "Action"}},
	}

	ids := func(items []domain.MediaItem) []int64 {
		out := make([]int64, len(items))
		for i, item := range items {
			out[i] = item.ID
		}
		return out
	}

	cases := []struct {
		name string
		opts detailFilterOptions
		want []int64
	}{
		{name: "default date desc", opts: detailFilterOptions{Sort: "Date", Asc: false}, want: []int64{2, 3, 4, 1}},
		{name: "date asc tie-break by id", opts: detailFilterOptions{Sort: "Date", Asc: true}, want: []int64{1, 4, 3, 2}},
		{name: "added desc", opts: detailFilterOptions{Sort: "Added", Asc: false}, want: []int64{4, 3, 2, 1}},
		{name: "added asc", opts: detailFilterOptions{Sort: "Added", Asc: true}, want: []int64{1, 2, 3, 4}},
		{name: "name asc case-insensitive", opts: detailFilterOptions{Sort: "Name", Asc: true}, want: []int64{2, 1, 3, 4}},
		{name: "name desc case-insensitive", opts: detailFilterOptions{Sort: "Name", Asc: false}, want: []int64{4, 3, 1, 2}},
		{name: "size asc tie-break by id", opts: detailFilterOptions{Sort: "Size", Asc: true}, want: []int64{2, 1, 4, 3}},
		{name: "size desc tie-break by id", opts: detailFilterOptions{Sort: "Size", Asc: false}, want: []int64{3, 4, 1, 2}},
		{name: "kind images", opts: detailFilterOptions{KindTab: detailKindImages, Sort: "Added", Asc: true}, want: []int64{1, 2, 4}},
		{name: "kind videos", opts: detailFilterOptions{KindTab: detailKindVideos, Sort: "Added", Asc: true}, want: []int64{3}},
		{name: "kind favorites", opts: detailFilterOptions{KindTab: detailKindFavorites, Sort: "Added", Asc: true}, want: []int64{2, 3}},
		{name: "tag case-insensitive", opts: detailFilterOptions{Tag: "BEACH", Sort: "Added", Asc: true}, want: []int64{1, 2}},
		{name: "all tags sentinel", opts: detailFilterOptions{Tag: allTagsChoice, Sort: "Added", Asc: true}, want: []int64{1, 2, 3, 4}},
		{name: "missing tag yields empty", opts: detailFilterOptions{Tag: "Nope", Sort: "Added", Asc: true}, want: []int64{}},
		{name: "search metadata json", opts: detailFilterOptions{Query: "fujifilm", Sort: "Added", Asc: true}, want: []int64{1}},
		{name: "combined kind tag search", opts: detailFilterOptions{KindTab: detailKindImages, Tag: "Beach", Query: "alpha", Sort: "Added", Asc: true}, want: []int64{2}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ids(filterAndSortAlbumMedia(media, tags, tc.opts))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got IDs %v, want %v", got, tc.want)
			}
		})
	}

	if !slices.Equal(ids(media), origIDs) {
		t.Fatalf("filterAndSortAlbumMedia mutated input slice: got %v, want %v", ids(media), origIDs)
	}
}

func TestAvailableTagsAndConfigSortMapping(t *testing.T) {
	tags := map[int64][]domain.Tag{
		1: {{Name: "Sunset"}, {Name: " "}, {Name: "Beach"}},
		2: {{Name: "sunset"}, {Name: "alpine"}},
	}
	got := availableTags(tags)
	want := []string{"alpine", "Beach", "Sunset"}
	if !slices.Equal(got, want) {
		t.Fatalf("availableTags = %v, want %v", got, want)
	}

	for in, exp := range map[string]string{
		"date":    "Date",
		"ADDED":   "Added",
		" name ":  "Name",
		"size":    "Size",
		"unknown": "Date",
		"":        "Date",
	} {
		if got := detailSortChoiceFromConfig(in); got != exp {
			t.Fatalf("detailSortChoiceFromConfig(%q) = %q, want %q", in, got, exp)
		}
	}
}

func TestControllerDetailSortInitializedAndFiltersReset(t *testing.T) {
	env := newTestEnv(t, false)
	env.cfg.DefaultSort = "size"
	env.cfg.DefaultSortOrder = "asc"
	album := env.seedAlbumAndFile(t, "Alpha", "albums/Alpha", "")
	env.attach(t)

	env.ctrl.mu.RLock()
	sortChoice, asc := env.ctrl.detailSortChoice, env.ctrl.detailAsc
	env.ctrl.mu.RUnlock()
	if sortChoice != "Size" || !asc {
		t.Fatalf("expected sort initialized from drive config (Size/asc), got %q/%v", sortChoice, asc)
	}

	env.ctrl.OpenAlbum(album.ID)
	env.ctrl.mu.Lock()
	env.ctrl.detailSearch = "sunset"
	env.ctrl.detailSearchApplied = "sunset"
	env.ctrl.detailKindTab = detailKindVideos
	env.ctrl.detailTagChoice = "Vacation"
	env.ctrl.detailSortChoice = "Name"
	env.ctrl.detailAsc = false
	env.ctrl.mu.Unlock()

	// ClearDetailFilters resets search, kind, and tag while preserving sort order.
	env.ctrl.ClearDetailFilters()
	env.ctrl.mu.RLock()
	if env.ctrl.detailSearch != "" || env.ctrl.detailSearchApplied != "" || env.ctrl.detailKindTab != detailKindAll || env.ctrl.detailTagChoice != allTagsChoice {
		t.Fatalf("expected filters cleared, got search=%q applied=%q kind=%d tag=%q", env.ctrl.detailSearch, env.ctrl.detailSearchApplied, env.ctrl.detailKindTab, env.ctrl.detailTagChoice)
	}
	if env.ctrl.detailSortChoice != "Name" || env.ctrl.detailAsc {
		t.Fatalf("expected sort preserved across ClearDetailFilters, got %q/%v", env.ctrl.detailSortChoice, env.ctrl.detailAsc)
	}
	env.ctrl.mu.RUnlock()

	// BackToGallery clears all filters.
	env.ctrl.mu.Lock()
	env.ctrl.detailKindTab = detailKindFavorites
	env.ctrl.detailTagChoice = "Beach"
	env.ctrl.mu.Unlock()
	env.ctrl.BackToGallery()
	env.ctrl.mu.RLock()
	if env.ctrl.detailKindTab != detailKindAll || env.ctrl.detailTagChoice != allTagsChoice {
		t.Fatalf("expected filters reset on BackToGallery, got kind=%d tag=%q", env.ctrl.detailKindTab, env.ctrl.detailTagChoice)
	}
	env.ctrl.mu.RUnlock()

	// Attach resets sort to the new drive config.
	newCfg := driveconfig.Defaults()
	env.ctrl.Attach(&env.drive, env.albumRepo, env.mediaRepo, env.tagRepo, newCfg)
	waitFor(t, "reattach default sort", func() bool { return !env.ctrl.Snapshot().Loading })
	env.ctrl.mu.RLock()
	sortChoice, asc = env.ctrl.detailSortChoice, env.ctrl.detailAsc
	env.ctrl.mu.RUnlock()
	if sortChoice != "Date" || asc {
		t.Fatalf("expected sort reset to Date/desc on Attach, got %q/%v", sortChoice, asc)
	}
}

func TestUIDetailFiltersSortAndCompactHeader(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, false)
	alpha := env.seedAlbumAndFile(t, "Summer Trip", "albums/Summer Trip", "Coastal road trip photos")
	imgA := env.seedMedia(t, "hash-fs-1", "albums/Summer Trip/bravo.jpg", "image/jpeg", 500, &alpha.ID)
	imgB := env.seedMedia(t, "hash-fs-2", "albums/Summer Trip/alpha.png", "image/png", 100, &alpha.ID)
	vid := env.seedMedia(t, "hash-fs-3", "albums/Summer Trip/surf.mp4", "video/mp4", 900, &alpha.ID)

	if err := env.mediaRepo.SetFavoriteBatch(ctx, []int64{imgB.ID, vid.ID}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := env.tagRepo.SetMediaTags(ctx, imgA.ID, []string{"Beach"}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.tagRepo.SetMediaTags(ctx, vid.ID, []string{"Action"}); err != nil {
		t.Fatal(err)
	}

	env.attach(t)
	env.ctrl.OpenAlbum(alpha.ID)
	waitFor(t, "detail loaded with 3 items", func() bool {
		return env.ctrl.Snapshot().SelectedAlbum != nil && len(env.ctrl.Snapshot().Media) == 3
	})

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		env.ctrl.View(c, 0)
	}, 1024, 760)
	tt.Frame()

	// Compact header keeps Back/Rename/Merge/Delete accessible and inline meta visible.
	for _, want := range []string{"Summer Trip", "albums/Summer Trip · Coastal road trip photos"} {
		if !tt.HasText(want) {
			t.Fatalf("missing compact header text %q, texts: %q", want, tt.Texts())
		}
	}
	for _, label := range []string{"Back", "Rename", "Merge", "Delete", "Filter by tag", "Sort by"} {
		if _, ok := tt.Access(label); !ok {
			t.Fatalf("missing accessible control %q", label)
		}
	}

	// Verify reduced headroom: first card sits near the top of the viewport.
	if info, ok := tt.Access("surf.mp4"); ok && info.Bounds.Y > 120 {
		t.Fatalf("expected compact headroom (card Y <= 120), got Y=%.1f", info.Bounds.Y)
	}

	// Kind segmented tab filtering: Images.
	if err := tt.Click("Images"); err != nil {
		t.Fatalf("click Images tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("bravo.jpg") || !tt.HasText("alpha.png") || tt.HasText("surf.mp4") || !tt.HasText("Showing 2 of 3") {
		t.Fatalf("Images filter mismatch, texts: %q", tt.Texts())
	}

	// Kind segmented tab filtering: Favorites.
	if err := tt.Click("Favorites"); err != nil {
		t.Fatalf("click Favorites tab: %v", err)
	}
	tt.Frame()
	if tt.HasText("bravo.jpg") || !tt.HasText("alpha.png") || !tt.HasText("surf.mp4") || !tt.HasText("Showing 2 of 3") {
		t.Fatalf("Favorites filter mismatch, texts: %q", tt.Texts())
	}

	// Tag filter combined with Favorites (Beach only exists on non-favorite bravo.jpg -> empty state).
	if err := tt.Click("Filter by tag"); err != nil {
		t.Fatalf("open tag filter: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Beach"); err != nil {
		t.Fatalf("select Beach tag: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("No matching media") || !tt.HasText("Clear Filters") {
		t.Fatalf("expected empty state with Clear Filters for Favorites+Beach, texts: %q", tt.Texts())
	}

	// Clear Filters restores all 3 items.
	if err := tt.Click("Clear Filters"); err != nil {
		t.Fatalf("click Clear Filters: %v", err)
	}
	tt.Frame()
	if !tt.HasText("bravo.jpg") || !tt.HasText("alpha.png") || !tt.HasText("surf.mp4") {
		t.Fatalf("expected all items restored after Clear Filters, texts: %q", tt.Texts())
	}

	// Sort by Name + Ascending reorders detailIDs.
	if err := tt.Click("Sort by"); err != nil {
		t.Fatalf("open sort select: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Name"); err != nil {
		t.Fatalf("select Name sort: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("Sort descending"); err != nil {
		t.Fatalf("toggle sort order: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()

	env.ctrl.mu.RLock()
	gotIDs := slices.Clone(env.ctrl.detailIDs)
	env.ctrl.mu.RUnlock()
	wantIDs := []int64{imgB.ID, imgA.ID, vid.ID} // alpha.png, bravo.jpg, surf.mp4
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("sorted detailIDs = %v, want %v", gotIDs, wantIDs)
	}
}
