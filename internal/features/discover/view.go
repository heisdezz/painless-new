package discover

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/ui/components/emptystate"
)

// View renders the full Discover & Staging screen inside the Onevra shell.
// View performs zero disk or SQLite I/O; all work runs in Controller workers.
func (c *Controller) View(ctx *ui.Context, topInset float32) {
	snap := c.Snapshot()
	if snap.Drive == nil {
		emptystate.EmptyState(ctx, emptystate.Options{
			Icon:        lucide.HardDrive,
			Title:       "No drive selected",
			Description: "Select a drive from Home to scan media and organize albums.",
		})
		return
	}

	topPad := max(float32(24), topInset+16)
	components.ScrollView(ctx, components.ScrollViewOptions{}).Fill().Children(func() {
		ui.Column(ctx).FillWidth().Padding(topPad, 28, 36, 28).Gap(16).Children(func() {
			c.buildHeader(ctx, snap)
			c.buildAlbumAndIgnoreCards(ctx, snap)
			c.buildScannerStatusCard(ctx, snap)
			c.buildStagingSection(ctx, snap)
		})
	})

	// Keep Onevra Dialog roots alive every frame for smooth enter/exit transitions.
	c.buildConfirmDialog(ctx, snap)
	c.buildRollbackDialog(ctx, snap)
	c.buildCompareDialog(ctx)
}

func (c *Controller) buildHeader(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()
	ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
		ui.Column(ctx).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			ui.Row(ctx).AlignItems(ui.Center).Gap(8).Children(func() {
				components.Text(ctx, "Discover & Staging").FontSize(22).Bold().TextColor(t.Text)
				if snap.ReadOnly {
					components.Badge(ctx, "Read-Only", components.BadgeOptions{Tone: components.BadgeWarning})
				}
			})
			components.Text(ctx, "Scan the drive for photos and videos, compare duplicates, and safely move files into album folders.").
				FontSize(13).
				TextColor(t.TextMuted)
		})

		running := snap.Progress.State == ScanRunning
		paused := snap.Progress.State == ScanPaused
		if running || paused {
			pauseLabel := "Pause"
			if paused {
				pauseLabel = "Resume"
			}
			components.Button(ctx, pauseLabel, components.ButtonOutline).OnClick(c.PauseOrResume)
			components.Button(ctx, "Stop Scan", components.ButtonSecondary).OnClick(c.StopScan)
		} else {
			components.Button(ctx, "Start Scan", components.ButtonPrimary).
				Disabled(snap.ReadOnly || snap.ExecRunning).
				OnClick(func() { c.StartScan(false) })
		}
	})
}

func (c *Controller) buildAlbumAndIgnoreCards(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()

	// Album folder card
	ui.Column(ctx).
		FillWidth().
		Padding(16).
		Radius(12).
		Background(t.Surface).
		Border(1, t.Border).
		Gap(10).
		Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				components.Icon(ctx, lucide.FolderOpen).Size(16, 16).TextColor(t.Accent)
				components.Text(ctx, "ALBUM FOLDER").FontSize(10).Bold().TextColor(t.TextMuted)
				ui.Spacer(ctx)
				components.Button(ctx, "Rescan Album Folder", components.ButtonOutline).
					Disabled(snap.ReadOnly || snap.Progress.State == ScanRunning || snap.ExecRunning).
					OnClick(func() { c.StartScan(true) })
			})
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Box(ctx).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					c.mu.Lock()
					box := components.TextBox(ctx, &c.albumInput, components.TextBoxOptions{
						ReadOnly:    snap.ReadOnly,
						LeadingIcon: lucide.Folder(),
					}).FillWidth().Label("Album folder path").Placeholder("albums")
					c.mu.Unlock()
					if box.Submitted() {
						c.SaveAlbumLocation()
					}
				})
				components.Button(ctx, "Browse…", components.ButtonOutline).
					Disabled(snap.ReadOnly || c.DirectoryPicker == nil).
					OnClick(c.PickAlbumFolder)
				components.Button(ctx, "Save Folder", components.ButtonSecondary).
					Disabled(snap.ReadOnly).
					OnClick(c.SaveAlbumLocation)
			})
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				components.Text(ctx, "Scan subfolder (optional):").FontSize(11).TextColor(t.TextMuted)
				ui.Box(ctx).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					c.mu.Lock()
					components.TextBox(ctx, &c.scanSubfolder, components.TextBoxOptions{
						ReadOnly: snap.ReadOnly,
					}).FillWidth().Label("Optional scan subfolder").Placeholder("Leave empty to scan entire drive")
					c.mu.Unlock()
				})
				components.Button(ctx, "Browse Subfolder…", components.ButtonOutline).
					Disabled(snap.ReadOnly || c.DirectoryPicker == nil).
					OnClick(c.PickScanSubfolder)
			})
		})

	// Ignorelist engine card
	ui.Column(ctx).
		FillWidth().
		Padding(16).
		Radius(12).
		Background(t.Surface).
		Border(1, t.Border).
		Gap(10).
		Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				components.Text(ctx, "IGNORE RULES").FontSize(10).Bold().TextColor(t.TextMuted)
				components.Badge(ctx, fmt.Sprintf("%d custom", len(snap.Config.IgnorePatterns)), components.BadgeOptions{Tone: components.BadgeNeutral})
				ui.Spacer(ctx)
				if len(snap.Config.IgnorePatterns) > 0 {
					components.Button(ctx, "Reset Rules", components.ButtonGhost).
						Disabled(snap.ReadOnly).
						OnClick(c.ResetIgnorePatterns)
				}
			})

			// Quick preset chips
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
				for _, preset := range PresetIgnorePatterns {
					preset := preset
					active := slices.ContainsFunc(snap.Config.IgnorePatterns, func(s string) bool {
						return strings.EqualFold(strings.TrimSpace(s), preset)
					})
					ctx.Key("preset:" + preset)
					variant := components.ButtonOutline
					label := "+ " + preset
					if active {
						variant = components.ButtonSecondary
						label = "✓ " + preset
					}
					components.Button(ctx, label, variant).
						Disabled(snap.ReadOnly).
						OnClick(func() { c.ToggleIgnorePreset(preset) })
				}
			})

			// Custom ignore input
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Box(ctx).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					c.mu.Lock()
					box := components.TextBox(ctx, &c.ignoreInput, components.TextBoxOptions{
						ReadOnly: snap.ReadOnly,
					}).FillWidth().Label("Custom ignore pattern").Placeholder("e.g. exports/ or *.tmp")
					c.mu.Unlock()
					if box.Submitted() {
						c.AddCustomIgnore()
					}
				})
				components.Button(ctx, "Add Rule", components.ButtonOutline).
					Disabled(snap.ReadOnly).
					OnClick(c.AddCustomIgnore)
				components.Button(ctx, "Ignore Folder…", components.ButtonOutline).
					Disabled(snap.ReadOnly || c.IgnorePathPicker == nil).
					OnClick(func() { c.PickIgnorePaths(true) })
				components.Button(ctx, "Ignore File…", components.ButtonOutline).
					Disabled(snap.ReadOnly || c.IgnorePathPicker == nil).
					OnClick(func() { c.PickIgnorePaths(false) })
			})

			// Active custom rules (removable)
			if len(snap.Config.IgnorePatterns) > 0 {
				ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
					components.Text(ctx, "Active:").FontSize(11).TextColor(t.TextMuted)
					for _, rule := range snap.Config.IgnorePatterns {
						rule := rule
						ctx.Key("rule:" + rule)
						components.Button(ctx, rule+" ×", components.ButtonSecondary).
							Disabled(snap.ReadOnly).
							Label("Remove ignore rule " + rule).
							OnClick(func() { c.RemoveIgnorePattern(rule) })
					}
				})
			}

			// Protected defaults
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
				components.Text(ctx, "Protected:").FontSize(11).TextColor(t.TextMuted)
				for _, rule := range ProtectedRuleLabels() {
					components.Badge(ctx, rule, components.BadgeOptions{Tone: components.BadgeNeutral})
				}
			})
		})
}

