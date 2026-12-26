// Package drives handles removable storage discovery, library detection,
// background mount polling, and the Onevra Drive Picker UI.
package drives

import (
	"context"
	"os"
	"path/filepath"
	"sort"

	"painless-new/internal/domain"
)

// LibraryDBFilename is the portable SQLite catalog file stored at a drive root.
const LibraryDBFilename = ".media_library.db"

// Detector enumerates currently mounted storage volumes.
type Detector interface {
	Detect(ctx context.Context) ([]domain.DriveInfo, error)
}

type systemDetector struct{}

func (systemDetector) Detect(ctx context.Context) ([]domain.DriveInfo, error) {
	return detectSystemDrives(ctx)
}

// Service wraps drive discovery and sorting.
type Service struct {
	detector Detector
}

// NewService creates a Service using the real OS drive detector unless a custom
// Detector is supplied (useful for tests).
func NewService(detector Detector) *Service {
	if detector == nil {
		detector = systemDetector{}
	}
	return &Service{detector: detector}
}

// ListDrives returns mounted non-system drives sorted with external drives
// first, then drives containing an existing library, then by name.
func (s *Service) ListDrives(ctx context.Context) ([]domain.DriveInfo, error) {
	list, err := s.detector.Detect(ctx)
	if err != nil {
		return nil, err
	}
	sortDrives(list)
	return list, nil
}

// HasLibrary reports whether mountPath already contains a Painless catalog DB.
func HasLibrary(mountPath string) bool {
	info, err := os.Stat(filepath.Join(mountPath, LibraryDBFilename))
	return err == nil && !info.IsDir()
}

// IsReadOnly checks whether mountPath refuses creating a temporary probe file.
func IsReadOnly(mountPath string) bool {
	f, err := os.CreateTemp(mountPath, ".painless-rw-check-*")
	if err != nil {
		return true
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return false
}

func sortDrives(list []domain.DriveInfo) {
	sort.SliceStable(list, func(i, j int) bool {
		ri, rj := driveRank(list[i]), driveRank(list[j])
		if ri != rj {
			return ri < rj
		}
		if list[i].HasLibrary != list[j].HasLibrary {
			return list[i].HasLibrary
		}
		if list[i].Name != list[j].Name {
			return list[i].Name < list[j].Name
		}
		return list[i].Path < list[j].Path
	})
}

func driveRank(d domain.DriveInfo) int {
	switch d.Type {
	case domain.DriveTypeExternal:
		return 0
	case domain.DriveTypeNetwork:
		return 1
	case domain.DriveTypeCustom:
		return 2
	default:
		return 3
	}
}
