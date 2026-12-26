package storage

import (
	"context"
	"slices"
	"testing"

	"painless-new/internal/domain"
)

func idSet(items []domain.MediaItem) map[int64]bool {
	out := make(map[int64]bool, len(items))
	for _, m := range items {
		out[m.ID] = true
	}
	return out
}

func idSlice(items []domain.MediaItem) []int64 {
	out := make([]int64, len(items))
	for i, m := range items {
		out[i] = m.ID
	}
	return out
}

func assertExactIDSet(t *testing.T, label string, items []domain.MediaItem, total int64, want ...int64) {
	t.Helper()
	if total != int64(len(want)) {
		t.Fatalf("%s: total = %d, want %d", label, total, len(want))
	}
	got := idSet(items)
	if len(got) != len(want) {
		t.Fatalf("%s: got IDs %v, want %v", label, idSlice(items), want)
	}
	for _, id := range want {
		if !got[id] {
			t.Fatalf("%s: missing ID %d in %v", label, id, idSlice(items))
		}
	}
}

func assertExactIDOrder(t *testing.T, label string, items []domain.MediaItem, want []int64) {
	t.Helper()
	got := idSlice(items)
	if !slices.Equal(got, want) {
		t.Fatalf("%s: got ID order %v, want %v", label, got, want)
	}
}

