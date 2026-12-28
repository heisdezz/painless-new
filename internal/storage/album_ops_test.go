package storage

import (
	"context"
	"errors"
	"testing"

	"painless-new/internal/domain"
)

func openTestAlbumDB(t *testing.T) (*DB, *AlbumRepo, *MediaRepo) {
	t.Helper()
	db, err := Open(t.TempDir(), Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, NewAlbumRepo(db), NewMediaRepo(db)
}

func TestAlbumListSummaries(t *testing.T) {
	db, albums, media := openTestAlbumDB(t)
	ctx := context.Background()

	zeta, err := albums.Create(ctx, domain.Album{Name: "Zeta", RelativePath: "albums/zeta", Description: "last"})
	if err != nil {
		t.Fatalf("create zeta: %v", err)
	}
	alpha, err := albums.Create(ctx, domain.Album{Name: "alpha", RelativePath: "albums/alpha", Description: "empty"})
	if err != nil {
		t.Fatalf("create alpha: %v", err)
	}
	beta, err := albums.Create(ctx, domain.Album{Name: "Beta", RelativePath: "albums/beta", Description: "two items"})
	if err != nil {
		t.Fatalf("create beta: %v", err)
	}

	inserted, err := media.InsertBatch(ctx, []domain.MediaItem{
		{FileHash: "sum-h1", OriginalRelativePath: "albums/beta/old.jpg", CurrentRelativePath: "albums/beta/old.jpg", FileSize: 1200, MIMEType: "image/jpeg", AlbumID: &beta.ID},
		{FileHash: "sum-h2", OriginalRelativePath: "albums/beta/new.jpg", CurrentRelativePath: "albums/beta/new.jpg", FileSize: 3400, MIMEType: "image/jpeg", AlbumID: &beta.ID},
		{FileHash: "sum-h3", OriginalRelativePath: "albums/zeta/clip.mp4", CurrentRelativePath: "albums/zeta/clip.mp4", FileSize: 5000, MIMEType: "video/mp4", AlbumID: &zeta.ID},
	})
	if err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}
	// Make old.jpg newer than new.jpg to verify ordering uses created_at DESC, id DESC.
	if _, err := db.Raw().ExecContext(ctx, `UPDATE media_items SET created_at = '2026-05-01T12:00:00Z' WHERE id = ?`, inserted[0].ID); err != nil {
		t.Fatalf("update created_at older: %v", err)
	}
	if _, err := db.Raw().ExecContext(ctx, `UPDATE media_items SET created_at = '2025-05-01T12:00:00Z' WHERE id = ?`, inserted[1].ID); err != nil {
		t.Fatalf("update created_at newer: %v", err)
	}

	summaries, err := albums.ListSummaries(ctx)
	if err != nil {
		t.Fatalf("ListSummaries: %v", err)
	}
	if len(summaries) != 3 {
		t.Fatalf("got %d summaries, want 3", len(summaries))
	}

	// Case-insensitive alphabetical order: alpha, Beta, Zeta.
	if summaries[0].Album.ID != alpha.ID || summaries[0].ItemCount != 0 || summaries[0].TotalBytes != 0 || summaries[0].CoverRelPath != "" || summaries[0].CoverID != 0 {
		t.Fatalf("alpha summary unexpected: %+v", summaries[0])
	}
	if summaries[1].Album.ID != beta.ID || summaries[1].ItemCount != 2 || summaries[1].TotalBytes != 4600 || summaries[1].CoverRelPath != "albums/beta/old.jpg" || summaries[1].CoverID <= 0 || summaries[1].CoverHash == "" || summaries[1].CoverMIME == "" {
		t.Fatalf("beta summary unexpected: %+v", summaries[1])
	}
	if summaries[2].Album.ID != zeta.ID || summaries[2].ItemCount != 1 || summaries[2].TotalBytes != 5000 || summaries[2].CoverRelPath != "albums/zeta/clip.mp4" || summaries[2].CoverID <= 0 || summaries[2].CoverMIME != "video/mp4" {
		t.Fatalf("zeta summary unexpected: %+v", summaries[2])
	}
}

