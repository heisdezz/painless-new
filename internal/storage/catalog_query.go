package storage

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"painless-new/internal/domain"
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
	Search string
	Filter CatalogFilter
	TagID  *int64
	Sort   string
	Asc    bool
	Limit  int
	Offset int
}

// CatalogList returns media items matching the given query, with total count.
// It is safe to call with a nil MediaRepo; it returns an empty result with count 0.
func (r *MediaRepo) CatalogList(ctx context.Context, q CatalogQuery) ([]domain.MediaItem, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, nil
	}

	var where []string
	var args []any

	switch q.Filter {
	case CatalogFilterImages:
		where = append(where, "mime_type LIKE 'image/%'")
	case CatalogFilterVideos:
		where = append(where, "mime_type LIKE 'video/%'")
	case CatalogFilterFavorites:
		where = append(where, "is_favorite = 1")
	}

	if q.TagID != nil {
		where = append(where, "EXISTS (SELECT 1 FROM media_tags mt WHERE mt.media_id = media_items.id AND mt.tag_id = ?)")
		args = append(args, *q.TagID)
	}

	search := strings.TrimSpace(q.Search)
	if search != "" {
		if utf8.RuneCountInString(search) >= 3 {
			sanitized := strings.ReplaceAll(search, `"`, "")
			where = append(where, "id IN (SELECT rowid FROM media_items_fts WHERE media_items_fts MATCH ?)")
			args = append(args, `"`+sanitized+`"`)
		} else {
			likePat := "%" + escapeLike(search) + "%"
			where = append(where, `(current_relative_path LIKE ? ESCAPE '\' OR COALESCE(metadata_json,'') LIKE ? ESCAPE '\')`)
			args = append(args, likePat, likePat)
		}
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	countQry := "SELECT COUNT(*) FROM media_items" + whereSQL
	if err := r.db.QueryRowContext(ctx, countQry, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("catalog count: %w", err)
	}

	dir := "DESC"
	if q.Asc {
		dir = "ASC"
	}
	orderClause := allowedSort(q.Sort) + " " + dir + ", id " + dir

	dataQry := `SELECT id, file_hash, original_relative_path, current_relative_path,
		file_size, mime_type, duration_seconds, COALESCE(metadata_json,''), album_id, created_at, is_favorite
	FROM media_items` + whereSQL + " ORDER BY " + orderClause
	dataArgs := slices.Clone(args)
	if q.Limit > 0 {
		dataQry += " LIMIT ? OFFSET ?"
		dataArgs = append(dataArgs, q.Limit, max(0, q.Offset))
	}

	rows, err := r.db.QueryContext(ctx, dataQry, dataArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("catalog query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := []domain.MediaItem{}
	for rows.Next() {
		var m domain.MediaItem
		if err := scanMediaItemRow(&m, rows); err != nil {
			return nil, 0, fmt.Errorf("scan media item: %w", err)
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate media item: %w", err)
	}

	return items, total, nil
}

// SetFavoriteBatch sets is_favorite for multiple media items by ID.
// Empty/nil ids slice is a no-op returning nil.
func (r *MediaRepo) SetFavoriteBatch(ctx context.Context, ids []int64, fav bool) error {
	if r == nil || r.db == nil || len(ids) == 0 {
		return nil
	}

	favInt := 0
	if fav {
		favInt = 1
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids)+1)
	args[0] = favInt
	for i, id := range ids {
		args[i+1] = id
	}

	_, err := r.db.ExecContext(ctx, "UPDATE media_items SET is_favorite = ? WHERE id IN ("+placeholders+")", args...)
	if err != nil {
		return fmt.Errorf("set favorite batch: %w", err)
	}
	return nil
}

// escapeLike escapes \, %, and _ characters for use with LIKE ... ESCAPE '\'.
func escapeLike(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\\' || r == '%' || r == '_' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// allowedSort returns the safe column expression for sorting, defaulting
// unknown values to created_at.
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
		return "created_at"
	}
}
