package settings

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/domain"
	"painless-new/internal/lib/format"
)

// View renders the searchable Onevra Settings screen (General, Backups, Logs).
// All slow I/O runs asynchronously in Controller workers.
func (c *Controller) View(ctx *ui.Context, topInset float32) {
	snap := c.Snapshot()
	w, _ := ctx.Size()
	narrow := w > 0 && w < 760
	topPad := max(float32(12), topInset)

	categories := []components.SettingsCategory{
		c.generalCategory(snap),
		c.backupsCategory(snap),
		c.logsCategory(),
		c.mobileCategory(snap),
	}

	ui.Box(ctx).Fill().Padding(topPad, 0, 0, 0).Children(func() {
		ctx.Key("settings-surface")
		components.Settings(ctx, &c.settingsState, categories, components.SettingsOptions{
			Narrow:            narrow,
			Title:             "Settings",
			SearchPlaceholder: "Search preferences, backups, logs…",
		})
	})

	// Keep the restore Dialog root alive every frame for smooth enter/exit transitions.
	c.buildRestoreDialog(ctx, snap)
	c.buildPairingQRDialog(ctx)
}

func (c *Controller) generalCategory(snap Snapshot) components.SettingsCategory {
	writable := snap.Drive != nil && !snap.ReadOnly
	driveDesc := "Select a writable drive to edit per-drive preferences."
	if snap.Drive != nil {
		if snap.ReadOnly {
			driveDesc = fmt.Sprintf("%s is mounted read-only.", snap.Drive.Name)
		} else {
			driveDesc = fmt.Sprintf("Stored in %s/.painless/settings.json", snap.Drive.Path)
		}
	}

	return components.SettingsCategory{
		ID:          CategoryGeneral,
		Title:       "General",
		Section:     "Application",
		Description: "Appearance and portable per-drive preferences.",
		Icon:        lucide.SlidersHorizontal(),
		Groups: []components.SettingsGroup{
			{
				ID:    "appearance",
				Title: "Appearance",
				Items: []components.SettingsItem{
					{
						ID:          "theme",
						Title:       "Theme",
						Description: "Follow the OS theme or force Dark / Light mode.",
						Keywords:    []string{"appearance", "dark", "light", "system", "mode"},
						Build: func(ctx *ui.Context) {
							c.mu.Lock()
							prev := c.themeChoice
							stringSelect(ctx, "Theme", &c.themeChoice, themeChoices, false, 120)
							changed := c.themeChoice != prev
							c.mu.Unlock()
							if changed {
								c.ApplyThemeChoice()
							}
						},
					},
				},
			},
			{
				ID:    "drive-prefs",
				Title: "Drive Preferences",
				Items: []components.SettingsItem{
					{
						ID:          "album-location",
						Title:       "Album folder",
						Description: driveDesc,
						Keywords:    []string{"album_location", "albums", "directory", "folder", "db", "library"},
						Stacked:     true,
						Build: func(ctx *ui.Context) {
							ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
								ui.Box(ctx).Grow(1).Shrink(1).MinWidth(0).Children(func() {
									c.mu.Lock()
									box := components.TextBox(ctx, &c.albumInput, components.TextBoxOptions{
										ReadOnly:    !writable,
										LeadingIcon: lucide.Folder(),
									}).FillWidth().Label("Album folder").Placeholder("albums")
									c.mu.Unlock()
									if box.Submitted() {
										c.SaveAlbumLocation()
									}
								})
								components.Button(ctx, "Save Folder", components.ButtonSecondary).
									Disabled(!writable).
									OnClick(c.SaveAlbumLocation)
							})
						},
					},
					{
						ID:          "load-thumbs",
						Title:       "Generate thumbnails",
						Description: "Auto-load and cache thumbnails in Catalog (turn off for slow USB drives).",
						Keywords:    []string{"load_thumbs", "thumbnails", "webp", "cache", "performance"},
						Build: func(ctx *ui.Context) {
							c.mu.Lock()
							prev := c.loadThumbs
							components.Switch(ctx, &c.loadThumbs, "Generate thumbnails", components.SwitchOptions{HideLabel: true}).Disabled(!writable)
							changed := writable && c.loadThumbs != prev
							c.mu.Unlock()
							if changed {
								c.SavePreferences()
							}
						},
					},
					{
						ID:          "autoplay",
						Title:       "Autoplay videos",
						Description: "Automatically start playback when opening a video in the Viewer.",
						Keywords:    []string{"autoplay", "video", "playback", "viewer"},
						Build: func(ctx *ui.Context) {
							c.mu.Lock()
							prev := c.autoplay
							components.Switch(ctx, &c.autoplay, "Autoplay videos", components.SwitchOptions{HideLabel: true}).Disabled(!writable)
							changed := writable && c.autoplay != prev
							c.mu.Unlock()
							if changed {
								c.SavePreferences()
							}
						},
					},
					{
						ID:          "video-muted",
						Title:       "Mute videos by default",
						Description: "Start video playback muted until unmuted in the Viewer transport bar.",
						Keywords:    []string{"video_muted", "mute", "audio", "sound", "video"},
						Build: func(ctx *ui.Context) {
							c.mu.Lock()
							prev := c.videoMuted
							components.Switch(ctx, &c.videoMuted, "Mute videos by default", components.SwitchOptions{HideLabel: true}).Disabled(!writable)
							changed := writable && c.videoMuted != prev
							c.mu.Unlock()
							if changed {
								c.SavePreferences()
							}
						},
					},
					{
						ID:          "default-sort",
						Title:       "Default catalog sort",
						Description: "Initial sort field and direction when opening a drive's Catalog.",
						Keywords:    []string{"default_sort", "default_sort_order", "sort", "order", "date", "name", "size"},
						Build: func(ctx *ui.Context) {
							ui.Row(ctx).AlignItems(ui.Center).Gap(8).Children(func() {
								c.mu.Lock()
								prevField, prevOrder := c.sortChoice, c.sortOrderChoice
								stringSelect(ctx, "Sort field", &c.sortChoice, sortFieldChoices, !writable, 100)
								stringSelect(ctx, "Sort order", &c.sortOrderChoice, sortOrderChoices, !writable, 128)
								changed := writable && (c.sortChoice != prevField || c.sortOrderChoice != prevOrder)
								c.mu.Unlock()
								if changed {
									c.SavePreferences()
								}
							})
						},
					},
				},
			},
		},
	}
}

