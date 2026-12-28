package app

import (
	"painless-new/internal/domain"
	"painless-new/internal/features/albums"
	"painless-new/internal/storage"
)

func (a *App) initAlbums() {
	a.albums = albums.NewController()
	a.albums.OnNotify = a.store.Notify
	a.albums.OnStateChanged = func() {
		a.store.Bus().Publish(Event{Kind: EventAlbumsChanged})
	}
	a.albums.OnMediaChanged = func() {
		if active := a.session.Active(); active != nil {
			a.RefreshDashboardData(*active)
			a.catalog.Refresh()
			a.store.Bus().Publish(Event{Kind: EventAlbumsChanged})
		}
	}
	a.albums.OnOpenItem = func(_ domain.MediaItem) {
		a.store.Navigate(domain.ScreenViewer)
	}
}

func (a *App) attachAlbums(opened domain.DriveInfo) {
	db := a.session.DB()
	if db == nil {
		a.albums.Attach(&opened, nil, nil, nil, a.session.Config())
		return
	}
	a.albums.Attach(
		&opened,
		storage.NewAlbumRepo(db),
		storage.NewMediaRepo(db),
		storage.NewTagRepo(db),
		a.session.Config(),
	)
}

func (a *App) detachAlbums() {
	a.albums.Attach(nil, nil, nil, nil, a.session.Config())
}

// Albums returns the albums and tags controller.
func (a *App) Albums() *albums.Controller { return a.albums }
