package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"painless-new/internal/domain"
	"painless-new/internal/features/drives"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/storage"
)

// LibrarySession is the single lifecycle owner for the currently active drive.
// It atomically owns the drive's SQLite catalog, per-drive config, and CLI
// teardown hooks so drive switches, hot-unplugs, album-folder switches, and
// (slice 8) backup restores tear down and reopen everything with zero stale handles.
type LibrarySession struct {
	mu      sync.RWMutex
	active  *domain.DriveInfo
	db      *storage.DB
	libRoot string
	config  driveconfig.Settings
	closers []func()
}

// ResolveLibraryRoot chooses where a drive's SQLite catalog lives:
//   - a custom (non-default) album_location always owns its own DB
//   - the default "albums" folder owns the DB if it already has .media_library.db
//   - otherwise the drive root is used (preserving existing drive-root libraries)
func ResolveLibraryRoot(driveRoot string, cfg driveconfig.Settings) string {
	albumDir := filepath.Clean(cfg.AlbumDir(driveRoot))
	defaultDir := filepath.Clean(filepath.Join(driveRoot, driveconfig.DefaultAlbumLocation))
	if albumDir != defaultDir {
		return albumDir
	}
	if storage.HasLibrary(albumDir) {
		return albumDir
	}
	return filepath.Clean(driveRoot)
}

func openDBAt(opened domain.DriveInfo, libRoot string) (*storage.DB, bool, bool, error) {
	existed := storage.HasLibrary(libRoot)
	readOnly := opened.ReadOnly
	if readOnly && !existed {
		// Nothing to open; dashboard shows an empty read-only library.
		return nil, false, true, nil
	}
	db, err := storage.Open(libRoot, storage.Options{ReadOnly: readOnly})
	if err != nil {
		if readOnly && errors.Is(err, storage.ErrLibraryMissing) {
			return nil, false, true, nil
		}
		return nil, existed, readOnly, err
	}
	return db, existed, readOnly || db.IsReadOnly(), nil
}

// NewLibrarySession returns an empty session with no open drive.
func NewLibrarySession() *LibrarySession {
	return &LibrarySession{config: driveconfig.Defaults()}
}

// Open replaces any currently open drive session with d: it runs prior
// teardown hooks, verifies writability, loads (and on writable drives
// persists defaults for) per-drive config, and opens the portable SQLite
// catalog — read-only with no migrations when the mount is read-only, and
// skipped entirely when a read-only drive has no catalog yet.
func (s *LibrarySession) Open(d domain.DriveInfo) (domain.DriveInfo, error) {
	s.Close()

	opened := d
	if !opened.ReadOnly {
		opened.ReadOnly = drives.IsReadOnly(opened.Path)
	}

	cfg, cfgErr := driveconfig.Load(opened.Path)
	_ = cfgErr // corrupt/missing settings fall back to defaults inside Load

	libRoot := ResolveLibraryRoot(opened.Path, cfg)
	db, existed, readOnly, err := openDBAt(opened, libRoot)
	if err != nil {
		return opened, err
	}
	opened.ReadOnly = readOnly
	opened.HasLibrary = existed || db != nil

	if !opened.ReadOnly && db != nil && !driveconfig.Exists(opened.Path) {
		// First open on a writable drive: persist defaults so the drive
		// carries its preferences from day one.
		_ = driveconfig.Save(opened.Path, cfg)
	}

	s.mu.Lock()
	s.active = &opened
	s.db = db
	s.libRoot = libRoot
	s.config = cfg
	s.mu.Unlock()
	return opened, nil
}

