package albums

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/domain"
	"painless-new/internal/lib/format"
	"painless-new/internal/ui/components/emptystate"
	"painless-new/internal/ui/components/mediacard"
)

func (c *Controller) buildDetailView(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()
	album := snap.SelectedAlbum
	if album == nil {
		return
	}

	var totalBytes int64
	for _, member := range snap.Media {
		totalBytes += max(int64(0), member.FileSize)
	}
	destinations := otherAlbums(snap.Summaries, album.ID)

	// Compact single-row header to keep vertical headroom low above the grid.
	ctx.Key("albums-detail-header")
	ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		ctx.Key("albums-detail-back")
		backBtn := components.IconButton(ctx, lucide.ArrowLeft(), "Back", components.IconButtonPlain)
		backBtn.OnClick(c.BackToGallery)

		ui.Row(ctx).AlignItems(ui.Center).Gap(8).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			components.Icon(ctx, lucide.FolderOpen).Size(16, 16).TextColor(t.Accent).Shrink(0)
			components.Text(ctx, album.Name).
				FontSize(16).
				Bold().
				TextColor(t.Text).
				SingleLine().
				Ellipsis("…").
				Shrink(0)

			meta := album.RelativePath
			if desc := strings.TrimSpace(album.Description); desc != "" {
				meta += " · " + desc
			}
			if meta != "" {
				components.Text(ctx, meta).
					FontSize(11).
					TextColor(t.TextMuted).
					SingleLine().
					Ellipsis("…").
					Shrink(1).
					MinWidth(0)
			}

			components.Badge(ctx, formatItemCount(int64(len(snap.Media)))+" · "+format.Bytes(safeBytes(totalBytes)), components.BadgeOptions{
				Tone: components.BadgeNeutral,
			})
		})

		ui.Row(ctx).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
			ctx.Key("albums-detail-rename")
			renameBtn := components.IconButton(ctx, lucide.Pencil(), "Rename", components.IconButtonPlain).
				Disabled(snap.ReadOnly)
			renameBtn.OnClick(c.OpenRenameDialog)

			ctx.Key("albums-detail-merge")
			mergeBtn := components.IconButton(ctx, lucide.Merge(), "Merge", components.IconButtonPlain).
				Disabled(snap.ReadOnly || len(snap.Summaries) < 2)
			mergeBtn.OnClick(c.OpenMergeDialog)

			ctx.Key("albums-detail-delete")
			deleteBtn := components.IconButton(ctx, lucide.Trash(), "Delete", components.IconButtonPlain).
				Disabled(snap.ReadOnly)
			if !snap.ReadOnly {
				deleteBtn.TextColor(t.Danger)
			}
			deleteBtn.OnClick(c.OpenDeleteDialog)
		})
	})

	if snap.LoadErr != "" {
		ctx.Key("albums-detail-warning")
		ui.Row(ctx).
			FillWidth().
			AlignItems(ui.Center).
			Padding(8, 12).
			Radius(10).
			Background(t.Surface).
			Border(1, t.Warning).
			Gap(8).
			Children(func() {
				components.Text(ctx, "Could not refresh album: "+snap.LoadErr).
					FontSize(12).
					TextColor(t.Warning).
					Grow(1).
					Shrink(1).
					MinWidth(0)
				components.Button(ctx, "Retry", components.ButtonOutline).OnClick(c.Refresh)
			})
	}

	if len(snap.Media) == 0 {
		c.mu.Lock()
		c.detailIDs = nil
		c.mu.Unlock()
		ctx.Key("albums-detail-empty")
		ui.Box(ctx).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			emptystate.EmptyState(ctx, emptystate.Options{
				Icon:        lucide.FolderOpen,
				Title:       "No media in this album",
				Description: "Move items into this album from another album or assign them during discovery.",
			})
		})
		return
	}

	c.mu.RLock()
	opts := detailFilterOptions{
		Query:   c.detailSearchApplied,
		KindTab: c.detailKindTab,
		Tag:     c.detailTagChoice,
		Sort:    c.detailSortChoice,
		Asc:     c.detailAsc,
	}
	draftNonEmpty := c.detailSearch != ""
	c.mu.RUnlock()

	filtered := filterAndSortAlbumMedia(snap.Media, snap.Tags, opts)
	tagNames := availableTags(snap.Tags)
	if opts.Tag != "" && opts.Tag != allTagsChoice && !containsFold(tagNames, opts.Tag) {
		tagNames = append(tagNames, opts.Tag)
	}

	c.buildDetailFilterBar(ctx, opts, draftNonEmpty, tagNames, len(filtered), len(snap.Media))
	c.scheduleDetailSearchDebounce()

	presentIDs := make([]int64, len(filtered))
	for i, member := range filtered {
		presentIDs[i] = member.ID
	}
	c.mu.Lock()
	c.detailIDs = presentIDs
	c.mu.Unlock()
	c.syncGridSelection(&c.detailSelection, &c.detailCursor, presentIDs)

	if len(filtered) == 0 {
		desc := "No items in this album match the current filters."
		actionLabel := "Clear Filters"
		if !hasActiveKindOrTagFilter(opts) && strings.TrimSpace(opts.Query) != "" {
			desc = fmt.Sprintf("No items in this album match %q.", strings.TrimSpace(opts.Query))
			actionLabel = "Clear Search"
		}
		ctx.Key("albums-detail-no-match")
		ui.Box(ctx).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			emptystate.EmptyState(ctx, emptystate.Options{
				Icon:        lucide.Search,
				Title:       "No matching media",
				Description: desc,
				ActionLabel: actionLabel,
				OnAction:    c.ClearDetailFilters,
			})
		})
		return
	}

	ctx.Key("albums-detail-grid")
	components.GridView(ctx, &c.detailGrid, len(filtered), mediacard.CardWidth, mediacard.CardHeight, func(i int) {
		if i < 0 || i >= len(filtered) {
			return
		}
		c.buildMemberCard(ctx, snap, filtered, filtered[i], destinations)
	}).Fill()
}

