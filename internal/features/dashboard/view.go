package dashboard

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/components/chart"
	"github.com/oneo-me/onevra/source/components/treemap"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/domain"
	"painless-new/internal/lib/format"
	"painless-new/internal/ui/components/emptystate"
	"painless-new/internal/ui/components/storagegauge"
)

// View renders the active-drive dashboard inside the shell content area.
// topInset clears the Onevra sidebar header overlay.
func (c *Controller) View(ctx *ui.Context, topInset float32) {
	drive, cfg, stats := c.Snapshot()
	if drive == nil {
		return
	}
	t := ctx.Theme()
	topPad := max(float32(24), topInset+16)
	albumDir := cfg.AlbumDir(drive.Path)

	components.ScrollView(ctx, components.ScrollViewOptions{}).Fill().Children(func() {
		ui.Column(ctx).FillWidth().Padding(topPad, 28, 36, 28).Gap(20).Children(func() {
			// Header card
			ui.Column(ctx).FillWidth().Padding(20).Radius(14).Background(t.Surface).Border(1, t.Border).Gap(16).Children(func() {
				ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(14).Children(func() {
					ui.Box(ctx).Size(48, 48).Center().Radius(12).Background(t.Background).Border(1, t.Border).Children(func() {
						components.Icon(ctx, lucide.HardDrive).Size(24, 24).TextColor(t.Accent)
					})
					ui.Column(ctx).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
						ui.Row(ctx).AlignItems(ui.Center).Gap(8).Children(func() {
							components.Text(ctx, drive.Name).FontSize(20).Bold().TextColor(t.Text).SingleLine().Ellipsis("…")
							if drive.HasLibrary {
								components.Badge(ctx, "Library Found", components.BadgeOptions{Tone: components.BadgeSuccess})
							} else {
								components.Badge(ctx, "New Volume", components.BadgeOptions{Tone: components.BadgeNeutral})
							}
							if drive.ReadOnly {
								components.Badge(ctx, "Read-Only", components.BadgeOptions{Tone: components.BadgeWarning})
							}
						})
						components.Text(ctx, fmt.Sprintf("%s · %s", drive.Path, drive.FileSystem)).FontSize(12).TextColor(t.TextMuted)
						components.Text(ctx, fmt.Sprintf("Albums: %s", albumDir)).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
					})
					ui.Row(ctx).Gap(8).Children(func() {
						if c.OnRefresh != nil {
							b := components.Button(ctx, "Refresh", components.ButtonOutline)
							b.OnClick(c.OnRefresh)
						}
						if c.OnDisconnect != nil {
							b := components.Button(ctx, "Disconnect", components.ButtonSecondary)
							b.OnClick(c.OnDisconnect)
						}
					})
				})
				storagegauge.StorageGauge(ctx, storagegauge.Options{
					UsedBytes:   drive.UsedBytes(),
					TotalBytes:  drive.TotalBytes,
					UsedPercent: drive.UsedPercentage,
				})
			})

			if stats.IsEmpty() {
				if c.Loading() {
					ui.Row(ctx).FillWidth().Padding(32).Center().Gap(10).Children(func() {
						components.ProgressRing(ctx, -1).Label("Loading library stats")
						components.Text(ctx, "Loading library stats…").FontSize(13).TextColor(t.TextMuted)
					})
					return
				}
				emptyLibrary(ctx, drive, c)
				return
			}

			// Stat cards
			ctx.Key("dashboard-stats")
			ui.Row(ctx).FillWidth().Gap(12).Children(func() {
				statCard(ctx, "Media items", fmt.Sprintf("%d", stats.TotalItems), format.Bytes(uint64(max(stats.LibraryBytes, 0))))
				statCard(ctx, "Albums", fmt.Sprintf("%d", stats.TotalAlbums), "consolidated folders")
				statCard(ctx, "Tags", fmt.Sprintf("%d", stats.TotalTags), "labels")
				cfgLine := "thumbnails on"
				if !cfg.LoadThumbs {
					cfgLine = "thumbnails off"
				}
				statCard(ctx, "Drive config", cfg.AlbumLocation, cfgLine)
			})

			// Treemap (folder sizes) + kind donut breakdown
			ui.Column(ctx).FillWidth().Padding(16).Radius(12).Background(t.Surface).Border(1, t.Border).Gap(12).Children(func() {
				components.Text(ctx, "Storage by folder").FontSize(13).FontWeight(600).TextColor(t.Text)
				ctx.Key("dashboard-treemap")
				treemap.View(ctx, &c.treeState, TreeNodes(stats), treemap.Options{
					Label:       "Storage by folder",
					Description: "Library bytes grouped by top-level folder",
					Height:      240,
					FormatValue: func(v float64) string { return format.Bytes(uint64(v)) },
				})
			})

			ui.Column(ctx).FillWidth().Padding(16).Radius(12).Background(t.Surface).Border(1, t.Border).Gap(12).Children(func() {
				components.Text(ctx, "Media by kind").FontSize(13).FontWeight(600).TextColor(t.Text)
				ctx.Key("dashboard-kind-donut")
				chart.Donut(ctx, &c.chartState, KindSlices(stats), chart.Options{
					Label:       "Media by kind",
					Description: "Item count by image, video, audio, or other",
					FormatValue: func(v float64) string { return fmt.Sprintf("%.0f items", v) },
				})
				for _, b := range stats.ByKind {
					components.Text(ctx, fmt.Sprintf("%s: %d · %s", b.Kind, b.Count, format.Bytes(uint64(max(b.Bytes, 0))))).
						FontSize(11).TextColor(t.TextMuted)
				}
			})

			recentStrip(ctx, stats, c.OnOpenItem)
			recentAlbumsStrip(ctx, stats)
		})
	})
}

