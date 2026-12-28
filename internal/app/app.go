// Package app orchestrates the Onevra sidebar shell, application state,
// main-thread UI bridge, and single-owner active-drive LibrarySession.
package app

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"github.com/oneo-me/onevra/source/shells/sidebar"
	"painless-new/internal/domain"
	"painless-new/internal/features/albums"
	"painless-new/internal/features/catalog"
	"painless-new/internal/features/dashboard"
	"painless-new/internal/features/discover"
	"painless-new/internal/features/drives"
	"painless-new/internal/features/mobilesync"
	"painless-new/internal/features/palette"
	"painless-new/internal/features/settings"
	"painless-new/internal/features/viewer"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/lib/format"
	"painless-new/internal/lib/logging"
	"painless-new/internal/ui/components/emptystate"
	"painless-new/internal/ui/components/storagegauge"
	"painless-new/internal/ui/theme"
)

// App coordinates the shell, drive monitor, state store, and library session.
type App struct {
	store     *Store
	session   *LibrarySession
	drives    *drives.Service
	monitor   *drives.Monitor
	dashboard *dashboard.Controller
	discover  *discover.Controller
	catalog   *catalog.Controller
	albums    *albums.Controller
	viewer    *viewer.Controller
	palette   *palette.Controller
	settings  *settings.Controller
	mobile    *mobilesync.Server
	logs      *logging.Logger
	shell     *sidebar.Shell

	ctx    context.Context
	cancel context.CancelFunc
	unsub  func()

	toastMu       sync.Mutex
	pendingToasts []ToastMessage

	statsGen atomic.Uint64
	statsWG  sync.WaitGroup
}

// Options configures App construction for production or headless tests.
type Options struct {
	Detector drives.Detector
}

// New constructs an App without creating a native window yet.
// Use Open() after mygo.App.WhenReady for the live desktop window.
func New(opts Options) *App {
	ctx, cancel := context.WithCancel(context.Background())
	logs := logging.New(logging.DefaultCapacity)
	a := &App{
		store:     NewStore(),
		session:   NewLibrarySession(),
		drives:    drives.NewService(opts.Detector),
		dashboard: dashboard.NewController(),
		discover:  discover.NewController(),
		catalog:   catalog.NewController(),
		viewer:    viewer.NewController(),
		logs:      logs,
		ctx:       ctx,
		cancel:    cancel,
	}
	logs.SetOnChange(func() {
		a.store.Bus().Publish(Event{Kind: EventLogsChanged})
	})
	a.dashboard.OnRefresh = a.RefreshDashboard
	a.dashboard.OnDisconnect = a.DisconnectDrive
	a.dashboard.OnDiscover = func() { a.store.Navigate(domain.ScreenDiscover) }
	a.discover.OnNotify = a.store.Notify
	a.discover.OnStateChanged = func() { a.store.Bus().Publish(Event{Kind: EventDiscoverChanged}) }
	a.discover.OnMediaChanged = func() {
		if active := a.session.Active(); active != nil {
			a.RefreshDashboardData(*active)
			a.catalog.Refresh()
			a.albums.Refresh()
			a.store.Bus().Publish(Event{Kind: EventDiscoverChanged})
		}
	}
	a.catalog.OnNotify = a.store.Notify
	a.catalog.OnStateChanged = func() { a.store.Bus().Publish(Event{Kind: EventCatalogChanged}) }
	a.catalog.OnOpen = a.openViewer
	a.catalog.OnDiscover = func() { a.store.Navigate(domain.ScreenDiscover) }
	a.viewer.OnNotify = a.store.Notify
	a.viewer.OnStateChanged = func() { a.store.Bus().Publish(Event{Kind: EventViewerChanged}) }
	a.viewer.OnMediaChanged = func() {
		if active := a.session.Active(); active != nil {
			a.RefreshDashboardData(*active)
			a.catalog.Refresh()
			a.albums.Refresh()
		}
		a.store.Bus().Publish(Event{Kind: EventMediaChanged})
	}
	a.viewer.OnExit = a.navigateBackFromViewer
	a.viewer.OnRescan = func() { a.store.Navigate(domain.ScreenDiscover) }
	a.viewer.OnInspectorChanged = func(open bool) {
		if a.shell != nil {
			a.shell.SetRightExpanded(open)
		}
	}
	a.dashboard.OnOpenItem = a.openViewer
	// Create the mobile server before wiring settings callbacks that
	// capture it (PairingTokenFn is a method value on a.mobile).
	a.mobile = a.newMobileServer()
	a.initAlbums()
	a.initPalette()
	a.initSettings()
	a.discover.OnConfigSaved = func(cfg driveconfig.Settings) {
		a.session.UpdateConfig(cfg)
		a.settings.SyncConfig(cfg)
		if active := a.session.Active(); active != nil {
			a.RefreshDashboardData(*active)
		}
	}
	a.discover.OnAlbumLocationChanged = a.ChangeAlbumLocation
	a.monitor = drives.NewMonitor(a.drives, drives.DefaultPollInterval, a.handleDrivesUpdate)
	return a
}

