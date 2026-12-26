package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// CatalogFilter controls which subset of media items to return from CatalogList.
type CatalogFilter int

const (
	// CatalogFilterAll returns all media items.
	CatalogFilterAll CatalogFilter = iota
	// CatalogFilterImages returns only image media items.
	CatalogFilterImages
	// CatalogFilterVideos returns only video media items.
	CatalogFilterVideos
	// CatalogFilterFavorites returns only favorited media items.
	CatalogFilterFavorites
)

// CatalogQuery parameters for building a filtered, sorted catalog query.
type CatalogQuery struct {
	Search   string
	Filter   CatalogFilter
	TagID    *int64
	Sort     string
	Asc      bool
	Limit    int
	Offset   int
}

// CatalogList returns media items matching the given query, with total count.
// It is safe to call with a nil MediaRepo; it returns an empty result with count 0.
func (r *MediaRepo) CatalogList(ctx context.Context, q CatalogQuery) ([]domain.MediaItem, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, nil
	}

	// Build WHERE conditions and COUNT WHERE conditions.
	var where []string
	var countWhere []string
	args := []any{}
	countArgs := []any{}

	// Filter by type (image/video/favorite)
	switch q.Filter {
	case CatalogFilterImages:
		where = append(where, "mime_type LIKE ?")
		args = append(args, "image/%")
		countWhere = append(countWhere, "mime_type LIKE ?")
		countArgs = append(countArgs, "image/%")
	case CatalogFilterVideos:
		where = append(where, "mime_type LIKE ?")
		args = append(args, "video/%")
		countWhere = append(countWhere, "mime_type LIKE ?")
		countArgs = append(countArgs, "video/%")
	case CatalogFilterFavorites:
		where = append(where, "is_favorite = 1")
		countWhere = append(countWhere, "is_favorite = 1")
	}

	// Filter by tag existence
	if q.TagID != nil {
		where = append(where, `EXISTS(SELECT 1 FROM media_tags mt WHERE mt.media_id = media_items.id AND mt.tag_id = ?)`)
		args = append(args, *q.TagID)
		countWhere = append(countWhere, `EXISTS(SELECT 1 FROM media_tags mt WHERE mt.media_id = media_items.id AND mt.tag_id = ?)`)
		countArgs = append(countArgs, *q.TagID)
	}

	// Full-text search (FTS5 trigram) or LIKE for short queries
	if q.Search != "" {
		if len(q.Search) >= 3 {
			where = append(where, `id IN (SELECT rowid FROM media_items_fts WHERE media_items_fts MATCH ?)`)
			args = append(args, `"`+q.Search+`"`)
			countWhere = append(countWhere, `id IN (SELECT rowid FROM media_items_fts WHERE media_items_fts MATCH ?)`)
			countArgs = append(countArgs, `"`+q.Search+`"`)
		} else {
			// len 1-2: escaped LIKE on path or metadata
			escaped := escapeLike(q.Search)
			likePat := "%" + escaped + "%"
			whereCond := `(current_relative_path LIKE ? ESCAPE '\\' OR COALESCE(metadata_json,'') LIKE ? ESCAPE '\\')`
			where = append(where, whereCond)
			args = append(args, likePat, likePat)
			countWhere = append(countWhere, whereCond)
		}
	}

// Build ORDER BY clause with tiebreak
	orderClause := allowedSort(q.Sort)
	if orderClause == "" {
		orderClause = "id"
	}
	direction := "ASC"
	if !q.Asc {
		direction = "DESC"
	}
	orderClause = orderClause + " " + direction + ", id " + direction

	// Apply LIMIT / OFFSET for the main query
	if q.Limit > 0 {
		if q.Offset < 0 {
			q.Offset = 0
		}
		where = append(where, "LIMIT ? OFFSET ?")
		args = append(args, q.Limit, q.Offset)
	}

	// Main query
	qry := fmt.Sprintf("SELECT id, file_hash, original_relative_path, current_relative_path, file_size, mime_type, duration_seconds, COALESCE(metadata_json,''), album_id, is_favorite, created_at FROM media_items WHERE %s ORDER BY %s", strings.Join(where, " "), orderClause)
	rows, err := r.db.QueryContext(ctx, qry, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("catalog query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var items []domain.MediaItem
	for rows.Next() {
		var m domain.MediaItem
		if err := rows.Scan(&m.ID, &m.FileHash, &m.OriginalRelativePath, &m.CurrentRelativePath,
			&m.FileSize, &m.MIMEType, &m.DurationSeconds, &m.MetadataJSON, &m.AlbumID, &m.IsFavorite, &m.CreatedAt); err != nil {
			return nil, 0, fmt.Errorf("scan media item: %w", err)
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate media item: %w", err)
	}

	// Count query: same WHERE conditions but no ORDER BY / LIMIT / OFFSET
	countQry := fmt.Sprintf("SELECT COUNT(*) FROM media_items WHERE %s", strings.Join(countWhere, " "))
	var total int64
	if err := r.db.QueryRowContext(ctx, countQry, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("catalog count: %w", err)
	}

	return items, total, nil
}

// SetFavoriteBatch sets is_favorite for multiple media items by ID.
// Empty/nil ids slice is a no-op returning nil.
func (r *MediaRepo) SetFavoriteBatch(ctx context.Context, ids []int64, fav bool) error {
	if r == nil || r.db == nil || len(ids) == 0 {
		return nil
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids)+1)
	args[0] = fav
	for i, id := range ids {
		args[i+1] = id
	}

	_, err := r.db.ExecContext(ctx, `
		UPDATE media_items SET is_favorite = ? WHERE id IN (`+placeholders+")", args...)
	if err != nil {
		return fmt.Errorf("set favorite batch: %w", err)
	}
	return nil
}

// escapeLike escapes % and _ characters for use with LIKE.
// It returns the escaped string safe for use in a LIKE pattern.
func escapeLike(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c == '%' || c == '_' {
			b.WriteByte('\\')
		}
		b.WriteByte(byte(c))
	}
	return b.String()
}

// allowedSort returns the safe column name for sorting, or an empty string
// if the sort value is not in the allowlist.
func allowedSort(s string) string {
	switch s {
	case "date":
		return "created_at"
	case "added":
		return "id"
	case "name":
		return "current_relative_path COLLATE NOCASE"
	case "size":
		return "file_size"
	default:
		return ""
	}
}