func (c *Controller) backupsCategory(snap Snapshot) components.SettingsCategory {
	hasDrive := snap.Drive != nil
	writable := hasDrive && !snap.ReadOnly

	return components.SettingsCategory{
		ID:          CategoryBackups,
		Title:       "Backups",
		Section:     "Library",
		Description: "Online VACUUM INTO snapshots, integrity checks, and safe restore.",
		Icon:        lucide.Database(),
		Groups: []components.SettingsGroup{
			{
				ID:    "db-health",
				Title: "Database Health",
				Actions: func(ctx *ui.Context) {
					components.Button(ctx, "Refresh", components.ButtonGhost).
						Disabled(!hasDrive || snap.BackupBusy).
						OnClick(c.RefreshBackups)
				},
				Items: []components.SettingsItem{
					{
						ID:          "db-status",
						Title:       "Portable Catalog",
						Description: "SQLite path, size, and PRAGMA integrity_check status.",
						Keywords:    []string{"database", "sqlite", "integrity", "health", "vacuum", "backup"},
						Content: func(ctx *ui.Context) {
							c.buildDBHealthCard(ctx, snap, hasDrive, writable)
						},
					},
				},
			},
			{
				ID:    "snapshots",
				Title: "Snapshots",
				Items: []components.SettingsItem{
					{
						ID:          "snapshot-list",
						Title:       "Local Backup History",
						Description: "Snapshots stored in .painless/backups/ on the active drive.",
						Keywords:    []string{"snapshots", "restore", "history", "backup"},
						Content: func(ctx *ui.Context) {
							c.buildSnapshotList(ctx, snap, hasDrive, writable)
						},
					},
				},
			},
		},
	}
}