func TestAlbumUpdatePrefixRewriteAndFTSSync(t *testing.T) {
	db, albums, media := openTestAlbumDB(t)
	ctx := context.Background()

	trip, err := albums.Create(ctx, domain.Album{Name: "Trip", RelativePath: "albums/trip", Description: "orig"})
	if err != nil {
		t.Fatalf("create trip: %v", err)
	}
	sibling, err := albums.Create(ctx, domain.Album{Name: "Trip 2", RelativePath: "albums/trip-2", Description: "sib"})
	if err != nil {
		t.Fatalf("create sibling: %v", err)
	}
	wild, err := albums.Create(ctx, domain.Album{Name: "Wild", RelativePath: "albums/a_b%c", Description: "wild"})
	if err != nil {
		t.Fatalf("create wild: %v", err)
	}

	inserted, err := media.InsertBatch(ctx, []domain.MediaItem{
		{FileHash: "upd-h1", OriginalRelativePath: "albums/trip/sub/photo.jpg", CurrentRelativePath: "albums/trip/sub/photo.jpg", FileSize: 100, MIMEType: "image/jpeg", AlbumID: &trip.ID},
		{FileHash: "upd-h2", OriginalRelativePath: "albums/trip-2/other.jpg", CurrentRelativePath: "albums/trip-2/other.jpg", FileSize: 200, MIMEType: "image/jpeg", AlbumID: &trip.ID},
		{FileHash: "upd-h3", OriginalRelativePath: "albums/trip-2/real.jpg", CurrentRelativePath: "albums/trip-2/real.jpg", FileSize: 300, MIMEType: "image/jpeg", AlbumID: &sibling.ID},
		{FileHash: "upd-h4", OriginalRelativePath: "albums/axbXc/nope.jpg", CurrentRelativePath: "albums/axbXc/nope.jpg", FileSize: 400, MIMEType: "image/jpeg", AlbumID: &wild.ID},
		{FileHash: "upd-h5", OriginalRelativePath: "albums/a_b%c/match.jpg", CurrentRelativePath: "albums/a_b%c/match.jpg", FileSize: 500, MIMEType: "image/jpeg", AlbumID: &wild.ID},
	})
	if err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}
	tripMemberID := inserted[0].ID
	tripWrongPrefixID := inserted[1].ID
	siblingMemberID := inserted[2].ID
	wildNonMatchID := inserted[3].ID
	wildMatchID := inserted[4].ID

	if err := albums.Update(ctx, trip.ID, "Renamed Trip", "albums/renamed-trip", "updated desc"); err != nil {
		t.Fatalf("Update trip: %v", err)
	}
	gotTrip, err := albums.GetByID(ctx, trip.ID)
	if err != nil {
		t.Fatalf("GetByID trip: %v", err)
	}
	if gotTrip.Name != "Renamed Trip" || gotTrip.RelativePath != "albums/renamed-trip" || gotTrip.Description != "updated desc" {
		t.Fatalf("unexpected updated album: %+v", gotTrip)
	}

	gotMember, err := media.GetByID(ctx, tripMemberID)
	if err != nil {
		t.Fatalf("GetByID member: %v", err)
	}
	if gotMember.CurrentRelativePath != "albums/renamed-trip/sub/photo.jpg" {
		t.Fatalf("member path = %q, want %q", gotMember.CurrentRelativePath, "albums/renamed-trip/sub/photo.jpg")
	}

	gotWrongPrefix, err := media.GetByID(ctx, tripWrongPrefixID)
	if err != nil {
		t.Fatalf("GetByID wrong prefix: %v", err)
	}
	if gotWrongPrefix.CurrentRelativePath != "albums/trip-2/other.jpg" {
		t.Fatalf("sibling-like path inside same album was rewritten: %q", gotWrongPrefix.CurrentRelativePath)
	}

	gotSibling, err := media.GetByID(ctx, siblingMemberID)
	if err != nil {
		t.Fatalf("GetByID sibling: %v", err)
	}
	if gotSibling.CurrentRelativePath != "albums/trip-2/real.jpg" {
		t.Fatalf("sibling album path was rewritten: %q", gotSibling.CurrentRelativePath)
	}

	// Verify FTS5 index reflects the rewritten path and no longer matches the old prefix.
	var newHits, oldHits int
	if err := db.Raw().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM media_items_fts WHERE media_items_fts MATCH ?`, `"renamed-trip/sub/photo.jpg"`).Scan(&newHits); err != nil {
		t.Fatalf("fts query new path: %v", err)
	}
	if newHits != 1 {
		t.Fatalf("fts new path hits = %d, want 1", newHits)
	}
	if err := db.Raw().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM media_items_fts WHERE media_items_fts MATCH ?`, `"albums/trip/sub/photo.jpg"`).Scan(&oldHits); err != nil {
		t.Fatalf("fts query old path: %v", err)
	}
	if oldHits != 0 {
		t.Fatalf("fts old path hits = %d, want 0", oldHits)
	}

	// Wildcard characters % and _ must be matched literally, not as SQL LIKE wildcards.
	if err := albums.Update(ctx, wild.ID, "Wild Renamed", "albums/wild-clean/", "literal"); err != nil {
		t.Fatalf("Update wild: %v", err)
	}
	gotWildNonMatch, err := media.GetByID(ctx, wildNonMatchID)
	if err != nil {
		t.Fatalf("GetByID wildNonMatch: %v", err)
	}
	if gotWildNonMatch.CurrentRelativePath != "albums/axbXc/nope.jpg" {
		t.Fatalf("wildcard-lookalike path was rewritten: %q", gotWildNonMatch.CurrentRelativePath)
	}
	gotWildMatch, err := media.GetByID(ctx, wildMatchID)
	if err != nil {
		t.Fatalf("GetByID wildMatch: %v", err)
	}
	if gotWildMatch.CurrentRelativePath != "albums/wild-clean/match.jpg" {
		t.Fatalf("literal wildcard path = %q, want %q", gotWildMatch.CurrentRelativePath, "albums/wild-clean/match.jpg")
	}

	// Missing album returns ErrNotFound.
	if err := albums.Update(ctx, 99999, "Ghost", "albums/ghost", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update missing err = %v, want ErrNotFound", err)
	}
}

