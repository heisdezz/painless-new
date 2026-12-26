package domain

import (
	"path/filepath"
	"strings"
	"time"
)

// MediaKind categorizes a media item by its MIME type family.
type MediaKind string

const (
	MediaKindImage MediaKind = "image"
	MediaKindVideo MediaKind = "video"
	MediaKindAudio MediaKind = "audio"
	MediaKindOther MediaKind = "other"
)

// ClassifyMediaKind maps a MIME type (or extension fallback) to a MediaKind.
func ClassifyMediaKind(mimeType string) MediaKind {
	m := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch {
	case strings.HasPrefix(m, "image/"):
		return MediaKindImage
	case strings.HasPrefix(m, "video/"):
		return MediaKindVideo
	case strings.HasPrefix(m, "audio/"):
		return MediaKindAudio
	default:
		return MediaKindOther
	}
}

// MediaItem is one cataloged file in the portable library.
type MediaItem struct {
	ID                   int64     `json:"id"`
	FileHash             string    `json:"file_hash"`
	OriginalRelativePath string    `json:"original_relative_path"`
	CurrentRelativePath  string    `json:"current_relative_path"`
	FileSize             int64     `json:"file_size"`
	MIMEType             string    `json:"mime_type"`
	DurationSeconds      *int      `json:"duration_seconds,omitempty"`
	MetadataJSON         string    `json:"metadata_json,omitempty"`
	AlbumID              *int64    `json:"album_id,omitempty"`
	CreatedAt            time.Time `json:"created_at"`
	IsFavorite           bool      `json:"is_favorite"`
}

// Kind returns the media family derived from MIMEType.
func (m MediaItem) Kind() MediaKind { return ClassifyMediaKind(m.MIMEType) }

// Name returns the base file name of the current path.
func (m MediaItem) Name() string { return filepath.Base(m.CurrentRelativePath) }

// Album is a consolidated folder in the library.
type Album struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	RelativePath string    `json:"relative_path"`
	Description  string    `json:"description,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// Tag is a free-form label attached to media items.
type Tag struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	ColorHex string `json:"color_hex"`
	Category string `json:"category"`
}

// KindBreakdown aggregates media of one kind for dashboard charts.
type KindBreakdown struct {
	Kind  MediaKind `json:"kind"`
	Count int64     `json:"count"`
	Bytes int64     `json:"bytes"`
}

// FolderSize aggregates library bytes under a top-level folder for the treemap.
type FolderSize struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
	Bytes int64  `json:"bytes"`
}

// LibraryStats is the dashboard snapshot computed from the portable catalog.
type LibraryStats struct {
	TotalItems   int64           `json:"total_items"`
	TotalAlbums  int64           `json:"total_albums"`
	TotalTags    int64           `json:"total_tags"`
	LibraryBytes int64           `json:"library_bytes"`
	ByKind       []KindBreakdown `json:"by_kind"`
	TopFolders   []FolderSize    `json:"top_folders"`
	Recent       []MediaItem     `json:"recent"`
	RecentAlbums []Album         `json:"recent_albums"`
}

// IsEmpty reports whether the catalog holds no media.
func (s LibraryStats) IsEmpty() bool { return s.TotalItems == 0 }
