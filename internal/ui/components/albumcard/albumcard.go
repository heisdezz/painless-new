// Package albumcard provides a presentational album tile for grid layouts:
// cover thumbnail (or folder placeholder), name, item count/size badges,
// relative path, and description. It mirrors mediacard's contract — callers
// own interaction and stable identity.
package albumcard

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/domain"
	"painless-new/internal/lib/format"
	"painless-new/internal/ui/components/mediacard"
)

const (
	// CardWidth/CardHeight are the grid cell content size the Albums
	// gallery uses for album cards.
	CardWidth     float32 = 210
	CardHeight    float32 = 232
	PreviewHeight float32 = 118
)

// Options configures a presentational AlbumCard. Cover/CoverState describe
// the album's newest member thumbnail; when CoverState is ThumbNone (no
// cover, thumbnails off, or no provider) a folder placeholder renders.
type Options struct {
	Name         string
	RelativePath string
	Description  string
	ItemCount    int64
	TotalBytes   int64
	Cover        ui.ImageSource
	CoverState   mediacard.ThumbState
	CoverKind    domain.MediaKind
	Selected     bool
}

// AlbumCard renders one album tile. The card attaches no click handlers;
// callers (typically a Onevra GridView cell plus an explicit Open button)
// own interaction and stable identity via c.Key("album-card-<id>") before
// calling. Nothing from *ui.Context or the returned element may be retained
// beyond the current build pass.
func AlbumCard(c *ui.Context, opts Options) ui.Element {
	t := c.Theme()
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
		Label(opts.Name).
		Children(func() {
			ui.Box(c).
				FillWidth().
				Height(PreviewHeight).
				Radius(8).
				Background(t.Background).
				Clip().
				Center().
				Children(func() {
					renderCover(c, opts)
				})
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				components.Text(c, opts.Name).
					FontSize(13).
					Bold().
					TextColor(t.Text).
					SingleLine().
					Ellipsis("…")
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					components.Badge(c, itemCountLabel(opts.ItemCount), components.BadgeOptions{Tone: components.BadgeNeutral})
					components.Text(c, format.Bytes(uint64(max(opts.TotalBytes, 0)))).
						FontSize(11).
						TextColor(t.TextMuted).
						SingleLine()
				})
				if opts.RelativePath != "" {
					components.Text(c, opts.RelativePath).
						FontSize(11).
						TextColor(t.TextMuted).
						SingleLine().
						Ellipsis("…")
				}
				if opts.Description != "" {
					components.Text(c, opts.Description).
						FontSize(11).
						TextColor(t.TextMuted).
						SingleLine().
						Ellipsis("…")
				}
			})
		})
}

func renderCover(c *ui.Context, opts Options) {
	t := c.Theme()
	switch opts.CoverState {
	case mediacard.ThumbReady:
		if opts.Cover != nil {
			components.Image(c, opts.Cover).Fill().Fit(ui.Cover).Radius(8).Label(opts.Name)
			return
		}
	case mediacard.ThumbPending:
		ui.Box(c).FillWidth().Padding(0, 10).Children(func() {
			components.Skeleton(c, components.SkeletonOptions{Lines: 2, Label: "Loading album cover"})
		})
		return
	}
	components.Icon(c, lucide.FolderOpen).Size(34, 34).TextColor(t.TextMuted)
}

func itemCountLabel(count int64) string {
	if count == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d items", count)
}
