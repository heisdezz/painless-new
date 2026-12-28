package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"painless-new/internal/domain"
	"painless-new/internal/features/palette"
	"painless-new/internal/features/settings"
)

func (a *App) initPalette() {
	a.palette = palette.NewController(palette.Options{
		BuildContext: a.paletteContext,
		OnExecute:    a.executePaletteCommand,
	})
	a.palette.OnStateChanged = func() {
		a.store.Bus().Publish(Event{Kind: EventPaletteChanged})
	}
}

// Palette returns the global command palette controller.
func (a *App) Palette() *palette.Controller { return a.palette }

func (a *App) paletteContext() palette.Context {
	snap := a.store.Snapshot()
	var albums []palette.AlbumEntry
	if snap.ActiveDrive != nil && a.albums != nil {
		summaries := a.albums.Snapshot().Summaries
		albums = make([]palette.AlbumEntry, 0, len(summaries))
		for _, s := range summaries {
			albums = append(albums, palette.AlbumEntry{
				ID:         s.Album.ID,
				Name:       s.Album.Name,
				MediaCount: int(s.ItemCount),
			})
		}
	}
	return palette.Context{
		Drives:      snap.Drives,
		ActiveDrive: snap.ActiveDrive,
		Screen:      snap.Screen,
		Albums:      albums,
		Appearance:  appearanceName(snap.Appearance),
	}
}

func (a *App) executePaletteCommand(id string) {
	act := palette.ParseID(id)
	switch act.Kind {
	case palette.ActionScreen:
		a.navigateTo(act.Screen)

	case palette.ActionDrive:
		snap := a.store.Snapshot()
		if snap.ActiveDrive != nil && snap.ActiveDrive.ID == act.DriveID {
			a.navigateTo(domain.ScreenDashboard)
			return
		}
		for _, d := range snap.Drives {
			if d.ID == act.DriveID {
				if snap.Screen == domain.ScreenViewer {
					a.viewer.CloseQuiet()
				}
				a.SelectDrive(d)
				return
			}
		}

	case palette.ActionAlbum:
		if a.store.Snapshot().ActiveDrive == nil {
			return
		}
		a.navigateTo(domain.ScreenAlbums)
		a.albums.OpenAlbum(act.AlbumID)

	case palette.ActionQuick:
		switch act.ID {
		case palette.IDActionScan:
			a.navigateTo(domain.ScreenDiscover)
			a.discover.StartScan(false)
		case palette.IDActionBackup:
			a.settings.SetCategory(settings.CategoryBackups)
			a.navigateTo(domain.ScreenSettings)
			a.settings.CreateBackup()
		case palette.IDActionRefreshDashboard:
			a.RefreshDashboard()
		case palette.IDActionRefreshDrives:
			a.RefreshDrives()
		case palette.IDActionToggleTheme:
			a.CycleAppearance()
		case palette.IDActionDisconnect:
			a.DisconnectDrive()
		}
	}
}

func (a *App) registerGlobalShortcuts(c *ui.Context) {
	c.OnWindowShortcut(ui.Cmd, ui.KeyK, a.palette.Toggle)
	c.OnWindowShortcut(ui.Cmd, ui.Key1, func() { a.navigateTo(domain.ScreenDashboard) })
	c.OnWindowShortcut(ui.Cmd, ui.Key2, func() { a.navigateTo(domain.ScreenCatalog) })
	c.OnWindowShortcut(ui.Cmd, ui.Key3, func() { a.navigateTo(domain.ScreenAlbums) })
	c.OnWindowShortcut(ui.Cmd, ui.Key4, func() { a.navigateTo(domain.ScreenDiscover) })
	c.OnWindowShortcut(ui.Cmd, ui.KeyComma, func() { a.navigateTo(domain.ScreenSettings) })
}

func appearanceName(src mygo.ThemeSource) string {
	switch src {
	case mygo.ThemeDark:
		return "Dark"
	case mygo.ThemeLight:
		return "Light"
	default:
		return "System"
	}
}
