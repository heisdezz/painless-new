package discover

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/h2non/filetype"
)

var mediaExtensions = map[string]string{
	// Images
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".gif":  "image/gif",
	".heic": "image/heic",
	".bmp":  "image/bmp",
	".tiff": "image/tiff",
	".tif":  "image/tiff",
	".svg":  "image/svg+xml",
	".ico":  "image/x-icon",
	// Videos
	".mp4":  "video/mp4",
	".mov":  "video/quicktime",
	".avi":  "video/x-msvideo",
	".mkv":  "video/x-matroska",
	".webm": "video/webm",
	".m4v":  "video/x-m4v",
	".flv":  "video/x-flv",
	".wmv":  "video/x-ms-wmv",
	".3gp":  "video/3gpp",
	// Audio
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".wav":  "audio/wav",
	".flac": "audio/flac",
	".aac":  "audio/aac",
	".ogg":  "audio/ogg",
	".wma":  "audio/x-ms-wma",
}

// HasMediaExtension reports whether path has a supported media file extension.
// Allows the directory walker to skip unrelated files without calling stat/open.
func HasMediaExtension(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	_, ok := mediaExtensions[ext]
	return ok
}

// DetectMediaMIME checks whether path has a supported media extension and
// confirms its MIME type via magic-byte sniffing (falling back to the
// extension mapping if magic bytes are inconclusive).
func DetectMediaMIME(path string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	fallback, ok := mediaExtensions[ext]
	if !ok {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()

	return detectMIMEFromFile(f, fallback), true
}

func detectMIMEFromFile(f *os.File, fallback string) string {
	var header [8192]byte
	n, err := f.Read(header[:])
	if err != nil && err != io.EOF {
		return fallback
	}
	buf := header[:n]
	if kind, err := filetype.Match(buf); err == nil && kind != filetype.Unknown {
		mime := kind.MIME.Value
		if strings.HasPrefix(mime, "image/") || strings.HasPrefix(mime, "video/") || strings.HasPrefix(mime, "audio/") {
			return mime
		}
	}
	if filetype.IsImage(buf) || filetype.IsVideo(buf) || filetype.IsAudio(buf) {
		return fallback
	}
	return fallback
}
