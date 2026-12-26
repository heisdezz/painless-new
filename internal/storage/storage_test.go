package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenCreatesMigratedWALDatabase(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var mode string
	if err := db.Raw().QueryRow("PRAGMA journal_mode;").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
	if _, err := os.Stat(filepath.Join(dir, LibraryDBFilename)); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.Raw().QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n < 3 {
		t.Fatalf("expected >=3 migrations applied, got %d", n)
	}
	// Idempotent reopen.
	_ = db.Close()
	db2, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db2.Close() }()
	var n2 int
	if err := db2.Raw().QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&n2); err != nil {
		t.Fatal(err)
	}
	if n2 != n {
		t.Fatalf("migrations re-applied: %d -> %d", n, n2)
	}
}

func TestStatsAndReadOnlyMissing(t *testing.T) {
	if _, err := Open(t.TempDir(), Options{ReadOnly: true}); err == nil {
		t.Fatal("expected error opening read-only without catalog")
	}
	dir := t.TempDir()
	db, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	if _, err := db.Raw().ExecContext(ctx, `INSERT INTO albums(name, relative_path) VALUES ('Trips','albums/trips')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Raw().ExecContext(ctx, `INSERT INTO media_items(file_hash, original_relative_path, current_relative_path, file_size, mime_type, album_id)
		VALUES ('abc','DCIM/a.jpg','DCIM/a.jpg',2048,'image/jpeg',1),
		       ('def','Videos/b.mp4','Videos/b.mp4',4096,'video/mp4',NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Raw().ExecContext(ctx, `INSERT INTO media_items(file_hash, original_relative_path, current_relative_path, file_size, mime_type)
		VALUES ('abc','dup.jpg','dup.jpg',1,'image/jpeg')`); err == nil {
		t.Fatal("expected unique file_hash violation (v3)")
	}
	s, err := db.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.TotalItems != 2 || s.TotalAlbums != 1 || s.LibraryBytes != 6144 {
		t.Fatalf("unexpected stats: %+v", s)
	}
	if len(s.ByKind) != 2 || len(s.TopFolders) != 2 || len(s.RecentAlbums) != 1 {
		t.Fatalf("unexpected breakdowns: %+v", s)
	}
	// FTS trigram search works.
	var hits int
	if err := db.Raw().QueryRowContext(ctx,
		"SELECT COUNT(*) FROM media_items_fts WHERE media_items_fts MATCH ?", `"a.jpg"`).Scan(&hits); err != nil {
		t.Fatalf("fts search: %v", err)
	}
	if hits < 1 {
		t.Fatalf("fts expected >=1 hit, got %d", hits)
	}
	// Read-only reopen of existing catalog.
	_ = db.Close()
	ro, err := Open(dir, Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ro.Close() }()
	if !ro.IsReadOnly() {
		t.Fatal("expected read-only DB")
	}
}
