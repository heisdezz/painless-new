package drives

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/domain"
	"painless-new/internal/ui/components/emptystate"
	"painless-new/internal/ui/components/storagegauge"
)

// PickerOptions supplies state and callbacks for the Drive Picker screen.
type PickerOptions struct {
	Drives     []domain.DriveInfo
	ActiveID   string
	Refreshing bool
	TopInset   float32
	OnSelect   func(domain.DriveInfo)
	OnRefresh  func()
}

// PickerView renders the Drive Onboarding picker using Onevra controls.
// It shows detected external, network, and internal drives with capacity gauges
// and portable library badges, or an EmptyState when none are mounted.
func PickerView(c *ui.Context, opts PickerOptions) {
	t := c.Theme()
	topPad := max(float32(24), opts.TopInset+16)

	components.ScrollView(c, components.ScrollViewOptions{}).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(topPad, 28, 36, 28).Gap(20).Children(func() {
			// Header row
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
					components.Text(c, "Select a Drive").FontSize(22).Bold().TextColor(t.Text)
					components.Text(c, "Choose an external drive or volume. Your library database and thumbnails stay right on the drive.").
						FontSize(13).
						TextColor(t.TextMuted)
				})
				refreshLabel := "Refresh Drives"
				if opts.Refreshing {
					refreshLabel = "Refreshing…"
				}
				btn := components.Button(c, refreshLabel, components.ButtonOutline).Disabled(opts.Refreshing)
				if opts.OnRefresh != nil {
					btn.OnClick(opts.OnRefresh)
				}
			})

			if len(opts.Drives) == 0 {
				ui.Box(c).FillWidth().Height(360).Children(func() {
					emptystate.EmptyState(c, emptystate.Options{
						Icon:        lucide.HardDrive,
						Title:       "No drives detected",
						Description: "Plug in a USB drive, external SSD, or SD card. Painless watches mount changes automatically every 3 seconds.",
						ActionLabel: "Refresh Drives",
						OnAction:    opts.OnRefresh,
					})
				})
				return
			}

			// External drives first, then other volumes.
			var external, other []domain.DriveInfo
			for _, d := range opts.Drives {
				if d.Type == domain.DriveTypeExternal {
					external = append(external, d)
				} else {
					other = append(other, d)
				}
			}

			if len(external) > 0 {
				driveSection(c, "EXTERNAL DRIVES", external, opts)
			}
			if len(other) > 0 {
				label := "OTHER VOLUMES"
				if len(external) == 0 {
					label = "DETECTED VOLUMES"
				}
				driveSection(c, label, other, opts)
			}
		})
	})
}

func driveSection(c *ui.Context, heading string, list []domain.DriveInfo, opts PickerOptions) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		components.Text(c, heading).FontSize(10).Bold().TextColor(t.TextMuted)
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			for _, d := range list {
				d := d
				c.Key(d.ID)
				driveCard(c, d, d.ID == opts.ActiveID, opts.OnSelect)
			}
		})
	})
}

func driveCard(c *ui.Context, d domain.DriveInfo, active bool, onSelect func(domain.DriveInfo)) {
	t := c.Theme()
	card := ui.ButtonBase(c).
		FillWidth().
		Padding(16).
		Radius(12).
		Label(fmt.Sprintf("Open drive %s at %s", d.Name, d.Path))

	bg := t.Surface
	borderColor := t.Border
	if active {
		borderColor = t.Accent
		bg = t.SurfaceHover
	} else if card.Pressed() {
		bg = t.SurfacePressed
	} else if card.Hovered() {
		bg = t.SurfaceHover
	}
	card.Background(bg).Border(1, borderColor)

	if onSelect != nil {
		card.OnClick(func() { onSelect(d) })
	}

	card.Children(func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Box(c).
					Size(42, 42).
					Center().
					Radius(10).
					Background(t.Background).
					Border(1, t.Border).
					Shrink(0).
					Children(func() {
						components.Icon(c, driveIcon(d.Type)).Size(20, 20).TextColor(t.Accent)
					})
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						components.Text(c, d.Name).FontSize(14).Bold().TextColor(t.Text).SingleLine().Ellipsis("…")
						if d.HasLibrary {
							components.Badge(c, "Library", components.BadgeOptions{Tone: components.BadgeSuccess})
						}
						if d.ReadOnly {
							components.Badge(c, "Read-Only", components.BadgeOptions{Tone: components.BadgeWarning})
						}
						if d.Type == domain.DriveTypeExternal {
							components.Badge(c, "External", components.BadgeOptions{Tone: components.BadgeNeutral})
						} else if d.Type == domain.DriveTypeNetwork {
							components.Badge(c, "Network", components.BadgeOptions{Tone: components.BadgeNeutral})
						}
					})
					fsLabel := strings.ToUpper(d.FileSystem)
					if fsLabel == "" {
						fsLabel = "UNKNOWN"
					}
					components.Text(c, fmt.Sprintf("%s · %s", d.Path, fsLabel)).
						FontSize(12).
						TextColor(t.TextMuted).
						SingleLine().
						Ellipsis("…")
				})
				components.Text(c, openLabel(active)).
					FontSize(12).
					FontWeight(600).
					TextColor(t.Accent)
			})

			storagegauge.StorageGauge(c, storagegauge.Options{
				UsedBytes:   d.UsedBytes(),
				TotalBytes:  d.TotalBytes,
				UsedPercent: d.UsedPercentage,
			})
		})
	})
}

func driveIcon(dt domain.DriveType) func() *ui.SVG {
	switch dt {
	case domain.DriveTypeNetwork:
		return lucide.Server
	default:
		return lucide.HardDrive
	}
}

func openLabel(active bool) string {
	if active {
		return "Active"
	}
	return "Open →"
}
