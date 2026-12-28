// Package mobilesync implements Slice 9: the token-authenticated LAN HTTP
// server that exposes the active drive's library to a mobile companion
// (GET /api/albums, GET /api/media), thumbnail and media file serving with
// HTTP 206 byte-range support (http.ServeContent), uploads into the drive's
// staging directory, and pairing-QR generation.
package mobilesync

import (
	"context"

	"painless-new/internal/domain"
)

// Store is the data access contract the mobile server uses to list the
// active drive's albums and media items. Implemented by internal/app
// adapters over the active storage.DB.
type Store interface {
	ListAlbums(ctx context.Context) ([]domain.Album, error)
	ListMedia(ctx context.Context) ([]domain.MediaItem, error)
}
