// Package discover implements Slice 3: concurrent media scanning, MIME sniffing,
// SHA-256 deduplication, metadata extraction, ignorelist rules, safe atomic file
// staging with an on-disk rollback journal, and the Onevra Discover UI.
package discover

import (
	"path/filepath"
	"strings"
)

// PresetIgnorePatterns are quick-toggle folder ignore rules offered in the UI.
var PresetIgnorePatterns = []string{"temp", "cache", "raw", "backups", "archive"}

var defaultIgnoredDirs = map[string]struct{}{
	".git":                      {},
	".svn":                      {},
	".hg":                       {},
	".painless":                 {},
	".media_thumbnails":         {},
	".media_backups":            {},
	".trashes":                  {},
	".spotlight-v100":           {},
	".fseventsd":                {},
	"node_modules":              {},
	"system volume information": {},
	"$recycle.bin":              {},
	"lost+found":                {},
}

var defaultIgnoredFiles = map[string]struct{}{
	".media_library.db":     {},
	".media_library.db-wal": {},
	".media_library.db-shm": {},
	".ds_store":             {},
	"thumbs.db":             {},
	"desktop.ini":           {},
}

// ProtectedRuleLabels lists the built-in exclusions shown in the UI.
func ProtectedRuleLabels() []string {
	return []string{
		".media_library.db*",
		".media_thumbnails/",
		".painless/",
		".* (hidden)",
		"lost+found",
		"node_modules/",
	}
}

// ShouldIgnoreDir reports whether a directory path should be skipped during a scan.
// Custom patterns apply case-insensitively: a trailing "/" requires an exact
// directory base-name match, otherwise a substring match against the slash path.
func ShouldIgnoreDir(relPath string, custom []string) bool {
	if relPath == "" || relPath == "." {
		return false
	}
	base := strings.ToLower(filepath.Base(relPath))
	if strings.HasPrefix(base, ".") && len(base) > 1 {
		return true
	}
	if _, skip := defaultIgnoredDirs[base]; skip {
		return true
	}
	return matchesAny(relPath, base, custom)
}

// ShouldIgnoreFile reports whether a file path should be skipped during a scan.
func ShouldIgnoreFile(relPath string, custom []string) bool {
	base := strings.ToLower(filepath.Base(relPath))
	if strings.HasPrefix(base, "._") || strings.HasPrefix(base, ".") {
		return true
	}
	if _, skip := defaultIgnoredFiles[base]; skip {
		return true
	}
	return matchesAny(relPath, base, custom)
}

func matchesAny(relPath, lowerBase string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	normPath := strings.ToLower(filepath.ToSlash(relPath))
	for _, raw := range patterns {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p == "" {
			continue
		}
		if strings.HasSuffix(p, "/") {
			target := strings.Trim(p, "/")
			if target == "" {
				continue
			}
			if strings.Contains(target, "/") {
				if normPath == target || strings.HasPrefix(normPath, target+"/") {
					return true
				}
				continue
			}
			if lowerBase == target {
				return true
			}
			continue
		}
		if strings.Contains(normPath, p) {
			return true
		}
	}
	return false
}
