package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"painless-new/internal/domain"
)

const (
	// DefaultSyncPageLimit is the default page size for mobile delta sync.
	DefaultSyncPageLimit = 200
	// MaxSyncPageLimit bounds one page returned by SyncMediaPage.
	MaxSyncPageLimit = 500
	// syncTimeLayout matches SQLite strftime('%Y-%m-%dT%H:%M:%fZ', 'now').
	syncTimeLayout = "2006-01-02T15:04:05.000Z"
)

// MediaSyncQuery configures keyset-paginated and delta media synchronization.
type MediaSyncQuery struct {
	Limit   int
	Cursor  string     // opaque "<updated_at>,<id>" from a previous NextCursor
	Since   *time.Time // return items updated after Since (and deleted_ids after Since)
	AlbumID *int64     // optional album filter
}

// MediaSyncPage is a single keyset-paginated delta response.
type MediaSyncPage struct {
	Items      []domain.MediaItem `json:"items"`
	NextCursor string             `json:"next_cursor,omitempty"`
	HasMore    bool               `json:"has_more"`
	Total      int64              `json:"total"`
	Limit      int                `json:"limit"`
	DeletedIDs []int64            `json:"deleted_ids"`
	ServerTime string             `json:"server_time"`
}

// EncodeSyncCursor formats an (updatedAt, id) pair as a keyset cursor.
func EncodeSyncCursor(updatedAt string, id int64) string {
	return updatedAt + "," + strconv.FormatInt(id, 10)
}

// DecodeSyncCursor parses a cursor produced by EncodeSyncCursor.
func DecodeSyncCursor(raw string) (updatedAt string, id int64, err error) {
	ts, idStr, ok := strings.Cut(strings.TrimSpace(raw), ",")
	if !ok || ts == "" || idStr == "" {
		return "", 0, fmt.Errorf("invalid cursor format")
	}
	if _, parseErr := time.Parse(time.RFC3339Nano, ts); parseErr != nil {
		return "", 0, fmt.Errorf("invalid cursor timestamp: %w", parseErr)
	}
	id, err = strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		return "", 0, fmt.Errorf("invalid cursor id")
	}
	// Normalize into the exact fixed-millisecond UTC string format stored in SQLite.
	parsed, _ := time.Parse(time.RFC3339Nano, ts)
	return parsed.UTC().Format(syncTimeLayout), id, nil
}

// SyncMediaPage returns media items ordered deterministically by (updated_at ASC, id ASC)
// using keyset pagination so mobile clients can maintain an incremental SQLite/Room cache.
func (r *MediaRepo) SyncMediaPage(ctx context.Context, q MediaSyncQuery) (MediaSyncPage, error) {
	serverTime := time.Now().UTC().Format(syncTimeLayout)
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultSyncPageLimit
	}
	if limit > MaxSyncPageLimit {
		limit = MaxSyncPageLimit
	}

	page := MediaSyncPage{
		Items:      []domain.MediaItem{},
		Limit:      limit,
		DeletedIDs: []int64{},
		ServerTime: serverTime,
	}
	if r == nil || r.db == nil {
		return page, nil
	}

	var baseWhere []string
	var baseArgs []any
	var sinceStr string
	if q.Since != nil {
		sinceStr = q.Since.UTC().Format(syncTimeLayout)
		baseWhere = append(baseWhere, "updated_at > ?")
		baseArgs = append(baseArgs, sinceStr)
	}
	if q.AlbumID != nil {
		baseWhere = append(baseWhere, "album_id = ?")
		baseArgs = append(baseArgs, *q.AlbumID)
	}

	countSQL := "SELECT COUNT(*) FROM media_items"
	if len(baseWhere) > 0 {
		countSQL += " WHERE " + strings.Join(baseWhere, " AND ")
	}
	if err := r.db.QueryRowContext(ctx, countSQL, baseArgs...).Scan(&page.Total); err != nil {
		return page, fmt.Errorf("count sync media: %w", err)
	}

	pageWhere := append([]string(nil), baseWhere...)
	pageArgs := append([]any(nil), baseArgs...)
	if strings.TrimSpace(q.Cursor) != "" {
		cursorTS, cursorID, err := DecodeSyncCursor(q.Cursor)
		if err != nil {
			return page, err
		}
		pageWhere = append(pageWhere, "(updated_at > ? OR (updated_at = ? AND id > ?))")
		pageArgs = append(pageArgs, cursorTS, cursorTS, cursorID)
	}

	querySQL := `
		SELECT id, file_hash, original_relative_path, current_relative_path,
			file_size, mime_type, duration_seconds, COALESCE(metadata_json,''),
			album_id, created_at, is_favorite, COALESCE(updated_at, '')
		FROM media_items`
	if len(pageWhere) > 0 {
		querySQL += " WHERE " + strings.Join(pageWhere, " AND ")
	}
	querySQL += " ORDER BY updated_at ASC, id ASC LIMIT ?"
	pageArgs = append(pageArgs, limit+1)

	rows, err := r.db.QueryContext(ctx, querySQL, pageArgs...)
	if err != nil {
		return page, fmt.Errorf("query sync media page: %w", err)
	}
	defer func() { _ = rows.Close() }()

	type rowEntry struct {
		item      domain.MediaItem
		updatedAt string
	}
	var fetched []rowEntry
	for rows.Next() {
		var m domain.MediaItem
		var updatedAt string
		var dur, album sql.NullInt64
		var created sql.NullTime
		var fav int
		if err := rows.Scan(
			&m.ID, &m.FileHash, &m.OriginalRelativePath, &m.CurrentRelativePath,
			&m.FileSize, &m.MIMEType, &dur, &m.MetadataJSON,
			&album, &created, &fav, &updatedAt,
		); err != nil {
			return page, fmt.Errorf("scan sync media row: %w", err)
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
		m.IsFavorite = fav != 0
		fetched = append(fetched, rowEntry{item: m, updatedAt: updatedAt})
	}
	if err := rows.Err(); err != nil {
		return page, fmt.Errorf("iterate sync media rows: %w", err)
	}

	if len(fetched) > limit {
		page.HasMore = true
		fetched = fetched[:limit]
		last := fetched[len(fetched)-1]
		page.NextCursor = EncodeSyncCursor(last.updatedAt, last.item.ID)
	}
	page.Items = make([]domain.MediaItem, len(fetched))
	for i, entry := range fetched {
		page.Items[i] = entry.item
	}

	if sinceStr != "" {
		delRows, err := r.db.QueryContext(ctx,
			"SELECT media_id FROM deleted_media WHERE deleted_at > ? ORDER BY deleted_at ASC, media_id ASC",
			sinceStr,
		)
		if err != nil {
			return page, fmt.Errorf("query deleted media tombstones: %w", err)
		}
		defer func() { _ = delRows.Close() }()
		for delRows.Next() {
			var id int64
			if err := delRows.Scan(&id); err != nil {
				return page, fmt.Errorf("scan deleted media id: %w", err)
			}
			page.DeletedIDs = append(page.DeletedIDs, id)
		}
		if err := delRows.Err(); err != nil {
			return page, fmt.Errorf("iterate deleted media tombstones: %w", err)
		}
	}

	return page, nil
}
