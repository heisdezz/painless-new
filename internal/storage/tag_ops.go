package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"painless-new/internal/domain"
)

const (
	defaultTagColorHex   = "#64748b"
	defaultTagCategory   = "general"
	maxEnsureTagAttempts = 5
)

// Note on tag uniqueness and collation:
// migrations/v1.sql declares `tags.name TEXT NOT NULL UNIQUE` using SQLite's
// default BINARY collation (not COLLATE NOCASE). Case-insensitive uniqueness
// therefore cannot be enforced by the index alone; EnsureTag, SetMediaTags, and
// BatchAddTag all serialize lookup+insert through ensureTagTx inside a single
// transaction, relying on the application's single-writer WAL assumption.

// ensureTagTx looks up a tag case-insensitively (COLLATE NOCASE) inside tx,
// preserving the existing row's canonical casing when found. If no row exists,
// it inserts a new tag with default color/category when blank and returns it.
func ensureTagTx(ctx context.Context, tx *sql.Tx, name, colorHex, category string) (domain.Tag, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return domain.Tag{}, errors.New("tag name cannot be empty")
	}
	if colorHex == "" {
		colorHex = defaultTagColorHex
	}
	if category == "" {
		category = defaultTagCategory
	}

	var existing domain.Tag
	err := tx.QueryRowContext(ctx, `
		SELECT id, name, color_hex, category
		FROM tags
		WHERE name = ? COLLATE NOCASE
		LIMIT 1`, trimmed).
		Scan(&existing.ID, &existing.Name, &existing.ColorHex, &existing.Category)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domain.Tag{}, fmt.Errorf("lookup tag %q: %w", trimmed, err)
	}

	execRes, err := tx.ExecContext(ctx, `
		INSERT INTO tags(name, color_hex, category) VALUES (?, ?, ?)`,
		trimmed, colorHex, category)
	if err != nil {
		return domain.Tag{}, fmt.Errorf("insert tag %q: %w", trimmed, err)
	}

	tagID, err := execRes.LastInsertId()
	if err != nil {
		return domain.Tag{}, fmt.Errorf("last insert id for tag %q: %w", trimmed, err)
	}

	return domain.Tag{
		ID:       tagID,
		Name:     trimmed,
		ColorHex: colorHex,
		Category: category,
	}, nil
}

// EnsureTag looks up a tag case-insensitively (COLLATE NOCASE) inside a
// transaction, preserving the canonical casing of an existing row, and inserts
// it otherwise. Retries up to maxEnsureTagAttempts times only on SQLite UNIQUE
// constraint violations.
func (r *TagRepo) EnsureTag(ctx context.Context, name, colorHex, category string) (domain.Tag, error) {
	if r == nil || r.db == nil {
		return domain.Tag{}, nil
	}

	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return domain.Tag{}, errors.New("tag name cannot be empty")
	}

	runAttempt := func() (domain.Tag, error) {
		tx, err := r.db.BeginTx(ctx, nil)
		if err != nil {
			return domain.Tag{}, fmt.Errorf("begin ensure tag: %w", err)
		}
		defer func() { _ = tx.Rollback() }()

		tag, err := ensureTagTx(ctx, tx, trimmed, colorHex, category)
		if err != nil {
			return domain.Tag{}, err
		}
		if err := tx.Commit(); err != nil {
			return domain.Tag{}, fmt.Errorf("commit ensure tag: %w", err)
		}
		return tag, nil
	}

	var lastErr error
	for attempt := 0; attempt < maxEnsureTagAttempts; attempt++ {
		tag, err := runAttempt()
		if err == nil {
			return tag, nil
		}
		if !isUniqueConstraintError(err) {
			return domain.Tag{}, err
		}
		lastErr = err
	}

	return domain.Tag{}, fmt.Errorf("ensure tag %q after %d attempts: %w", trimmed, maxEnsureTagAttempts, lastErr)
}

