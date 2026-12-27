package albums

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/lib/format"
	"painless-new/internal/ui/components/emptystate"
)

func (c *Controller) buildGalleryView(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()

	ctx.Key("albums-gallery-header")
	ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Row(ctx).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
			components.Text(ctx, "Albums").FontSize(22).Bold().TextColor(t.Text)
			components.Badge(ctx, fmt.Sprintf("%d", len(snap.Summaries)), components.BadgeOptions{
				Tone: components.BadgeNeutral,
			})
		})

		ui.Spacer(ctx)

		ctx.Key("albums-search")
		ui.Box(ctx).Width(240).Shrink(1).MinWidth(140).Children(func() {
			components.TextBox(ctx, &c.search, components.TextBoxOptions{
				LeadingIcon: lucide.Search(),
			}).FillWidth().Placeholder("Search albums…").Label("Search albums")
		})

		ctx.Key("albums-new-btn")
		ui.Box(ctx).Shrink(0).Children(func() {
			newBtn := components.Button(ctx, "", components.ButtonPrimary).Label("New Album").Disabled(snap.ReadOnly)
			newBtn.Children(func() {
				ui.Row(ctx).AlignItems(ui.Center).Gap(6).Children(func() {
					components.Icon(ctx, lucide.FolderPlus).Size(14, 14)
					components.Text(ctx, "New Album").SingleLine()
				})
			})
			newBtn.OnClick(c.OpenCreateDialog)
		})
	})

	c.mu.RLock()
	query := c.search
	c.mu.RUnlock()

	if snap.LoadErr != "" && len(snap.Summaries) > 0 {
		ctx.Key("albums-load-warning")
		ui.Row(ctx).
			FillWidth().
			AlignItems(ui.Center).
			Padding(10, 14).
			Radius(10).
			Background(t.Surface).
			Border(1, t.Warning).
			Gap(8).
			Children(func() {
				components.Text(ctx, "Could not refresh albums: "+snap.LoadErr).
					FontSize(12).
					TextColor(t.Warning).
					Grow(1).
					Shrink(1).
					MinWidth(0)
				components.Button(ctx, "Retry", components.ButtonOutline).OnClick(c.Refresh)
			})
	}

	if snap.Loading && len(snap.Summaries) == 0 {
		ctx.Key("albums-loading")
		ui.Box(ctx).FillWidth().Grow(1).Shrink(1).MinHeight(0).Center().Children(func() {
			components.ProgressRing(ctx, -1).Label("Loading albums")
		})
		return
	}

	if snap.LoadErr != "" && len(snap.Summaries) == 0 {
		ctx.Key("albums-load-error")
		ui.Box(ctx).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			emptystate.EmptyState(ctx, emptystate.Options{
				Icon:        lucide.CircleAlert,
				Title:       "Could not load albums",
				Description: snap.LoadErr,
				ActionLabel: "Retry",
				OnAction:    c.Refresh,
			})
		})
		return
	}

	if len(snap.Summaries) == 0 {
		desc := "Create an album to organize media into folders on this drive."
		actionLabel := "New Album"
		onAction := c.OpenCreateDialog
		if snap.ReadOnly {
			desc = "This drive is read-only. Album creation is available when mounted read-write."
			actionLabel = ""
			onAction = nil
		}
		ctx.Key("albums-empty")
		ui.Box(ctx).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			emptystate.EmptyState(ctx, emptystate.Options{
				Icon:        lucide.FolderOpen,
				Title:       "No albums yet",
				Description: desc,
				ActionLabel: actionLabel,
				OnAction:    onAction,
			})
		})
		return
	}

	filtered := filterSummaries(snap.Summaries, query)
	if len(filtered) == 0 {
		ctx.Key("albums-no-match")
		ui.Box(ctx).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			emptystate.EmptyState(ctx, emptystate.Options{
				Icon:        lucide.Search,
				Title:       "No matching albums",
				Description: "Try another search term or clear your search.",
				ActionLabel: "Clear Search",
				OnAction: func() {
					c.mu.Lock()
					c.search = ""
					c.mu.Unlock()
					c.emitChange()
				},
			})
		})
		return
	}

	ctx.Key("albums-gallery-scroll")
	components.ScrollView(ctx, components.ScrollViewOptions{}).
		FillWidth().
		Grow(1).
		Shrink(1).
		MinHeight(0).
		Children(func() {
			ui.Column(ctx).FillWidth().Gap(10).Padding(0, 0, 12, 0).Children(func() {
				for _, summary := range filtered {
					summary := summary
					c.buildAlbumCard(ctx, summary)
				}
			})
		})
}

func (c *Controller) buildAlbumCard(ctx *ui.Context, summary Summary) {
	t := ctx.Theme()

	ctx.Key(fmt.Sprintf("album-card-%d", summary.Album.ID))
	ui.Row(ctx).
		FillWidth().
		AlignItems(ui.Center).
		Gap(14).
		Padding(14, 16).
		Radius(12).
		Background(t.Surface).
		Border(1, t.Border).
		Children(func() {
			ui.Box(ctx).
				Size(42, 42).
				Center().
				Radius(10).
				Background(t.Background).
				Border(1, t.Border).
				Shrink(0).
				Children(func() {
					components.Icon(ctx, lucide.Folder).Size(20, 20).TextColor(t.Accent)
				})

			ui.Column(ctx).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
					components.Text(ctx, summary.Album.Name).
						FontSize(15).
						Bold().
						TextColor(t.Text).
						SingleLine().
						Ellipsis("…")
					components.Badge(ctx, formatItemCount(summary.ItemCount), components.BadgeOptions{
						Tone: components.BadgeNeutral,
					})
					components.Badge(ctx, format.Bytes(safeBytes(summary.TotalBytes)), components.BadgeOptions{
						Tone: components.BadgeNeutral,
					})
				})

				components.Text(ctx, summary.Album.RelativePath).
					FontSize(12).
					TextColor(t.TextMuted).
					SingleLine().
					Ellipsis("…")

				if desc := strings.TrimSpace(summary.Album.Description); desc != "" {
					components.Text(ctx, desc).
						FontSize(12).
						TextColor(t.TextMuted)
				}
			})

			openBtn := components.Button(ctx, "Open", components.ButtonOutline).Shrink(0)
			openBtn.OnClick(func() {
				c.OpenAlbum(summary.Album.ID)
			})
		})
}

func filterSummaries(summaries []Summary, query string) []Summary {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return summaries
	}
	matched := make([]Summary, 0, len(summaries))
	for _, s := range summaries {
		if strings.Contains(strings.ToLower(s.Album.Name), q) ||
			strings.Contains(strings.ToLower(s.Album.Description), q) ||
			strings.Contains(strings.ToLower(s.Album.RelativePath), q) {
			matched = append(matched, s)
		}
	}
	return matched
}

func formatItemCount(count int64) string {
	if count == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d items", count)
}

func safeBytes(bytes int64) uint64 {
	return uint64(max(int64(0), bytes))
}
