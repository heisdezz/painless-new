package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"painless-new/internal/domain"
)

// AlbumSummary pairs an album row with aggregate member counts, byte totals,
// and the newest member's identity for cover thumbnail display.
type AlbumSummary struct {
	Album        domain.Album
	ItemCount    int64
	TotalBytes   int64
	CoverRelPath string
	CoverID      int64
	CoverHash    string
	CoverMIME    string
}

// ListSummaries returns all albums ordered case-insensitively by name along
// with member counts, total file bytes, and the newest member's relative path.
func (r *AlbumRepo) ListSummaries(ctx context.Context) ([]AlbumSummary, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			a.id, a.name, a.relative_path, COALESCE(a.description, ''), a.created_at,
			COUNT(m.id),
			COALESCE(SUM(m.file_size), 0),
			COALESCE((SELECT m2.current_relative_path FROM media_items m2 WHERE m2.album_id = a.id ORDER BY m2.created_at DESC, m2.id DESC LIMIT 1), ''),
			COALESCE((SELECT m2.id FROM media_items m2 WHERE m2.album_id = a.id ORDER BY m2.created_at DESC, m2.id DESC LIMIT 1), 0),
			COALESCE((SELECT m2.file_hash FROM media_items m2 WHERE m2.album_id = a.id ORDER BY m2.created_at DESC, m2.id DESC LIMIT 1), ''),
			COALESCE((SELECT m2.mime_type FROM media_items m2 WHERE m2.album_id = a.id ORDER BY m2.created_at DESC, m2.id DESC LIMIT 1), '')
		FROM albums a
		LEFT JOIN media_items m ON m.album_id = a.id
		GROUP BY a.id, a.name, a.relative_path, a.description, a.created_at
		ORDER BY a.name COLLATE NOCASE ASC`)
	if err != nil {
		return nil, fmt.Errorf("list album summaries: %w", err)
	}
	defer func() { _ = rows.Close() }()

	summaries := []AlbumSummary{}
	for rows.Next() {
		var summary AlbumSummary
		var created sql.NullTime
		if err := rows.Scan(
			&summary.Album.ID,
			&summary.Album.Name,
			&summary.Album.RelativePath,
			&summary.Album.Description,
			&created,
			&summary.ItemCount,
			&summary.TotalBytes,
			&summary.CoverRelPath,
			&summary.CoverID,
			&summary.CoverHash,
			&summary.CoverMIME,
		); err != nil {
			return nil, fmt.Errorf("scan album summary: %w", err)
		}
		if created.Valid {
			summary.Album.CreatedAt = created.Time
		}
		summaries = append(summaries, summary)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate album summaries: %w", err)
	}
	return summaries, nil
}

// Update modifies an album's metadata inside a transaction. When both the old
// and new normalized relative paths are non-empty and differ, member items'
// current_relative_path prefixes are rewritten using exact substr matching so
// media_items_fts stays synchronized via its AFTER UPDATE trigger without SQL
// LIKE wildcard hazards.
func (r *AlbumRepo) Update(ctx context.Context, id int64, name, relPath, description string) error {
	if r == nil || r.db == nil {
		return ErrNotFound
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin album update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var existingRelPath string
	err = tx.QueryRowContext(ctx, `SELECT relative_path FROM albums WHERE id = ?`, id).Scan(&existingRelPath)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lookup album %d: %w", id, err)
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE albums SET name = ?, relative_path = ?, description = ? WHERE id = ?`,
		name, relPath, description, id,
	); err != nil {
		return fmt.Errorf("update album %d: %w", id, err)
	}

	oldRel := strings.TrimSuffix(filepath.ToSlash(existingRelPath), "/")
	newRel := strings.TrimSuffix(filepath.ToSlash(relPath), "/")
	if oldRel != "" && newRel != "" && oldRel != newRel {
		oldPrefix := oldRel + "/"
		newPrefix := newRel + "/"
		if _, err := tx.ExecContext(ctx, `
			UPDATE media_items
			SET current_relative_path = ? || substr(current_relative_path, length(?) + 1)
			WHERE album_id = ? AND substr(current_relative_path, 1, length(?)) = ?`,
			newPrefix, oldPrefix, id, oldPrefix, oldPrefix,
		); err != nil {
			return fmt.Errorf("rewrite member paths for album %d: %w", id, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit album update: %w", err)
	}
	return nil
}

// Delete removes only the album row; referencing media_items keep their rows
// with album_id cleared via the ON DELETE SET NULL foreign key.
func (r *AlbumRepo) Delete(ctx context.Context, id int64) error {
	if r == nil || r.db == nil {
		return ErrNotFound
	}
	execRes, err := r.db.ExecContext(ctx, `DELETE FROM albums WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete album %d: %w", id, err)
	}
	affected, err := execRes.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete album %d rows affected: %w", id, err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// Merge reassigns all media items from sourceID to targetID and deletes
// sourceID inside a single transaction without changing media file paths.
func (r *AlbumRepo) Merge(ctx context.Context, sourceID, targetID int64) error {
	if sourceID == targetID {
		return fmt.Errorf("cannot merge album %d into itself", sourceID)
	}
	if r == nil || r.db == nil {
		return ErrNotFound
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin album merge: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM albums WHERE id = ?`, targetID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lookup target album %d: %w", targetID, err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE media_items SET album_id = ? WHERE album_id = ?`, targetID, sourceID); err != nil {
		return fmt.Errorf("reassign media from album %d to %d: %w", sourceID, targetID, err)
	}

	execRes, err := tx.ExecContext(ctx, `DELETE FROM albums WHERE id = ?`, sourceID)
	if err != nil {
		return fmt.Errorf("delete source album %d: %w", sourceID, err)
	}
	affected, err := execRes.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete source album %d rows affected: %w", sourceID, err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit album merge: %w", err)
	}
	return nil
}

// ListAlbumMedia returns all media items belonging to albumID ordered newest
// first, reusing scanMediaItemRow so IsFavorite and nullable columns are populated.
func (r *AlbumRepo) ListAlbumMedia(ctx context.Context, albumID int64) ([]domain.MediaItem, error) {
	items, _, err := r.ListAlbumMediaPage(ctx, albumID, 0, 0)
	return items, err
}

// ListAlbumMediaPage returns a bounded slice of media items belonging to albumID
// ordered newest first, along with the total member count. When limit <= 0, all
// matching rows are returned for compatibility with existing callers.
func (r *AlbumRepo) ListAlbumMediaPage(ctx context.Context, albumID int64, limit, offset int) ([]domain.MediaItem, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, nil
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_items WHERE album_id = ?`, albumID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count album %d media: %w", albumID, err)
	}

	query := `
		SELECT id, file_hash, original_relative_path, current_relative_path,
			file_size, mime_type, duration_seconds, COALESCE(metadata_json,''), album_id, created_at, is_favorite
		FROM media_items
		WHERE album_id = ?
		ORDER BY created_at DESC, id DESC`
	args := []any{albumID}
	if limit > 0 {
		query += ` LIMIT ? OFFSET ?`
		args = append(args, limit, max(0, offset))
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list album %d media: %w", albumID, err)
	}
	defer func() { _ = rows.Close() }()

	items := []domain.MediaItem{}
	for rows.Next() {
		var media domain.MediaItem
		if err := scanMediaItemRow(&media, rows); err != nil {
			return nil, 0, fmt.Errorf("scan album %d media: %w", albumID, err)
		}
		items = append(items, media)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate album %d media: %w", albumID, err)
	}
	return items, total, nil
}
