package albums

import (
	"context"

	"painless-new/internal/domain"
	"painless-new/internal/storage"
)

// Summary is a feature-local alias for storage.AlbumSummary to avoid import cycles
// while keeping the feature package decoupled. Storage is allowed since features
// import storage.
type Summary = storage.AlbumSummary

// AlbumStore is the narrow interface the album controller needs from the storage layer.
// Methods mirror storage.AlbumRepo's public API but at the feature boundary.
type AlbumStore interface {
	ListSummaries(ctx context.Context) ([]storage.AlbumSummary, error)
	Get(ctx context.Context, id int64) (domain.Album, error)
	Create(ctx context.Context, name, relPath, description string) (domain.Album, error)
	Update(ctx context.Context, id int64, name, relPath, description string) error
	Delete(ctx context.Context, id int64) error
	Merge(ctx context.Context, sourceID, targetID int64) error
	ListAlbumMedia(ctx context.Context, albumID int64) ([]domain.MediaItem, error)
}

// MediaStore is a minimal placeholder interface for media operations the album
// controller may eventually need. Currently no methods are required; implementors
// should add only what the controller actually uses.
type MediaStore interface{}

// TagStore provides tag operations for the album feature.
type TagStore interface {
	EnsureTag(ctx context.Context, name, colorHex, category string) (domain.Tag, error)
	DeleteTag(ctx context.Context, id int64) error
	TagsForMedia(ctx context.Context, mediaID int64) ([]domain.Tag, error)
	SetMediaTags(ctx context.Context, mediaID int64, names []string) ([]domain.Tag, error)
	BatchAddTag(ctx context.Context, mediaIDs []int64, tagName string) (domain.Tag, error)
}