func emptyLibrary(ctx *ui.Context, drive *domain.DriveInfo, c *Controller) {
	desc := "This drive has a portable library but no media yet. Scanning arrives in the next slice — refresh after adding files, or disconnect and pick another drive."
	if drive.ReadOnly {
		desc = "Read-only drive with an empty (or new) library. Browsing is available; scanning and edits need a writable mount."
	}
	action := c.OnRefresh
	label := "Refresh"
	if c.OnDiscover != nil && !drive.ReadOnly {
		action = c.OnDiscover
		label = "Go to Discover"
	}
	emptystate.EmptyState(ctx, emptystate.Options{
		Icon:        lucide.Images,
		Title:       "Library connected — no media yet",
		Description: desc,
		ActionLabel: label,
		OnAction:    action,
	})
}

func statCard(ctx *ui.Context, label, value, sub string) {
	t := ctx.Theme()
	ui.Column(ctx).Grow(1).Shrink(1).MinWidth(0).Padding(14).Radius(12).Background(t.Surface).Border(1, t.Border).Gap(4).Children(func() {
		components.Text(ctx, label).FontSize(11).TextColor(t.TextMuted)
		components.Text(ctx, value).FontSize(18).Bold().TextColor(t.Text).SingleLine().Ellipsis("…")
		components.Text(ctx, sub).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
	})
}

func recentStrip(ctx *ui.Context, stats domain.LibraryStats, onOpen func(item domain.MediaItem, items []domain.MediaItem)) {
	if len(stats.Recent) == 0 {
		return
	}
	t := ctx.Theme()
	ui.Column(ctx).FillWidth().Padding(16).Radius(12).Background(t.Surface).Border(1, t.Border).Gap(8).Children(func() {
		components.Text(ctx, "Recent media").FontSize(13).FontWeight(600).TextColor(t.Text)
		for _, m := range stats.Recent {
			ctx.Key(fmt.Sprintf("recent-%d", m.ID))
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				components.Icon(ctx, kindIcon(m.Kind())).Size(16, 16).TextColor(t.Accent)
				ui.Column(ctx).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					components.Text(ctx, m.Name()).FontSize(12).FontWeight(600).TextColor(t.Text).SingleLine().Ellipsis("…")
					components.Text(ctx, m.CurrentRelativePath).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
				})
				components.Badge(ctx, string(m.Kind()), components.BadgeOptions{Tone: components.BadgeNeutral})
				components.Text(ctx, format.Bytes(uint64(max(m.FileSize, 0)))).FontSize(11).TextColor(t.TextMuted)
				if onOpen != nil {
					item := m
					items := stats.Recent
					openBtn := components.IconButton(ctx, lucide.Eye(), "Open "+item.Name(), components.IconButtonPlain)
					openBtn.OnClick(func() { onOpen(item, items) })
				}
			})
		}
	})
}

func recentAlbumsStrip(ctx *ui.Context, stats domain.LibraryStats) {
	if len(stats.RecentAlbums) == 0 {
		return
	}
	t := ctx.Theme()
	ui.Column(ctx).FillWidth().Padding(16).Radius(12).Background(t.Surface).Border(1, t.Border).Gap(8).Children(func() {
		components.Text(ctx, "Recent albums").FontSize(13).FontWeight(600).TextColor(t.Text)
		for _, a := range stats.RecentAlbums {
			ctx.Key(fmt.Sprintf("album-%d", a.ID))
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				components.Icon(ctx, lucide.FolderOpen).Size(16, 16).TextColor(t.Accent)
				components.Text(ctx, a.Name).FontSize(12).FontWeight(600).TextColor(t.Text).SingleLine().Ellipsis("…")
				ui.Spacer(ctx)
				components.Text(ctx, a.RelativePath).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
			})
		}
	})
}

func kindIcon(k domain.MediaKind) func() *ui.SVG {
	switch k {
	case domain.MediaKindVideo:
		return lucide.Clapperboard
	case domain.MediaKindAudio:
		return lucide.AudioLines
	case domain.MediaKindImage:
		return lucide.Image
	default:
		return lucide.File
	}
}