// linuxWindowControlsCSS prevents desktop GTK themes (notably KDE Breeze,
// whose `headerbar button:hover:not(:checked):not(:active) { background: unset; }`
// shorthand resets background-size and background-position) from zooming and
// clipping SVG titlebar button assets on hover.
const linuxWindowControlsCSS = `
window headerbar.mygo-window-controls button.titlebutton,
window headerbar.mygo-window-controls button.titlebutton:hover,
window headerbar.mygo-window-controls button.titlebutton:hover:not(:checked):not(:active),
window headerbar.mygo-window-controls button.titlebutton:active,
window headerbar.mygo-window-controls button.titlebutton:backdrop,
window headerbar.mygo-window-controls button.titlebutton:backdrop:hover,
window headerbar.mygo-window-controls button.titlebutton:backdrop:active {
	background-size: 18px 18px;
	background-position: center;
	background-repeat: no-repeat;
}
`

// Open constructs the App, creates the Onevra sidebar shell window, starts
// live drive monitoring, and wires background updates onto the UI thread.
func Open() *App {
	a := New(Options{})
	mygo.Theme.SetSource(a.store.Snapshot().Appearance)
	if err := mygo.Theme.SetGTKCSS(linuxWindowControlsCSS); err != nil {
		a.logs.Warn("ui", "failed to apply GTK window control styles: %v", err)
	}

	a.shell = sidebar.NewShell(sidebar.ShellOptions{
		Title:         "Painless",
		Width:         1080,
		Height:        760,
		MinWidth:      820,
		MinHeight:     740,
		StateKey:      "main",
		LeftWidth:     240,
		LeftMinWidth:  196,
		LeftMaxWidth:  320,
		Theme:         theme.Painless,
		Left:          a.buildSidebar,
		LeftToolbar:   a.buildSidebarToolbar,
		ContentTitle:  a.buildContentTitle,
		Content:       a.buildContent,
		Right:         a.buildRight,
		RightHeader:   a.buildRightHeader,
		RightWidth:    300,
		RightMinWidth: 240,
		RightMaxWidth: 420,
	})

	a.syncInspectorShell()
	win := a.shell.Window()
	a.discover.DirectoryPicker = func(title, defaultPath string) (string, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:            win,
			Title:             title,
			DefaultPath:       defaultPath,
			Directory:         true,
			CreateDirectories: true,
		})
		if err != nil || len(paths) == 0 {
			return "", err
		}
		return paths[0], nil
	}
	a.discover.IgnorePathPicker = func(title, defaultPath string, directory bool) ([]string, error) {
		return mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       title,
			DefaultPath: defaultPath,
			Directory:   directory,
			Multiple:    true,
		})
	}
	a.settings.SetExportLogPicker(func(title, defaultName string) (string, error) {
		return mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       title,
			DefaultPath: defaultName,
			Filters:     []mygo.FileFilter{{Name: "Text Files", Extensions: []string{"txt", "log"}}},
		})
	})
	a.unsub = a.store.Bus().Subscribe(func(evt Event) {
		if evt.Kind == EventToast && evt.Toast != nil {
			a.toastMu.Lock()
			a.pendingToasts = append(a.pendingToasts, *evt.Toast)
			a.toastMu.Unlock()
		}
		if evt.Kind == EventScreenChanged {
			a.syncInspectorShell()
		}
		if win != nil {
			win.Update(func() {})
		}
	})

	win.OnClosed(func() {
		a.Close()
		mygo.App.Quit()
	})

	a.monitor.Start(a.ctx)
	return a
}

