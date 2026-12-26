package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"painless-new/internal/domain"
	"painless-new/internal/features/drives"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/storage"
)

// LibrarySession is the single lifecycle owner for the currently active drive.
// It atomically owns the drive's SQLite catalog, per-drive config, and CLI
// teardown hooks so drive switches, hot-unplugs, and (slice 8) backup
// restores tear down and reopen everything with zero stale handles.
type LibrarySession struct {
	mu      sync.RWMutex
	active  *domain.DriveInfo
	db      *storage.DB
	config  driveconfig.Settings
	closers []func()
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
	opened.HasLibrary = drives.HasLibrary(opened.Path)

	cfg, cfgErr := driveconfig.Load(opened.Path)
	_ = cfgErr // corrupt/missing settings fall back to defaults inside Load

	var db *storage.DB
	if opened.ReadOnly && !opened.HasLibrary {
		// Nothing to open; dashboard shows an empty read-only library.
	} else {
		var err error
		db, err = storage.Open(opened.Path, storage.Options{ReadOnly: opened.ReadOnly})
		if err != nil {
			if opened.ReadOnly && errors.Is(err, storage.ErrLibraryMissing) {
				db = nil
			} else {
				return opened, err
			}
		} else {
			opened.ReadOnly = opened.ReadOnly || db.IsReadOnly()
			opened.HasLibrary = true
		}
	}

	if !opened.ReadOnly && db != nil && !driveconfig.Exists(opened.Path) {
		// First open on a writable drive: persist defaults so the drive
		// carries its preferences from day one.
		_ = driveconfig.Save(opened.Path, cfg)
	}

	s.mu.Lock()
	s.active = &opened
	s.db = db
	s.config = cfg
	s.mu.Unlock()
	return opened, nil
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
	s.active = nil
	s.config = driveconfig.Defaults()
	s.mu.Unlock()

	for i := len(closers) - 1; i >= 0; i-- {
		closers[i]()
	}
	if db != nil {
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
