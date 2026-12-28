package albums

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/domain"
	"painless-new/internal/lib/format"
	"painless-new/internal/ui/components/emptystate"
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

	ctx.Key("albums-detail-scroll")
	components.ScrollView(ctx, components.ScrollViewOptions{}).
		FillWidth().
		Grow(1).
		Shrink(1).
		MinHeight(0).
		Children(func() {
			ui.Column(ctx).FillWidth().Gap(10).Padding(0, 0, 12, 0).Children(func() {
				for _, member := range snap.Media {
					member := member
					c.buildMemberRow(ctx, snap, member, destinations)
				}
			})
		})
}

func (c *Controller) buildMemberRow(ctx *ui.Context, snap Snapshot, member domain.MediaItem, destinations []Summary) {
	t := ctx.Theme()

	c.mu.RLock()
	openItem := c.OnOpenItem
	c.mu.RUnlock()

	ctx.Key(fmt.Sprintf("album-member-%d", member.ID))
	ui.Column(ctx).
		FillWidth().
		Gap(10).
		Padding(14, 16).
		Radius(12).
		Background(t.Surface).
		Border(1, t.Border).
		Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
				ui.Column(ctx).Grow(1).Shrink(1).MinWidth(160).Gap(3).Children(func() {
					ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						components.Text(ctx, member.Name()).
							FontSize(14).
							FontWeight(600).
							TextColor(t.Text).
							SingleLine().
							Ellipsis("…")
						components.Badge(ctx, string(member.Kind()), components.BadgeOptions{
							Tone: components.BadgeNeutral,
						})
						components.Text(ctx, format.Bytes(safeBytes(member.FileSize))).
							FontSize(12).
							TextColor(t.TextMuted).
							Shrink(0)
					})
					components.Text(ctx, member.CurrentRelativePath).
						FontSize(11).
						TextColor(t.TextMuted).
						SingleLine().
						Ellipsis("…")
				})

				ui.Row(ctx).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
					c.buildMoveSelect(ctx, snap, member, destinations)

					ctx.Key(fmt.Sprintf("album-member-remove-%d", member.ID))
					ui.Box(ctx).Shrink(0).Children(func() {
						removeBtn := components.Button(ctx, "Remove", components.ButtonOutline).Disabled(snap.ReadOnly)
						removeBtn.OnClick(func() {
							c.SubmitRemoveMember(member.ID)
						})
					})

					if openItem != nil {
						ctx.Key(fmt.Sprintf("album-member-open-%d", member.ID))
						ui.Box(ctx).Shrink(0).Children(func() {
							openBtn := components.Button(ctx, "Open", components.ButtonGhost)
							openBtn.OnClick(func() {
								openItem(member, snap.Media)
							})
						})
					}
				})
			})

			c.buildMemberTags(ctx, snap, member)
		})
}

func (c *Controller) buildMoveSelect(ctx *ui.Context, snap Snapshot, member domain.MediaItem, destinations []Summary) {
	c.mu.RLock()
	targetID := c.moveTargets[member.ID]
	c.mu.RUnlock()

	moveLabel := "Move to…"
	for _, dest := range destinations {
		if dest.Album.ID == targetID {
			moveLabel = dest.Album.Name
			break
		}
	}
	if moveLabel == "Move to…" {
		targetID = 0
	}

	ctx.Key(fmt.Sprintf("album-member-move-%d", member.ID))
	ui.Box(ctx).Width(156).Shrink(0).Children(func() {
		sel := components.Select(ctx, &targetID)
		sel.Trigger.FillWidth().
			Label("Move " + member.Name() + " to album").
			Disabled(snap.ReadOnly || len(destinations) == 0).
			Children(func() {
				components.Text(ctx, moveLabel).SingleLine().Ellipsis("…")
			})
		sel.Popup(func(panel ui.Element) {
			panel.MinWidth(180)
			for _, dest := range destinations {
				dest := dest
				item := sel.Item(dest.Album.ID)
				item.Children(func() {
					components.Text(ctx, dest.Album.Name).SingleLine()
				})
			}
		})
		if sel.Trigger.Changed() && targetID > 0 && !snap.ReadOnly {
			c.mu.Lock()
			c.moveTargets[member.ID] = targetID
			c.mu.Unlock()
			c.SubmitMoveMember(member.ID, targetID)
		}
	})
}

func (c *Controller) buildMemberTags(ctx *ui.Context, snap Snapshot, member domain.MediaItem) {
	t := ctx.Theme()

	if snap.ReadOnly {
		tagList := snap.Tags[member.ID]
		ctx.Key(fmt.Sprintf("album-member-tags-readonly-%d", member.ID))
		ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
			components.Icon(ctx, lucide.Tags).Size(14, 14).TextColor(t.TextMuted).Shrink(0)
			if len(tagList) == 0 {
				components.Text(ctx, "No tags").FontSize(12).TextColor(t.TextMuted)
				return
			}
			for _, tg := range tagList {
				ctx.Key(fmt.Sprintf("album-member-tag-%d-%d", member.ID, tg.ID))
				components.Badge(ctx, tg.Name, components.BadgeOptions{
					Tone: components.BadgeNeutral,
					Icon: lucide.Tag(),
				})
			}
		})
		return
	}

	c.mu.RLock()
	localTags := slices.Clone(c.memberTags[member.ID])
	c.mu.RUnlock()

	ctx.Key(fmt.Sprintf("album-member-tags-%d", member.ID))
	ui.Box(ctx).FillWidth().MinWidth(0).Children(func() {
		tagCtrl := components.TagInput(ctx, &localTags)
		tagCtrl.Label("Tags for " + member.Name())
		tagCtrl.Placeholder("Add tag…")
		tagCtrl.FillWidth()
		if tagCtrl.Changed() {
			saved := slices.Clone(localTags)
			c.mu.Lock()
			c.memberTags[member.ID] = saved
			c.mu.Unlock()
			c.SubmitSaveTags(member.ID, saved)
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