// Store returns the app's state store.
func (a *App) Store() *Store { return a.store }

// Session returns the single-owner active-drive session.
func (a *App) Session() *LibrarySession { return a.session }

// Dashboard returns the dashboard controller.
func (a *App) Dashboard() *dashboard.Controller { return a.dashboard }

// Discover returns the discover and staging controller.
func (a *App) Discover() *discover.Controller { return a.discover }

// Catalog returns the media catalog controller.
func (a *App) Catalog() *catalog.Controller { return a.catalog }

// Viewer returns the media viewer controller.
func (a *App) Viewer() *viewer.Controller { return a.viewer }

// Settings returns the settings, backups, and logs controller.
func (a *App) Settings() *settings.Controller { return a.settings }

// Logs returns the application's ring-buffer logger.
func (a *App) Logs() *logging.Logger { return a.logs }

// Shell returns the Onevra sidebar shell (nil in headless test mode).
func (a *App) Shell() *sidebar.Shell { return a.shell }

// Close stops background monitoring, releases the active drive, and unsubscribes.
func (a *App) Close() {
	if a.cancel != nil {
		a.cancel()
	}
	if a.monitor != nil {
		a.monitor.Stop()
	}
	if a.discover != nil {
		a.discover.CancelAndWait()
	}
	if a.catalog != nil {
		a.catalog.CancelAndWait()
	}
	if a.viewer != nil {
		a.viewer.CancelAndWait()
	}
	if a.albums != nil {
		a.albums.CancelAndWait()
	}
	if a.settings != nil {
		a.settings.Wait()
	}
	if a.palette != nil {
		a.palette.Release()
	}
	if a.session != nil {
		a.session.Close()
	}
	if a.mobile != nil {
		a.mobile.Stop()
	}
	if a.unsub != nil {
		a.unsub()
		a.unsub = nil
	}
}

// SelectDrive opens d in LibrarySession (portable DB + per-drive config)
// and activates it in the UI. On catalog failure it stays on the Drive
// Picker with an error toast.
func (a *App) SelectDrive(d domain.DriveInfo) {
	opened, err := a.session.Open(d)
	if err != nil {
		a.store.Notify(fmt.Sprintf("Could not open library on %s: %s", d.Name, err.Error()), components.ToastError)
		return
	}
	a.attachSession(opened)
	a.store.Navigate(domain.ScreenDashboard)
	a.logs.Info("drive", "opened %s at %s (readOnly=%t)", opened.Name, opened.Path, opened.ReadOnly)
	if opened.ReadOnly {
		a.store.Notify(fmt.Sprintf("Opened %s (read-only)", opened.Name), components.ToastWarning)
	} else {
		a.store.Notify(fmt.Sprintf("Opened %s", opened.Name), components.ToastSuccess)
	}
}

