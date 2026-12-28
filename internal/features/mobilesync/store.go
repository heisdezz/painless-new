// Package mobilesync implements Slice 9: the token-authenticated LAN HTTP
// server that exposes the active drive's library to a mobile companion
// (GET /api/albums, GET /api/media with optional pagination/delta sync),
// thumbnail and media file serving with HTTP 206 byte-range support
// (http.ServeContent), uploads into the drive's staging directory, and
// pairing-QR generation.
package mobilesync

import (
	"context"
	"time"

	"painless-new/internal/domain"
)

// Store is the data access contract the mobile server uses to list the
// active drive's albums and media items. Implemented by internal/app
// adapters over the active storage.DB.
type Store interface {
	ListAlbums(ctx context.Context) ([]domain.Album, error)
	ListMedia(ctx context.Context) ([]domain.MediaItem, error)
}

// MediaPageQuery configures paginated and delta GET /api/media responses.
type MediaPageQuery struct {
	Limit   int
	Cursor  string
	Since   *time.Time
	AlbumID *int64
}

// MediaPage is the JSON envelope returned by paginated/delta GET /api/media.
type MediaPage struct {
	Items      []domain.MediaItem `json:"items"`
	NextCursor string             `json:"next_cursor,omitempty"`
	HasMore    bool               `json:"has_more"`
	Total      int64              `json:"total"`
	Limit      int                `json:"limit"`
	DeletedIDs []int64            `json:"deleted_ids"`
	ServerTime string             `json:"server_time"`
}

// SyncStore is optionally implemented by Store adapters to serve keyset-paginated
// and delta-synced media pages for mobile SQLite/Room caches.
type SyncStore interface {
	ListMediaPage(ctx context.Context, q MediaPageQuery) (MediaPage, error)
}

// ThumbProvider is optionally implemented by Store adapters to generate and
// cache missing thumbnails on demand when GET /thumbnail/<key> misses disk.
type ThumbProvider interface {
	GenerateThumbnail(ctx context.Context, fileHash string) ([]byte, error)
}
