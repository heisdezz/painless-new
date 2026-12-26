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
	queries := []struct {
		q    string
		dest *int64
	}{
		{"SELECT COUNT(*) FROM media_items", &s.TotalItems},
		{"SELECT COUNT(*) FROM albums", &s.TotalAlbums},
		{"SELECT COUNT(*) FROM tags", &s.TotalTags},
		{"SELECT COALESCE(SUM(file_size),0) FROM media_items", &s.LibraryBytes},
	}
	for _, tc := range queries {
		if err := d.db.QueryRowContext(ctx, tc.q).Scan(tc.dest); err != nil {
			return s, fmt.Errorf("stats query: %w", err)
		}
	}

	// Breakdown by media kind in Go so MIME parsing matches domain rules.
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

	// Recent media and albums (metadata-only until slice 4 thumbnails).
	recent, err := d_recentMedia(ctx, d.db, 8)
	if err != nil {
		return s, err
	}
	s.Recent = recent
	albums, err := d_recentAlbums(ctx, d.db, 8)
	if err != nil {
		return s, err
	}
	s.RecentAlbums = albums
	return s, nil
}

func d_recentMedia(ctx context.Context, db *sql.DB, limit int) ([]domain.MediaItem, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, file_hash, original_relative_path, current_relative_path, file_size,
			mime_type, duration_seconds, COALESCE(metadata_json,''), album_id, created_at
		FROM media_items ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("recent media: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := []domain.MediaItem{}
	for rows.Next() {
		var m domain.MediaItem
		var dur sql.NullInt64
		var album sql.NullInt64
		var created sql.NullTime
		if err := rows.Scan(&m.ID, &m.FileHash, &m.OriginalRelativePath, &m.CurrentRelativePath,
			&m.FileSize, &m.MIMEType, &dur, &m.MetadataJSON, &album, &created); err != nil {
			return nil, err
		}
		if dur.Valid {
			v := int(dur.Int64)
			m.DurationSeconds = &v
		}
		if album.Valid {
			v := album.Int64
			m.AlbumID = &v
		}
		if created.Valid {
			m.CreatedAt = created.Time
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
