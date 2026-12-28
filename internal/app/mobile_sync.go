package app

import (
	"path/filepath"

	"github.com/oneo-me/onevra/source/components"
	"painless-new/internal/domain"
	"painless-new/internal/features/mobilesync"
	"painless-new/internal/lib/driveconfig"
)

// newMobileServer creates the LAN mobile sync server with an auto-generated
// token; the token is replaced from the persisted drive config on attach.
func (a *App) newMobileServer() *mobilesync.Server {
	return mobilesync.NewServer(mobilesync.Config{
		Port:      driveconfig.DefaultMobilePort,
		Token:     mobilesync.EnsureToken(""),
		DriveRoot: "",
		StageDir:  "",
	})
}

// attachMobileSync points the mobile server at the active drive: resolves
// thumbnails/media under the drive root, stages uploads in <drive>/.painless/mobile_stage,
// installs the catalog-backed store, and syncs the persisted token.
// The server is stopped on drive switch/disconnect.
func (a *App) attachMobileSync(opened domain.DriveInfo) {
	a.mobile.Stop()
	a.mobile.SetDriveRoot(opened.Path)
	a.mobile.SetStageDir(filepath.Join(opened.Path, ".painless", "mobile_stage"))
	cfg := a.session.Config()
	a.mobile.SetPort(cfg.MobileSync.Port)
	a.mobile.SetToken(mobilesync.EnsureToken(cfg.MobileSync.Token))
	if db := a.session.DB(); db != nil {
		a.mobile.SetStore(newMobileStore(db, a.catalog.GetThumbnail))
	}
}

// detachMobileSync stops the mobile server when the active drive goes away.
func (a *App) detachMobileSync() {
	a.mobile.Stop()
}

// SetMobileSyncEnabled starts or stops the mobile sync server based on the
// session-volatile settings toggle.
func (a *App) SetMobileSyncEnabled(enabled bool) {
	if enabled {
		active := a.session.Active()
		if active == nil || active.ReadOnly {
			a.store.Notify("Connect a writable drive to start mobile sync", components.ToastWarning)
			return
		}
		a.mobile.SetPort(a.session.Config().MobileSync.Port)
		if err := a.mobile.Start(); err != nil {
			a.store.Notify("Mobile sync server failed: "+err.Error(), components.ToastError)
			return
		}
		// Persist the auto-generated token so it survives restarts.
		if cfg := a.session.Config(); cfg.MobileSync.Token == "" {
			cfg.MobileSync.Token = a.mobile.Token()
			if err := driveconfig.Save(active.Path, cfg); err == nil {
				a.session.UpdateConfig(cfg)
			}
		}
		a.store.Notify("Mobile sync server started", components.ToastSuccess)
	} else {
		a.mobile.Stop()
	}
}

// SetMobileSyncPort persists the new LAN port in drive config and updates
// the running server.
func (a *App) SetMobileSyncPort(port int) {
	active := a.session.Active()
	if active == nil || active.ReadOnly {
		return
	}
	cfg := a.session.Config()
	cfg.MobileSync.Port = port
	if err := driveconfig.Save(active.Path, cfg); err != nil {
		a.store.Notify("Could not save settings: "+err.Error(), components.ToastError)
		return
	}
	a.session.UpdateConfig(cfg)
	wasRunning := a.mobile.IsRunning()
	prevPort := a.mobile.Port()
	a.mobile.SetPort(port)
	if wasRunning && prevPort != port {
		a.mobile.Stop()
		if err := a.mobile.Start(); err != nil {
			a.store.Notify("Mobile sync restart failed: "+err.Error(), components.ToastError)
		} else {
			a.store.Notify("Mobile sync server restarted", components.ToastInfo)
		}
	}
}

// RegenerateMobileToken generates a new pairing token and persists it.
func (a *App) RegenerateMobileToken() {
	active := a.session.Active()
	if active == nil || active.ReadOnly {
		return
	}
	cfg := a.session.Config()
	cfg.MobileSync.Token = mobilesync.EnsureToken("")
	if err := driveconfig.Save(active.Path, cfg); err != nil {
		a.store.Notify("Could not save settings: "+err.Error(), components.ToastError)
		return
	}
	a.session.UpdateConfig(cfg)
	a.mobile.SetToken(cfg.MobileSync.Token)
	a.store.Notify("Pairing token regenerated", components.ToastInfo)
}

// CopyMobileLanURL reports the current LAN URL.
func (a *App) CopyMobileLanURL() {
	if url := a.mobile.URL(); url != "" {
		a.store.Notify("LAN URL: "+url, components.ToastInfo)
	}
}

// mobilePairingQR renders the pairing QR using the live bound port when
// running (or configured port when stopped) in a painless:// deep link.
func (a *App) mobilePairingQR() ([]byte, error) {
	port := a.mobile.Port()
	if port <= 0 {
		port = a.mobilePort()
	}
	return mobilesync.GeneratePairingQR(mobilesync.PairingURI(port, a.mobile.Token()))
}

// mobilePort returns the configured LAN port from the active drive config.
func (a *App) mobilePort() int {
	cfg := a.session.Config()
	return cfg.MobileSync.Port
}