func (a *App) attachSession(opened domain.DriveInfo) {
	a.session.OnClose(a.discover.CancelAndWait)
	a.session.OnClose(a.catalog.CancelAndWait)
	a.session.OnClose(a.albums.CancelAndWait)
	a.session.OnClose(a.viewer.CancelAndWait)
	a.session.OnClose(a.cancelDashboardStatsAndWait)
	a.discover.Attach(&opened, a.session.DB(), a.session.Config())
	a.catalog.Attach(&opened, a.session.DB(), a.session.Config())
	a.viewer.Attach(&opened, a.session.DB(), a.session.Config(), a.catalog.Throttler())
	a.settings.Attach(&opened, a.session.Config())
	a.attachMobileSync(opened)
	a.attachAlbums(opened)
	a.store.SetActiveDrive(opened)
	a.RefreshDashboardDataAsync(opened)
}

func (a *App) cancelDashboardStatsAndWait() {
	a.statsGen.Add(1)
	a.statsWG.Wait()
}

// RefreshDashboardDataAsync shows the dashboard immediately in a loading state
// and computes stats off the UI thread so selecting a drive never freezes.
func (a *App) RefreshDashboardDataAsync(opened domain.DriveInfo) {
	gen := a.statsGen.Add(1)
	a.dashboard.SetLoading(&opened, a.session.Config())
	a.store.Bus().Publish(Event{Kind: EventDashboardChanged})

	a.statsWG.Add(1)
	go func() {
		defer a.statsWG.Done()
		stats, err := a.session.Stats()
		if a.statsGen.Load() != gen {
			return
		}
		if err != nil {
			a.dashboard.Set(&opened, a.session.Config(), domain.LibraryStats{})
			a.store.Notify("Could not read library stats: "+err.Error(), components.ToastError)
			a.store.Bus().Publish(Event{Kind: EventDashboardChanged})
			return
		}
		if active := a.session.Active(); active != nil {
			opened = *active
		}
		a.dashboard.Set(&opened, a.session.Config(), stats)
		a.store.Bus().Publish(Event{Kind: EventDashboardChanged})
	}()
}

// ChangeAlbumLocation switches the active library to cfg's album folder: if
// that folder already contains .media_library.db it is loaded; otherwise an
// empty migrated DB is created there. Every screen is re-attached immediately.
func (a *App) ChangeAlbumLocation(cfg driveconfig.Settings) error {
	active := a.session.Active()
	if active == nil {
		return fmt.Errorf("no active drive")
	}
	prevDir := filepath.Clean(a.session.Config().AlbumDir(active.Path))
	nextDir := filepath.Clean(cfg.AlbumDir(active.Path))
	if prevDir == nextDir {
		if !active.ReadOnly {
			if err := driveconfig.Save(active.Path, cfg); err != nil {
				a.store.Notify("Could not save album folder: "+err.Error(), components.ToastError)
				return err
			}
		}
		a.session.UpdateConfig(cfg)
		a.RefreshDashboardData(*active)
		a.store.Notify("Album folder unchanged", components.ToastInfo)
		return nil
	}

	opened, existed, err := a.session.SwitchLibraryRoot(cfg)
	if err != nil {
		a.store.Notify("Could not open library in album folder: "+err.Error(), components.ToastError)
		return err
	}
	a.attachSession(opened)
	if existed {
		a.logs.Info("library", "loaded existing library from %s", cfg.AlbumLocation)
		a.store.Notify(fmt.Sprintf("Loaded existing library from %s", cfg.AlbumLocation), components.ToastSuccess)
	} else {
		a.logs.Info("library", "created empty library in %s", cfg.AlbumLocation)
		a.store.Notify(fmt.Sprintf("Created empty library in %s", cfg.AlbumLocation), components.ToastSuccess)
	}
	return nil
}

// RefreshDashboardData recomputes dashboard stats from the active catalog
// and pushes them into the dashboard controller.
func (a *App) RefreshDashboardData(opened domain.DriveInfo) {
	stats, err := a.session.Stats()
	if err != nil {
		a.store.Notify("Could not read library stats: "+err.Error(), components.ToastError)
		return
	}
	if active := a.session.Active(); active != nil {
		opened = *active
	}
	a.dashboard.Set(&opened, a.session.Config(), stats)
}

