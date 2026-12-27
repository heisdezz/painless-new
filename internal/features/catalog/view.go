package catalog

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/ui/components/emptystate"
	"painless-new/internal/ui/components/mediacard"
	"painless-new/internal/ui/components/paginationbar"
)

// View renders the catalog grid, filter bar, empty/error states, and floating
// selection bar inside the Onevra shell content area.
// View performs zero SQLite, disk, or ffmpeg I/O; background work runs in Controller.
func (c *Controller) View(ctx *ui.Context, topInset float32) {
	c.syncSelection()
	snap := c.Snapshot()
	if snap.Drive == nil {
		return
	}

	c.mu.RLock()
	tagLabel := c.tagChoice
	sortLabel := c.sortChoice
	asc := c.asc
	c.mu.RUnlock()

	topPad := max(float32(24), topInset+16)

	ui.Box(ctx).Fill().Children(func() {
		ui.Column(ctx).Fill().Padding(topPad, 28, 16, 28).Gap(12).Children(func() {
			c.buildFilterBar(ctx, snap, tagLabel, sortLabel, asc)
			c.checkFilterChange()

			ui.Box(ctx).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
				c.buildBody(ctx, snap)
				if len(snap.SelectedIDs) > 0 {
					c.buildSelectionBar(ctx, snap)
				}
			})

			if snap.Total > 0 {
				ctx.Key("catalog-pagination-bar")
				paginationbar.PaginationBar(ctx, paginationbar.Options{
					Page:           snap.Page,
					PageSize:       snap.PageSize,
					PageSizeChoice: &c.pageSizeChoice,
					Total:          snap.Total,
					Disabled:       snap.Loading,
					OnPage:         c.SetPage,
				})
				c.checkFilterChange()
			}
		})
	})
}

func (c *Controller) buildFilterBar(ctx *ui.Context, snap Snapshot, tagLabel, sortLabel string, asc bool) {
	t := ctx.Theme()

	ctx.Key("catalog-filter-bar")
	ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		ctx.Key("catalog-filter-search")
		ui.Box(ctx).Grow(1).Shrink(1).MinWidth(120).Children(func() {
			components.TextBox(ctx, &c.search, components.TextBoxOptions{
				LeadingIcon: lucide.Search(),
			}).FillWidth().Placeholder("Search media").Label("Search media")
		})

		ctx.Key("catalog-filter-kind")
		ui.Box(ctx).Shrink(0).Children(func() {
			components.Tabs(ctx, &c.kindTab, components.TabsSegmented, "All", "Images", "Videos", "Favorites")
		})

		ctx.Key("catalog-filter-tag")
		ui.Box(ctx).Width(120).Shrink(0).Children(func() {
			sel := components.Select(ctx, &c.tagChoice)
			sel.Trigger.FillWidth().Label("Filter by tag").Children(func() {
				components.Text(ctx, tagLabel).SingleLine().Ellipsis("…")
			})
			sel.Popup(func(panel ui.Element) {
				panel.MinWidth(160)
				allItem := sel.Item(allTagsChoice)
				allItem.Children(func() {
					components.Text(ctx, allTagsChoice).SingleLine()
				})
				for _, tag := range snap.Tags {
					tag := tag
					item := sel.Item(tag.Name)
					item.Children(func() {
						components.Text(ctx, tag.Name).SingleLine()
					})
				}
			})
		})

		ctx.Key("catalog-filter-sort")
		ui.Box(ctx).Width(92).Shrink(0).Children(func() {
			sortSel := components.Select(ctx, &c.sortChoice)
			sortSel.Trigger.FillWidth().Label("Sort by").Children(func() {
				components.Text(ctx, sortLabel).SingleLine()
			})
			sortSel.Popup(func(panel ui.Element) {
				for _, opt := range sortChoices {
					opt := opt
					item := sortSel.Item(opt)
					item.Children(func() {
						components.Text(ctx, opt).SingleLine()
					})
				}
			})
		})

		orderLabel := "Descending"
		if asc {
			orderLabel = "Ascending"
		}
		ctx.Key("catalog-filter-order")
		ui.Box(ctx).Shrink(0).Children(func() {
			components.ToggleButton(ctx, &c.asc, orderLabel).Label("Sort " + strings.ToLower(orderLabel))
		})

		components.Text(ctx, fmt.Sprintf("%d items", snap.Total)).
			FontSize(11).
			TextColor(t.TextMuted).
			Shrink(0)
	})
}

