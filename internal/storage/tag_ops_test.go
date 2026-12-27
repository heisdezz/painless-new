package storage

import (
	"context"
	"errors"
	"strings"
	"testing"

	"painless-new/internal/domain"
)

func openTestTagDB(t *testing.T) (*DB, *TagRepo) {
	t.Helper()
	db, err := Open(t.TempDir(), Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, NewTagRepo(db)
}

func insertTestMedia(t *testing.T, ctx context.Context, db *DB, hash, relPath string) int64 {
	t.Helper()
	execRes, err := db.Raw().ExecContext(ctx,
		`INSERT INTO media_items(file_hash, original_relative_path, current_relative_path, file_size, mime_type) VALUES (?, ?, ?, 100, 'image/jpeg')`,
		hash, relPath, relPath)
	if err != nil {
		t.Fatalf("insert media %s: %v", relPath, err)
	}
	mediaID, err := execRes.LastInsertId()
	if err != nil {
		t.Fatalf("last insert id for media %s: %v", relPath, err)
	}
	return mediaID
}

func TestEnsureTag(t *testing.T) {
	_, tagRepo := openTestTagDB(t)
	ctx := context.Background()

	// Rejects blank name after trim
	_, err := tagRepo.EnsureTag(ctx, "  ", "#ff0000", "personal")
	if err == nil {
		t.Error("expected error for blank tag name, got nil")
	} else if !strings.Contains(err.Error(), "cannot be empty") {
		t.Errorf("expected error about empty tag name, got: %v", err)
	}

	// Trims whitespace and uses default color/category
	tag, err := tagRepo.EnsureTag(ctx, "  travel  ", "", "")
	if err != nil {
		t.Fatalf("ensure tag: %v", err)
	}
	if tag.Name != "travel" {
		t.Errorf("expected trimmed name 'travel', got %q", tag.Name)
	}
	if tag.ColorHex != "#64748b" {
		t.Errorf("expected default color %q, got %q", "#64748b", tag.ColorHex)
	}
	if tag.Category != "general" {
		t.Errorf("expected default category %q, got %q", "general", tag.Category)
	}

	// Preserves canonical DB casing - "Travel" vs "travel" returns same ID and "travel"
	tag2, err := tagRepo.EnsureTag(ctx, "Travel", "", "")
	if err != nil {
		t.Fatalf("ensure tag Travel: %v", err)
	}
	if tag2.ID != tag.ID {
		t.Errorf("expected same tag ID for 'Travel' vs 'travel', got %d vs %d", tag2.ID, tag.ID)
	}
	if tag2.Name != "travel" {
		t.Errorf("expected canonical casing 'travel', got %q", tag2.Name)
	}
}

func TestDeleteTag(t *testing.T) {
	db, tagRepo := openTestTagDB(t)
	ctx := context.Background()

	tag, err := tagRepo.EnsureTag(ctx, "DeleteMe", "", "")
	if err != nil {
		t.Fatalf("ensure tag: %v", err)
	}
	mediaID := insertTestMedia(t, ctx, db, "h-del", "del.jpg")

	if _, err := db.Raw().ExecContext(ctx, `INSERT INTO media_tags(media_id, tag_id) VALUES (?, ?)`, mediaID, tag.ID); err != nil {
		t.Fatalf("attach tag: %v", err)
	}

	var beforeCount int
	if err := db.Raw().QueryRowContext(ctx, `SELECT COUNT(*) FROM media_tags WHERE media_id = ? AND tag_id = ?`, mediaID, tag.ID).Scan(&beforeCount); err != nil {
		t.Fatalf("count media_tags before delete: %v", err)
	}
	if beforeCount != 1 {
		t.Fatalf("expected 1 media_tags row before delete, got %d", beforeCount)
	}

	if err := tagRepo.DeleteTag(ctx, tag.ID); err != nil {
		t.Fatalf("delete tag: %v", err)
	}

	var afterCount int
	if err := db.Raw().QueryRowContext(ctx, `SELECT COUNT(*) FROM media_tags WHERE tag_id = ?`, tag.ID).Scan(&afterCount); err != nil {
		t.Fatalf("count media_tags after delete: %v", err)
	}
	if afterCount != 0 {
		t.Errorf("expected media_tags cascade to leave 0 rows for tag %d, got %d", tag.ID, afterCount)
	}

	remainingTags, err := tagRepo.TagsForMedia(ctx, mediaID)
	if err != nil {
		t.Fatalf("tags for media after delete: %v", err)
	}
	if len(remainingTags) != 0 {
		t.Errorf("expected 0 remaining tags for media %d, got %v", mediaID, remainingTags)
	}

	err = tagRepo.DeleteTag(ctx, 999999)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound for missing tag ID, got: %v", err)
	}
}

