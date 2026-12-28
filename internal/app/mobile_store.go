package app

import (
	"context"

	"painless-new/internal/domain"
	"painless-new/internal/storage"
)

// mobileStore adapts the active storage.DB to the mobilesync.Store contract
// (library listing endpoints for the mobile companion API).
type mobileStore struct {
	db *storage.DB
}

// newMobileStore wraps the active DB in the mobilesync Store adapter.
func newMobileStore(db *storage.DB) *mobileStore {
	return &mobileStore{db: db}
}

// ListAlbums lists the active drive's albums.
func (m *mobileStore) ListAlbums(ctx context.Context) ([]domain.Album, error) {
	if m == nil || m.db == nil {
		return nil, nil
	}
	return storage.NewAlbumRepo(m.db).List(ctx)
}

// ListMedia lists the active drive's media items.
func (m *mobileStore) ListMedia(ctx context.Context) ([]domain.MediaItem, error) {
	if m == nil || m.db == nil {
		return nil, nil
	}
	repo := storage.NewMediaRepo(m.db)
	items, _, err := repo.CatalogList(ctx, storage.CatalogQuery{})
	if err != nil {
		return nil, err
	}
	return items, nil
}