// RefreshDashboard re-queries stats (header Refresh button) and toasts.
func (a *App) RefreshDashboard() {
	active := a.session.Active()
	if active == nil {
		return
	}
	a.RefreshDashboardData(*active)
	a.store.Notify("Dashboard refreshed", components.ToastInfo)
}

// DisconnectDrive closes LibrarySession cleanly and returns to the Drive Picker.
func (a *App) DisconnectDrive() {
	active := a.session.Active()
	a.session.Close()
	a.discover.Attach(nil, nil, a.session.Config())
	a.catalog.Attach(nil, nil, a.session.Config())
	a.viewer.Attach(nil, nil, a.session.Config(), nil)
	a.settings.Attach(nil, a.session.Config())
	a.detachAlbums()
	a.dashboard.Set(nil, a.session.Config(), domain.LibraryStats{})
	a.store.ClearActiveDrive()
	if active != nil {
		a.logs.Info("drive", "disconnected %s", active.Name)
		a.store.Notify(fmt.Sprintf("Disconnected %s", active.Name), components.ToastInfo)
	}
}

// RefreshDrives triggers an immediate off-thread drive poll.
func (a *App) RefreshDrives() {
	a.store.SetRefreshing(true)
	go func() {
		if _, err := a.monitor.RefreshNow(a.ctx); err != nil {
			a.store.SetRefreshing(false)
			a.logs.Error("drive", "refresh drives failed: %v", err)
			a.store.Notify("Failed to refresh drives: "+err.Error(), components.ToastError)
		}
	}()
}

// SetAppearance updates the theme preference and native theme source.
func (a *App) SetAppearance(src mygo.ThemeSource) {
	a.store.SetAppearance(src)
	a.settings.SyncAppearance(src)
	if a.shell != nil {
		mygo.Theme.SetSource(src)
	}
}

// CycleAppearance cycles system → dark → light and updates MyGo's native theme source.
func (a *App) CycleAppearance() {
	next := a.store.CycleAppearance()
	a.settings.SyncAppearance(next)
	if a.shell != nil {
		mygo.Theme.SetSource(next)
	}
}

func (a *App) handleDrivesUpdate(list []domain.DriveInfo, events []domain.DriveEvent) {
	a.store.SetDrives(list)
	active := a.session.Active()
	if active != nil {
		if snap := a.store.Snapshot(); snap.ActiveDrive != nil {
			a.dashboard.UpdateDrive(snap.ActiveDrive)
		}
	}

	for _, evt := range events {
		switch evt.Type {
		case domain.DriveEventMounted:
			a.store.Notify(fmt.Sprintf("Drive connected: %s", evt.Drive.Name), components.ToastInfo)
		case domain.DriveEventUnmounted:
			if active != nil && active.ID == evt.Drive.ID {
				a.session.Close()
				a.discover.Attach(nil, nil, a.session.Config())
				a.catalog.Attach(nil, nil, a.session.Config())
				a.viewer.Attach(nil, nil, a.session.Config(), nil)
				a.settings.Attach(nil, a.session.Config())
				a.detachMobileSync()
				a.detachAlbums()
				a.dashboard.Set(nil, a.session.Config(), domain.LibraryStats{})
				a.store.ClearActiveDrive()
				a.logs.Warn("drive", "active drive disconnected: %s", evt.Drive.Name)
				a.store.Notify(fmt.Sprintf("Active drive disconnected: %s", evt.Drive.Name), components.ToastWarning)
			} else {
				a.store.Notify(fmt.Sprintf("Drive removed: %s", evt.Drive.Name), components.ToastInfo)
			}
		}
	}
}