func TestTagsForMedia(t *testing.T) {
	db, tagRepo := openTestTagDB(t)
	ctx := context.Background()

	emptyTags, err := tagRepo.TagsForMedia(ctx, 999999)
	if err != nil {
		t.Fatalf("tags for missing media: %v", err)
	}
	if emptyTags == nil || len(emptyTags) != 0 {
		t.Errorf("expected non-nil empty slice for media with no tags, got %#v", emptyTags)
	}

	tag1, err := tagRepo.EnsureTag(ctx, "Zebra", "", "")
	if err != nil {
		t.Fatalf("ensure tag: %v", err)
	}
	tag2, err := tagRepo.EnsureTag(ctx, "alpha", "", "")
	if err != nil {
		t.Fatalf("ensure tag: %v", err)
	}
	tag3, err := tagRepo.EnsureTag(ctx, "Middle", "", "")
	if err != nil {
		t.Fatalf("ensure tag: %v", err)
	}

	mediaID := insertTestMedia(t, ctx, db, "h1", "test1.jpg")
	for _, tag := range []domain.Tag{tag1, tag2, tag3} {
		if _, err := db.Raw().ExecContext(ctx, `INSERT OR IGNORE INTO media_tags(media_id, tag_id) VALUES (?, ?)`, mediaID, tag.ID); err != nil {
			t.Fatalf("attach tag: %v", err)
		}
	}

	tags, err := tagRepo.TagsForMedia(ctx, mediaID)
	if err != nil {
		t.Fatalf("tags for media: %v", err)
	}
	if len(tags) != 3 {
		t.Fatalf("expected 3 tags, got %d", len(tags))
	}

	// Verify COLLATE NOCASE ASC ordering: alpha, Middle, Zebra
	wantOrder := []string{"alpha", "Middle", "Zebra"}
	for idx, want := range wantOrder {
		if tags[idx].Name != want {
			t.Errorf("tags[%d].Name = %q, want %q", idx, tags[idx].Name, want)
		}
	}
}

func TestSetMediaTags(t *testing.T) {
	db, tagRepo := openTestTagDB(t)
	ctx := context.Background()

	tag1, err := tagRepo.EnsureTag(ctx, "First", "#ff0000", "category1")
	if err != nil {
		t.Fatalf("ensure tag First: %v", err)
	}
	tag2, err := tagRepo.EnsureTag(ctx, "Second", "#00ff00", "category2")
	if err != nil {
		t.Fatalf("ensure tag Second: %v", err)
	}
	tag3, err := tagRepo.EnsureTag(ctx, "Third", "#0000ff", "category3")
	if err != nil {
		t.Fatalf("ensure tag Third: %v", err)
	}
	beachTag, err := tagRepo.EnsureTag(ctx, "Beach", "#0099ff", "place")
	if err != nil {
		t.Fatalf("ensure tag Beach: %v", err)
	}

	mediaID := insertTestMedia(t, ctx, db, "h1", "test1.jpg")
	for _, tag := range []domain.Tag{tag1, tag2, tag3} {
		if _, err := db.Raw().ExecContext(ctx, `INSERT OR IGNORE INTO media_tags(media_id, tag_id) VALUES (?, ?)`, mediaID, tag.ID); err != nil {
			t.Fatalf("attach initial tag: %v", err)
		}
	}

	// Replace with trimmed, deduped, blank-dropped list plus lowercase match for existing "Beach"
	newNames := []string{"  new1  ", "", "   ", " new1 ", "new2", "NEW1", "beach"}
	tags, err := tagRepo.SetMediaTags(ctx, mediaID, newNames)
	if err != nil {
		t.Fatalf("set media tags: %v", err)
	}
	if len(tags) != 3 {
		t.Fatalf("expected 3 tags (new1, new2, Beach), got %d: %+v", len(tags), tags)
	}

	byName := make(map[string]domain.Tag, len(tags))
	for _, tag := range tags {
		byName[tag.Name] = tag
	}
	if _, ok := byName["new1"]; !ok {
		t.Errorf("expected tag 'new1', got %+v", tags)
	}
	if _, ok := byName["new2"]; !ok {
		t.Errorf("expected tag 'new2', got %+v", tags)
	}
	gotBeach, ok := byName["Beach"]
	if !ok {
		t.Errorf("expected canonical tag casing 'Beach' when passing 'beach', got %+v", tags)
	} else if gotBeach.ID != beachTag.ID {
		t.Errorf("expected existing Beach tag ID %d, got %d", beachTag.ID, gotBeach.ID)
	}

	// Verify DB state matches and old tags (First, Second, Third) were removed
	persisted, err := tagRepo.TagsForMedia(ctx, mediaID)
	if err != nil {
		t.Fatalf("tags for media after set: %v", err)
	}
	if len(persisted) != 3 {
		t.Fatalf("expected 3 persisted tags, got %d: %+v", len(persisted), persisted)
	}
	persistedNames := make(map[string]bool, len(persisted))
	for _, tag := range persisted {
		persistedNames[tag.Name] = true
	}
	for _, removed := range []string{"First", "Second", "Third"} {
		if persistedNames[removed] {
			t.Errorf("expected old tag %q to be removed, persisted=%v", removed, persistedNames)
		}
	}
	for _, kept := range []string{"Beach", "new1", "new2"} {
		if !persistedNames[kept] {
			t.Errorf("expected tag %q to be persisted, persisted=%v", kept, persistedNames)
		}
	}

	// Clearing all tags returns a non-nil empty slice
	cleared, err := tagRepo.SetMediaTags(ctx, mediaID, []string{"  ", ""})
	if err != nil {
		t.Fatalf("clear media tags: %v", err)
	}
	if cleared == nil || len(cleared) != 0 {
		t.Errorf("expected non-nil empty slice when clearing tags, got %#v", cleared)
	}
}