func (c *Controller) buildDetailFilterBar(ctx *ui.Context, opts detailFilterOptions, draftNonEmpty bool, tagNames []string, shown, total int) {
	t := ctx.Theme()
	tagLabel := opts.Tag
	if tagLabel == "" {
		tagLabel = allTagsChoice
	}
	sortLabel := opts.Sort
	if sortLabel == "" {
		sortLabel = "Date"
	}
	orderLabel := "Descending"
	if opts.Asc {
		orderLabel = "Ascending"
	}
	filteredActive := hasActiveDetailFilters(opts)

	ctx.Key("albums-detail-filter-bar")
	ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
		ctx.Key("albums-detail-search")
		ui.Box(ctx).Grow(1).Shrink(1).MinWidth(120).Children(func() {
			components.TextBox(ctx, &c.detailSearch, components.TextBoxOptions{
				LeadingIcon: lucide.Search(),
			}).FillWidth().Label("Search album media").Placeholder("Search name, path, type, or tag…")
		})

		ctx.Key("albums-detail-kind")
		ui.Box(ctx).Shrink(0).Children(func() {
			components.Tabs(ctx, &c.detailKindTab, components.TabsSegmented, "All", "Images", "Videos", "Favorites")
		})

		ctx.Key("albums-detail-tag")
		ui.Box(ctx).Width(116).Shrink(0).Children(func() {
			sel := components.Select(ctx, &c.detailTagChoice)
			sel.Trigger.FillWidth().Label("Filter by tag").Disabled(len(tagNames) == 0).Children(func() {
				components.Text(ctx, tagLabel).SingleLine().Ellipsis("…")
			})
			sel.Popup(func(panel ui.Element) {
				panel.MinWidth(160)
				sel.Item(allTagsChoice).Children(func() {
					components.Text(ctx, allTagsChoice).SingleLine()
				})
				for _, tag := range tagNames {
					tag := tag
					sel.Item(tag).Children(func() {
						components.Text(ctx, tag).SingleLine()
					})
				}
			})
		})

		ctx.Key("albums-detail-sort")
		ui.Box(ctx).Width(88).Shrink(0).Children(func() {
			sortSel := components.Select(ctx, &c.detailSortChoice)
			sortSel.Trigger.FillWidth().Label("Sort by").Children(func() {
				components.Text(ctx, sortLabel).SingleLine()
			})
			sortSel.Popup(func(panel ui.Element) {
				for _, opt := range detailSortChoices {
					opt := opt
					sortSel.Item(opt).Children(func() {
						components.Text(ctx, opt).SingleLine()
					})
				}
			})
		})

		ctx.Key("albums-detail-order")
		ui.Box(ctx).Shrink(0).Children(func() {
			components.ToggleButton(ctx, &c.detailAsc, orderLabel).Label("Sort " + strings.ToLower(orderLabel))
		})

		if filteredActive {
			components.Text(ctx, fmt.Sprintf("Showing %d of %d", shown, total)).
				FontSize(11).
				TextColor(t.TextMuted).
				Shrink(0)
		}

		if filteredActive || draftNonEmpty {
			ctx.Key("albums-detail-clear-filters")
			components.Button(ctx, "Clear", components.ButtonGhost).
				Label("Clear filters").
				OnClick(c.ClearDetailFilters)
		}
	})
}