// SwitchLibraryRoot checks cfg's album folder for an existing catalog DB
// (loading it if present, or creating an empty migrated DB there on writable
// drives), persists cfg on writable drives, and atomically swaps the active
// session to it. On failure the previous session remains intact.
// existed reports whether a catalog DB was already present in the new folder.
func (s *LibrarySession) SwitchLibraryRoot(cfg driveconfig.Settings) (opened domain.DriveInfo, existed bool, err error) {
	s.mu.RLock()
	if s.active == nil {
		s.mu.RUnlock()
		return domain.DriveInfo{}, false, errors.New("no active drive")
	}
	cur := *s.active
	s.mu.RUnlock()

	newLibRoot := filepath.Clean(cfg.AlbumDir(cur.Path))
	newDB, existed, readOnly, err := openDBAt(cur, newLibRoot)
	if err != nil {
		return cur, existed, err
	}

	if !cur.ReadOnly {
		if err := driveconfig.Save(cur.Path, cfg); err != nil {
			if newDB != nil {
				_ = newDB.Close()
			}
			return cur, existed, err
		}
	}

	s.mu.Lock()
	if s.active == nil || s.active.ID != cur.ID {
		s.mu.Unlock()
		if newDB != nil {
			_ = newDB.Close()
		}
		return domain.DriveInfo{}, false, errors.New("active drive changed")
	}
	closers := s.closers
	s.closers = nil
	oldDB := s.db
	opened = *s.active
	opened.ReadOnly = readOnly
	opened.HasLibrary = existed || newDB != nil
	s.active = &opened
	s.db = newDB
	s.libRoot = newLibRoot
	s.config = cfg
	s.mu.Unlock()

	// Drain prior workers before closing the old DB handle so nothing reads closed SQLite.
	for i := len(closers) - 1; i >= 0; i-- {
		closers[i]()
	}
	if oldDB != nil {
		_ = oldDB.Close()
	}
	return opened, existed, nil
}

// OnClose registers a teardown hook invoked before the active drive is closed
// or replaced. Hooks run in LIFO order. The DB close hook is registered
// internally and always runs last-before hooks? No: it runs with the others
// in LIFO order of registration; internal DB close is drained first in Close.
func (s *LibrarySession) OnClose(fn func()) {
	if fn == nil {
		return
	}
	s.mu.Lock()
	s.closers = append(s.closers, fn)
	s.mu.Unlock()
}

// Close runs teardown hooks (LIFO), closes the catalog, and releases the drive.
func (s *LibrarySession) Close() {
	s.mu.Lock()
	closers := s.closers
	s.closers = nil
	db := s.db
	s.db = nil
	s.libRoot = ""
	s.active = nil
	s.config = driveconfig.Defaults()
	s.mu.Unlock()

	for i := len(closers) - 1; i >= 0; i-- {
		closers[i]()
	}
	if db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = db.Checkpoint(ctx)
		cancel()
		_ = db.Close()
	}
}

// Active returns a copy of the active drive info, or nil when disconnected.
func (s *LibrarySession) Active() *domain.DriveInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.active == nil {
		return nil
	}
	cp := *s.active
	return &cp
}

// ReadOnly reports whether the currently open drive is mounted read-only.
func (s *LibrarySession) ReadOnly() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.active != nil && s.active.ReadOnly
}

// DB returns the active drive's catalog, or nil for read-only drives without
// a catalog / when disconnected.
func (s *LibrarySession) DB() *storage.DB {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.db
}

// LibraryRoot returns the directory holding the currently open catalog DB
// (either the drive root or the configured album directory).
func (s *LibrarySession) LibraryRoot() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.libRoot
}

// Config returns the active drive's per-drive settings.
func (s *LibrarySession) Config() driveconfig.Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.config
}

// UpdateConfig updates the in-memory config copy after a persisted save.
func (s *LibrarySession) UpdateConfig(cfg driveconfig.Settings) {
	s.mu.Lock()
	s.config = cfg
	s.mu.Unlock()
}

