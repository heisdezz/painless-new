// Package mediacard provides a presentational catalog tile displaying a media
// thumbnail or typed placeholder, favorite and duration badges, and file metadata.
package mediacard

import (
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/domain"
	"painless-new/internal/lib/format"
)

const (
	CardWidth     float32 = 168
	CardHeight    float32 = 188
	PreviewHeight float32 = 110
)

// ThumbState describes the preview state rendered inside a MediaCard.
type ThumbState int

const (
	ThumbNone ThumbState = iota
	ThumbPending
	ThumbReady
	ThumbFailed
)

// Options configures a presentational MediaCard tile.
type Options struct {
	Item     domain.MediaItem
	Thumb    ui.ImageSource
	State    ThumbState
	Selected bool
}

// MediaCard renders a presentational catalog tile for a single media item,
// showing its thumbnail (or loading/typed placeholder), optional favorite and
// video duration overlays, file name, formatted byte size, and media kind.
//
// The card does not attach click, double-click, or selection handlers and does
// not paint a selection background fill; callers (typically a Onevra GridView
// cell) own interaction, selection tinting, and stable identity via
// c.Key("media-card-<id>") before calling MediaCard. Nothing from *ui.Context
// or the returned ui.Element may be retained beyond the current build pass.
func MediaCard(c *ui.Context, opts Options) ui.Element {
	t := c.Theme()
	name := opts.Item.Name()
	borderWidth := float32(1)
	borderColor := t.Border
	if opts.Selected {
		borderWidth = 2
		borderColor = t.Accent
	}

	return ui.Column(c).
		Fill().
		Padding(10).
		Gap(8).
		Radius(12).
		Background(t.Surface).
		Border(borderWidth, borderColor).
		Label(name).
		Children(func() {
			ui.Box(c).
				FillWidth().
				Height(PreviewHeight).
				Radius(8).
				Background(t.Background).
				Clip().
				Center().
				Children(func() {
					renderPreview(c, opts, name)
					renderOverlays(c, opts)
				})
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				components.Text(c, name).
					FontSize(12).
					FontWeight(600).
					TextColor(t.Text).
					SingleLine().
					Ellipsis("…")
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					components.Text(c, format.Bytes(uint64(max(opts.Item.FileSize, 0)))).
						FontSize(11).
						TextColor(t.TextMuted).
						SingleLine()
					ui.Spacer(c)
					components.Text(c, string(opts.Item.Kind())).
						FontSize(11).
						TextColor(t.TextMuted).
						SingleLine()
				})
			})
		})
}

func renderPreview(c *ui.Context, opts Options, name string) {
	t := c.Theme()
	switch opts.State {
	case ThumbReady:
		if opts.Thumb != nil {
			components.Image(c, opts.Thumb).Fill().Fit(ui.Cover).Radius(8).Label(name)
			return
		}
	case ThumbPending:
		ui.Box(c).FillWidth().Padding(0, 10).Children(func() {
			components.Skeleton(c, components.SkeletonOptions{Lines: 2, Label: "Loading preview"})
		})
		return
	}
	components.Icon(c, kindIcon(opts.Item.Kind())).Size(28, 28).TextColor(t.TextMuted)
}

func renderOverlays(c *ui.Context, opts Options) {
	t := c.Theme()
	if opts.Item.IsFavorite {
		ui.Box(c).
			Absolute().
			Top(6).
			Right(6).
			Size(22, 22).
			Center().
			Radius(11).
			Background(t.Surface.Alpha(0.88)).
			Border(1, t.Border).
			Label("Favorite").
			Children(func() {
				components.Icon(c, lucide.Heart).Size(14, 14).TextColor(t.Accent)
			})
	}
	if opts.Item.Kind() == domain.MediaKindVideo && opts.Item.DurationSeconds != nil && *opts.Item.DurationSeconds > 0 {
		ui.Box(c).
			Absolute().
			Bottom(6).
			Right(6).
			Radius(4).
			Padding(2, 5).
			Background(ui.RGBA(0, 0, 0, 0.7)).
			Children(func() {
				components.Text(c, format.DurationLabel(*opts.Item.DurationSeconds)).
					FontSize(11).
					TextColor(ui.RGB(255, 255, 255))
			})
	}
}

func kindIcon(kind domain.MediaKind) func() *ui.SVG {
	switch kind {
	case domain.MediaKindImage:
		return lucide.Image
	case domain.MediaKindVideo:
		return lucide.Clapperboard
	case domain.MediaKindAudio:
		return lucide.AudioLines
	default:
		return lucide.File
	}
}