func TestBatchAddTag(t *testing.T) {
	db, tagRepo := openTestTagDB(t)
	ctx := context.Background()

	// Empty mediaIDs is a no-op and creates zero rows in tags
	zeroTag, err := tagRepo.BatchAddTag(ctx, []int64{}, "testtag")
	if err != nil {
		t.Fatalf("batch add tag empty: %v", err)
	}
	if zeroTag != (domain.Tag{}) {
		t.Errorf("expected zero tag for empty mediaIDs, got %+v", zeroTag)
	}
	var tagCount int
	if err := db.Raw().QueryRowContext(ctx, `SELECT COUNT(*) FROM tags`).Scan(&tagCount); err != nil {
		t.Fatalf("count tags after empty batch add: %v", err)
	}
	if tagCount != 0 {
		t.Errorf("expected 0 rows in tags after empty mediaIDs no-op, got %d", tagCount)
	}

	mediaID1 := insertTestMedia(t, ctx, db, "h1", "a.jpg")
	mediaID2 := insertTestMedia(t, ctx, db, "h2", "b.jpg")

	if _, err := tagRepo.BatchAddTag(ctx, []int64{mediaID1, mediaID2}, "  "); err == nil {
		t.Errorf("expected error for blank tag name in BatchAddTag, got nil")
	}

	created, err := tagRepo.BatchAddTag(ctx, []int64{mediaID1, mediaID2}, "sharedtag")
	if err != nil {
		t.Fatalf("batch add tag: %v", err)
	}
	if created.ID == 0 || created.Name != "sharedtag" {
		t.Errorf("unexpected created tag: %+v", created)
	}

	tags1, err := tagRepo.TagsForMedia(ctx, mediaID1)
	if err != nil {
		t.Fatalf("tags for media %d: %v", mediaID1, err)
	}
	tags2, err := tagRepo.TagsForMedia(ctx, mediaID2)
	if err != nil {
		t.Fatalf("tags for media %d: %v", mediaID2, err)
	}
	if len(tags1) != 1 || tags1[0].Name != "sharedtag" {
		t.Errorf("expected media %d to have tag 'sharedtag', got %v", mediaID1, tags1)
	}
	if len(tags2) != 1 || tags2[0].Name != "sharedtag" {
		t.Errorf("expected media %d to have tag 'sharedtag', got %v", mediaID2, tags2)
	}

	// Idempotent and case-insensitive: re-running with different casing keeps canonical name and ID
	again, err := tagRepo.BatchAddTag(ctx, []int64{mediaID1, mediaID2}, "SharedTag")
	if err != nil {
		t.Fatalf("batch add tag idempotent: %v", err)
	}
	if again.ID != created.ID || again.Name != "sharedtag" {
		t.Errorf("expected canonical tag %+v, got %+v", created, again)
	}
}

func TestNilTagRepoSafety(t *testing.T) {
	var tagRepo *TagRepo

	// Nil receiver should not panic
	_, err := tagRepo.EnsureTag(context.Background(), "test", "", "")
	if err != nil {
		t.Fatalf("nil EnsureTag: %v", err)
	}

	err = tagRepo.DeleteTag(context.Background(), 1)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("nil DeleteTag expected ErrNotFound, got: %v", err)
	}

	var tags []domain.Tag
	tags, err = tagRepo.TagsForMedia(context.Background(), 1)
	if err != nil || len(tags) != 0 {
		t.Errorf("nil TagsForMedia expected empty, got %v, %v", tags, err)
	}

	var returnedTags []domain.Tag
	returnedTags, err = tagRepo.SetMediaTags(context.Background(), 1, []string{"test"})
	if err != nil || len(returnedTags) != 0 {
		t.Errorf("nil SetMediaTags expected empty, got %v, %v", returnedTags, err)
	}

	_, err = tagRepo.BatchAddTag(context.Background(), []int64{1}, "test")
	if err != nil {
		t.Fatalf("nil BatchAddTag: %v", err)
	}
}