func (c *Controller) buildScannerStatusCard(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()
	p := snap.Progress

	tone := components.BadgeNeutral
	switch p.State {
	case ScanRunning:
		tone = components.BadgeAccent
	case ScanPaused:
		tone = components.BadgeWarning
	case ScanCompleted:
		tone = components.BadgeSuccess
	case ScanFailed:
		tone = components.BadgeDanger
	}

	ui.Column(ctx).
		FillWidth().
		Padding(16).
		Radius(12).
		Background(t.Surface).
		Border(1, t.Border).
		Gap(12).
		Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				components.Text(ctx, "SCANNER STATUS").FontSize(10).Bold().TextColor(t.TextMuted)
				components.Badge(ctx, string(p.State), components.BadgeOptions{Tone: tone})
				ui.Spacer(ctx)
				if p.Elapsed > 0 {
					components.Text(ctx, p.Elapsed.Round(100*time.Millisecond).String()).FontSize(11).TextColor(t.TextMuted)
				}
			})

			// Indeterminate bar while running/executing; solid full bar when completed.
			var barVal float64
			switch {
			case snap.ExecRunning && snap.ExecTotal > 0:
				barVal = float64(snap.ExecDone) / float64(snap.ExecTotal)
			case p.State == ScanRunning || snap.ExecRunning:
				barVal = -1
			case p.State == ScanCompleted:
				barVal = 1
			}
			components.Progress(ctx, barVal).Label("Scanner progress")

			ui.Row(ctx).FillWidth().Gap(20).Wrap().Children(func() {
				statItem(ctx, "Checked Files", fmt.Sprintf("%d", p.CheckedFiles))
				statItem(ctx, "New Discovered", fmt.Sprintf("%d", p.Discovered))
				statItem(ctx, "Inserted", fmt.Sprintf("%d", p.Inserted))
				statItem(ctx, "Duplicates", fmt.Sprintf("%d", p.Duplicates))
				statItem(ctx, "SQLite Cataloged", fmt.Sprintf("%d", snap.CatalogCount))
				if p.Errors > 0 {
					statItem(ctx, "Errors", fmt.Sprintf("%d", p.Errors))
				}
			})

			if p.CurrentPath != "" && p.State == ScanRunning {
				components.Text(ctx, p.CurrentPath).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
			}
			if p.LastError != "" && p.State == ScanFailed {
				components.Text(ctx, p.LastError).FontSize(12).TextColor(t.Danger)
			}
		})
}

func statItem(ctx *ui.Context, label, value string) {
	t := ctx.Theme()
	ui.Column(ctx).Gap(2).Children(func() {
		components.Text(ctx, label).FontSize(10).TextColor(t.TextMuted)
		components.Text(ctx, value).FontSize(16).FontWeight(600).TextColor(t.Text)
	})
}
