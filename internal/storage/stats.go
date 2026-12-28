package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"painless-new/internal/domain"
)

// Stats computes the dashboard snapshot from the catalog. Queries are
// index-backed aggregates; call from action handlers, never view builders.
func (d *DB) Stats(ctx context.Context) (domain.LibraryStats, error) {
	var s domain.LibraryStats
	if d == nil || d.db == nil {
		return s, nil
	}
	if err := d.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM albums").Scan(&s.TotalAlbums); err != nil {
		return s, fmt.Errorf("stats query: %w", err)
	}
	if err := d.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM tags").Scan(&s.TotalTags); err != nil {
		return s, fmt.Errorf("stats query: %w", err)
	}

	// Single scan over media_items computes TotalItems, LibraryBytes, and the
	// kind breakdown in Go so MIME parsing matches domain rules without extra scans.
	rows, err := d.db.QueryContext(ctx, "SELECT mime_type, COUNT(*), COALESCE(SUM(file_size),0) FROM media_items GROUP BY mime_type")
	if err != nil {
		return s, fmt.Errorf("kind breakdown: %w", err)
	}
	byKind := map[domain.MediaKind]*domain.KindBreakdown{}
	for rows.Next() {
		var mime string
		var count, bytes int64
		if err := rows.Scan(&mime, &count, &bytes); err != nil {
			_ = rows.Close()
			return s, err
		}
		s.TotalItems += count
		s.LibraryBytes += bytes
		k := domain.ClassifyMediaKind(mime)
		b := byKind[k]
		if b == nil {
			b = &domain.KindBreakdown{Kind: k}
			byKind[k] = b
		}
		b.Count += count
		b.Bytes += bytes
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return s, err
	}
	_ = rows.Close()
	for _, k := range []domain.MediaKind{domain.MediaKindImage, domain.MediaKindVideo, domain.MediaKindAudio, domain.MediaKindOther} {
		if b, ok := byKind[k]; ok {
			s.ByKind = append(s.ByKind, *b)
		}
	}

	if s.TotalItems > 0 {
		// Top-level folders by bytes (first path segment), for the treemap.
		folderRows, err := d.db.QueryContext(ctx, `
			SELECT CASE WHEN instr(current_relative_path,'/')>0
				THEN substr(current_relative_path,1,instr(current_relative_path,'/')-1)
				ELSE '.' END AS folder, COUNT(*), COALESCE(SUM(file_size),0)
			FROM media_items GROUP BY folder ORDER BY 3 DESC LIMIT 8`)
		if err != nil {
			return s, fmt.Errorf("folder sizes: %w", err)
		}
		defer func() { _ = folderRows.Close() }()
		for folderRows.Next() {
			var f domain.FolderSize
			if err := folderRows.Scan(&f.Name, &f.Count, &f.Bytes); err != nil {
				return s, err
			}
			if strings.TrimSpace(f.Name) == "" {
				f.Name = "."
			}
			s.TopFolders = append(s.TopFolders, f)
		}
		if err := folderRows.Err(); err != nil {
			return s, err
		}

		recent, err := d_recentMedia(ctx, d.db, 8)
		if err != nil {
			return s, err
		}
		s.Recent = recent
	}

	if s.TotalAlbums > 0 {
		albums, err := d_recentAlbums(ctx, d.db, 8)
		if err != nil {
			return s, err
		}
		s.RecentAlbums = albums
	}
	return s, nil
}

func d_recentMedia(ctx context.Context, db *sql.DB, limit int) ([]domain.MediaItem, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, file_hash, original_relative_path, current_relative_path, file_size,
			mime_type, duration_seconds, COALESCE(metadata_json,''), album_id, created_at, is_favorite
		FROM media_items ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("recent media: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := []domain.MediaItem{}
	for rows.Next() {
		var m domain.MediaItem
		if err := scanMediaItemRow(&m, rows); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

func d_recentAlbums(ctx context.Context, db *sql.DB, limit int) ([]domain.Album, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, name, relative_path, COALESCE(description,''), created_at
		FROM albums ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("recent albums: %w", err)
	}
	defer func() { _ = rows.Close() }()
	albums := []domain.Album{}
	for rows.Next() {
		var a domain.Album
		var created time.Time
		if err := rows.Scan(&a.ID, &a.Name, &a.RelativePath, &a.Description, &created); err != nil {
			return nil, err
		}
		a.CreatedAt = created
		albums = append(albums, a)
	}
	return albums, rows.Err()
}