// buildMemberCard renders a bare media card (thumbnail + basic details).
// All actions live in the card's flat right-click context menu:
// Open, Move to… (modal), Set tags (modal), and Delete (remove from album).
func (c *Controller) buildMemberCard(ctx *ui.Context, snap Snapshot, visible []domain.MediaItem, member domain.MediaItem, destinations []Summary) {
	c.mu.RLock()
	openItem := c.OnOpenItem
	c.mu.RUnlock()

	ctx.Key(fmt.Sprintf("album-member-%d", member.ID))
	thumb, state := c.thumbFor(member)
	card := mediacard.MediaCard(ctx, mediacard.Options{
		Item:     member,
		Thumb:    thumb,
		State:    state,
		Selected: c.detailSelection.Has(member.ID),
	})
	// Batch semantics: right-clicking a card inside a multi-selection
	// targets the whole selection for Move; otherwise just this card.
	moveIDs := []int64{member.ID}
	if c.detailSelection.Has(member.ID) {
		selected := make([]int64, 0)
		for _, m := range visible {
			if c.detailSelection.Has(m.ID) {
				selected = append(selected, m.ID)
			}
		}
		if len(selected) > 1 {
			moveIDs = selected
		}
	}
	moveLabel := "Move to…"
	if len(moveIDs) > 1 {
		moveLabel = fmt.Sprintf("Move to… (%d items)", len(moveIDs))
	}
	components.ContextMenu(ctx, card, func(m *components.Menu) {
		if m.Item("Open").Disabled(openItem == nil).Chosen() && openItem != nil {
			openItem(member, visible)
		}
		if m.Item(moveLabel).Disabled(snap.ReadOnly || len(destinations) == 0).Chosen() {
			c.OpenMoveDialog(moveIDs)
		}
		if m.Item("Set tags").Disabled(snap.ReadOnly).Chosen() {
			c.OpenTagsDialog(member.ID)
		}
		m.Separator()
		if m.Item("Delete").Disabled(snap.ReadOnly).Chosen() {
			c.SubmitRemoveMember(member.ID)
		}
	})
}

func otherAlbums(summaries []Summary, excludeID int64) []Summary {
	destinations := make([]Summary, 0, len(summaries))
	for _, summary := range summaries {
		if summary.Album.ID != excludeID {
			destinations = append(destinations, summary)
		}
	}
	return destinations
}
