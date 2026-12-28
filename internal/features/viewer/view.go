package viewer

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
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
	ctx.OnWindowShortcut(0, ui.KeyEqual, c.ZoomIn)
	ctx.OnWindowShortcut(0, ui.KeyMinus, c.ZoomOut)
	ctx.OnWindowShortcut(0, ui.Key0, c.ResetZoom)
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
		zoomOut := components.IconButton(ctx, lucide.ZoomOut(), "Zoom out", components.IconButtonPlain)
		zoomOut.Disabled(snap.Zoom.Scale <= 1)
		zoomOut.OnClick(c.ZoomOut)
		if snap.Zoom.Scale > 1 {
			components.Text(ctx, fmt.Sprintf("%d%%", int(snap.Zoom.Scale*100+0.5))).FontSize(12).TextColor(ui.RGB(255, 255, 255)).Shrink(0)
		}
		zoomIn := components.IconButton(ctx, lucide.ZoomIn(), "Zoom in", components.IconButtonPlain)
		zoomIn.Disabled(snap.Zoom.Scale >= 8)
		zoomIn.OnClick(c.ZoomIn)
		reset := components.IconButton(ctx, lucide.Maximize(), "Reset view", components.IconButtonPlain)
		reset.Disabled(snap.Zoom.Scale <= 1 && snap.Zoom.PanX == 0 && snap.Zoom.PanY == 0)
		reset.OnClick(c.ResetZoom)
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
		if snap.Player == nil {
			centerText(ctx, "Loading…")
			return
		}
		player := snap.Player
		c.zoomableStage(ctx, snap, "Video stage", func(disp ZoomState) {
			vid := ui.Video(ctx, player).Fill().Fit(ui.Contain).IgnoreInput(true).TransformOrigin(0, 0)
			if zoomed(disp) {
				vid = vid.Transform(zoomTransform(disp))
			}
			_ = vid
			if player.Buffering() || !player.Ready() {
				loadingOverlay(ctx)
			}
		})
	case domain.MediaKindImage:
		if snap.Image == nil {
			centerText(ctx, "Loading…")
			return
		}
		img := snap.Image
		c.zoomableStage(ctx, snap, "Photo stage", func(disp ZoomState) {
			im := ui.Image(ctx, img).Fill().Fit(ui.Contain).IgnoreInput(true).TransformOrigin(0, 0)
			if zoomed(disp) {
				im = im.Transform(zoomTransform(disp))
			}
			_ = im
		})
	default:
		centerText(ctx, "Unsupported media type")
	}
}

// loadingOverlay centers a spinner + label over the stage while a video
// loads its first frame. It must Fill the (absolute) stage area for
// Center to center within the stage — an Absolute box without Fill sizes
// to its content and pins to the stage's top-left corner.
func loadingOverlay(ctx *ui.Context) {
	ui.Box(ctx).Absolute().Fill().Center().PassThrough().Children(func() {
		ui.Column(ctx).AlignItems(ui.Center).Gap(10).Children(func() {
			components.Spinner(ctx, components.SpinnerRing).Label("Loading video")
			components.Text(ctx, "Loading…").FontSize(13).TextColor(ui.RGB(255, 255, 255))
		})
	})
}

// zoomed reports whether the stage is away from fit.
func zoomed(z ZoomState) bool { return z.Scale != 1 || z.PanX != 0 || z.PanY != 0 }

// zoomTransform maps retained zoom state to a visual transform: scale
// around the stage center first, then translate by the pan offset, so
// screen = scale*point + pan. The zero transform means fit (identity).
func zoomTransform(z ZoomState) ui.Transform {
	if z.Scale == 1 && z.PanX == 0 && z.PanY == 0 {
		return ui.Transform{}
	}
	s := float32(z.Scale)
	if s == 0 {
		s = 1
	}
	return ui.Scaling(s, s).Then(ui.Translation(z.PanX, z.PanY))
}

var zoomButtonAnim = ui.Animation{
	Duration: 160 * time.Millisecond,
	Ease:     ui.CubicBezier(0.22, 1, 0.36, 1),
}

// zoomableStage renders a clipped black stage: content gets the unified
// wheel/pinch/touchpad/drag/double-click handler, grab cursors while
// zoomed, and a display transform that snaps for gesture/drag changes but
// animates (160ms) for button/key/double-click zooms — matching the
// reference viewer's smoothness model. Media is TransformOrigin(0,0) so
// pan + zoom*p anchoring is exact without needing the stage size.
func (c *Controller) zoomableStage(ctx *ui.Context, snap Snapshot, label string, fill func(ZoomState)) {
	ctx.Key("viewer-stage-" + label)
	cursor := ui.CursorDefault
	if snap.Panning {
		cursor = ui.CursorGrabbing
	} else if snap.Zoom.Scale > 1 {
		cursor = ui.CursorGrab
	}
	stage := ui.Box(ctx).Fill().Background(stageBlack).Clip().Label(label).Cursor(cursor)
	stage.Draw(func(_ *ui.Painter, r ui.Rect) {
		c.mu.Lock()
		c.stageW, c.stageH = r.W, r.H
		c.mu.Unlock()
	})
	stage.HandleInput(c.handleStageInput)

	disp := snap.Zoom
	if snap.Zoom.Scale != 1 || snap.Zoom.PanX != 0 || snap.Zoom.PanY != 0 {
		if c.consumeSnap() {
			disp.Scale = float64(stage.Jump("viewer-zoom", float32(snap.Zoom.Scale)))
			disp.PanX = stage.Jump("viewer-panx", snap.Zoom.PanX)
			disp.PanY = stage.Jump("viewer-pany", snap.Zoom.PanY)
		} else {
			disp.Scale = float64(stage.AnimateTo("viewer-zoom", float32(snap.Zoom.Scale), zoomButtonAnim))
			disp.PanX = stage.AnimateTo("viewer-panx", snap.Zoom.PanX, zoomButtonAnim)
			disp.PanY = stage.AnimateTo("viewer-pany", snap.Zoom.PanY, zoomButtonAnim)
		}
	} else {
		stage.Jump("viewer-zoom", 1)
		stage.Jump("viewer-panx", 0)
		stage.Jump("viewer-pany", 0)
	}
	stage.Children(func() { fill(disp) })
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