func TestAlbumDeletePreservesMedia(t *testing.T) {
	_, albums, media := openTestAlbumDB(t)
	ctx := context.Background()

	album, err := albums.Create(ctx, domain.Album{Name: "DeleteMe", RelativePath: "albums/deleteme"})
	if err != nil {
		t.Fatalf("create album: %v", err)
	}
	inserted, err := media.InsertBatch(ctx, []domain.MediaItem{
		{FileHash: "del-h1", OriginalRelativePath: "albums/deleteme/keep.jpg", CurrentRelativePath: "albums/deleteme/keep.jpg", FileSize: 777, MIMEType: "image/jpeg", AlbumID: &album.ID},
	})
	if err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}
	itemID := inserted[0].ID

	if err := albums.Delete(ctx, album.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := albums.GetByID(ctx, album.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID after Delete err = %v, want ErrNotFound", err)
	}

	kept, err := media.GetByID(ctx, itemID)
	if err != nil {
		t.Fatalf("GetByID media after album Delete: %v", err)
	}
	if kept.AlbumID != nil {
		t.Fatalf("kept.AlbumID = %v, want nil", *kept.AlbumID)
	}
	if kept.CurrentRelativePath != "albums/deleteme/keep.jpg" {
		t.Fatalf("kept path changed to %q", kept.CurrentRelativePath)
	}

	if err := albums.Delete(ctx, album.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete missing err = %v, want ErrNotFound", err)
	}
}

