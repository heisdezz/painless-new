package discover

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// ErrDestinationExists indicates a no-replace move encountered an existing file.
var ErrDestinationExists = errors.New("destination file already exists")

var windowsReservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
	"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
	"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

// SanitizePathSegment cleans a single directory name for safe cross-OS use.
func SanitizePathSegment(name string) string {
	cleaned := stripIllegalChars(name)
	cleaned = strings.Trim(cleaned, " .")
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "unnamed_album"
	}
	if _, reserved := windowsReservedNames[strings.ToUpper(cleaned)]; reserved {
		cleaned = "_" + cleaned
	}
	return cleaned
}

// SanitizeFilename cleans a media filename while preserving its extension.
func SanitizeFilename(name string) string {
	base := filepath.Base(name)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	stem = strings.Trim(stripIllegalChars(stem), " .")
	if stem == "" || stem == "." || stem == ".." {
		stem = "media_item"
	}
	if _, reserved := windowsReservedNames[strings.ToUpper(stem)]; reserved {
		stem = "_" + stem
	}
	ext = strings.TrimSpace(stripIllegalChars(ext))
	return stem + ext
}

func stripIllegalChars(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ResolveCollision finds a non-clobbering destination path for targetPath.
// If an existing file has matching size and SHA-256 hash as srcHash, it returns
// (existingPath, true, nil) so the caller can flag it for duplicate review.
func ResolveCollision(targetPath, srcHash string, srcSize int64) (destPath string, isDup bool, err error) {
	if !fileExists(targetPath) {
		return targetPath, false, nil
	}
	if dup, _ := checkExistingCollision(targetPath, srcHash, srcSize); dup {
		return targetPath, true, nil
	}

	dir := filepath.Dir(targetPath)
	base := filepath.Base(targetPath)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)

	for i := 1; i <= 9999; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, i, ext))
		if !fileExists(candidate) {
			return candidate, false, nil
		}
		if dup, _ := checkExistingCollision(candidate, srcHash, srcSize); dup {
			return candidate, true, nil
		}
	}
	return "", false, fmt.Errorf("could not resolve collision for %s after 9999 attempts", targetPath)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func checkExistingCollision(path, srcHash string, srcSize int64) (isDup bool, checked bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false, false
	}
	if srcHash == "" {
		return false, true
	}
	if srcSize > 0 && info.Size() != srcSize {
		return false, true
	}
	existingHash, err := ComputeFullSHA256(path)
	if err != nil {
		return false, true
	}
	return existingHash == srcHash, true
}

// MoveFileNoReplace moves src to dst without overwriting an existing destination.
// On Linux it uses renameat2(RENAME_NOREPLACE); across devices or filesystems
// without support it falls back to exclusive create + copy + fsync + full
// read-back SHA-256 verification before removing src.
func MoveFileNoReplace(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("create destination directory: %w", err)
	}
	err := renameNoReplace(src, dst)
	if err == nil {
		return nil
	}
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: %s", ErrDestinationExists, dst)
	}
	if errors.Is(err, os.ErrPermission) || errors.Is(err, os.ErrNotExist) {
		return err
	}
	return copyAndVerifyMove(src, dst)
}

// MoveFile atomically renames src to dst (falling back to verified copy across
// filesystems). Used by rollback when restoring original paths.
func MoveFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("create destination directory: %w", err)
	}
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	if errors.Is(err, os.ErrPermission) || errors.Is(err, os.ErrNotExist) {
		return err
	}
	return copyAndVerifyMove(src, dst)
}

func copyAndVerifyMove(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("stat source %s: %w", src, err)
	}
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open source %s: %w", src, err)
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, srcInfo.Mode().Perm())
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%w: %s", ErrDestinationExists, dst)
		}
		return fmt.Errorf("create destination %s: %w", dst, err)
	}

	cleanup := func(cause error) error {
		_ = out.Close()
		_ = os.Remove(dst)
		return cause
	}

	hasher := sha256.New()
	buf := make([]byte, hashBufSize)
	written, err := io.CopyBuffer(io.MultiWriter(out, hasher), in, buf)
	if err != nil {
		return cleanup(fmt.Errorf("copy %s -> %s: %w", src, dst, err))
	}
	if err := out.Sync(); err != nil {
		return cleanup(fmt.Errorf("sync destination %s: %w", dst, err))
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("close destination %s: %w", dst, err)
	}
	if written != srcInfo.Size() {
		_ = os.Remove(dst)
		return fmt.Errorf("size mismatch copying %s: wrote %d, want %d", src, written, srcInfo.Size())
	}

	expected := hex.EncodeToString(hasher.Sum(nil))
	actual, err := ComputeFullSHA256(dst)
	if err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("verify destination hash %s: %w", dst, err)
	}
	if actual != expected {
		_ = os.Remove(dst)
		return fmt.Errorf("hash mismatch copying %s -> %s", src, dst)
	}
	if err := os.Remove(src); err != nil {
		return fmt.Errorf("remove verified source %s: %w", src, err)
	}
	return nil
}
