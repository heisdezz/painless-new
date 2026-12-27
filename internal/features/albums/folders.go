package albums

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"painless-new/internal/lib/driveconfig"
)

var (
	// ErrEmptyName is returned when an album folder name is empty after sanitization.
	ErrEmptyName = errors.New("album folder name cannot be empty after sanitization")
	// ErrPathTraversal is returned when a path is empty, absolute, or escapes the drive root.
	ErrPathTraversal = errors.New("path escapes drive root")
	// ErrDestinationExists is returned by RenameAlbumFolder when the destination already exists.
	ErrDestinationExists = errors.New("destination directory already exists")
)

// SanitizeAlbumFolder trims, replaces cross-OS illegal characters, strips control
// characters, and returns a single safe directory segment.
func SanitizeAlbumFolder(name string) (string, error) {
	cleaned := strings.TrimSpace(name)
	if cleaned == "" {
		return "", ErrEmptyName
	}

	var builder strings.Builder
	builder.Grow(len(cleaned))
	for _, r := range cleaned {
		if unicode.IsControl(r) {
			continue
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			builder.WriteByte('_')
		default:
			builder.WriteRune(r)
		}
	}

	cleaned = strings.Trim(builder.String(), " .")
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "", ErrEmptyName
	}
	return cleaned, nil
}

// AlbumRelPath validates albumLocation and joins it with the sanitized album folder
// name, returning a normalized forward-slash relative path.
func AlbumRelPath(albumLocation, name string) (string, error) {
	sanitized, err := SanitizeAlbumFolder(name)
	if err != nil {
		return "", err
	}

	loc := strings.TrimSpace(albumLocation)
	if loc == "" {
		loc = driveconfig.DefaultAlbumLocation
	}
	if isAbsoluteOrDrivePath(loc) {
		return "", fmt.Errorf("%w: %q", ErrPathTraversal, albumLocation)
	}

	slashLoc := strings.ReplaceAll(loc, "\\", "/")
	for _, seg := range strings.Split(slashLoc, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: %q", ErrPathTraversal, albumLocation)
		}
	}

	cleanLoc := strings.Trim(path.Clean(slashLoc), "/")
	if cleanLoc == "" || cleanLoc == "." {
		return sanitized, nil
	}
	return path.Join(cleanLoc, sanitized), nil
}

// EnsureAlbumFolder creates the album folder under driveRoot after verifying that
// relPath stays strictly inside driveRoot.
func EnsureAlbumFolder(driveRoot, relPath string) error {
	absTarget, err := resolveUnderDriveRoot(driveRoot, relPath)
	if err != nil {
		return err
	}
	return os.MkdirAll(absTarget, 0o755)
}

// RenameAlbumFolder renames oldRel to newRel under driveRoot without clobbering an
// existing destination path.
func RenameAlbumFolder(driveRoot, oldRel, newRel string) error {
	oldAbs, err := resolveUnderDriveRoot(driveRoot, oldRel)
	if err != nil {
		return err
	}
	newAbs, err := resolveUnderDriveRoot(driveRoot, newRel)
	if err != nil {
		return err
	}
	if oldAbs == newAbs {
		return nil
	}

	if _, err := os.Lstat(newAbs); err == nil {
		return fmt.Errorf("%w: %s", ErrDestinationExists, newRel)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat destination %q: %w", newRel, err)
	}

	if err := os.MkdirAll(filepath.Dir(newAbs), 0o755); err != nil {
		return fmt.Errorf("create destination parent for %q: %w", newRel, err)
	}
	return os.Rename(oldAbs, newAbs)
}

func resolveUnderDriveRoot(driveRoot, relPath string) (string, error) {
	if strings.TrimSpace(driveRoot) == "" {
		return "", fmt.Errorf("%w: empty drive root", ErrPathTraversal)
	}
	if strings.TrimSpace(relPath) == "" {
		return "", fmt.Errorf("%w: empty relative path", ErrPathTraversal)
	}
	if isAbsoluteOrDrivePath(relPath) {
		return "", fmt.Errorf("%w: %q", ErrPathTraversal, relPath)
	}

	absRoot, err := filepath.Abs(driveRoot)
	if err != nil {
		return "", fmt.Errorf("resolve drive root %q: %w", driveRoot, err)
	}
	slashRel := strings.ReplaceAll(relPath, "\\", "/")
	absTarget := filepath.Clean(filepath.Join(absRoot, filepath.FromSlash(slashRel)))

	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q", ErrPathTraversal, relPath)
	}
	return absTarget, nil
}

func isAbsoluteOrDrivePath(p string) bool {
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\") {
		return true
	}
	return hasWindowsDrivePrefix(p)
}

func hasWindowsDrivePrefix(s string) bool {
	if len(s) < 2 || s[1] != ':' {
		return false
	}
	c := s[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