func TestAlbumMerge(t *testing.T) {
	_, albums, media := openTestAlbumDB(t)
	ctx := context.Background()

	source, err := albums.Create(ctx, domain.Album{Name: "Source", RelativePath: "albums/source"})
	if err != nil {
		t.Fatalf("create source: %v", err)
	}
	target, err := albums.Create(ctx, domain.Album{Name: "Target", RelativePath: "albums/target"})
	if err != nil {
		t.Fatalf("create target: %v", err)
	}

	inserted, err := media.InsertBatch(ctx, []domain.MediaItem{
		{FileHash: "mrg-h1", OriginalRelativePath: "albums/source/a.jpg", CurrentRelativePath: "albums/source/a.jpg", FileSize: 100, MIMEType: "image/jpeg", AlbumID: &source.ID},
		{FileHash: "mrg-h2", OriginalRelativePath: "albums/target/b.jpg", CurrentRelativePath: "albums/target/b.jpg", FileSize: 200, MIMEType: "image/jpeg", AlbumID: &target.ID},
	})
	if err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}
	sourceItemID := inserted[0].ID

	// Self-merge rejected.
	if err := albums.Merge(ctx, source.ID, source.ID); err == nil {
		t.Fatal("expected error for self-merge")
	}
	// Missing target rejected.
	if err := albums.Merge(ctx, source.ID, 99999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Merge missing target err = %v, want ErrNotFound", err)
	}
	// Missing source rejected without harming target.
	if err := albums.Merge(ctx, 99999, target.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Merge missing source err = %v, want ErrNotFound", err)
	}

	if err := albums.Merge(ctx, source.ID, target.ID); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if _, err := albums.GetByID(ctx, source.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("source still exists after Merge: err = %v", err)
	}

	moved, err := media.GetByID(ctx, sourceItemID)
	if err != nil {
		t.Fatalf("GetByID moved item: %v", err)
	}
	if moved.AlbumID == nil || *moved.AlbumID != target.ID {
		t.Fatalf("moved.AlbumID = %v, want %d", moved.AlbumID, target.ID)
	}
	if moved.CurrentRelativePath != "albums/source/a.jpg" {
		t.Fatalf("Merge changed path to %q, want original", moved.CurrentRelativePath)
	}

	members, err := albums.ListAlbumMedia(ctx, target.ID)
	if err != nil {
		t.Fatalf("ListAlbumMedia target: %v", err)
	}
	if len(members) != 2 {
		t.Fatalf("got %d members in target after merge, want 2", len(members))
	}
}