func (c *Controller) buildDBHealthCard(ctx *ui.Context, snap Snapshot, hasDrive, writable bool) {
	t := ctx.Theme()
	dbPath := "No drive selected"
	var dbSize int64
	if hasDrive && c.opts.Backups != nil {
		if p := c.opts.Backups.DBPath(); p != "" {
			dbPath = p
		}
		dbSize = c.opts.Backups.DBSizeBytes()
	}

	ui.Column(ctx).FillWidth().Padding(14).Radius(10).Background(t.Surface).Border(1, t.Border).Gap(10).Children(func() {
		ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			components.Icon(ctx, lucide.Database).Size(16, 16).TextColor(t.Accent)
			components.Text(ctx, dbPath).FontSize(12).FontWeight(600).TextColor(t.Text).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
			if snap.IntegrityChecked {
				if snap.IntegrityOK {
					components.Badge(ctx, "Integrity OK", components.BadgeOptions{Tone: components.BadgeSuccess})
				} else {
					components.Badge(ctx, "Integrity Issue", components.BadgeOptions{Tone: components.BadgeDanger})
				}
			} else {
				components.Badge(ctx, "Not checked", components.BadgeOptions{Tone: components.BadgeNeutral})
			}
		})
		components.Text(ctx, fmt.Sprintf("Size: %s", format.Bytes(uint64(max(dbSize, 0))))).FontSize(11).TextColor(t.TextMuted)
		if snap.IntegrityChecked && snap.IntegrityReport != "" && !snap.IntegrityOK {
			components.Text(ctx, snap.IntegrityReport).FontSize(11).TextColor(t.Danger)
		}
		if snap.BackupErr != "" {
			components.Text(ctx, snap.BackupErr).FontSize(11).TextColor(t.Danger)
		}
		ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			components.Button(ctx, "Check Integrity", components.ButtonOutline).
				Disabled(!hasDrive || snap.BackupBusy).
				OnClick(c.RunIntegrityCheck)
			components.Button(ctx, "Create Backup", components.ButtonPrimary).
				Disabled(!writable || snap.BackupBusy).
				OnClick(c.CreateBackup)
			if snap.BackupBusy {
				components.Text(ctx, "Working…").FontSize(11).TextColor(t.TextMuted)
			}
		})
	})
}

func (c *Controller) buildSnapshotList(ctx *ui.Context, snap Snapshot, hasDrive, writable bool) {
	t := ctx.Theme()
	if !hasDrive {
		components.Text(ctx, "Select a drive to view or create local database snapshots.").FontSize(12).TextColor(t.TextMuted)
		return
	}
	if len(snap.Backups) == 0 {
		components.Text(ctx, "No backups yet. Click Create Backup to take an online VACUUM INTO snapshot.").FontSize(12).TextColor(t.TextMuted)
		return
	}
	ui.Column(ctx).FillWidth().Gap(8).Children(func() {
		for _, b := range snap.Backups {
			b := b
			ctx.Key("bkp:" + b.Path)
			ui.Row(ctx).FillWidth().Padding(10, 12).Radius(8).Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Gap(10).Children(func() {
				components.Icon(ctx, lucide.ShieldCheck).Size(15, 15).TextColor(t.TextMuted)
				ui.Column(ctx).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					components.Text(ctx, b.Name).FontSize(12).FontWeight(600).TextColor(t.Text).SingleLine().Ellipsis("…")
					components.Text(ctx, fmt.Sprintf("%s · %s", format.Bytes(uint64(max(b.SizeBytes, 0))), b.CreatedAt.Local().Format("2006-01-02 15:04:05"))).
						FontSize(11).TextColor(t.TextMuted)
				})
				components.Button(ctx, "Restore", components.ButtonOutline).
					Disabled(!writable || snap.BackupBusy).
					Label("Restore " + b.Name).
					OnClick(func() { c.OpenRestoreDialog(b) })
			})
		}
	})
}

func (c *Controller) buildRestoreDialog(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()
	components.Dialog(ctx, &c.restoreOpen, components.DialogOptions{Label: "Restore Database Backup"}, func(panel ui.Element) {
		panel.Width(440).Padding(20).Gap(14)
		name := ""
		if snap.RestoreTarget != nil {
			name = snap.RestoreTarget.Name
		}
		components.Text(ctx, "Restore Backup").FontSize(16).Bold().TextColor(t.Text)
		components.Text(ctx, fmt.Sprintf("Restore %q as the active catalog database? Painless verifies snapshot integrity first, keeps a .pre-restore safety copy, stops background workers, and reopens every screen cleanly.", name)).
			FontSize(12).TextColor(t.TextMuted)
		ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Spacer(ctx)
			components.Button(ctx, "Cancel", components.ButtonOutline).OnClick(c.CloseRestoreDialog)
			h := components.HoldToConfirm(ctx, &c.restoreConfirmed, "Hold to Restore", components.HoldToConfirmOptions{
				ConfirmedLabel: "Restoring…",
				Tone:           components.HoldDanger,
			})
			if h.Changed() && c.restoreConfirmed {
				c.ConfirmRestore()
			}
		})
	})
}

