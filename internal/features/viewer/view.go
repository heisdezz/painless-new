package viewer

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/components/gesture"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/domain"
	"painless-new/internal/ui/components/inspectorrail"
)

var stageBlack = ui.Hex("#000000")

// View renders the full-bleed theater stage: unboxed 52px top bar, black
// stage (photo zoom/pan or native video + transport), and shortcuts.
// topInset clears the Onevra sidebar shell header overlay.
func (c *Controller) View(ctx *ui.Context, topInset float32) {
	snap := c.Snapshot()
	ctx.OnWindowShortcut(0, ui.KeyLeft, c.Prev)
	ctx.OnWindowShortcut(0, ui.KeyRight, c.Next)
	ctx.OnWindowShortcut(0, ui.KeyEscape, c.CloseViewer)
	ctx.OnWindowShortcut(0, ui.KeyI, c.ToggleInspector)
	ctx.OnWindowShortcut(0, ui.KeySpace, func() {
		if snap.Player != nil {
			c.TogglePlay()
		}
	})

	ui.Column(ctx).Fill().Background(stageBlack).Children(func() {
		c.buildTopBar(ctx, snap, topInset)
		ui.Box(ctx).FillWidth().Grow(1).Shrink(1).MinHeight(0).Background(stageBlack).Children(func() {
			c.buildStage(ctx, snap)
		})
		if snap.Item.Kind() == domain.MediaKindVideo && snap.Player != nil {
			c.buildTransport(ctx, snap)
		}
	})
}

func (c *Controller) buildTopBar(ctx *ui.Context, snap Snapshot, topInset float32) {
	topPad := max(float32(4), topInset)
	name := ""
	favLabel := "Favorite"
	if snap.HasItem {
		name = snap.Item.Name()
		if snap.Item.IsFavorite {
			favLabel = "Unfavorite"
		}
	}
	ui.Row(ctx).FillWidth().Height(52+topPad).Padding(topPad, 12, 4, 12).AlignItems(ui.Center).Gap(8).Children(func() {
		back := components.IconButton(ctx, lucide.ArrowLeft(), "Back", components.IconButtonPlain)
		back.OnClick(c.CloseViewer)
		components.Text(ctx, name).FontSize(13).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
		if snap.Counter != "" {
			components.Text(ctx, snap.Counter).FontSize(12).TextColor(ui.RGB(255, 255, 255))
		}
		prev := components.IconButton(ctx, lucide.ChevronLeft(), "Previous", components.IconButtonPlain)
		prev.Disabled(snap.Index <= 0)
		prev.OnClick(c.Prev)
		next := components.IconButton(ctx, lucide.ChevronRight(), "Next", components.IconButtonPlain)
		next.Disabled(snap.Total == 0 || snap.Index >= snap.Total-1)
		next.OnClick(c.Next)
		if snap.HasItem {
			fav := components.IconButton(ctx, lucide.Heart(), favLabel, components.IconButtonPlain)
			fav.OnClick(c.ToggleFavorite)
		}
		insp := components.IconButton(ctx, lucide.PanelRight(), "Toggle inspector", components.IconButtonPlain)
		insp.OnClick(c.ToggleInspector)
		closeBtn := components.IconButton(ctx, lucide.X(), "Close viewer", components.IconButtonPlain)
		closeBtn.OnClick(c.CloseViewer)
	})
	_ = fmt.Sprintf
}

func (c *Controller) buildStage(ctx *ui.Context, snap Snapshot) {
	if !snap.HasItem {
		centerText(ctx, "No media selected")
		return
	}
	if snap.Error != "" {
		c.buildError(ctx, snap)
		return
	}
	if snap.Loading {
		ui.Box(ctx).Fill().Center().Children(func() {
			ui.Column(ctx).AlignItems(ui.Center).Gap(10).Children(func() {
				components.Spinner(ctx, components.SpinnerRing).Label("Loading media")
				components.Text(ctx, "Loading…").FontSize(13).TextColor(ui.RGB(255, 255, 255))
			})
		})
		return
	}
	switch snap.Item.Kind() {
	case domain.MediaKindVideo:
		if snap.Player != nil {
			if snap.Player.Buffering() || !snap.Player.Ready() {
				ui.Box(ctx).Fill().Children(func() {
					ui.Video(ctx, snap.Player).Fill().Fit(ui.Contain)
					ui.Box(ctx).Absolute().Center().Children(func() {
						components.Spinner(ctx, components.SpinnerRing).Label("Loading video")
					})
				})
				return
			}
			ui.Video(ctx, snap.Player).Label("Video stage").Fill().Fit(ui.Contain)
			return
		}
		centerText(ctx, "Loading…")
	case domain.MediaKindImage:
		if snap.Image == nil {
			centerText(ctx, "Loading…")
			return
		}
		ctx.Key("viewer-stage")
		stage := ui.Box(ctx).Fill().Background(stageBlack).Clip().Label("Photo stage")
		stage.Children(func() {
			imgEl := ui.Image(ctx, snap.Image).Fill().Fit(ui.Contain)
			if snap.Zoom.Scale != 1 || snap.Zoom.PanX != 0 || snap.Zoom.PanY != 0 {
				s := float32(snap.Zoom.Scale)
				imgEl = imgEl.Transform(ui.Translation(snap.Zoom.PanX, snap.Zoom.PanY).Then(ui.Scaling(s, s)))
			}
			_ = imgEl
		})
		c.nav.Handle(ctx, stage, func(ev gesture.Event) {
			c.ApplyGesture(ev)
		}, func(ev ui.InputEvent) bool {
			return false
		})
		if stage.DoubleClicked() {
			c.mu.Lock()
			c.zoom = ZoomState{Scale: 1}
			c.mu.Unlock()
			c.emitChange()
		}
		if dx, dy, held := stage.Dragged(); held {
			c.mu.Lock()
			c.zoom.PanBy(dx, dy)
			c.mu.Unlock()
		}
	default:
		centerText(ctx, "Unsupported media type")
	}
}