func TestListAlbumMediaOrderingAndFavorite(t *testing.T) {
	db, albums, media := openTestAlbumDB(t)
	ctx := context.Background()

	album, err := albums.Create(ctx, domain.Album{Name: "FavoritesTest", RelativePath: "albums/favs"})
	if err != nil {
		t.Fatalf("create album: %v", err)
	}
	other, err := albums.Create(ctx, domain.Album{Name: "Other", RelativePath: "albums/other"})
	if err != nil {
		t.Fatalf("create other: %v", err)
	}

	inserted, err := media.InsertBatch(ctx, []domain.MediaItem{
		{FileHash: "lst-h1", OriginalRelativePath: "albums/favs/first.jpg", CurrentRelativePath: "albums/favs/first.jpg", FileSize: 100, MIMEType: "image/jpeg", AlbumID: &album.ID},
		{FileHash: "lst-h2", OriginalRelativePath: "albums/favs/second.jpg", CurrentRelativePath: "albums/favs/second.jpg", FileSize: 200, MIMEType: "image/jpeg", AlbumID: &album.ID},
		{FileHash: "lst-h3", OriginalRelativePath: "albums/favs/third.jpg", CurrentRelativePath: "albums/favs/third.jpg", FileSize: 300, MIMEType: "image/jpeg", AlbumID: &album.ID},
		{FileHash: "lst-h4", OriginalRelativePath: "albums/other/ignored.jpg", CurrentRelativePath: "albums/other/ignored.jpg", FileSize: 400, MIMEType: "image/jpeg", AlbumID: &other.ID},
	})
	if err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}
	idFirst, idSecond, idThird := inserted[0].ID, inserted[1].ID, inserted[2].ID

	// Tie on created_at between second and third to verify id DESC tie-breaker.
	for _, stmt := range []struct {
		id int64
		ts string
	}{
		{idFirst, "2025-01-01T00:00:00Z"},
		{idSecond, "2026-01-01T00:00:00Z"},
		{idThird, "2026-01-01T00:00:00Z"},
	} {
		if _, err := db.Raw().ExecContext(ctx, `UPDATE media_items SET created_at = ? WHERE id = ?`, stmt.ts, stmt.id); err != nil {
			t.Fatalf("set created_at for %d: %v", stmt.id, err)
		}
	}
	if err := media.SetFavoriteBatch(ctx, []int64{idFirst, idThird}, true); err != nil {
		t.Fatalf("SetFavoriteBatch: %v", err)
	}

	got, err := albums.ListAlbumMedia(ctx, album.ID)
	if err != nil {
		t.Fatalf("ListAlbumMedia: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d items, want 3", len(got))
	}
	if got[0].ID != idThird || !got[0].IsFavorite {
		t.Fatalf("got[0] = (id=%d fav=%v), want (id=%d fav=true)", got[0].ID, got[0].IsFavorite, idThird)
	}
	if got[1].ID != idSecond || got[1].IsFavorite {
		t.Fatalf("got[1] = (id=%d fav=%v), want (id=%d fav=false)", got[1].ID, got[1].IsFavorite, idSecond)
	}
	if got[2].ID != idFirst || !got[2].IsFavorite {
		t.Fatalf("got[2] = (id=%d fav=%v), want (id=%d fav=true)", got[2].ID, got[2].IsFavorite, idFirst)
	}

	// Paginated album media query returns bounded page + total count.
	page1, total1, err := albums.ListAlbumMediaPage(ctx, album.ID, 2, 0)
	if err != nil {
		t.Fatalf("ListAlbumMediaPage page 1: %v", err)
	}
	if total1 != 3 || len(page1) != 2 || page1[0].ID != idThird || page1[1].ID != idSecond {
		t.Fatalf("page1 = (%d items, total=%d, %+v), want ([%d %d], total=3)", len(page1), total1, page1, idThird, idSecond)
	}
	page2, total2, err := albums.ListAlbumMediaPage(ctx, album.ID, 2, 2)
	if err != nil {
		t.Fatalf("ListAlbumMediaPage page 2: %v", err)
	}
	if total2 != 3 || len(page2) != 1 || page2[0].ID != idFirst {
		t.Fatalf("page2 = (%d items, total=%d, %+v), want ([%d], total=3)", len(page2), total2, page2, idFirst)
	}
	// Negative offset clamps to 0.
	clampedPage, clampedTotal, err := albums.ListAlbumMediaPage(ctx, album.ID, 1, -5)
	if err != nil || clampedTotal != 3 || len(clampedPage) != 1 || clampedPage[0].ID != idThird {
		t.Fatalf("clampedPage = (%+v, total=%d, err=%v)", clampedPage, clampedTotal, err)
	}
	// Limit <= 0 returns all rows with total count.
	allPage, allTotal, err := albums.ListAlbumMediaPage(ctx, album.ID, 0, 0)
	if err != nil || allTotal != 3 || len(allPage) != 3 {
		t.Fatalf("allPage = (%d items, total=%d, err=%v)", len(allPage), allTotal, err)
	}

	// Nil receiver safe calls.
	var nilRepo *AlbumRepo
	if s, err := nilRepo.ListSummaries(ctx); err != nil || len(s) != 0 {
		t.Fatalf("nil ListSummaries = (%v, %v)", s, err)
	}
	if m, err := nilRepo.ListAlbumMedia(ctx, album.ID); err != nil || len(m) != 0 {
		t.Fatalf("nil ListAlbumMedia = (%v, %v)", m, err)
	}
	if m, n, err := nilRepo.ListAlbumMediaPage(ctx, album.ID, 10, 0); err != nil || n != 0 || len(m) != 0 {
		t.Fatalf("nil ListAlbumMediaPage = (%v, %d, %v)", m, n, err)
	}
	if err := nilRepo.Update(ctx, album.ID, "a", "b", "c"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nil Update err = %v, want ErrNotFound", err)
	}
	if err := nilRepo.Delete(ctx, album.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nil Delete err = %v, want ErrNotFound", err)
	}
	if err := nilRepo.Merge(ctx, 1, 2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nil Merge err = %v, want ErrNotFound", err)
	}
}
