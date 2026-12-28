package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"painless-new/internal/features/settings"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/storage"
)

type sessionBackupsBackend struct {
	app *App
}

func (b sessionBackupsBackend) DBPath() string {
	db := b.app.session.DB()
	if db != nil {
		return db.Path()
	}
	active := b.app.session.Active()
	if active == nil {
		return ""
	}
	root := b.app.session.LibraryRoot()
	if root == "" {
		root = ResolveLibraryRoot(active.Path, b.app.session.Config())
	}
	return filepath.Join(root, storage.LibraryDBFilename)
}

func (b sessionBackupsBackend) DBSizeBytes() int64 {
	path := b.DBPath()
	if path == "" {
		return 0
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func (b sessionBackupsBackend) IntegrityCheck(ctx context.Context) (string, bool) {
	db := b.app.session.DB()
	if db == nil {
		return "no open database", false
	}
	return db.IntegrityCheck(ctx)
}

func (b sessionBackupsBackend) CreateBackup(ctx context.Context) (settings.BackupInfo, error) {
	active := b.app.session.Active()
	if active == nil {
		return settings.BackupInfo{}, errors.New("no active drive")
	}
	db := b.app.session.DB()
	if db == nil {
		return settings.BackupInfo{}, errors.New("no open database")
	}
	return db.CreateBackup(ctx, active.Path)
}

func (b sessionBackupsBackend) ListBackups() ([]settings.BackupInfo, error) {
	active := b.app.session.Active()
	if active == nil {
		return nil, nil
	}
	return storage.ListBackups(active.Path)
}

func (b sessionBackupsBackend) RestoreBackup(path string) error {
	opened, err := b.app.session.RestoreBackup(path)
	if err != nil {
		return err
	}
	b.app.attachSession(opened)
	b.app.store.Bus().Publish(Event{Kind: EventMediaChanged})
	return nil
}

func (a *App) initSettings() {
	a.settings = settings.NewController(settings.Options{
		Backups:                 sessionBackupsBackend{app: a},
		Logger:                  a.logs,
		OnSaveConfig:            a.saveDriveConfig,
		OnChangeAlbumDir:        a.ChangeAlbumLocation,
		OnSetAppearance:         a.SetAppearance,
		OnNotify:                a.store.Notify,
		OnMobileSyncEnabled:     a.SetMobileSyncEnabled,
		OnMobileSyncPortChanged: a.SetMobileSyncPort,
		OnRegenerateToken:       a.RegenerateMobileToken,
		OnCopyLanURL:            a.CopyMobileLanURL,
		PairingQRFn:             a.mobilePairingQR,
		PairingTokenFn:          a.mobile.Token,
		OnStateChanged: func() {
			a.store.Bus().Publish(Event{Kind: EventSettingsChanged})
		},
	})
}

func (a *App) saveDriveConfig(cfg driveconfig.Settings) error {
	active := a.session.Active()
	if active == nil {
		return errors.New("no active drive")
	}
	if active.ReadOnly {
		return errors.New("drive is read-only")
	}
	if err := driveconfig.Save(active.Path, cfg); err != nil {
		return err
	}
	a.session.UpdateConfig(cfg)
	a.catalog.Attach(active, a.session.DB(), cfg)
	a.viewer.Attach(active, a.session.DB(), cfg, a.catalog.Throttler())
	a.RefreshDashboardData(*active)
	return nil
}
