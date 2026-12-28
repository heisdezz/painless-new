package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// BackupRelDir is the portable snapshots directory inside a drive's .painless folder.
const BackupRelDir = ".painless/backups"

// BackupInfo describes one local SQLite backup snapshot on disk.
type BackupInfo struct {
	Name      string
	Path      string
	SizeBytes int64
	CreatedAt time.Time
}

// BackupDir returns the local backup snapshots folder for driveRoot.
func BackupDir(driveRoot string) string {
	return filepath.Join(driveRoot, filepath.FromSlash(BackupRelDir))
}

// CreateBackup takes an online SQLite snapshot using VACUUM INTO and writes it
// into <driveRoot>/.painless/backups/.
func (d *DB) CreateBackup(ctx context.Context, driveRoot string) (BackupInfo, error) {
	if d == nil || d.db == nil {
		return BackupInfo{}, errors.New("no open database")
	}
	if d.IsReadOnly() {
		return BackupInfo{}, errors.New("cannot create backup on a read-only drive")
	}
	if strings.TrimSpace(driveRoot) == "" {
		return BackupInfo{}, errors.New("drive root path cannot be empty")
	}
	dir := BackupDir(driveRoot)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return BackupInfo{}, fmt.Errorf("create backup directory: %w", err)
	}

	dest := uniqueBackupPath(dir, time.Now())
	escaped := strings.ReplaceAll(filepath.ToSlash(dest), "'", "''")
	if _, err := d.db.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", escaped)); err != nil {
		_ = os.Remove(dest)
		return BackupInfo{}, fmt.Errorf("vacuum backup into %s: %w", dest, err)
	}
	info, err := os.Stat(dest)
	if err != nil {
		return BackupInfo{}, fmt.Errorf("stat backup %s: %w", dest, err)
	}
	return BackupInfo{
		Name:      info.Name(),
		Path:      dest,
		SizeBytes: info.Size(),
		CreatedAt: info.ModTime(),
	}, nil
}

// ListBackups returns all .db snapshots in <driveRoot>/.painless/backups/, sorted newest first.
// A missing backup directory returns an empty slice and nil error.
func ListBackups(driveRoot string) ([]BackupInfo, error) {
	if strings.TrimSpace(driveRoot) == "" {
		return nil, nil
	}
	dir := BackupDir(driveRoot)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read backup directory: %w", err)
	}
	out := make([]BackupInfo, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".db") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		out = append(out, BackupInfo{
			Name:      info.Name(),
			Path:      filepath.Join(dir, info.Name()),
			SizeBytes: info.Size(),
			CreatedAt: info.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].Name > out[j].Name
	})
	return out, nil
}

// IntegrityCheck runs PRAGMA integrity_check on the live database connection.
func (d *DB) IntegrityCheck(ctx context.Context) (string, bool) {
	if d == nil || d.db == nil {
		return "no open database", false
	}
	var report string
	if err := d.db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&report); err != nil {
		return err.Error(), false
	}
	return report, report == "ok"
}

// CheckFileIntegrity opens dbPath read-only and validates it with PRAGMA integrity_check.
func CheckFileIntegrity(ctx context.Context, dbPath string) (string, bool) {
	info, err := os.Stat(dbPath)
	if err != nil {
		return err.Error(), false
	}
	if info.IsDir() {
		return "backup path is a directory", false
	}
	sqlDB, err := sql.Open("sqlite", buildDSN(dbPath, true))
	if err != nil {
		return err.Error(), false
	}
	defer func() { _ = sqlDB.Close() }()
	sqlDB.SetMaxOpenConns(1)

	var report string
	if err := sqlDB.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&report); err != nil {
		return err.Error(), false
	}
	return report, report == "ok"
}

// Checkpoint flushes WAL frames into the main database file so the drive can be
// cleanly disconnected or ejected. No-op on read-only or closed handles.
func (d *DB) Checkpoint(ctx context.Context) error {
	if d == nil || d.db == nil || d.IsReadOnly() {
		return nil
	}
	_, err := d.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}

func uniqueBackupPath(dir string, now time.Time) string {
	base := fmt.Sprintf("media_library-%s", now.Format("20060102-150405"))
	cand := filepath.Join(dir, base+".db")
	if _, err := os.Stat(cand); os.IsNotExist(err) {
		return cand
	}
	for i := 1; ; i++ {
		cand = filepath.Join(dir, fmt.Sprintf("%s-%d.db", base, i))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
}
