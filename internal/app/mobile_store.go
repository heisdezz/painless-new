package app

import (
	"context"

	"painless-new/internal/domain"
	"painless-new/internal/features/mobilesync"
	"painless-new/internal/storage"
)

// mobileStore adapts the active storage.DB to the mobilesync.Store and
// mobilesync.SyncStore contracts (library listing and delta-sync endpoints).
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