func TestCatalogQuery(t *testing.T) {
	db, err := OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	repo := NewMediaRepo(db)
	tagRepo := NewTagRepo(db)
	ctx := context.Background()

	dur12 := 12
	dur45 := 45
	dur180 := 180

	seed := []domain.MediaItem{
		{FileHash: "hash1", OriginalRelativePath: "trips/holiday-beach.jpg", CurrentRelativePath: "trips/holiday-beach.jpg", FileSize: 500, MIMEType: "image/jpeg"},
		{FileHash: "hash2", OriginalRelativePath: "clips/sunset.mp4", CurrentRelativePath: "clips/sunset.mp4", FileSize: 200, MIMEType: "video/mp4", DurationSeconds: &dur12},
		{FileHash: "hash3", OriginalRelativePath: "notes/ab.jpg", CurrentRelativePath: "notes/ab.jpg", FileSize: 600, MIMEType: "image/png"},
		{FileHash: "hash4", OriginalRelativePath: "clips/alpha.mov", CurrentRelativePath: "clips/alpha.mov", FileSize: 100, MIMEType: "video/quicktime", DurationSeconds: &dur45},
		{FileHash: "hash5", OriginalRelativePath: "notes/éà.jpg", CurrentRelativePath: "notes/éà.jpg", FileSize: 400, MIMEType: "image/jpeg"},
		{FileHash: "hash6", OriginalRelativePath: "audio/track.mp3", CurrentRelativePath: "audio/track.mp3", FileSize: 300, MIMEType: "audio/mpeg", DurationSeconds: &dur180},
	}
	inserted, err := repo.InsertBatch(ctx, seed)
	if err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}
	if len(inserted) != 6 {
		t.Fatalf("InsertBatch inserted %d items, want 6", len(inserted))
	}
	id1, id2, id3 := inserted[0].ID, inserted[1].ID, inserted[2].ID
	id4, id5, id6 := inserted[3].ID, inserted[4].ID, inserted[5].ID

	// Verify default IsFavorite == false and nullable fields via GetByID, GetByHash, and Stats.
	byID1, err := repo.GetByID(ctx, id1)
	if err != nil {
		t.Fatalf("GetByID(id1): %v", err)
	}
	if byID1.IsFavorite {
		t.Fatalf("GetByID(id1).IsFavorite = true, want false")
	}
	if byID1.DurationSeconds != nil || byID1.AlbumID != nil {
		t.Fatalf("GetByID(id1) nullable fields: dur=%v album=%v, want nil/nil", byID1.DurationSeconds, byID1.AlbumID)
	}

	byHash1, err := repo.GetByHash(ctx, "hash1")
	if err != nil {
		t.Fatalf("GetByHash(hash1): %v", err)
	}
	if byHash1.ID != id1 || byHash1.IsFavorite || byHash1.DurationSeconds != nil || byHash1.AlbumID != nil {
		t.Fatalf("GetByHash(hash1) unexpected item: %+v", byHash1)
	}

	byHash2, err := repo.GetByHash(ctx, "hash2")
	if err != nil {
		t.Fatalf("GetByHash(hash2): %v", err)
	}
	if byHash2.ID != id2 || byHash2.DurationSeconds == nil || *byHash2.DurationSeconds != 12 || byHash2.AlbumID != nil {
		t.Fatalf("GetByHash(hash2) unexpected item: %+v", byHash2)
	}

	stats, err := db.Stats(ctx)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if len(stats.Recent) != 6 {
		t.Fatalf("len(stats.Recent) = %d, want 6", len(stats.Recent))
	}
	for _, m := range stats.Recent {
		if m.IsFavorite {
			t.Fatalf("stats.Recent item %d unexpectedly favorited", m.ID)
		}
	}

	// Insert tags "work" and "trip", attach "trip" to 3 items and "work" to 1 item.
	resWork, err := db.Raw().ExecContext(ctx, `INSERT INTO tags(name, color_hex, category) VALUES ('work', '#336699', 'general')`)
	if err != nil {
		t.Fatalf("insert tag work: %v", err)
	}
	tagWorkID, err := resWork.LastInsertId()
	if err != nil {
		t.Fatalf("tag work LastInsertId: %v", err)
	}
	resTrip, err := db.Raw().ExecContext(ctx, `INSERT INTO tags(name, color_hex, category) VALUES ('trip', '#00aa55', 'travel')`)
	if err != nil {
		t.Fatalf("insert tag trip: %v", err)
	}
	tagTripID, err := resTrip.LastInsertId()
	if err != nil {
		t.Fatalf("tag trip LastInsertId: %v", err)
	}
	if _, err := db.Raw().ExecContext(ctx,
		`INSERT INTO media_tags(media_id, tag_id) VALUES (?, ?), (?, ?), (?, ?), (?, ?)`,
		id1, tagTripID, id2, tagTripID, id3, tagTripID, id4, tagWorkID,
	); err != nil {
		t.Fatalf("insert media_tags: %v", err)
	}

	tags, err := tagRepo.List(ctx)
	if err != nil {
		t.Fatalf("TagRepo.List: %v", err)
	}
	tagNames := make([]string, len(tags))
	for i, tg := range tags {
		tagNames[i] = tg.Name
	}
	if !slices.Equal(tagNames, []string{"trip", "work"}) {
		t.Fatalf("TagRepo.List names = %v, want [trip work]", tagNames)
	}

	// SetFavoriteBatch true, then nil/empty no-ops.
	if err := repo.SetFavoriteBatch(ctx, []int64{id2, id3}, true); err != nil {
		t.Fatalf("SetFavoriteBatch(true): %v", err)
	}
	for _, id := range []int64{id2, id3} {
		m, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID(%d): %v", id, err)
		}
		if !m.IsFavorite {
			t.Fatalf("GetByID(%d).IsFavorite = false, want true", id)
		}
	}
	favs, total, err := repo.CatalogList(ctx, CatalogQuery{Filter: CatalogFilterFavorites})
	if err != nil {
		t.Fatalf("CatalogList(Favorites): %v", err)
	}
	assertExactIDSet(t, "Favorites", favs, total, id2, id3)

	if err := repo.SetFavoriteBatch(ctx, nil, false); err != nil {
		t.Fatalf("SetFavoriteBatch(nil): %v", err)
	}
	if err := repo.SetFavoriteBatch(ctx, []int64{}, false); err != nil {
		t.Fatalf("SetFavoriteBatch(empty): %v", err)
	}
	favsAfterNoop, totalAfterNoop, err := repo.CatalogList(ctx, CatalogQuery{Filter: CatalogFilterFavorites})
	if err != nil {
		t.Fatalf("CatalogList(Favorites after noop): %v", err)
	}
	assertExactIDSet(t, "Favorites after noop", favsAfterNoop, totalAfterNoop, id2, id3)

	// Unfiltered query (empty WHERE).
	allItems, allTotal, err := repo.CatalogList(ctx, CatalogQuery{})
	if err != nil {
		t.Fatalf("CatalogList(unfiltered): %v", err)
	}
	assertExactIDSet(t, "unfiltered", allItems, allTotal, id1, id2, id3, id4, id5, id6)

	// Images and Videos filters (audio excluded).
	imgs, imgTotal, err := repo.CatalogList(ctx, CatalogQuery{Filter: CatalogFilterImages})
	if err != nil {
		t.Fatalf("CatalogList(Images): %v", err)
	}
	assertExactIDSet(t, "Images", imgs, imgTotal, id1, id3, id5)

	vids, vidTotal, err := repo.CatalogList(ctx, CatalogQuery{Filter: CatalogFilterVideos})
	if err != nil {
		t.Fatalf("CatalogList(Videos): %v", err)
	}
	assertExactIDSet(t, "Videos", vids, vidTotal, id2, id4)

	// Combined multi-filter AND: Favorites + TagID(trip) + Search("ab") => {id3}.
	tripIDVar := tagTripID
	combined, combTotal, err := repo.CatalogList(ctx, CatalogQuery{
		Filter: CatalogFilterFavorites,
		TagID:  &tripIDVar,
		Search: "ab",
	})
	if err != nil {
		t.Fatalf("CatalogList(combined): %v", err)
	}
	assertExactIDSet(t, "combined Favorites+TagID+Search", combined, combTotal, id3)

	// Images + TagID(trip) => {id1, id3}.
	imgTrip, imgTripTotal, err := repo.CatalogList(ctx, CatalogQuery{
		Filter: CatalogFilterImages,
		TagID:  &tripIDVar,
	})
	if err != nil {
		t.Fatalf("CatalogList(Images+TagID): %v", err)
	}
	assertExactIDSet(t, "Images+TagID", imgTrip, imgTripTotal, id1, id3)

	// FTS search >= 3 runes and embedded quote safety.
	ftsHits, ftsTotal, err := repo.CatalogList(ctx, CatalogQuery{Search: "holiday"})
	if err != nil {
		t.Fatalf("CatalogList(FTS holiday): %v", err)
	}
	assertExactIDSet(t, "FTS holiday", ftsHits, ftsTotal, id1)

	quoteHits, quoteTotal, err := repo.CatalogList(ctx, CatalogQuery{Search: `foo"bar`})
	if err != nil {
		t.Fatalf("CatalogList(FTS quote): %v", err)
	}
	assertExactIDSet(t, "FTS quote", quoteHits, quoteTotal)

	// Short LIKE searches (1-2 runes), escaped wildcard, and 2-rune multibyte.
	abHits, abTotal, err := repo.CatalogList(ctx, CatalogQuery{Search: "ab"})
	if err != nil {
		t.Fatalf("CatalogList(LIKE ab): %v", err)
	}
	assertExactIDSet(t, "LIKE ab", abHits, abTotal, id3)

	pctHits, pctTotal, err := repo.CatalogList(ctx, CatalogQuery{Search: "a%"})
	if err != nil {
		t.Fatalf("CatalogList(LIKE a%%): %v", err)
	}
	assertExactIDSet(t, "LIKE a%", pctHits, pctTotal)

	mbHits, mbTotal, err := repo.CatalogList(ctx, CatalogQuery{Search: "éà"})
	if err != nil {
		t.Fatalf("CatalogList(LIKE éà): %v", err)
	}
	assertExactIDSet(t, "LIKE éà", mbHits, mbTotal, id5)

	// Whitespace-only search behaves as unfiltered.
	wsHits, wsTotal, err := repo.CatalogList(ctx, CatalogQuery{Search: "   "})
	if err != nil {
		t.Fatalf("CatalogList(whitespace search): %v", err)
	}
	assertExactIDSet(t, "whitespace search", wsHits, wsTotal, id1, id2, id3, id4, id5, id6)

	// TagID filter exact count 3 and exact IDs.
	tagID := tagTripID
	tagHits, tagTotal, err := repo.CatalogList(ctx, CatalogQuery{TagID: &tagID})
	if err != nil {
		t.Fatalf("CatalogList(TagID trip): %v", err)
	}
	assertExactIDSet(t, "TagID trip", tagHits, tagTotal, id1, id2, id3)

	// Assign distinct RFC3339 created_at values in an order differing from id.
	dates := []struct {
		id int64
		ts string
	}{
		{id1, "2024-03-01T10:00:00Z"},
		{id2, "2024-01-01T10:00:00Z"},
		{id3, "2024-05-01T10:00:00Z"},
		{id4, "2024-02-01T10:00:00Z"},
		{id5, "2024-06-01T10:00:00Z"},
		{id6, "2024-04-01T10:00:00Z"},
	}
	for _, d := range dates {
		if _, err := db.Raw().ExecContext(ctx, `UPDATE media_items SET created_at = ? WHERE id = ?`, d.ts, d.id); err != nil {
			t.Fatalf("update created_at for %d: %v", d.id, err)
		}
	}

	// Sorts: name ASC/DESC, size ASC, added ASC, unknown defaults to created_at.
	nameASC, _, err := repo.CatalogList(ctx, CatalogQuery{Sort: "name", Asc: true})
	if err != nil {
		t.Fatalf("sort name ASC: %v", err)
	}
	assertExactIDOrder(t, "sort name ASC", nameASC, []int64{id6, id4, id2, id3, id5, id1})

	nameDESC, _, err := repo.CatalogList(ctx, CatalogQuery{Sort: "name", Asc: false})
	if err != nil {
		t.Fatalf("sort name DESC: %v", err)
	}
	assertExactIDOrder(t, "sort name DESC", nameDESC, []int64{id1, id5, id3, id2, id4, id6})

	sizeASC, _, err := repo.CatalogList(ctx, CatalogQuery{Sort: "size", Asc: true})
	if err != nil {
		t.Fatalf("sort size ASC: %v", err)
	}
	assertExactIDOrder(t, "sort size ASC", sizeASC, []int64{id4, id2, id6, id5, id1, id3})

	addedASC, _, err := repo.CatalogList(ctx, CatalogQuery{Sort: "added", Asc: true})
	if err != nil {
		t.Fatalf("sort added ASC: %v", err)
	}
	assertExactIDOrder(t, "sort added ASC", addedASC, []int64{id1, id2, id3, id4, id5, id6})

	unknownDESC, _, err := repo.CatalogList(ctx, CatalogQuery{Sort: "unknown_sort", Asc: false})
	if err != nil {
		t.Fatalf("sort unknown DESC: %v", err)
	}
	assertExactIDOrder(t, "sort unknown DESC (created_at)", unknownDESC, []int64{id5, id3, id6, id1, id4, id2})

	unknownASC, _, err := repo.CatalogList(ctx, CatalogQuery{Sort: "unknown_sort", Asc: true})
	if err != nil {
		t.Fatalf("sort unknown ASC: %v", err)
	}
	assertExactIDOrder(t, "sort unknown ASC (created_at)", unknownASC, []int64{id2, id4, id1, id6, id3, id5})

	// Pagination: Limit 2, Offset 1 returns 2 items while total == 6.
	page, pageTotal, err := repo.CatalogList(ctx, CatalogQuery{Sort: "size", Asc: true, Limit: 2, Offset: 1})
	if err != nil {
		t.Fatalf("pagination: %v", err)
	}
	if pageTotal != 6 {
		t.Fatalf("pagination total = %d, want 6", pageTotal)
	}
	assertExactIDOrder(t, "pagination size ASC limit 2 offset 1", page, []int64{id2, id6})

	// Un-favorite id3 and verify.
	if err := repo.SetFavoriteBatch(ctx, []int64{id3}, false); err != nil {
		t.Fatalf("SetFavoriteBatch(id3, false): %v", err)
	}
	m3After, err := repo.GetByID(ctx, id3)
	if err != nil {
		t.Fatalf("GetByID(id3): %v", err)
	}
	if m3After.IsFavorite {
		t.Fatalf("GetByID(id3).IsFavorite = true, want false after unfavorite")
	}
	favsFinal, favsFinalTotal, err := repo.CatalogList(ctx, CatalogQuery{Filter: CatalogFilterFavorites})
	if err != nil {
		t.Fatalf("CatalogList(Favorites final): %v", err)
	}
	assertExactIDSet(t, "Favorites final", favsFinal, favsFinalTotal, id2)

	// Nil MediaRepo and nil TagRepo safe calls.
	var nilMedia *MediaRepo
	if items, n, err := nilMedia.CatalogList(ctx, CatalogQuery{}); err != nil || n != 0 || len(items) != 0 {
		t.Fatalf("nil MediaRepo.CatalogList = (%v, %d, %v), want (empty, 0, nil)", items, n, err)
	}
	if err := nilMedia.SetFavoriteBatch(ctx, []int64{id1}, true); err != nil {
		t.Fatalf("nil MediaRepo.SetFavoriteBatch = %v, want nil", err)
	}
	var nilTags *TagRepo
	if tags, err := nilTags.List(ctx); err != nil || len(tags) != 0 {
		t.Fatalf("nil TagRepo.List = (%v, %v), want (empty, nil)", tags, err)
	}
}

