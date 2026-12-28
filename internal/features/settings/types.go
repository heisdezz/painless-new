// Package settings implements Slice 8: the searchable Settings UI built with
// Onevra's components.Settings covering per-drive preferences & appearance,
// online VACUUM INTO local DB backup/restore with HoldToConfirm, and the live
// ring-buffer System Logs console.
package settings

import (
	"context"

	"github.com/egoist/mygo"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/lib/logging"
	"painless-new/internal/storage"
)

// BackupInfo aliases storage.BackupInfo for Settings snapshot views.
type BackupInfo = storage.BackupInfo

// BackupsBackend is the narrow contract Settings uses for SQLite health,
// snapshots, and atomic restore. Implemented by internal/app.
type BackupsBackend interface {
	DBPath() string
	DBSizeBytes() int64
	IntegrityCheck(ctx context.Context) (string, bool)
	CreateBackup(ctx context.Context) (BackupInfo, error)
	ListBackups() ([]BackupInfo, error)
	RestoreBackup(path string) error
}

// Options supplies host callbacks and shared services to Controller.
type Options struct {
	Backups                 BackupsBackend
	Logger                  *logging.Logger
	OnSaveConfig            func(cfg driveconfig.Settings) error
	OnChangeAlbumDir        func(cfg driveconfig.Settings) error
	OnSetAppearance         func(src mygo.ThemeSource)
	OnNotify                func(text, toastType string)
	OnMobileSyncEnabled     func(bool)
	OnMobileSyncPortChanged func(int)
	OnRegenerateToken       func()
	OnCopyLanURL            func()
	PairingQRFn             func() ([]byte, error)
	PairingTokenFn          func() string
	OnStateChanged          func()
	ExportLogPicker         func(title, defaultName string) (string, error)
}
