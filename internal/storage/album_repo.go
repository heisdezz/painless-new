package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"painless-new/internal/domain"
)

// AlbumRepo provides CRUD and lookup operations over albums.
type AlbumRepo struct {
	db *sql.DB
}

// NewAlbumRepo wraps d's connection pool.
func NewAlbumRepo(d *DB) *AlbumRepo {
	if d == nil {
		return nil
	}
	return &AlbumRepo{db: d.db}
}

// List returns all albums sorted by name.
func (r *AlbumRepo) List(ctx context.Context) ([]domain.Album, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, relative_path, COALESCE(description,''), created_at
		FROM albums ORDER BY name COLLATE NOCASE ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []domain.Album{}
	for rows.Next() {
		var a domain.Album
		var created time.Time
		if err := rows.Scan(&a.ID, &a.Name, &a.RelativePath, &a.Description, &created); err != nil {
			return nil, err
		}
		a.CreatedAt = created
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetByID fetches an album by primary key.
func (r *AlbumRepo) GetByID(ctx context.Context, id int64) (domain.Album, error) {
	var a domain.Album
	if r == nil || r.db == nil {
		return a, ErrNotFound
	}
	var created time.Time
	err := r.db.QueryRowContext(ctx, `
		SELECT id, name, relative_path, COALESCE(description,''), created_at
		FROM albums WHERE id = ?`, id).
		Scan(&a.ID, &a.Name, &a.RelativePath, &a.Description, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, err
	}
	a.CreatedAt = created
	return a, nil
}

// GetByName fetches an album by exact name.
func (r *AlbumRepo) GetByName(ctx context.Context, name string) (domain.Album, error) {
	var a domain.Album
	if r == nil || r.db == nil {
		return a, ErrNotFound
	}
	var created time.Time
	err := r.db.QueryRowContext(ctx, `
		SELECT id, name, relative_path, COALESCE(description,''), created_at
		FROM albums WHERE name = ? LIMIT 1`, name).
		Scan(&a.ID, &a.Name, &a.RelativePath, &a.Description, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, err
	}
	a.CreatedAt = created
	return a, nil
}

// Create inserts a new album row.
func (r *AlbumRepo) Create(ctx context.Context, a domain.Album) (domain.Album, error) {
	if r == nil || r.db == nil {
		return a, fmt.Errorf("album repo not initialized")
	}
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO albums(name, relative_path, description) VALUES (?, ?, ?)`,
		a.Name, a.RelativePath, a.Description)
	if err != nil {
		return a, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return a, err
	}
	a.ID = id
	a.CreatedAt = time.Now().UTC()
	return a, nil
}

// EnsureByName returns the existing album with name or creates it atomically
// (retrying lookup on a concurrent unique-constraint race).
func (r *AlbumRepo) EnsureByName(ctx context.Context, name, relPath string) (domain.Album, error) {
	if existing, err := r.GetByName(ctx, name); err == nil {
		return existing, nil
	} else if !errors.Is(err, ErrNotFound) {
		return domain.Album{}, err
	}
	created, err := r.Create(ctx, domain.Album{Name: name, RelativePath: relPath})
	if err == nil {
		return created, nil
	}
	if existing, retryErr := r.GetByName(ctx, name); retryErr == nil {
		return existing, nil
	}
	return domain.Album{}, err
}
