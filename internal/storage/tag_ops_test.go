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

func TestEnsureTag(t *testing.T) {
	_, tagRepo := openTestTagDB(t)
	ctx := context.Background()

	// Test 1: Rejects blank name after trim
	_, err := tagRepo.EnsureTag(ctx, "  ", "#ff0000", "personal")
	if err == nil {
		t.Error("expected error for blank tag name, got nil")
	} else if !strings.Contains(err.Error(), "cannot be empty") {
		t.Errorf("expected error about empty tag name, got: %v", err)
	}

	// Test 2: Trims whitespace and uses default color/category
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
		t.Errorf("default category %q, got %q", "general", tag.Category)
	}

	// Test 3: Preserves canonical casing - "Travel" vs "travel" returns same ID
	tag2, err := tagRepo.EnsureTag(ctx, "Travel", "", "")
	if err != nil {
		t.Fatalf("ensure tag Travel: %v", err)
	}
	if tag2.ID != tag.ID {
		t.Errorf("expected same tag ID for 'Travel' vs 'travel', got %d vs %d", tag2.ID, tag.ID)
	}
	if tag2.Name != "travel" {
		t.Errorf("expected canonical casing 'Travel', got %q", tag2.Name)
	}
}

func TestDeleteTag(t *testing.T) {
	_, tagRepo := openTestTagDB(t)
	ctx := context.Background()

	// Create a tag first
	tag, err := tagRepo.EnsureTag(ctx, "DeleteMe", "", "")
	if err != nil {
		t.Fatalf("ensure tag: %v", err)
	}

	// Delete the tag - should cascade media_tags automatically
	err = tagRepo.DeleteTag(ctx, tag.ID)
	if err != nil {
		t.Fatalf("delete tag: %v", err)
	}

	// Test ErrNotFound for missing ID
	err = tagRepo.DeleteTag(ctx, 999999)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound for missing tag ID, got: %v", err)
	}
}

func TestTagsForMedia(t *testing.T) {
	db, tagRepo := openTestTagDB(t)
	ctx := context.Background()

	// Create tags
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

	// Insert media item and attach tags
	_, err = db.Raw().ExecContext(ctx, `INSERT INTO media_items(file_hash, original_relative_path, current_relative_path, file_size, mime_type) VALUES ('h1', 'test1.jpg', 'test1.jpg', 100, 'image/jpeg')`)
	if err != nil {
		t.Fatalf("insert media: %v", err)
	}
	var lastID int64
	err = db.Raw().QueryRowContext(ctx, "SELECT last_insert_rowid()").Scan(&lastID)
	if err != nil {
		t.Fatalf("last insert rowid: %v", err)
	}
	mediaID := lastID

	// Attach tags to media
	for _, tag := range []domain.Tag{tag1, tag2, tag3} {
		_, err = db.Raw().ExecContext(ctx, `INSERT OR IGNORE INTO media_tags(media_id, tag_id) VALUES (?, ?)`, mediaID, tag.ID)
		if err != nil {
			t.Fatalf("attach tag: %v", err)
		}
	}

	// Get tags for media
	tags, err := tagRepo.TagsForMedia(ctx, mediaID)
	if err != nil {
		t.Fatalf("tags for media: %v", err)
	}

	if len(tags) != 3 {
		t.Errorf("expected 3 tags, got %d", len(tags))
	}

	// Verify COLLATE NOCASE ASC ordering: alpha, Middle, Zebra
	if tags[0].Name != "alpha" {
		t.Errorf("expected first tag 'alpha', got %q", tags[0].Name)
	}
	if tags[1].Name != "Middle" {
		t.Errorf("expected second tag 'Middle', got %q", tags[1].Name)
	}
	if tags[2].Name != "Zebra" {
		t.Errorf("expected third tag 'Zebra', got %q", tags[2].Name)
	}
}