func (c *Controller) buildError(ctx *ui.Context, snap Snapshot) {
	ui.Box(ctx).Fill().Center().Padding(24).Children(func() {
		ui.Column(ctx).AlignItems(ui.Center).Gap(12).MaxWidth(480).Children(func() {
			components.Icon(ctx, lucide.TriangleAlert()).Size(32, 32).TextColor(ui.RGB(255, 255, 255))
			components.Text(ctx, snap.Error).FontSize(14).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).TextAlign(ui.Center)
			if snap.MissingPath != "" {
				components.Text(ctx, snap.MissingPath).FontSize(12).TextColor(ui.RGB(200, 200, 200)).TextAlign(ui.Center)
			}
			ui.Row(ctx).Gap(8).AlignItems(ui.Center).Children(func() {
				ret := components.Button(ctx, "Return", components.ButtonSecondary)
				ret.OnClick(c.CloseViewer)
				if c.OnRescan != nil {
					rescan := components.Button(ctx, "Rescan", components.ButtonPrimary)
					rescan.OnClick(c.OnRescan)
				}
			})
		})
	})
}

func (c *Controller) buildTransport(ctx *ui.Context, snap Snapshot) {
	p := snap.Player
	dur := p.Duration().Seconds()
	if dur <= 0 && snap.Item.DurationSeconds != nil {
		dur = float64(*snap.Item.DurationSeconds)
	}
	if dur <= 0 && snap.Meta.DurationSeconds != nil {
		dur = *snap.Meta.DurationSeconds
	}
	pos := p.Position().Seconds()
	playing := p.Playing()

	c.mu.Lock()
	c.seek = pos
	seekPtr := &c.seek
	volPtr := &c.volume
	c.mu.Unlock()
	hi := dur
	if hi <= 0 {
		hi = 1
	}
	*seekPtr = min(*seekPtr, hi)

	ui.Row(ctx).FillWidth().Height(52).Padding(6, 12, 6, 12).AlignItems(ui.Center).Gap(10).Background(stageBlack).Children(func() {
		icon := lucide.Play()
		label := "Play"
		if playing {
			icon = lucide.Pause()
			label = "Pause"
		}
		playBtn := components.IconButton(ctx, icon, label, components.IconButtonPlain)
		playBtn.OnClick(c.TogglePlay)

		components.Text(ctx, fmt.Sprintf("%s / %s", Clock(pos), Clock(dur))).
			FontSize(12).TextColor(ui.RGB(255, 255, 255)).Shrink(0)

		ctx.Key("viewer-seek")
		seek := components.Slider(ctx, seekPtr, 0, hi)
		seek.Label("Seek").Grow(1).Shrink(1).MinWidth(0)
		if seek.Changed() {
			c.Seek(*seekPtr)
		}

		volIcon := lucide.Volume2()
		volLabel := "Mute"
		if snap.Muted {
			volIcon = lucide.VolumeX()
			volLabel = "Unmute"
		}
		muteBtn := components.IconButton(ctx, volIcon, volLabel, components.IconButtonPlain)
		muteBtn.OnClick(func() { c.SetMuted(!snap.Muted) })

		ctx.Key("viewer-volume")
		vol := components.Slider(ctx, volPtr, 0, 1)
		vol.Label("Volume").Width(90).Shrink(0)
		if vol.Changed() {
			c.SetVolume(*volPtr)
		}
	})
	_ = time.Second
}

func centerText(ctx *ui.Context, text string) {
	ui.Box(ctx).Fill().Center().Children(func() {
		components.Text(ctx, text).FontSize(13).TextColor(ui.RGB(255, 255, 255))
	})
}

// InspectorView renders the EXIF rail for the current item (shell Right slot
// and headless right column). Clipboard writes happen here via the context.
func (c *Controller) InspectorView(ctx *ui.Context) {
	snap := c.Snapshot()
	if !snap.HasItem {
		centerText(ctx, "No media selected")
		return
	}
	tags := slices.Clone(snap.Tags)
	item := snap.Item
	meta := snap.Meta
	ctx.Key("viewer-inspector")
	inspectorrail.InspectorRail(ctx, inspectorrail.Options{
		Item:     item,
		Meta:     meta,
		Tags:     &tags,
		ReadOnly: snap.ReadOnly,
		OnTagsChanged: func(names []string) {
			c.SaveTags(names)
		},
		OnCopyHash: func() {
			if item.FileHash != "" {
				ctx.WriteClipboard(item.FileHash)
				c.notify("SHA-256 copied", components.ToastSuccess)
			}
		},
		OnCopyGPS: func() {
			if gps := inspectorrail.GPSString(meta); gps != "" {
				ctx.WriteClipboard(gps)
				c.notify("GPS coordinates copied", components.ToastSuccess)
			}
		},
	})
}
