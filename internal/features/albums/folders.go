package albums

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// ErrEmptyName is returned when an album folder name is empty after sanitization.
var ErrEmptyName = errors.New("album folder name cannot be empty after sanitization")

// ErrPathTraversal is returned when a path attempts to escape the drive root.
var ErrPathTraversal = errors.New("path escapes drive root")

// SanitizeAlbumFolder trims, rejects empty, replaces invalid chars, prevents
// path traversal, and returns a single cross-OS-safe directory segment.
func SanitizeAlbumFolder(name string) (string, error) {
	// Trim whitespace
	cleaned := strings.TrimSpace(name)

	// Reject empty name
	if cleaned == "" {
		return "", ErrEmptyName
	}

	// Replace illegal cross-OS characters with underscore
	// Characters that are invalid on both Windows and Linux: < > : " / \ | ? *
	// Also strip control characters (consistent with stripIllegalChars in fileops.go).
	var b strings.Builder
	b.Grow(len(cleaned))
	for _, r := range cleaned {
		switch {
		case r == '<' || r == '>' || r == '"' || r == '/' || r == '\\' || r == '|' || r == '?' || r == '*':
			b.WriteRune('_')
		case unicode.IsControl(r):
			// skip control characters
		default:
			b.WriteRune(r)
		}
	}
	cleaned = b.String()

	// Trim leading/trailing spaces and dots
	cleaned = strings.Trim(cleaned, " .")

	// Reject reserved names that are empty, ".", or ".." (path traversal)
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "unnamed_album", nil
	}

	// Additional check: reject if the result contains any path separator
	// (ensures we return a single segment)
	if strings.ContainsAny(cleaned, string(filepath.Separator)) {
		// Strip everything after the first separator
		if idx := strings.IndexAny(cleaned, string(filepath.Separator)); idx >= 0 {
			cleaned = cleaned[:idx]
		}
	}

	// Final trim after separator stripping
	cleaned = strings.Trim(cleaned, " .")

	// Reject again after potential strip
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "unnamed_album", nil
	}

	return cleaned, nil
}

// AlbumRelPath joins albumDir with a sanitized name and normalizes the result
// to forward-slash paths (cross-OS), trimming any trailing slash.
func AlbumRelPath(albumDir, name string) string {
	sanitized, _ := SanitizeAlbumFolder(name)
	joined := filepath.Join(albumDir, sanitized)
	normalized := filepath.ToSlash(joined)
	// Trim trailing slash
	normalized = strings.TrimSuffix(normalized, "/")
	return normalized
}

// EnsureAlbumFolder creates the album folder under driveRoot, guarding against
// path traversal outside the allowed root. It returns an error if the resolved
// path escapes driveRoot.
func EnsureAlbumFolder(driveRoot, relPath string) error {
	// Clean and normalize the drive root
	cleanDriveRoot := filepath.ToSlash(filepath.Clean(driveRoot))

	// Resolve the full path: driveRoot/relPath
	fullPath := filepath.ToSlash(filepath.Join(cleanDriveRoot, relPath))
	cleanFullPath := filepath.Clean(fullPath)

	// Guard: ensure the resolved path is within driveRoot
	// Use filepath.Rel to check; if Rel returns an error or a path with "..",
	// the path escapes the root.
	rel, err := filepath.Rel(cleanDriveRoot, cleanFullPath)
	if err != nil {
		return err
	}
	// If the relative path starts with "..", the target is outside driveRoot
	if strings.HasPrefix(rel, "..") {
		return ErrPathTraversal
	}

	// Ensure the directory exists under driveRoot
	return os.MkdirAll(cleanFullPath, 0o755)
}

// RenameAlbumFolder renames the folder from oldRel to newRel under driveRoot.
// It refuses if the destination directory already exists, guards against path
// traversal, and uses os.Rename for the operation.
func RenameAlbumFolder(driveRoot, oldRel, newRel string) error {
	// Resolve old and new full paths
	oldPath := filepath.ToSlash(filepath.Join(driveRoot, oldRel))
	newPath := filepath.ToSlash(filepath.Join(driveRoot, newRel))

	// Guard: ensure both paths are within driveRoot
	if err := withinDriveRoot(driveRoot, oldPath); err != nil {
		return err
	}
	if err := withinDriveRoot(driveRoot, newPath); err != nil {
		return err
	}

	// Refuse if destination already exists
	if fileExists(newPath) {
		return ErrDestinationExists
	}

	// Perform the rename
	return os.Rename(oldPath, newPath)
}

// ErrDestinationExists is returned by RenameAlbumFolder when the destination
// directory already exists.
var ErrDestinationExists = errors.New("destination directory already exists")

// withinDriveRoot checks that the given path is within the driveRoot directory.
func withinDriveRoot(driveRoot, path string) error {
	cleanDriveRoot := filepath.ToSlash(filepath.Clean(driveRoot))
	cleanPath := filepath.ToSlash(filepath.Clean(path))

	rel, err := filepath.Rel(cleanDriveRoot, cleanPath)
	if err != nil {
		return err
	}
	// If the relative path starts with "..", the path is outside driveRoot
	if strings.HasPrefix(rel, "..") {
		return ErrPathTraversal
	}
	return nil
}

// fileExists reports whether the given path exists on disk.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