func TestSetMediaTags(t *testing.T) {
	db, tagRepo := openTestTagDB(t)
	ctx := context.Background()

	// Create some initial tags
	tag1, err := tagRepo.EnsureTag(ctx, "First", "#ff0000", "category1")
	if err != nil {
		t.Fatalf("ensure tag: %v", err)
	}
	tag2, err := tagRepo.EnsureTag(ctx, "Second", "#00ff00", "category2")
	if err != nil {
		t.Fatalf("ensure tag: %v", err)
	}
	tag3, err := tagRepo.EnsureTag(ctx, "Third", "#0000ff", "category3")
	if err != nil {
		t.Fatalf("ensure tag: %v", err)
	}

	// Create a media item
	_, err = db.Raw().ExecContext(ctx, `INSERT INTO media_items(file_hash, original_relative_path, current_relative_path, file_size, mime_type) VALUES ('h1', 'test1.jpg', 'test1.jpg', 100, 'image/jpeg')`)
	if err != nil {
		t.Fatalf("insert media: %v", err)
	}
	var lastID int64
	err = db.Raw().QueryRowContext(ctx, "SELECT last_insert_rowid()").Scan(&lastID)
	if err != nil {
		t.Fatalf("last insert rowid: %v", err)
	}
	mediaID := lastID

	// Attach initial tags
	for _, tag := range []domain.Tag{tag1, tag2, tag3} {
		_, err = db.Raw().ExecContext(ctx, `INSERT OR IGNORE INTO media_tags(media_id, tag_id) VALUES (?, ?)`, mediaID, tag.ID)
		if err != nil {
			t.Fatalf("attach initial tag: %v", err)
		}
	}

	// Now set new tags - trim, drop blanks, dedupe
	newNames := []string{"  new1  ", "", " new1 ", "new2", "NEW1"}
	tags, err := tagRepo.SetMediaTags(ctx, mediaID, newNames)
	if err != nil {
		t.Fatalf("set media tags: %v", err)
	}

	if len(tags) != 2 {
		t.Errorf("expected 2 tags (new1 deduped with NEW1, new2), got %d", len(tags))
	}

	// Verify canonical casing preserved
	canonicalNames := make(map[string]bool)
	for _, t := range tags {
		canonicalNames[t.Name] = true
	}
	// "new1" and "NEW1" should deduplicate to one tag with canonical casing
	// The first occurrence "  new1  " trimmed becomes "new1", and "NEW1" is EqualFold match
	// So we should have either "new1" or "NEW1" as the canonical form
	if !canonicalNames["new1"] && !canonicalNames["NEW1"] {
		t.Errorf("expected one tag with name 'new1' or 'NEW1', got keys: %v", canonicalNames)
	}
	if !canonicalNames["new2"] {
		t.Errorf("expected tag 'new2', got keys: %v", canonicalNames)
	}
}

func TestBatchAddTag(t *testing.T) {
	db, tagRepo := openTestTagDB(t)
	ctx := context.Background()

	// Test 1: No-op on empty slice
	tag, err := tagRepo.BatchAddTag(ctx, []int64{}, "testtag")
	if err != nil {
		t.Fatalf("batch add tag empty: %v", err)
	}
	if tag.Name != "" {
		t.Errorf("expected tag name 'testtag', got %q", tag.Name)
	}

	// Test 2: Attaches idempotently to multiple media IDs
	// Create media items
	_, err = db.Raw().ExecContext(ctx, `INSERT INTO media_items(file_hash, original_relative_path, current_relative_path, file_size, mime_type) VALUES ('h1', 'a.jpg', 'a.jpg', 100, 'image/jpeg')`)
	if err != nil {
		t.Fatalf("insert media: %v", err)
	}
	var id1 int64
	err = db.Raw().QueryRowContext(ctx, "SELECT last_insert_rowid()").Scan(&id1)
	if err != nil {
		t.Fatalf("last id1: %v", err)
	}

	_, err = db.Raw().ExecContext(ctx, `INSERT INTO media_items(file_hash, original_relative_path, current_relative_path, file_size, mime_type) VALUES ('h2', 'b.jpg', 'b.jpg', 100, 'image/jpeg')`)
	if err != nil {
		t.Fatalf("insert media: %v", err)
	}
	var id2 int64
	err = db.Raw().QueryRowContext(ctx, "SELECT last_insert_rowid()").Scan(&id2)
	if err != nil {
		t.Fatalf("last id2: %v", err)
	}

	// Batch add tag to both media IDs
	tag, err = tagRepo.BatchAddTag(ctx, []int64{id1, id2}, "sharedtag")
	if err != nil {
		t.Fatalf("batch add tag: %v", err)
	}

	// Verify tag attached to both
	tags1, _ := tagRepo.TagsForMedia(ctx, id1)
	tags2, _ := tagRepo.TagsForMedia(ctx, id2)
	if len(tags1) != 1 || tags1[0].Name != "sharedtag" {
		t.Errorf("expected media %d to have tag 'sharedtag', got %v", id1, tags1)
	}
	if len(tags2) != 1 || tags2[0].Name != "sharedtag" {
		t.Errorf("expected media %d to have tag 'sharedtag', got %v", id2, tags2)
	}

	// Idempotent: run again, should not error
	_, err = tagRepo.BatchAddTag(ctx, []int64{id1, id2}, "sharedtag")
	if err != nil {
		t.Fatalf("batch add tag idempotent: %v", err)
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