// DeleteTag deletes a tag by ID. media_tags cascades automatically.
// Returns ErrNotFound when 0 rows are affected.
func (r *TagRepo) DeleteTag(ctx context.Context, id int64) error {
	if r == nil || r.db == nil {
		return ErrNotFound
	}

	execRes, err := r.db.ExecContext(ctx, `DELETE FROM tags WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete tag %d: %w", id, err)
	}

	affected, err := execRes.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete tag %d rows affected: %w", id, err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	return nil
}

// TagsForMedia returns all tags attached to a media item, ordered by name
// COLLATE NOCASE ASC. Returns a non-nil empty slice when no rows match.
func (r *TagRepo) TagsForMedia(ctx context.Context, mediaID int64) ([]domain.Tag, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT t.id, t.name, t.color_hex, t.category
		FROM tags t
		INNER JOIN media_tags mt ON t.id = mt.tag_id
		WHERE mt.media_id = ?
		ORDER BY t.name COLLATE NOCASE ASC`, mediaID)
	if err != nil {
		return nil, fmt.Errorf("tags for media %d: %w", mediaID, err)
	}
	defer func() { _ = rows.Close() }()

	out := []domain.Tag{}
	for rows.Next() {
		var tag domain.Tag
		if err := rows.Scan(&tag.ID, &tag.Name, &tag.ColorHex, &tag.Category); err != nil {
			return nil, fmt.Errorf("scan tag: %w", err)
		}
		out = append(out, tag)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tags: %w", err)
	}
	return out, nil
}

// SetMediaTags transactionally replaces all tags for a media item.
// It trims whitespace, drops blanks, deduplicates case-insensitively
// (matching Onevra TagInput's strings.EqualFold), deletes old media_tags,
// ensures each tag via ensureTagTx (preserving canonical DB casing), attaches
// each tag in media_tags, commits, and returns a non-nil slice of attached tags.
func (r *TagRepo) SetMediaTags(ctx context.Context, mediaID int64, names []string) ([]domain.Tag, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}

	deduped := make([]string, 0, len(names))
	for _, rawName := range names {
		trimmed := strings.TrimSpace(rawName)
		if trimmed == "" {
			continue
		}
		duplicate := false
		for _, seen := range deduped {
			if strings.EqualFold(trimmed, seen) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			deduped = append(deduped, trimmed)
		}
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin set media tags: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM media_tags WHERE media_id = ?`, mediaID); err != nil {
		return nil, fmt.Errorf("delete old media_tags for media %d: %w", mediaID, err)
	}

	attached := make([]domain.Tag, 0, len(deduped))
	for _, tagName := range deduped {
		tag, err := ensureTagTx(ctx, tx, tagName, "", "")
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO media_tags(media_id, tag_id) VALUES (?, ?)`, mediaID, tag.ID); err != nil {
			return nil, fmt.Errorf("insert media_tag (%d, %d): %w", mediaID, tag.ID, err)
		}
		attached = append(attached, tag)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit set media tags: %w", err)
	}
	return attached, nil
}

// BatchAddTag ensures a tag exists and attaches it to each media ID inside a
// single atomic transaction. Empty mediaIDs is a no-op returning zero Tag, nil.
func (r *TagRepo) BatchAddTag(ctx context.Context, mediaIDs []int64, tagName string) (domain.Tag, error) {
	if r == nil || r.db == nil {
		return domain.Tag{}, nil
	}
	if len(mediaIDs) == 0 {
		return domain.Tag{}, nil
	}

	trimmed := strings.TrimSpace(tagName)
	if trimmed == "" {
		return domain.Tag{}, errors.New("tag name cannot be empty")
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Tag{}, fmt.Errorf("begin batch add tag: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	tag, err := ensureTagTx(ctx, tx, trimmed, "", "")
	if err != nil {
		return domain.Tag{}, err
	}

	for _, mediaID := range mediaIDs {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO media_tags(media_id, tag_id) VALUES (?, ?)`, mediaID, tag.ID); err != nil {
			return domain.Tag{}, fmt.Errorf("batch add media_tag (%d, %d): %w", mediaID, tag.ID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return domain.Tag{}, fmt.Errorf("commit batch add tag: %w", err)
	}
	return tag, nil
}

// isUniqueConstraintError reports whether err indicates a SQLite UNIQUE constraint violation.
func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint failed") ||
		strings.Contains(msg, "already exists in")
}