func (a *App) drainToasts(c *ui.Context) {
	a.toastMu.Lock()
	if len(a.pendingToasts) == 0 {
		a.toastMu.Unlock()
		return
	}
	batch := a.pendingToasts
	a.pendingToasts = nil
	a.toastMu.Unlock()

	for _, msg := range batch {
		c.AddToast(ui.Toast{Title: msg.Text, Type: msg.Type})
	}
}

// View renders the full application shell content inside headless ui.NewTester tests.
func (a *App) View(c *ui.Context) {
	theme.Apply(c)
	t := c.Theme()
	ui.Row(c).Fill().Background(t.Background).Children(func() {
		ui.Column(c).Width(240).FillHeight().Background(t.Surface).Children(func() {
			a.buildSidebar(c)
			a.buildSidebarToolbar(c)
		})
		ui.Box(c).FillHeight().Width(1).Background(t.Border)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() {
			a.buildContent(c)
		})
		if a.store.Snapshot().Screen == domain.ScreenViewer && a.viewer.InspectorOpen() {
			if w, _ := c.Size(); w >= viewer.NarrowCollapseWidth {
				ui.Box(c).FillHeight().Width(1).Background(t.Border)
				ui.Column(c).Width(300).FillHeight().Shrink(0).Children(func() {
					a.viewer.InspectorView(c)
				})
			}
		}
	})
}

func (a *App) buildSidebar(c *ui.Context) {
	snap := a.store.Snapshot()
	t := c.Theme()
	topInset := sidebar.HeaderHeight(c)

	components.ScrollView(c, components.ScrollViewOptions{}).
		FillWidth().
		Grow(1).
		Shrink(1).
		MinHeight(0).
		Children(func() {
			ui.Column(c).FillWidth().Padding(max(float32(12), topInset), 0, 12, 0).Gap(12).Children(func() {
				// Brand header
				ui.Row(c).FillWidth().Padding(0, 16, 4, 16).AlignItems(ui.Center).Gap(8).Children(func() {
					components.Icon(c, lucide.HardDrive).Size(16, 16).TextColor(t.Accent)
					components.Text(c, "PAINLESS").FontSize(11).Bold().TextColor(t.Text)
				})

				components.Sidebar(c).Children(func() {
					components.SidebarSection(c, "Library", func() {
						for _, s := range domain.SidebarScreens() {
							s := s
							c.Key(string(s))
							item := components.SidebarItem(c, s.Label(), screenIcon(s)(), snap.Screen == s)
							item.OnClick(func() { a.navigateTo(s) })
						}
					})

					if snap.ActiveDrive != nil {
						d := *snap.ActiveDrive
						components.SidebarSection(c, "Active Drive", func() {
							ui.Column(c).
								FillWidth().
								Padding(10).
								Radius(8).
								Background(t.Background).
								Border(1, t.Border).
								Gap(8).
								Children(func() {
									ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
										components.Icon(c, lucide.HardDrive).Size(14, 14).TextColor(t.Accent)
										components.Text(c, d.Name).FontSize(12).FontWeight(600).TextColor(t.Text).SingleLine().Ellipsis("…")
									})
									storagegauge.StorageGauge(c, storagegauge.Options{
										UsedBytes:   d.UsedBytes(),
										TotalBytes:  d.TotalBytes,
										UsedPercent: d.UsedPercentage,
										Compact:     true,
									})
									components.Text(c, fmt.Sprintf("%s free of %s", format.Bytes(d.FreeBytes), format.Bytes(d.TotalBytes))).
										FontSize(10).
										TextColor(t.TextMuted)
									btn := components.Button(c, "Disconnect", components.ButtonOutline).FillWidth()
									btn.OnClick(a.DisconnectDrive)
								})
						})
					}

					components.SidebarSection(c, "System", func() {
						c.Key("settings")
						item := components.SidebarItem(c, domain.ScreenSettings.Label(), lucide.Settings(), snap.Screen == domain.ScreenSettings)
						item.OnClick(func() { a.navigateTo(domain.ScreenSettings) })
					})
				})
			})
		})
}