func (c *Controller) buildBody(ctx *ui.Context, snap Snapshot) {
	if snap.Loading && len(snap.Items) == 0 {
		ctx.Key("catalog-loading-grid")
		components.GridView(ctx, nil, 12, mediacard.CardWidth, mediacard.CardHeight, func(i int) {
			ctx.Key(fmt.Sprintf("media-skeleton-%d", i))
			mediacard.MediaCard(ctx, mediacard.Options{State: mediacard.ThumbPending})
		}).Fill()
		return
	}

	if snap.LoadErr != "" && len(snap.Items) == 0 {
		ctx.Key("catalog-query-retry")
		ui.Box(ctx).Fill().Children(func() {
			emptystate.EmptyState(ctx, emptystate.Options{
				Icon:        lucide.CircleAlert,
				Title:       "Could not load media",
				Description: snap.LoadErr,
				ActionLabel: "Retry",
				OnAction:    c.Reload,
			})
		})
		return
	}

	if snap.TotalAll == 0 {
		actionLabel := "Refresh"
		onAction := c.Refresh
		if !snap.ReadOnly && c.OnDiscover != nil {
			actionLabel = "Go to Discover"
			onAction = c.OnDiscover
		}
		ctx.Key("catalog-empty-action")
		ui.Box(ctx).Fill().Children(func() {
			emptystate.EmptyState(ctx, emptystate.Options{
				Icon:        lucide.Images,
				Title:       "No media in this library",
				Description: "Add media to this drive, then scan it in Discover to build your catalog.",
				ActionLabel: actionLabel,
				OnAction:    onAction,
			})
		})
		return
	}

	if len(snap.Items) == 0 {
		ctx.Key("catalog-empty-action")
		ui.Box(ctx).Fill().Children(func() {
			emptystate.EmptyState(ctx, emptystate.Options{
				Icon:        lucide.Search,
				Title:       "No matching media",
				Description: "Try another search or clear your filters.",
				ActionLabel: "Clear Filters",
				OnAction:    c.ClearFilters,
			})
		})
		return
	}

	ctx.Key("catalog-grid")
	components.GridView(ctx, &c.gridState, len(snap.Items), mediacard.CardWidth, mediacard.CardHeight, func(i int) {
		if i < 0 || i >= len(snap.Items) {
			return
		}
		item := snap.Items[i]
		ctx.Key(fmt.Sprintf("media-card-%d", item.ID))
		var thumb ui.ImageSource
		state := mediacard.ThumbNone
		if snap.LoadThumbs {
			thumb, state = c.thumbFor(item)
			if state == mediacard.ThumbNone {
				state = mediacard.ThumbPending
				c.requestThumb(item)
			}
		}
		mediacard.MediaCard(ctx, mediacard.Options{
			Item:     item,
			Thumb:    thumb,
			State:    state,
			Selected: c.isSelected(item.ID),
		})
	}).Fill()
}

func (c *Controller) buildSelectionBar(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()
	favLabel := "Favorite"
	if allSelectedFavorited(snap.Items, snap.SelectedIDs) {
		favLabel = "Unfavorite"
	}

	ui.Row(ctx).Absolute().Left(0).Right(0).Bottom(16).Justify(ui.Center).Children(func() {
		ctx.Key("catalog-selection-actions")
		ui.Row(ctx).
			Padding(6, 12).
			Gap(10).
			AlignItems(ui.Center).
			Radius(12).
			Background(t.Surface).
			Border(1, t.Border).
			Children(func() {
				components.Text(ctx, fmt.Sprintf("%d selected", len(snap.SelectedIDs))).
					FontSize(12).
					TextColor(t.Text)

				group := components.FloatingButtonGroup(
					ctx,
					"Selection actions",
					components.FloatingButtonGroupRaised,
					ui.Horizontal,
					[]components.FloatingButtonGroupItem{
						{
							ID:       "favorite",
							Label:    favLabel,
							Icon:     lucide.Heart,
							Disabled: snap.ReadOnly,
						},
						{
							ID:       "clear",
							Label:    "Clear selection",
							Icon:     lucide.X,
							IconOnly: true,
						},
					},
				)
				switch group.Clicked() {
				case "favorite":
					c.ToggleFavoriteSelected()
				case "clear":
					c.ClearSelection()
				}
			})
	})
}
