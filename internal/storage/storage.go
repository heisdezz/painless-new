// Package storage owns the portable SQLite catalog (.media_library.db) on
// each drive: connection setup (WAL, pure-Go modernc driver), embedded
// migrations, and read queries backing the dashboard. Later slices add
// media/album/tag write repos here.
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

// LibraryDBFilename is the portable catalog stored at a drive root.
const LibraryDBFilename = ".media_library.db"

// ErrLibraryMissing is returned when opening read-only with no catalog file.
var ErrLibraryMissing = errors.New("media library database not found")

// DB wraps the SQLite connection pool for one drive's catalog.
type DB struct {
	db       *sql.DB
	path     string
	readOnly bool
	mu       sync.RWMutex // guards Close idempotence
	closed   bool
}

// Options configures Open.
type Options struct {
	ReadOnly bool
}

// HasLibrary reports whether driveRoot already contains a catalog DB.
func HasLibrary(driveRoot string) bool {
	info, err := os.Stat(filepath.Join(driveRoot, LibraryDBFilename))
	return err == nil && !info.IsDir()
}

// Open opens (creating and migrating when writable) the drive's catalog.
// Read-only opens never create files or run migrations; a missing catalog
// yields ErrLibraryMissing so the session can show an empty library.
func Open(driveRoot string, opts Options) (*DB, error) {
	if strings.TrimSpace(driveRoot) == "" {
		return nil, fmt.Errorf("drive root path cannot be empty")
	}
	dbPath := filepath.Join(driveRoot, LibraryDBFilename)
	if opts.ReadOnly && !HasLibrary(driveRoot) {
		return nil, ErrLibraryMissing
	}
	if !opts.ReadOnly {
		if err := os.MkdirAll(driveRoot, 0o755); err != nil {
			return nil, fmt.Errorf("create drive directory %s: %w", driveRoot, err)
		}
	}
	sqlDB, err := sql.Open("sqlite", buildDSN(dbPath, opts.ReadOnly))
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	sqlDB.SetMaxOpenConns(max(4, runtime.NumCPU()))
	sqlDB.SetMaxIdleConns(2)
	if err := sqlDB.PingContext(context.Background()); err != nil {
		_ = sqlDB.Close()
		if !opts.ReadOnly && isReadOnlyError(err) {
			return Open(driveRoot, Options{ReadOnly: true})
		}
		return nil, fmt.Errorf("ping sqlite database at %s: %w", dbPath, err)
	}
	if !opts.ReadOnly {
		pragmas := []string{
			"PRAGMA journal_mode = WAL;",
			"PRAGMA synchronous = NORMAL;",
			"PRAGMA foreign_keys = ON;",
			"PRAGMA busy_timeout = 5000;",
		}
		for _, p := range pragmas {
			if _, err := sqlDB.Exec(p); err != nil {
				_ = sqlDB.Close()
				return nil, fmt.Errorf("execute %s: %w", p, err)
			}
		}
		if err := RunMigrations(sqlDB); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("apply migrations: %w", err)
		}
	}
	return &DB{db: sqlDB, path: dbPath, readOnly: opts.ReadOnly}, nil
}

// OpenMemory creates a migrated in-memory catalog (tests).
func OpenMemory() (*DB, error) {
	sqlDB, err := sql.Open("sqlite", ":memory:?_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	if err := RunMigrations(sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return &DB{db: sqlDB, path: ":memory:"}, nil
}

// Raw returns the underlying pool (later slices' repos / backups).
func (d *DB) Raw() *sql.DB { return d.db }

// Path returns the catalog file path.
func (d *DB) Path() string { return d.path }

// IsReadOnly reports whether opened read-only.
func (d *DB) IsReadOnly() bool { return d.readOnly }

// Close closes the pool. Safe to call repeatedly.
func (d *DB) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.db == nil {
		return nil
	}
	d.closed = true
	return d.db.Close()
}

func buildDSN(dbPath string, readOnly bool) string {
	v := url.Values{}
	v.Set("_pragma", "busy_timeout(5000)")
	if readOnly {
		v.Set("mode", "ro")
	} else {
		v.Add("_pragma", "journal_mode(WAL)")
		v.Add("_pragma", "synchronous(NORMAL)")
		v.Add("_pragma", "foreign_keys(ON)")
	}
	return fmt.Sprintf("file:%s?%s", filepath.ToSlash(dbPath), v.Encode())
}

func isReadOnlyError(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "readonly") || strings.Contains(msg, "read-only") || strings.Contains(msg, "permission denied")
}
