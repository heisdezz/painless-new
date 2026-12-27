package albums

import (
	"context"

	"painless-new/internal/domain"
	"painless-new/internal/storage"
)

// Summary is a feature-local alias for storage.AlbumSummary.
type Summary = storage.AlbumSummary

// AlbumStore is the narrow interface the album controller needs from storage.AlbumRepo.
type AlbumStore interface {
	ListSummaries(ctx context.Context) ([]storage.AlbumSummary, error)
	GetByID(ctx context.Context, id int64) (domain.Album, error)
	Create(ctx context.Context, a domain.Album) (domain.Album, error)
	Update(ctx context.Context, id int64, name, relPath, description string) error
	Delete(ctx context.Context, id int64) error
	Merge(ctx context.Context, sourceID, targetID int64) error
	ListAlbumMedia(ctx context.Context, albumID int64) ([]domain.MediaItem, error)
}

// MediaStore is the narrow interface the album controller needs from storage.MediaRepo.
type MediaStore interface {
	MoveToAlbum(ctx context.Context, id int64, albumID *int64) error
}

// TagStore is the narrow interface the album controller needs from storage.TagRepo.
type TagStore interface {
	List(ctx context.Context) ([]domain.Tag, error)
	EnsureTag(ctx context.Context, name, colorHex, category string) (domain.Tag, error)
	DeleteTag(ctx context.Context, id int64) error
	TagsForMedia(ctx context.Context, mediaID int64) ([]domain.Tag, error)
	SetMediaTags(ctx context.Context, mediaID int64, names []string) ([]domain.Tag, error)
	BatchAddTag(ctx context.Context, mediaIDs []int64, tagName string) (domain.Tag, error)
}

var (
	_ AlbumStore = (*storage.AlbumRepo)(nil)
	_ MediaStore = (*storage.MediaRepo)(nil)
	_ TagStore   = (*storage.TagRepo)(nil)
)
