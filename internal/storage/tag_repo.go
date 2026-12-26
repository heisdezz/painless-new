package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"painless-new/internal/domain"
)

// TagRepo provides lookups and listing over tags.
type TagRepo struct {
	db *sql.DB
}

// NewTagRepo wraps d's connection pool.
func NewTagRepo(d *DB) *TagRepo {
	if d == nil {
		return nil
	}
	return &TagRepo{db: d.db}
}

// List returns all tags sorted by name COLLATE NOCASE.
func (r *TagRepo) List(ctx context.Context) ([]domain.Tag, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, color_hex, category
		FROM tags ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("tag list: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []domain.Tag{}
	for rows.Next() {
		var t domain.Tag
		var colorHex, category string
		if err := rows.Scan(&t.ID, &t.Name, &colorHex, &category); err != nil {
			return nil, fmt.Errorf("scan tag: %w", err)
		}
		t.ColorHex = colorHex
		t.Category = category
		out = append(out, t)
	}
	return out, rows.Err()
}