func (c *Controller) logsCategory() components.SettingsCategory {
	return components.SettingsCategory{
		ID:          CategoryLogs,
		Title:       "Logs",
		Section:     "Library",
		Description: "Live ring-buffer system diagnostics with search, filtering, and export.",
		Icon:        lucide.ScrollText(),
		Groups: []components.SettingsGroup{
			{
				ID:    "console",
				Title: "System Console",
				Items: []components.SettingsItem{
					{
						ID:          "log-viewer",
						Title:       "Live Logs",
						Description: "Search, filter by severity level, clear, or export logs as plain text.",
						Keywords:    []string{"logs", "console", "debug", "info", "warn", "error", "export", "diagnostics"},
						Content: func(ctx *ui.Context) {
							c.buildLogsConsole(ctx)
						},
					},
				},
			},
		},
	}
}

func (c *Controller) buildLogsConsole(ctx *ui.Context) {
	t := ctx.Theme()
	entries := c.FilteredLogs()

	ui.Column(ctx).FillWidth().Gap(10).Children(func() {
		ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			ui.Box(ctx).Grow(1).Shrink(1).MinWidth(180).Children(func() {
				c.mu.Lock()
				components.TextBox(ctx, &c.logQuery, components.TextBoxOptions{
					LeadingIcon: lucide.Search(),
				}).FillWidth().Label("Filter logs").Placeholder("Search source or message…")
				c.mu.Unlock()
			})
			c.mu.Lock()
			stringSelect(ctx, "Minimum log level", &c.logLevelLabel, logLevelChoices, false, 96)
			components.Switch(ctx, &c.logAutoScroll, "Auto-scroll")
			c.mu.Unlock()
			components.Button(ctx, "Export…", components.ButtonOutline).
				Disabled(len(entries) == 0).
				OnClick(c.ExportLogs)
			components.Button(ctx, "Clear", components.ButtonGhost).
				Disabled(len(entries) == 0).
				OnClick(c.ClearLogs)
		})

		ui.Column(ctx).FillWidth().Height(320).Radius(8).Background(t.Surface).Border(1, t.Border).Clip().Children(func() {
			if len(entries) == 0 {
				ui.Box(ctx).Fill().Center().Children(func() {
					components.Text(ctx, "No matching log entries").FontSize(12).TextColor(t.TextMuted)
				})
				return
			}
			components.ScrollView(ctx, components.ScrollViewOptions{}).Fill().Children(func() {
				ui.Column(ctx).FillWidth().Padding(8).Gap(4).Children(func() {
					for i, e := range entries {
						ctx.Key(fmt.Sprintf("log-%d-%d", e.Time.UnixNano(), i))
						ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							components.Text(ctx, e.Time.Local().Format("15:04:05")).FontSize(10).TextColor(t.TextMuted).Shrink(0)
							components.Badge(ctx, string(e.Level), components.BadgeOptions{Tone: logBadgeTone(e.Level)})
							if e.Source != "" {
								components.Text(ctx, "["+e.Source+"]").FontSize(10).TextColor(t.TextMuted).Shrink(0)
							}
							components.Text(ctx, e.Message).FontSize(11).TextColor(t.Text).Grow(1).Shrink(1).MinWidth(0)
						})
					}
				})
			})
		})
	})
}

func stringSelect(ctx *ui.Context, label string, selected *string, choices []string, disabled bool, width float32) {
	ctx.Key("select:" + label)
	ui.Box(ctx).Width(width).Shrink(0).Children(func() {
		sel := components.Select(ctx, selected)
		sel.Trigger.FillWidth().Label(label).Disabled(disabled).Children(func() {
			components.Text(ctx, *selected).SingleLine().Ellipsis("…")
		})
		sel.Popup(func(panel ui.Element) {
			panel.MinWidth(width)
			for _, choice := range choices {
				choice := choice
				item := sel.Item(choice)
				item.Children(func() {
					components.Text(ctx, choice).SingleLine()
				})
			}
		})
	})
}

func logBadgeTone(level domain.LogLevel) components.BadgeTone {
	switch level {
	case domain.LogLevelError:
		return components.BadgeDanger
	case domain.LogLevelWarn:
		return components.BadgeWarning
	case domain.LogLevelInfo:
		return components.BadgeAccent
	default:
		return components.BadgeNeutral
	}
}