func (a *App) buildSidebarToolbar(c *ui.Context) {
	snap := a.store.Snapshot()
	t := c.Theme()

	ui.Row(c).
		FillWidth().
		Padding(6, 10, 6, 10).
		AlignItems(ui.Center).
		Gap(4).
		Children(func() {
			themeBtn := components.IconButton(c, appearanceIcon(snap.Appearance)(), appearanceLabel(snap.Appearance), components.IconButtonPlain)
			themeBtn.OnClick(a.CycleAppearance)

			cmdBtn := components.IconButton(c, lucide.Search(), "Command Palette ("+palette.ShortcutLabel("K")+")", components.IconButtonPlain)
			cmdBtn.OnClick(a.palette.Open)

			ui.Spacer(c)

			countLabel := fmt.Sprintf("%d drives", len(snap.Drives))
			if len(snap.Drives) == 1 {
				countLabel = "1 drive"
			}
			components.Text(c, countLabel).FontSize(11).TextColor(t.TextMuted)

			refreshBtn := components.IconButton(c, lucide.RefreshCw(), "Refresh Drives", components.IconButtonPlain)
			refreshBtn.OnClick(a.RefreshDrives)
		})
}

func (a *App) buildContentTitle(c *ui.Context) {
	snap := a.store.Snapshot()
	if snap.Screen == domain.ScreenViewer {
		return
	}
	t := c.Theme()

	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		components.Text(c, snap.Screen.Label()).FontSize(13).FontWeight(600).TextColor(t.Text)
		if snap.ActiveDrive != nil {
			components.Badge(c, snap.ActiveDrive.Name, components.BadgeOptions{Tone: components.BadgeNeutral})
			if snap.ActiveDrive.ReadOnly {
				components.Badge(c, "Read-Only", components.BadgeOptions{Tone: components.BadgeWarning})
			}
		}
	})
}

func (a *App) buildContent(c *ui.Context) {
	a.drainToasts(c)
	snap := a.store.Snapshot()
	topInset := sidebar.HeaderHeight(c)
	a.registerGlobalShortcuts(c)
	a.buildScreen(c, snap, topInset)
	a.palette.View(c)
}

func (a *App) buildScreen(c *ui.Context, snap Snapshot, topInset float32) {
	switch snap.Screen {
	case domain.ScreenDashboard:
		if snap.ActiveDrive == nil {
			drives.PickerView(c, drives.PickerOptions{
				Drives:     snap.Drives,
				Refreshing: snap.Refreshing,
				TopInset:   topInset,
				OnSelect:   a.SelectDrive,
				OnRefresh:  a.RefreshDrives,
			})
			return
		}
		a.dashboard.View(c, topInset)

	case domain.ScreenCatalog:
		if snap.ActiveDrive == nil {
			emptystate.EmptyState(c, emptystate.Options{
				Icon:        lucide.HardDrive,
				Title:       "No drive selected",
				Description: "Select a drive from Home to access your portable media library.",
				ActionLabel: "Choose Drive",
				OnAction:    func() { a.store.Navigate(domain.ScreenDashboard) },
			})
			return
		}
		a.catalog.View(c, topInset)

	case domain.ScreenAlbums:
		if snap.ActiveDrive == nil {
			emptystate.EmptyState(c, emptystate.Options{
				Icon:        lucide.HardDrive,
				Title:       "No drive selected",
				Description: "Select a drive from Home to access your portable media library.",
				ActionLabel: "Choose Drive",
				OnAction:    func() { a.store.Navigate(domain.ScreenDashboard) },
			})
			return
		}
		a.albums.View(c, topInset)

	case domain.ScreenViewer:
		if snap.ActiveDrive == nil {
			emptystate.EmptyState(c, emptystate.Options{
				Icon:        lucide.HardDrive,
				Title:       "No drive selected",
				Description: "Select a drive from Home to access your portable media library.",
				ActionLabel: "Choose Drive",
				OnAction:    func() { a.store.Navigate(domain.ScreenDashboard) },
			})
			return
		}
		a.viewer.View(c, topInset)

	case domain.ScreenDiscover:
		a.discover.View(c, topInset)

	case domain.ScreenSettings:
		a.settings.View(c, topInset)

	default:
		if snap.ActiveDrive == nil {
			emptystate.EmptyState(c, emptystate.Options{
				Icon:        lucide.HardDrive,
				Title:       "No drive selected",
				Description: "Select a drive from Home to access your portable media library.",
				ActionLabel: "Choose Drive",
				OnAction:    func() { a.store.Navigate(domain.ScreenDashboard) },
			})
			return
		}
		emptystate.EmptyState(c, emptystate.Options{
			Icon:        screenIcon(snap.Screen),
			Title:       fmt.Sprintf("%s — Coming Next", snap.Screen.Label()),
			Description: fmt.Sprintf("Drive %q is mounted and ready. This screen wires up in an upcoming vertical slice.", snap.ActiveDrive.Name),
			ActionLabel: "Back to Home",
			OnAction:    func() { a.store.Navigate(domain.ScreenDashboard) },
		})
	}
}

