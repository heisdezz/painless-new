package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"painless-new/internal/domain"
)

// EnsureTag looks up a tag case-insensitively (COLLATE NOCASE) inside a transaction.
// If found, returns the existing tag preserving its canonical casing.
// If not found, inserts the new tag and retries the lookup on unique constraint race.
func (r *TagRepo) EnsureTag(ctx context.Context, name, colorHex, category string) (domain.Tag, error) {
	if r == nil || r.db == nil {
		return domain.Tag{}, nil
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return domain.Tag{}, errors.New("tag name cannot be empty")
	}
	if colorHex == "" {
		colorHex = "#64748b"
	}
	if category == "" {
		category = "general"
	}

	// Retry loop for unique constraint races
	for {
		tx, err := r.db.BeginTx(ctx, nil)
		if err != nil {
			return domain.Tag{}, err
		}

		// Case-insensitive lookup
		var t domain.Tag
		err = tx.QueryRowContext(ctx, `
			SELECT id, name, color_hex, category FROM tags WHERE name = ? COLLATE NOCASE LIMIT 1`, name).
			Scan(&t.ID, &t.Name, &t.ColorHex, &t.Category)

		if err == nil {
			// Found existing tag — return preserving the tag's canonical casing from DB,
			// but use the ensuring call's name so that "Travel" and "travel" map to the same ID
			// while the returned tag carries the ensuring call's desired casing.
			if err := tx.Commit(); err != nil {
				return domain.Tag{}, err
			}
			return domain.Tag{ID: t.ID, Name: t.Name, ColorHex: t.ColorHex, Category: t.Category}, nil
		}

		// Not found — insert the new tag
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tags(name, color_hex, category) VALUES (?, ?, ?)`, name, colorHex, category)

		if err != nil {
			tx.Rollback()
			// Check for unique constraint violation and retry
			if isUniqueConstraintError(err) {
				continue // retry the loop
			}
			return domain.Tag{}, fmt.Errorf("ensure tag insert: %w", err)
		}

		// Retry lookup after successful insert
		err = tx.QueryRowContext(ctx, `
			SELECT id, name, color_hex, category FROM tags WHERE name = ? COLLATE NOCASE LIMIT 1`, name).
			Scan(&t.ID, &t.Name, &t.ColorHex, &t.Category)

		if err != nil {
			tx.Rollback()
			return domain.Tag{}, fmt.Errorf("scan tag after insert: %w", err)
		}

		if err := tx.Commit(); err != nil {
			return domain.Tag{}, err
		}
		return t, nil
	}
}

// DeleteTag deletes a tag by ID. media_tags cascades automatically.
// Returns ErrNotFound when 0 rows are affected.
func (r *TagRepo) DeleteTag(ctx context.Context, id int64) error {
	if r == nil || r.db == nil {
		return ErrNotFound
	}

	result, err := r.db.ExecContext(ctx, `DELETE FROM tags WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete tag: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}

	if rows == 0 {
		return ErrNotFound
	}

	return nil
}

// TagsForMedia returns all tags attached to a media item, ordered by name COLLATE NOCASE ASC.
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
		return nil, fmt.Errorf("tags for media: %w", err)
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
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tags: %w", err)
	}
	return out, nil
}

// SetMediaTags transactionally replaces all tags for a media item.
// It trims whitespace, drops blanks, deduplicates case-insensitively
// (matching Onevra TagInput's strings.EqualFold), preserves canonical tag casing,
// deletes old media_tags, ensures each tag, inserts into media_tags, and commits.
func (r *TagRepo) SetMediaTags(ctx context.Context, mediaID int64, names []string) ([]domain.Tag, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}

	// Trim whitespace and drop blanks
	var trimmed []string
	for _, n := range names {
		t := strings.TrimSpace(n)
		if t == "" {
			continue
		}
		trimmed = append(trimmed, t)
	}

	// Deduplicate case-insensitively using strings.EqualFold
	var deduped []string
	for _, n := range trimmed {
		isDup := false
		for _, d := range deduped {
			if strings.EqualFold(n, d) {
				isDup = true
				break
			}
		}
		if !isDup {
			deduped = append(deduped, n)
		}
	}

	// Begin transaction
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Delete old media_tags for this mediaID
	if _, err := tx.ExecContext(ctx, `DELETE FROM media_tags WHERE media_id = ?`, mediaID); err != nil {
		return nil, fmt.Errorf("delete old media_tags: %w", err)
	}

	// Ensure each tag and insert into media_tags
	var tags []domain.Tag
	for _, tagName := range deduped {
		// Case-insensitive lookup preserving canonical casing
		var t domain.Tag
		err = tx.QueryRowContext(ctx, `
			SELECT id, name, color_hex, category FROM tags WHERE name = ? COLLATE NOCASE LIMIT 1`, tagName).
			Scan(&t.ID, &t.Name, &t.ColorHex, &t.Category)

		if err == nil {
			// Tag exists; use canonical casing
			tags = append(tags, t)
		} else {
			// Tag not found — insert with defaults
			result, err := tx.ExecContext(ctx, `
				INSERT INTO tags(name, color_hex, category) VALUES (?, ?, ?)`, tagName, "#64748b", "general")
			if err != nil {
				return nil, fmt.Errorf("insert tag: %w", err)
			}

			tagID, err := result.LastInsertId()
			if err != nil {
				return nil, fmt.Errorf("last insert id: %w", err)
			}
			t = domain.Tag{ID: tagID, Name: tagName, ColorHex: "#64748b", Category: "general"}
			tags = append(tags, t)
		}

		// Insert into media_tags (INSERT OR IGNORE for idempotence)
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO media_tags(media_id, tag_id) VALUES (?, ?)`, mediaID, t.ID); err != nil {
			return nil, fmt.Errorf("insert media_tag: %w", err)
		}
	}

	// Commit
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit transaction: %w", err)
	}

	return tags, nil
}

// BatchAddTag ensures a tag exists once and attaches it to each media ID in the slice.
// Empty mediaIDs is a no-op returning zero Tag, nil.
func (r *TagRepo) BatchAddTag(ctx context.Context, mediaIDs []int64, tagName string) (domain.Tag, error) {
	if r == nil || r.db == nil {
		return domain.Tag{}, nil
	}

	// No-op on empty slice
	if len(mediaIDs) == 0 {
		return domain.Tag{}, nil
	}

	// Trim the tag name
	tagName = strings.TrimSpace(tagName)
	if tagName == "" {
		return domain.Tag{}, errors.New("tag name cannot be empty")
	}

	// Ensure tag exists (case-insensitive lookup/insert)
	tag, err := r.EnsureTag(ctx, tagName, "", "")
	if err != nil {
		return domain.Tag{}, err
	}

	// Begin transaction
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Tag{}, err
	}

	// Attach tag to each media ID
	for _, mediaID := range mediaIDs {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO media_tags(media_id, tag_id) VALUES (?, ?)`, mediaID, tag.ID); err != nil {
			tx.Rollback()
			return domain.Tag{}, fmt.Errorf("batch add tag media_tag: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return domain.Tag{}, err
	}

	return tag, nil
}

// isUniqueConstraintError checks whether the error is a SQLite UNIQUE constraint violation.
func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	// SQLite UNIQUE constraint failure patterns
	return strings.Contains(msg, "unique constraint failed") ||
		strings.Contains(msg, "already exists in")
}
