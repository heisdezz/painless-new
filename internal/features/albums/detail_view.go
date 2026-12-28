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

	ctx.Key("albums-detail-header")
	ui.Column(ctx).FillWidth().Gap(8).Children(func() {
		ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
			ctx.Key("albums-detail-back")
			ui.Box(ctx).Shrink(0).Children(func() {
				backBtn := components.Button(ctx, "", components.ButtonGhost).Label("Back")
				backBtn.Children(func() {
					ui.Row(ctx).AlignItems(ui.Center).Gap(6).Children(func() {
						components.Icon(ctx, lucide.ArrowLeft).Size(14, 14)
						components.Text(ctx, "Back").SingleLine()
					})
				})
				backBtn.OnClick(c.BackToGallery)
			})

			ui.Row(ctx).AlignItems(ui.Center).Gap(8).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				components.Icon(ctx, lucide.FolderOpen).Size(18, 18).TextColor(t.Accent).Shrink(0)
				components.Text(ctx, album.Name).
					FontSize(20).
					Bold().
					TextColor(t.Text).
					SingleLine().
					Ellipsis("…")
				components.Badge(ctx, formatItemCount(int64(len(snap.Media))), components.BadgeOptions{
					Tone: components.BadgeNeutral,
				})
				components.Badge(ctx, format.Bytes(safeBytes(totalBytes)), components.BadgeOptions{
					Tone: components.BadgeNeutral,
				})
			})

			ui.Row(ctx).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				ctx.Key("albums-detail-rename")
				ui.Box(ctx).Shrink(0).Children(func() {
					renameBtn := components.Button(ctx, "", components.ButtonOutline).Label("Rename").Disabled(snap.ReadOnly)
					renameBtn.Children(func() {
						ui.Row(ctx).AlignItems(ui.Center).Gap(6).Children(func() {
							components.Icon(ctx, lucide.Pencil).Size(14, 14)
							components.Text(ctx, "Rename").SingleLine()
						})
					})
					renameBtn.OnClick(c.OpenRenameDialog)
				})

				ctx.Key("albums-detail-merge")
				ui.Box(ctx).Shrink(0).Children(func() {
					mergeBtn := components.Button(ctx, "", components.ButtonOutline).Label("Merge").Disabled(snap.ReadOnly || len(snap.Summaries) < 2)
					mergeBtn.Children(func() {
						ui.Row(ctx).AlignItems(ui.Center).Gap(6).Children(func() {
							components.Icon(ctx, lucide.Merge).Size(14, 14)
							components.Text(ctx, "Merge").SingleLine()
						})
					})
					mergeBtn.OnClick(c.OpenMergeDialog)
				})

				ctx.Key("albums-detail-delete")
				ui.Box(ctx).Shrink(0).Children(func() {
					deleteBtn := components.Button(ctx, "", components.ButtonOutline).Label("Delete").Disabled(snap.ReadOnly)
					if !snap.ReadOnly {
						deleteBtn.TextColor(t.Danger)
					}
					deleteBtn.Children(func() {
						ui.Row(ctx).AlignItems(ui.Center).Gap(6).Children(func() {
							components.Icon(ctx, lucide.Trash).Size(14, 14)
							components.Text(ctx, "Delete").SingleLine()
						})
					})
					deleteBtn.OnClick(c.OpenDeleteDialog)
				})
			})
		})

		ui.Column(ctx).FillWidth().Gap(2).Padding(0, 0, 0, 4).Children(func() {
			components.Text(ctx, album.RelativePath).
				FontSize(12).
				TextColor(t.TextMuted).
				SingleLine().
				Ellipsis("…")
			if desc := strings.TrimSpace(album.Description); desc != "" {
				components.Text(ctx, desc).FontSize(12).TextColor(t.TextMuted)
			}
		})
	})

	if snap.LoadErr != "" {
		ctx.Key("albums-detail-warning")
		ui.Row(ctx).
			FillWidth().
			AlignItems(ui.Center).
			Padding(10, 14).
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

	// Search bar (debounced 300ms via scheduleDetailSearchDebounce).
	ctx.Key("albums-detail-search-row")
	ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Box(ctx).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			c.mu.Lock()
			components.TextBox(ctx, &c.detailSearch, components.TextBoxOptions{
				LeadingIcon: lucide.Search(),
			}).FillWidth().Label("Search album media").Placeholder("Search name, path, type, or tag…")
			c.mu.Unlock()
		})
		c.mu.RLock()
		hasDraft := c.detailSearch != "" || c.detailSearchApplied != ""
		appliedQuery := c.detailSearchApplied
		c.mu.RUnlock()
		if hasDraft {
			components.Button(ctx, "Clear", components.ButtonGhost).
				Label("Clear search").
				OnClick(c.ClearDetailSearch)
		}
		_ = appliedQuery
	})
	c.scheduleDetailSearchDebounce()

	c.mu.RLock()
	appliedQuery := c.detailSearchApplied
	c.mu.RUnlock()
	filtered := filterAlbumMedia(snap.Media, snap.Tags, appliedQuery)
	if strings.TrimSpace(appliedQuery) != "" {
		components.Text(ctx, fmt.Sprintf("Showing %d of %d", len(filtered), len(snap.Media))).
			FontSize(11).
			TextColor(t.TextMuted)
	}

	presentIDs := make([]int64, len(filtered))
	for i, member := range filtered {
		presentIDs[i] = member.ID
	}
	c.mu.Lock()
	c.detailIDs = presentIDs
	c.mu.Unlock()
	c.syncGridSelection(&c.detailSelection, &c.detailCursor, presentIDs)

	if len(filtered) == 0 {
		ctx.Key("albums-detail-no-match")
		ui.Box(ctx).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			emptystate.EmptyState(ctx, emptystate.Options{
				Icon:        lucide.Search,
				Title:       "No matching media",
				Description: fmt.Sprintf("No items in this album match %q.", strings.TrimSpace(appliedQuery)),
				ActionLabel: "Clear Search",
				OnAction:    c.ClearDetailSearch,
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

func filterAlbumMedia(media []domain.MediaItem, tagsByMedia map[int64][]domain.Tag, query string) []domain.MediaItem {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return media
	}
	out := make([]domain.MediaItem, 0, len(media))
	for _, m := range media {
		if strings.Contains(strings.ToLower(m.Name()), q) ||
			strings.Contains(strings.ToLower(m.CurrentRelativePath), q) ||
			strings.Contains(strings.ToLower(m.MIMEType), q) ||
			strings.Contains(strings.ToLower(string(m.Kind())), q) ||
			strings.Contains(strings.ToLower(m.MetadataJSON), q) {
			out = append(out, m)
			continue
		}
		for _, tg := range tagsByMedia[m.ID] {
			if strings.Contains(strings.ToLower(tg.Name), q) {
				out = append(out, m)
				break
			}
		}
	}
	return out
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
