package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"painless-new/internal/domain"
)

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = errors.New("record not found")

// Scanner is an interface that both *sql.Row and *sql.Rows satisfy,
// via their Scan(...any) error method, so a single helper can work
// with query results from QueryRowContext or QueryContext.
type Scanner interface {
	Scan(...any) error
}

// scanMediaItemRow scans a single media item row from a *sql.Row or *sql.Rows.
// It populates all fields of m including IsFavorite.
func scanMediaItemRow(m *domain.MediaItem, s Scanner) error {
	var dur, album sql.NullInt64
	var created sql.NullTime
	var fav int
	if err := s.Scan(
		&m.ID, &m.FileHash, &m.OriginalRelativePath, &m.CurrentRelativePath,
		&m.FileSize, &m.MIMEType, &dur, &m.MetadataJSON,
		&album, &created, &fav,
	); err != nil {
		return err
	}
	if dur.Valid {
		seconds := int(dur.Int64)
		m.DurationSeconds = &seconds
	} else {
		m.DurationSeconds = nil
	}
	if album.Valid {
		albumID := album.Int64
		m.AlbumID = &albumID
	} else {
		m.AlbumID = nil
	}
	if created.Valid {
		m.CreatedAt = created.Time
	}
	m.IsFavorite = fav != 0
	return nil
}

// MediaRepo provides CRUD and batch operations over media_items.
type MediaRepo struct {
	db *sql.DB
}

// NewMediaRepo wraps d's connection pool.
func NewMediaRepo(d *DB) *MediaRepo {
	if d == nil {
		return nil
	}
	return &MediaRepo{db: d.db}
}

// InsertBatch inserts items in a single transaction, ignoring duplicate file_hash
// conflicts (v3 unique index). Returns the IDs of newly inserted items.
func (r *MediaRepo) InsertBatch(ctx context.Context, items []domain.MediaItem) ([]domain.MediaItem, error) {
	if r == nil || r.db == nil || len(items) == 0 {
		return nil, nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin media batch: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT OR IGNORE INTO media_items(
			file_hash, original_relative_path, current_relative_path,
			file_size, mime_type, duration_seconds, metadata_json, album_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("prepare media insert: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	inserted := make([]domain.MediaItem, 0, len(items))
	for _, it := range items {
		var dur any
		if it.DurationSeconds != nil {
			dur = *it.DurationSeconds
		}
		var album any
		if it.AlbumID != nil {
			album = *it.AlbumID
		}
		var meta any
		if it.MetadataJSON != "" {
			meta = it.MetadataJSON
		}
		res, err := stmt.ExecContext(ctx,
			it.FileHash, it.OriginalRelativePath, it.CurrentRelativePath,
			it.FileSize, it.MIMEType, dur, meta, album,
		)
		if err != nil {
			_ = tx.Rollback()
			return nil, fmt.Errorf("insert media %s: %w", it.CurrentRelativePath, err)
		}
		affected, _ := res.RowsAffected()
		if affected > 0 {
			if id, err := res.LastInsertId(); err == nil {
				it.ID = id
			}
			it.CreatedAt = time.Now().UTC()
			inserted = append(inserted, it)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit media batch: %w", err)
	}
	return inserted, nil
}

// GetByID fetches a single media item by primary key.
func (r *MediaRepo) GetByID(ctx context.Context, id int64) (domain.MediaItem, error) {
	var m domain.MediaItem
	if r == nil || r.db == nil {
		return m, ErrNotFound
	}
	query := `
		SELECT id, file_hash, original_relative_path, current_relative_path,
			file_size, mime_type, duration_seconds, COALESCE(metadata_json,''), album_id, created_at, is_favorite
		FROM media_items WHERE id = ?`
	row := r.db.QueryRowContext(ctx, query, id)
	err := scanMediaItemRow(&m, row)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	if err != nil {
		return m, err
	}
	return m, nil
}

// GetByHash fetches a media item matching the given content hash.
func (r *MediaRepo) GetByHash(ctx context.Context, hash string) (domain.MediaItem, error) {
	var m domain.MediaItem
	if r == nil || r.db == nil || hash == "" {
		return m, ErrNotFound
	}
	query := `
		SELECT id, file_hash, original_relative_path, current_relative_path,
			file_size, mime_type, duration_seconds, COALESCE(metadata_json,''), album_id, created_at, is_favorite
		FROM media_items WHERE file_hash = ? LIMIT 1`
	row := r.db.QueryRowContext(ctx, query, hash)
	err := scanMediaItemRow(&m, row)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	if err != nil {
		return m, err
	}
	return m, nil
}

// ExistsByHash reports whether a catalog row already has the given file hash.
func (r *MediaRepo) ExistsByHash(ctx context.Context, hash string) (bool, error) {
	if r == nil || r.db == nil || hash == "" {
		return false, nil
	}
	var exists int
	err := r.db.QueryRowContext(ctx, "SELECT 1 FROM media_items WHERE file_hash = ? LIMIT 1", hash).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// Count returns total cataloged media rows.
func (r *MediaRepo) Count(ctx context.Context) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	var n int64
	err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM media_items").Scan(&n)
	return n, err
}

// ScanIndex preloads known file hashes (-> current_relative_path) and
// indexed paths (-> file_size) in a single query so scans avoid per-file
// SQLite lookups and skip unchanged already-cataloged files.
func (r *MediaRepo) ScanIndex(ctx context.Context) (hashes map[string]string, pathSizes map[string]int64, err error) {
	hashes = make(map[string]string)
	pathSizes = make(map[string]int64)
	if r == nil || r.db == nil {
		return hashes, pathSizes, nil
	}
	rows, err := r.db.QueryContext(ctx, "SELECT file_hash, current_relative_path, file_size FROM media_items")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var hash, relPath string
		var size int64
		if err := rows.Scan(&hash, &relPath, &size); err != nil {
			return nil, nil, err
		}
		if hash != "" {
			hashes[hash] = relPath
		}
		if relPath != "" {
			pathSizes[relPath] = size
		}
	}
	return hashes, pathSizes, rows.Err()
}

// UpdatePath updates current_relative_path for id.
func (r *MediaRepo) UpdatePath(ctx context.Context, id int64, newRelPath string) error {
	if r == nil || r.db == nil {
		return ErrNotFound
	}
	res, err := r.db.ExecContext(ctx, "UPDATE media_items SET current_relative_path = ? WHERE id = ?", newRelPath, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MoveToAlbum sets album_id for id (or clears it when albumID is nil).
func (r *MediaRepo) MoveToAlbum(ctx context.Context, id int64, albumID *int64) error {
	if r == nil || r.db == nil {
		return ErrNotFound
	}
	var val any
	if albumID != nil {
		val = *albumID
	}
	res, err := r.db.ExecContext(ctx, "UPDATE media_items SET album_id = ? WHERE id = ?", val, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteBatch removes media rows by ID in one query.
func (r *MediaRepo) DeleteBatch(ctx context.Context, ids []int64) error {
	if r == nil || r.db == nil || len(ids) == 0 {
		return nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	_, err := r.db.ExecContext(ctx, "DELETE FROM media_items WHERE id IN ("+placeholders+")", args...)
	return err
}