// Stats computes fresh dashboard stats from the catalog (empty when no DB).
func (s *LibrarySession) Stats() (domain.LibraryStats, error) {
	db := s.DB()
	if db == nil {
		return domain.LibraryStats{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return db.Stats(ctx)
}

// RestoreBackup validates backupPath with PRAGMA integrity_check, drains all
// active drive workers, closes the live DB, swaps the snapshot in atomically
// (keeping a .pre-restore safety copy), and reopens the library so every
// screen immediately sees restored data with zero stale handles.
func (s *LibrarySession) RestoreBackup(backupPath string) (domain.DriveInfo, error) {
	s.mu.RLock()
	if s.active == nil {
		s.mu.RUnlock()
		return domain.DriveInfo{}, errors.New("no active drive")
	}
	cur := *s.active
	libRoot := s.libRoot
	cfg := s.config
	s.mu.RUnlock()

	if cur.ReadOnly {
		return cur, errors.New("cannot restore backup on a read-only drive")
	}
	if libRoot == "" {
		libRoot = ResolveLibraryRoot(cur.Path, cfg)
	}
	dest := filepath.Join(libRoot, storage.LibraryDBFilename)
	if filepath.Clean(backupPath) == filepath.Clean(dest) {
		return cur, errors.New("cannot restore the database onto itself")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if report, ok := storage.CheckFileIntegrity(ctx, backupPath); !ok {
		return cur, fmt.Errorf("backup failed integrity check: %s", report)
	}

	tmpPath, err := stageCopy(libRoot, backupPath, ".restore-*"+storage.LibraryDBFilename)
	if err != nil {
		return cur, fmt.Errorf("stage backup copy: %w", err)
	}

	s.mu.Lock()
	if s.active == nil || s.active.ID != cur.ID {
		s.mu.Unlock()
		_ = os.Remove(tmpPath)
		return domain.DriveInfo{}, errors.New("active drive changed")
	}
	closers := s.closers
	s.closers = nil
	oldDB := s.db
	s.db = nil
	s.mu.Unlock()

	// Drain all drive workers before closing oldDB or swapping the file.
	for i := len(closers) - 1; i >= 0; i-- {
		closers[i]()
	}
	if oldDB != nil {
		cpCtx, cpCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = oldDB.Checkpoint(cpCtx)
		cpCancel()
		_ = oldDB.Close()
	}

	preRestore := dest + ".pre-restore"
	hasPreRestore := false
	if _, statErr := os.Stat(dest); statErr == nil {
		if copyErr := copyFile(dest, preRestore); copyErr == nil {
			hasPreRestore = true
		}
	}
	_ = os.Remove(dest + "-wal")
	_ = os.Remove(dest + "-shm")

	if err := os.Rename(tmpPath, dest); err != nil {
		_ = os.Remove(tmpPath)
		return cur, s.recoverPreviousDB(cur, libRoot, dest, preRestore, hasPreRestore, fmt.Errorf("replace database: %w", err))
	}

	newDB, err := storage.Open(libRoot, storage.Options{ReadOnly: false})
	if err != nil {
		return cur, s.recoverPreviousDB(cur, libRoot, dest, preRestore, hasPreRestore, fmt.Errorf("reopen restored database: %w", err))
	}

	s.mu.Lock()
	opened := cur
	opened.ReadOnly = newDB.IsReadOnly()
	opened.HasLibrary = true
	s.active = &opened
	s.db = newDB
	s.libRoot = libRoot
	s.mu.Unlock()
	return opened, nil
}

func (s *LibrarySession) recoverPreviousDB(cur domain.DriveInfo, libRoot, dest, preRestore string, hasPreRestore bool, cause error) error {
	if hasPreRestore {
		_ = os.Remove(dest + "-wal")
		_ = os.Remove(dest + "-shm")
		_ = os.Rename(preRestore, dest)
	}
	if db, err := storage.Open(libRoot, storage.Options{ReadOnly: false}); err == nil {
		s.mu.Lock()
		opened := cur
		opened.ReadOnly = db.IsReadOnly()
		opened.HasLibrary = true
		s.active = &opened
		s.db = db
		s.libRoot = libRoot
		s.mu.Unlock()
	}
	return cause
}

func stageCopy(dir, srcPath, pattern string) (string, error) {
	src, err := os.Open(srcPath)
	if err != nil {
		return "", err
	}
	defer func() { _ = src.Close() }()

	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return tmpPath, nil
}

func copyFile(srcPath, dstPath string) error {
	tmpPath, err := stageCopy(filepath.Dir(dstPath), srcPath, ".pre-restore-*")
	if err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