func TestSetFavoriteBatchReadOnly(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir, Options{})
	if err != nil {
		t.Fatalf("Open rw: %v", err)
	}
	ctx := context.Background()
	repo := NewMediaRepo(db)
	inserted, err := repo.InsertBatch(ctx, []domain.MediaItem{
		{FileHash: "rohash1", OriginalRelativePath: "ro/a.jpg", CurrentRelativePath: "ro/a.jpg", FileSize: 123, MIMEType: "image/jpeg"},
	})
	if err != nil {
		_ = db.Close()
		t.Fatalf("InsertBatch: %v", err)
	}
	if len(inserted) != 1 {
		_ = db.Close()
		t.Fatalf("expected 1 inserted item, got %d", len(inserted))
	}
	id := inserted[0].ID
	if err := db.Close(); err != nil {
		t.Fatalf("Close rw: %v", err)
	}

	roDB, err := Open(dir, Options{ReadOnly: true})
	if err != nil {
		t.Fatalf("Open ro: %v", err)
	}
	defer func() { _ = roDB.Close() }()

	roRepo := NewMediaRepo(roDB)
	if err := roRepo.SetFavoriteBatch(ctx, []int64{id}, true); err == nil {
		t.Fatal("expected non-nil error calling SetFavoriteBatch on read-only DB")
	}
}
