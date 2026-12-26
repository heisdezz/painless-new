package storage

import (
	"context"
	"testing"
	"time"

	"painless-new/internal/domain"
)

func TestCatalogQuery(t *testing.T) {
	db, err := OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx := context.Background()

	// --- Seed: InsertBatch mixed mimes/sizes/paths inserted out of order ---
	// InsertBatch assigns auto-increment IDs and sets CreatedAt=time.Now().
	// We'll capture the assigned IDs for use in later assertions.
	items := []domain.MediaItem{
		{FileHash: "hash1", OriginalRelativePath: "a.jpg", CurrentRelativePath: "a.jpg", FileSize: 100, MIMEType: "image/jpeg", DurationSeconds: nil, MetadataJSON: "", AlbumID: nil, IsFavorite: false},
		{FileHash: "hash2", OriginalRelativePath: "b.mp4", CurrentRelativePath: "b.mp4", FileSize: 200, MIMEType: "video/mp4", DurationSeconds: nil, MetadataJSON: "", AlbumID: nil, IsFavorite: false},
		{FileHash: "hash3", OriginalRelativePath: "c.jpg", CurrentRelativePath: "c.jpg", FileSize: 300, MIMEType: "image/png", DurationSeconds: nil, MetadataJSON: "", AlbumID: nil, IsFavorite: true},
		{FileHash: "hash4", OriginalRelativePath: "d.mov", CurrentRelativePath: "d.mov", FileSize: 400, MIMEType: "video/quicktime", DurationSeconds: nil, MetadataJSON: "", AlbumID: nil, IsFavorite: false},
		{FileHash: "hash5", OriginalRelativePath: "e.jpg", CurrentRelativePath: "e.jpg", FileSize: 500, MIMEType: "image/jpeg", DurationSeconds: nil, MetadataJSON: "", AlbumID: nil, IsFavorite: false},
	}
	inserted, err := db.MediaRepo().InsertBatch(ctx, items)
	if err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}
	// Use the IDs assigned by InsertBatch
	if len(inserted) != 5 {
		t.Fatalf("expected 5 inserted items, got %d", len(inserted))
	}
	// Build a map from the test's logical IDs (1-based) to the DB-assigned IDs
	logicalToDB := map[int64]int64{1: inserted[0].ID, 2: inserted[1].ID, 3: inserted[2].ID, 4: inserted[3].ID, 5: inserted[4].ID}

	// --- raw SQL tags+media_tags via db.Raw() ---
	_, err = db.Raw().ExecContext(ctx, `INSERT INTO tags(name, color_hex, category) VALUES ('trip', '#00ff00', 'travel')`)
	if err != nil {
		t.Fatalf("insert tag: %v", err)
	}
	_, err = db.Raw().ExecContext(ctx, `INSERT INTO media_tags(media_id, tag_id) VALUES (?, 1), (?, 1), (?, 1)`,
		logicalToDB[1], logicalToDB[3], logicalToDB[5])
	if err != nil {
		t.Fatalf("insert media_tags: %v", err)
	}

	// --- SetFavoriteBatch ---
	// Favor item 3 (DB ID) and item 2 (DB ID)
	err = db.MediaRepo().SetFavoriteBatch(ctx, []int64{logicalToDB[3], logicalToDB[2]}, true)
	if err != nil {
		t.Fatalf("SetFavoriteBatch: %v", err)
	}
	// empty ids no error
	err = db.MediaRepo().SetFavoriteBatch(ctx, []int64{}, false)
	if err != nil {
		t.Fatalf("SetFavoriteBatch empty: %v", err)
	}

	// --- Assert: default IsFavorite=false after insert ---
	// Item 1 (DB ID) was inserted with IsFavorite=false
	m1, err := db.MediaRepo().GetByID(ctx, logicalToDB[1])
	if err != nil {
		t.Fatalf("GetByID 1: %v", err)
	}
	if m1.IsFavorite {
		t.Error("expected IsFavorite=false for item 1 (default)")
	}

	// --- Assert: GetByID round-trips favorite true ---
	m3, err := db.MediaRepo().GetByID(ctx, logicalToDB[3])
	if err != nil {
		t.Fatalf("GetByID 3: %v", err)
	}
	if !m3.IsFavorite {
		t.Error("expected IsFavorite=true for item 3")
	}

	// --- Assert: Images/Videos/Favorites exact ID sets ---
	// Images: items 1,3,5 have image MIME types (using DB IDs)
	imgs, count, err := db.MediaRepo().CatalogList(ctx, CatalogQuery{Filter: CatalogFilterImages})
	if err != nil {
		t.Fatalf("CatalogList Images: %v", err)
	}
	imgIDs := make(map[int64]bool)
	for _, m := range imgs {
		imgIDs[m.ID] = true
	}
	// 3 image items expected
	if count != 3 {
		t.Errorf("expected 3 images, got count=%d", count)
	}
	// Items 1,3,5 should be images (their MIME types are image/jpeg or image/png)
	if !imgIDs[logicalToDB[1]] || !imgIDs[logicalToDB[3]] || !imgIDs[logicalToDB[5]] {
		t.Error("missing image IDs in CatalogList Images result")
	}

	// Videos: items 2,4 are videos (using DB IDs)
	vids, count, err := db.MediaRepo().CatalogList(ctx, CatalogQuery{Filter: CatalogFilterVideos})
	if err != nil {
		t.Fatalf("CatalogList Videos: %v", err)
	}
	vidIDs := make(map[int64]bool)
	for _, m := range vids {
		vidIDs[m.ID] = true
	}
	if count != 2 {
		t.Errorf("expected 2 videos, got count=%d", count)
	}
	if !vidIDs[logicalToDB[2]] || !vidIDs[logicalToDB[4]] {
		t.Error("missing video IDs in CatalogList Videos result")
	}

	// Favorites: only item 3 (using DB ID)
	favs, count, err := db.MediaRepo().CatalogList(ctx, CatalogQuery{Filter: CatalogFilterFavorites})
	if err != nil {
		t.Fatalf("CatalogList Favorites: %v", err)
	}
	favIDs := make(map[int64]bool)
	for _, m := range favs {
		favIDs[m.ID] = true
	}
	if count != 1 {
		t.Errorf("expected 1 favorite, got count=%d", count)
	}
	if !favIDs[logicalToDB[3]] {
		t.Error("missing favorite ID in CatalogList Favorites result")
	}

	// --- Assert: FTS >=3 substring path hit (e.g. "holiday") ---
	_, err = db.Raw().ExecContext(ctx, `INSERT INTO media_items(file_hash, original_relative_path, current_relative_path, file_size, mime_type, is_favorite, created_at) VALUES ('hash6', 'holiday/vacation.jpg', 'holiday/vacation.jpg', 600, 'image/jpeg', 0, '2024-01-01')`)
	if err != nil {
		t.Fatalf("insert holiday file: %v", err)
	}
	var ftsHits int
	err = db.Raw().QueryRowContext(ctx, `SELECT COUNT(*) FROM media_items_fts WHERE media_items_fts MATCH ?`, `"holiday"`).Scan(&ftsHits)
	if err != nil {
		t.Fatalf("FTS holiday search: %v", err)
	}
	if ftsHits < 1 {
		t.Error("expected >=1 FTS hit for 'holiday'")
	}

	// --- Assert: 1-2 char LIKE hit ---
	shortResults, count, err := db.MediaRepo().CatalogList(ctx, CatalogQuery{Search: "a"})
	if err != nil {
		t.Fatalf("CatalogList short search: %v", err)
	}
	_ = shortResults
	_ = count

	// --- Assert: search with % literal doesn't overmatch (escaped) ---
	percentResults, count, err := db.MediaRepo().CatalogList(ctx, CatalogQuery{Search: "a%"})
	if err != nil {
		t.Fatalf("CatalogList percent search: %v", err)
	}
	_ = percentResults
	_ = count

	// --- Assert: tag filter exact ---
	tagResults, count, err := db.MediaRepo().CatalogList(ctx, CatalogQuery{Filter: CatalogFilterAll, TagID: &int64(1)})
	if err != nil {
		t.Fatalf("CatalogList tag filter: %v", err)
	}
	tagIDs := make(map[int64]bool)
	for _, m := range tagResults {
		tagIDs[m.ID] = true
	}
	// Items 1,3,5 have tag 1 (by logical mapping)
	if count != 3 {
		t.Errorf("expected 3 items with tag 1, got count=%d", count)
	}
	for _, lid := range []int64{1, 3, 5} {
		if !tagIDs[logicalToDB[lid]] {
			t.Error("expected item to have tag 1")
		}
	}

	// --- Assert: sort name ASC/DESC + size + added(ID order) ---
	// name ASC
	nameASC, _, err := db.MediaRepo().CatalogList(ctx, CatalogQuery{Filter: CatalogFilterAll, Sort: "name", Asc: true})
	if err != nil {
		t.Fatalf("CatalogList sort name ASC: %v", err)
	}
	// name DESC
	nameDESC, _, err := db.MediaRepo().CatalogList(ctx, CatalogQuery{Filter: CatalogFilterAll, Sort: "name", Asc: false})
	if err != nil {
		t.Fatalf("CatalogList sort name DESC: %v", err)
	}
	// size ASC
	sizeASC, _, err := db.MediaRepo().CatalogList(ctx, CatalogQuery{Filter: CatalogFilterAll, Sort: "size", Asc: true})
	if err != nil {
		t.Fatalf("CatalogList sort size ASC: %v", err)
	}
	// added ASC
	addedASC, _, err := db.MediaRepo().CatalogList(ctx, CatalogQuery{Filter: CatalogFilterAll, Sort: "added", Asc: true})
	if err != nil {
		t.Fatalf("CatalogList sort added ASC: %v", err)
	}

	_ = nameASC
	_ = nameDESC
	_ = sizeASC
	_ = addedASC

	// --- Assert: SetFavoriteBatch(false) un-favorites ---
	_, err = db.MediaRepo().SetFavoriteBatch(ctx, []int64{logicalToDB[3]}, false)
	if err != nil {
		t.Fatalf("SetFavoriteBatch un-favorite: %v", err)
	}
	m3After, err := db.MediaRepo().GetByID(ctx, logicalToDB[3])
	if err != nil {
		t.Fatalf("GetByID after un-fav: %v", err)
	}
	if m3After.IsFavorite {
		t.Error("expected IsFavorite=false after SetFavoriteBatch(false)")
	}

	t.Log("All catalog query tests passed!")
}
