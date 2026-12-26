// Package driveconfig owns the per-drive settings document stored at
// <drive-root>/.painless/settings.json so preferences travel with the media.
package driveconfig

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DirName is the hidden per-drive directory holding app settings.
	DirName = ".painless"
	// FileName is the JSON settings document inside DirName.
	FileName = "settings.json"
	// DefaultAlbumLocation is the default consolidated-albums folder.
	DefaultAlbumLocation = "albums"
	// DefaultMobilePort is the mobile-sync LAN server port.
	DefaultMobilePort = 51790
)

// MobileSyncConfig holds LAN mobile companion settings. Enabled is
// intentionally session-volatile and never persisted.
type MobileSyncConfig struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
}

// GDriveConfig holds Google Drive backup settings. Credentials are never logged.
type GDriveConfig struct {
	FolderID        string `json:"folder_id"`
	CredentialsJSON string `json:"credentials_json"`
}

// Settings is the on-disk per-drive preferences document.
type Settings struct {
	AlbumLocation    string           `json:"album_location"`
	LoadThumbs       bool             `json:"load_thumbs"`
	Autoplay         bool             `json:"autoplay"`
	VideoMuted       bool             `json:"video_muted"`
	DefaultSort      string           `json:"default_sort"`
	DefaultSortOrder string           `json:"default_sort_order"`
	IgnorePatterns   []string         `json:"ignore_patterns"`
	MobileSync       MobileSyncConfig `json:"mobile_sync"`
	GDrive           GDriveConfig     `json:"gdrive"`
	// Legacy flat keys written by original Painless wiring; read for compat.
	MobileToken       string `json:"mobile_token,omitempty"`
	MobilePortLegacy  int    `json:"mobile_port,omitempty"`
	GDriveCredentials string `json:"gdrive_credentials,omitempty"`
	GDriveFolderID    string `json:"gdrive_folder_id,omitempty"`
}

// Defaults returns the documented default settings. Booleans that default to
// true are set explicitly here (zero-value unmarshaling would lose them).
func Defaults() Settings {
	return Settings{
		AlbumLocation:    DefaultAlbumLocation,
		LoadThumbs:       true,
		Autoplay:         true,
		VideoMuted:       false,
		DefaultSort:      "date",
		DefaultSortOrder: "desc",
		IgnorePatterns:   []string{},
		MobileSync:       MobileSyncConfig{Port: DefaultMobilePort},
	}
}

// Path returns the settings file location for a drive root.
func Path(driveRoot string) string {
	return filepath.Join(driveRoot, DirName, FileName)
}

// Load reads settings for driveRoot. A missing or corrupt file yields
// defaults (with a non-nil error only for unreadable-but-present files, so
// callers may log a warning without failing drive open).
func Load(driveRoot string) (Settings, error) {
	s := Defaults()
	if driveRoot == "" {
		return s, nil
	}
	data, err := os.ReadFile(Path(driveRoot))
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return s, fmt.Errorf("read drive settings: %w", err)
	}
	// Unmarshal onto defaults so absent keys keep documented defaults,
	// while explicit false values in JSON still win.
	if err := json.Unmarshal(data, &s); err != nil {
		return Defaults(), fmt.Errorf("parse drive settings: %w", err)
	}
	applyLegacy(&s)
	s.normalize()
	return s, nil
}

// Exists reports whether a settings file is present on the drive.
func Exists(driveRoot string) bool {
	info, err := os.Stat(Path(driveRoot))
	return err == nil && !info.IsDir()
}

// Save writes settings atomically (temp file + rename in the same directory).
func Save(driveRoot string, s Settings) error {
	if driveRoot == "" {
		return fmt.Errorf("no active drive: settings not saved")
	}
	s.normalize()
	dir := filepath.Join(driveRoot, DirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create settings dir: %w", err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	tmp, err := os.CreateTemp(dir, FileName+".tmp*")
	if err != nil {
		return fmt.Errorf("create settings temp file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write settings: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close settings temp file: %w", err)
	}
	if err := os.Rename(tmpPath, Path(driveRoot)); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("replace settings file: %w", err)
	}
	return nil
}

// AlbumDir returns the validated absolute albums directory inside driveRoot.
// Values escaping the drive (absolute outside paths, ".." traversal) fall
// back to the default location.
func (s Settings) AlbumDir(driveRoot string) string {
	loc := strings.TrimSpace(s.AlbumLocation)
	if loc == "" {
		loc = DefaultAlbumLocation
	}
	root, err := filepath.Abs(driveRoot)
	if err != nil {
		return filepath.Join(driveRoot, DefaultAlbumLocation)
	}
	var candidate string
	if filepath.IsAbs(loc) {
		candidate = filepath.Clean(loc)
	} else {
		candidate = filepath.Join(root, loc)
	}
	rel, err := filepath.Rel(root, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.Join(root, DefaultAlbumLocation)
	}
	return candidate
}

func (s *Settings) normalize() {
	if strings.TrimSpace(s.AlbumLocation) == "" {
		s.AlbumLocation = DefaultAlbumLocation
	}
	switch s.DefaultSort {
	case "date", "added", "name", "size":
	default:
		s.DefaultSort = "date"
	}
	switch s.DefaultSortOrder {
	case "asc", "desc":
	default:
		s.DefaultSortOrder = "desc"
	}
	if s.MobileSync.Port <= 0 || s.MobileSync.Port > 65535 {
		s.MobileSync.Port = DefaultMobilePort
	}
	if s.IgnorePatterns == nil {
		s.IgnorePatterns = []string{}
	}
}

func applyLegacy(s *Settings) {
	if s.MobileSync.Token == "" && s.MobileToken != "" {
		s.MobileSync.Token = s.MobileToken
	}
	if s.MobileSync.Port == DefaultMobilePort && s.MobilePortLegacy > 0 {
		s.MobileSync.Port = s.MobilePortLegacy
	}
	if s.GDrive.CredentialsJSON == "" && s.GDriveCredentials != "" {
		s.GDrive.CredentialsJSON = s.GDriveCredentials
	}
	if s.GDrive.FolderID == "" && s.GDriveFolderID != "" {
		s.GDrive.FolderID = s.GDriveFolderID
	}
}
