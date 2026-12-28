package storage

import (
	"context"
	"testing"
	"time"

	"painless-new/internal/domain"
)

func TestSyncMediaPagePaginationAndDelta(t *testing.T) {
	db, err := Open(t.TempDir(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	ctx := context.Background()
	repo := NewMediaRepo(db)
	album, err := NewAlbumRepo(db).Create(ctx, domain.Album{
		Name:         "Trips",
		RelativePath: "albums/trips",
	})
	if err != nil {
		t.Fatal(err)
	}

	inserted, err := repo.InsertBatch(ctx, []domain.MediaItem{
		{FileHash: "h1", OriginalRelativePath: "a.jpg", CurrentRelativePath: "a.jpg", FileSize: 100, MIMEType: "image/jpeg", AlbumID: &album.ID},
		{FileHash: "h2", OriginalRelativePath: "b.jpg", CurrentRelativePath: "b.jpg", FileSize: 200, MIMEType: "image/jpeg"},
		{FileHash: "h3", OriginalRelativePath: "c.jpg", CurrentRelativePath: "c.jpg", FileSize: 300, MIMEType: "image/jpeg"},
	})
	if err != nil || len(inserted) != 3 {
		t.Fatalf("InsertBatch: len=%d err=%v", len(inserted), err)
	}

	// Page 1 (limit=2)
	p1, err := repo.SyncMediaPage(ctx, MediaSyncQuery{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(p1.Items) != 2 || !p1.HasMore || p1.NextCursor == "" || p1.Total != 3 {
		t.Fatalf("unexpected page 1: %+v", p1)
	}

	// Page 2 using cursor
	p2, err := repo.SyncMediaPage(ctx, MediaSyncQuery{Limit: 2, Cursor: p1.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Items) != 1 || p2.HasMore || p2.NextCursor != "" || p2.Total != 3 {
		t.Fatalf("unexpected page 2: %+v", p2)
	}

	seen := map[int64]bool{}
	for _, it := range append(p1.Items, p2.Items...) {
		seen[it.ID] = true
	}
	if len(seen) != 3 {
		t.Fatalf("expected 3 unique items across pages, got %d", len(seen))
	}

	// Filter by album_id
	albPage, err := repo.SyncMediaPage(ctx, MediaSyncQuery{Limit: 10, AlbumID: &album.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(albPage.Items) != 1 || albPage.Items[0].ID != inserted[0].ID {
		t.Fatalf("unexpected album page: %+v", albPage)
	}

	// Wait briefly so updated_at / deleted_at advance past since watermark.
	since := time.Now().UTC()
	time.Sleep(15 * time.Millisecond)

	// Toggle favorite (UPDATE triggers updated_at) and delete one item (records tombstone).
	if err := repo.SetFavoriteBatch(ctx, []int64{inserted[1].ID}, true); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteBatch(ctx, []int64{inserted[2].ID}); err != nil {
		t.Fatal(err)
	}

	delta, err := repo.SyncMediaPage(ctx, MediaSyncQuery{Limit: 50, Since: &since})
	if err != nil {
		t.Fatal(err)
	}
	if len(delta.Items) != 1 || delta.Items[0].ID != inserted[1].ID || !delta.Items[0].IsFavorite {
		t.Fatalf("unexpected delta items: %+v", delta.Items)
	}
	if len(delta.DeletedIDs) != 1 || delta.DeletedIDs[0] != inserted[2].ID {
		t.Fatalf("unexpected delta deleted_ids: %+v", delta.DeletedIDs)
	}

	// Invalid cursor fails cleanly.
	if _, err := repo.SyncMediaPage(ctx, MediaSyncQuery{Cursor: "bad-cursor"}); err == nil {
		t.Fatal("expected error for invalid cursor")
	}
}
