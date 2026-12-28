package app

import (
	"context"
	"errors"

	"painless-new/internal/domain"
	"painless-new/internal/features/mobilesync"
	"painless-new/internal/storage"
)

// mobileStore adapts the active storage.DB (and optional thumbnail generator)
// to the mobilesync.Store, SyncStore, and ThumbProvider contracts.
type mobileStore struct {
	db      *storage.DB
	thumbFn func(ctx context.Context, item domain.MediaItem) ([]byte, error)
}

// newMobileStore wraps the active DB and optional thumbnail loader.
func newMobileStore(db *storage.DB, thumbFn func(ctx context.Context, item domain.MediaItem) ([]byte, error)) *mobileStore {
	return &mobileStore{db: db, thumbFn: thumbFn}
}

// ListAlbums lists the active drive's albums.
func (m *mobileStore) ListAlbums(ctx context.Context) ([]domain.Album, error) {
	if m == nil || m.db == nil {
		return nil, nil
	}
	return storage.NewAlbumRepo(m.db).List(ctx)
}

// ListMedia lists all media items (legacy unpaginated response).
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

// ListMediaPage returns a keyset-paginated delta page for mobile Room/SQLite caches.
func (m *mobileStore) ListMediaPage(ctx context.Context, q mobilesync.MediaPageQuery) (mobilesync.MediaPage, error) {
	if m == nil || m.db == nil {
		return mobilesync.MediaPage{Items: []domain.MediaItem{}, DeletedIDs: []int64{}}, nil
	}
	page, err := storage.NewMediaRepo(m.db).SyncMediaPage(ctx, storage.MediaSyncQuery{
		Limit:   q.Limit,
		Cursor:  q.Cursor,
		Since:   q.Since,
		AlbumID: q.AlbumID,
	})
	if err != nil {
		return mobilesync.MediaPage{}, err
	}
	return mobilesync.MediaPage{
		Items:      page.Items,
		NextCursor: page.NextCursor,
		HasMore:    page.HasMore,
		Total:      page.Total,
		Limit:      page.Limit,
		DeletedIDs: page.DeletedIDs,
		ServerTime: page.ServerTime,
	}, nil
}

// GenerateThumbnail resolves item by fileHash and generates/caches its thumbnail
// using the desktop catalog's ThumbService.
func (m *mobileStore) GenerateThumbnail(ctx context.Context, fileHash string) ([]byte, error) {
	if m == nil || m.db == nil || m.thumbFn == nil {
		return nil, errors.New("thumbnail generator unavailable")
	}
	item, err := storage.NewMediaRepo(m.db).GetByHash(ctx, fileHash)
	if err != nil {
		return nil, err
	}
	return m.thumbFn(ctx, item)
}