// openViewer opens item in the transient viewer screen.
func (a *App) openViewer(item domain.MediaItem, seq []domain.MediaItem) {
	a.viewer.Open(item, seq)
	if a.store.Snapshot().Screen != domain.ScreenViewer {
		a.store.Navigate(domain.ScreenViewer)
	}
	a.syncInspectorShell()
}

// navigateBackFromViewer restores the pre-viewer screen.
func (a *App) navigateBackFromViewer() {
	prev := a.store.Snapshot().PrevScreen
	if !prev.Valid() || prev == domain.ScreenViewer {
		prev = domain.ScreenDashboard
	}
	a.store.Navigate(prev)
	a.syncInspectorShell()
}

// navigateTo leaves the viewer (stopping playback) when switching screens.
func (a *App) navigateTo(screen domain.Screen) {
	if a.store.Snapshot().Screen == domain.ScreenViewer && screen != domain.ScreenViewer {
		a.viewer.CloseQuiet()
	}
	a.store.Navigate(screen)
	a.syncInspectorShell()
}

func (a *App) syncInspectorShell() {
	if a.shell == nil {
		return
	}
	open := a.store.Snapshot().Screen == domain.ScreenViewer && a.viewer.InspectorOpen()
	a.shell.SetRightExpanded(open)
}

func (a *App) buildRight(c *ui.Context) {
	if a.store.Snapshot().Screen != domain.ScreenViewer || !a.viewer.HasItem() {
		return
	}
	a.viewer.InspectorView(c)
}

func (a *App) buildRightHeader(c *ui.Context) {
	components.Text(c, "Inspector").FontSize(13).FontWeight(600)
}

func screenIcon(s domain.Screen) func() *ui.SVG {
	switch s {
	case domain.ScreenDashboard:
		return lucide.House
	case domain.ScreenCatalog:
		return lucide.Images
	case domain.ScreenAlbums:
		return lucide.FolderOpen
	case domain.ScreenDiscover:
		return lucide.Compass
	case domain.ScreenSettings:
		return lucide.Settings
	default:
		return lucide.House
	}
}

func appearanceIcon(src mygo.ThemeSource) func() *ui.SVG {
	switch src {
	case mygo.ThemeDark:
		return lucide.Moon
	case mygo.ThemeLight:
		return lucide.Sun
	default:
		return lucide.Monitor
	}
}

func appearanceLabel(src mygo.ThemeSource) string {
	switch src {
	case mygo.ThemeDark:
		return "Theme: Dark (click to switch)"
	case mygo.ThemeLight:
		return "Theme: Light (click to switch)"
	default:
		return "Theme: System (click to switch)"
	}
}
