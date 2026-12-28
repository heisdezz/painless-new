package albums

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/lib/format"
)

// buildDialogs keeps all six Onevra dialog overlay roots built every frame,
// regardless of whether they are open or which subview is active.
func (c *Controller) buildDialogs(ctx *ui.Context, snap Snapshot) {
	c.buildCreateDialog(ctx, snap)
	c.buildRenameDialog(ctx, snap)
	c.buildMergeDialog(ctx, snap)
	c.buildDeleteDialog(ctx, snap)
	c.buildTagsDialog(ctx, snap)
	c.buildMoveDialog(ctx, snap)
}

func (c *Controller) buildCreateDialog(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()

	c.mu.Lock()
	openPtr := &c.createOpen
	namePtr := &c.createName
	descPtr := &c.createDesc
	c.mu.Unlock()

	ctx.Key("create-album-dialog")
	components.Dialog(ctx, openPtr, components.DialogOptions{Label: "Create Album"}, func(_ ui.Element) {
		ui.Column(ctx).FillWidth().Gap(14).Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				components.Text(ctx, "Create Album").FontSize(16).Bold().TextColor(t.Text)
				ui.Spacer(ctx)
				components.IconButton(ctx, lucide.X(), "Close", components.IconButtonPlain).OnClick(c.CloseDialogs)
			})

			components.Text(ctx, "Creates a folder inside this drive's configured album location and registers the album in the catalog.").
				FontSize(12).
				TextColor(t.TextMuted)

			ui.Column(ctx).FillWidth().Gap(6).Children(func() {
				components.Text(ctx, "Name").FontSize(12).FontWeight(600).TextColor(t.Text)
				components.TextBox(ctx, namePtr, components.TextBoxOptions{}).
					FillWidth().
					Placeholder("e.g. Summer Trip").
					Label("Album name")
			})

			ui.Column(ctx).FillWidth().Gap(6).Children(func() {
				components.Text(ctx, "Description").FontSize(12).FontWeight(600).TextColor(t.Text)
				components.TextBox(ctx, descPtr, components.TextBoxOptions{Multiline: true}).
					FillWidth().
					Placeholder("Optional description").
					Label("Album description")
			})

			c.mu.RLock()
			nameEmpty := strings.TrimSpace(c.createName) == ""
			c.mu.RUnlock()

			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Spacer(ctx)
				components.Button(ctx, "Cancel", components.ButtonOutline).OnClick(c.CloseDialogs)
				components.Button(ctx, "Create", components.ButtonPrimary).
					Disabled(snap.ReadOnly || nameEmpty).
					OnClick(c.SubmitCreate)
			})
		})
	})
}

func (c *Controller) buildRenameDialog(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()

	c.mu.Lock()
	openPtr := &c.renameOpen
	namePtr := &c.renameName
	descPtr := &c.renameDesc
	c.mu.Unlock()

	ctx.Key("rename-album-dialog")
	components.Dialog(ctx, openPtr, components.DialogOptions{Label: "Rename Album"}, func(_ ui.Element) {
		ui.Column(ctx).FillWidth().Gap(14).Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				components.Text(ctx, "Rename Album").FontSize(16).Bold().TextColor(t.Text)
				ui.Spacer(ctx)
				components.IconButton(ctx, lucide.X(), "Close", components.IconButtonPlain).OnClick(c.CloseDialogs)
			})

			components.Text(ctx, "Updates the album name, description, and folder path on disk. The folder rename is rolled back if saving fails.").
				FontSize(12).
				TextColor(t.TextMuted)

			ui.Column(ctx).FillWidth().Gap(6).Children(func() {
				components.Text(ctx, "Name").FontSize(12).FontWeight(600).TextColor(t.Text)
				components.TextBox(ctx, namePtr, components.TextBoxOptions{}).
					FillWidth().
					Placeholder("Album name").
					Label("Album name")
			})

			ui.Column(ctx).FillWidth().Gap(6).Children(func() {
				components.Text(ctx, "Description").FontSize(12).FontWeight(600).TextColor(t.Text)
				components.TextBox(ctx, descPtr, components.TextBoxOptions{Multiline: true}).
					FillWidth().
					Placeholder("Optional description").
					Label("Album description")
			})

			c.mu.RLock()
			nameEmpty := strings.TrimSpace(c.renameName) == ""
			c.mu.RUnlock()

			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Spacer(ctx)
				components.Button(ctx, "Cancel", components.ButtonOutline).OnClick(c.CloseDialogs)
				components.Button(ctx, "Save", components.ButtonPrimary).
					Disabled(snap.ReadOnly || nameEmpty).
					OnClick(c.SubmitRename)
			})
		})
	})
}

func (c *Controller) buildMergeDialog(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()

	c.mu.Lock()
	openPtr := &c.mergeOpen
	c.mu.Unlock()

	ctx.Key("merge-album-dialog")
	components.Dialog(ctx, openPtr, components.DialogOptions{Label: "Merge Album"}, func(_ ui.Element) {
		ui.Column(ctx).FillWidth().Gap(14).Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				components.Text(ctx, "Merge Album").FontSize(16).Bold().TextColor(t.Text)
				ui.Spacer(ctx)
				components.IconButton(ctx, lucide.X(), "Close", components.IconButtonPlain).OnClick(c.CloseDialogs)
			})

			var sourceID int64
			sourceName := "this album"
			if snap.SelectedAlbum != nil {
				sourceID = snap.SelectedAlbum.ID
				sourceName = snap.SelectedAlbum.Name
			}
			destinations := otherAlbums(snap.Summaries, sourceID)

			components.Text(ctx, fmt.Sprintf("Merge \"%s\" into another album? Media items are reassigned in the catalog only — physical files remain untouched on disk.", sourceName)).
				FontSize(12).
				TextColor(t.TextMuted)

			c.mu.RLock()
			targetID := c.mergeTargetID
			c.mu.RUnlock()

			targetLabel := "Select destination album…"
			for _, dest := range destinations {
				if dest.Album.ID == targetID {
					targetLabel = dest.Album.Name
					break
				}
			}
			if targetLabel == "Select destination album…" {
				targetID = 0
			}

			ui.Column(ctx).FillWidth().Gap(6).Children(func() {
				components.Text(ctx, "Destination album").FontSize(12).FontWeight(600).TextColor(t.Text)
				if len(destinations) == 0 {
					components.Text(ctx, "No other albums are available to merge into.").
						FontSize(12).
						TextColor(t.TextMuted)
				} else {
					ctx.Key("merge-target-select")
					ui.Box(ctx).FillWidth().Children(func() {
						sel := components.Select(ctx, &targetID)
						sel.Trigger.FillWidth().Label("Destination album").Disabled(snap.ReadOnly).Children(func() {
							components.Text(ctx, targetLabel).SingleLine().Ellipsis("…")
						})
						sel.Popup(func(panel ui.Element) {
							panel.MinWidth(240)
							for _, dest := range destinations {
								dest := dest
								item := sel.Item(dest.Album.ID)
								item.Children(func() {
									components.Text(ctx, fmt.Sprintf("%s (%s)", dest.Album.Name, formatItemCount(dest.ItemCount))).SingleLine()
								})
							}
						})
						if sel.Trigger.Changed() {
							c.mu.Lock()
							c.mergeTargetID = targetID
							c.mu.Unlock()
						}
					})
				}
			})

			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Spacer(ctx)
				components.Button(ctx, "Cancel", components.ButtonOutline).OnClick(c.CloseDialogs)
				components.Button(ctx, "Merge", components.ButtonPrimary).
					Disabled(snap.ReadOnly || targetID <= 0 || len(destinations) == 0).
					OnClick(c.SubmitMerge)
			})
		})
	})
}

func (c *Controller) buildDeleteDialog(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()

	c.mu.Lock()
	openPtr := &c.deleteOpen
	confirmedPtr := &c.deleteConfirmed
	c.mu.Unlock()

	ctx.Key("delete-album-dialog")
	components.Dialog(ctx, openPtr, components.DialogOptions{Label: "Delete Album"}, func(_ ui.Element) {
		ui.Column(ctx).FillWidth().Gap(14).Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				components.Text(ctx, "Delete Album").FontSize(16).Bold().TextColor(t.Text)
				ui.Spacer(ctx)
				components.IconButton(ctx, lucide.X(), "Close", components.IconButtonPlain).OnClick(c.CloseDialogs)
			})

			if snap.SelectedAlbum != nil {
				components.Text(ctx, fmt.Sprintf("Remove album \"%s\"?", snap.SelectedAlbum.Name)).
					FontSize(13).
					FontWeight(600).
					TextColor(t.Text)

				if len(snap.Media) > 0 {
					var totalBytes int64
					for _, member := range snap.Media {
						totalBytes += max(int64(0), member.FileSize)
					}
					components.Text(ctx, fmt.Sprintf("Contains %s · %s.", formatItemCount(int64(len(snap.Media))), format.Bytes(safeBytes(totalBytes)))).
						FontSize(12).
						TextColor(t.TextMuted)
				}
			}

			components.Text(ctx, "Media files on disk remain safe and untouched — only the album record is removed.").
				FontSize(12).
				TextColor(t.TextMuted)

			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Spacer(ctx)
				components.Button(ctx, "Cancel", components.ButtonOutline).OnClick(c.CloseDialogs)

				ctx.Key("delete-album-hold-confirm")
				ui.Box(ctx).Shrink(0).Children(func() {
					hold := components.HoldToConfirm(ctx, confirmedPtr, "Hold to Delete Album", components.HoldToConfirmOptions{
						ConfirmedLabel: "Deleted",
						Tone:           components.HoldDanger,
					})
					hold.Disabled(snap.ReadOnly)
					if hold.Changed() && !snap.ReadOnly {
						c.SubmitDelete()
					}
				})
			})
		})
	})
}

func (c *Controller) buildTagsDialog(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()

	c.mu.Lock()
	openPtr := &c.tagsOpen
	draftPtr := &c.tagsDraft
	mediaID := c.tagsMediaID
	c.mu.Unlock()

	name := ""
	for _, member := range snap.Media {
		if member.ID == mediaID {
			name = member.Name()
			break
		}
	}

	ctx.Key("edit-tags-dialog")
	components.Dialog(ctx, openPtr, components.DialogOptions{Label: "Set Tags"}, func(_ ui.Element) {
		ui.Column(ctx).FillWidth().Gap(14).Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				components.Text(ctx, "Set tags").FontSize(16).Bold().TextColor(t.Text)
				ui.Spacer(ctx)
				components.IconButton(ctx, lucide.X(), "Close", components.IconButtonPlain).OnClick(c.CloseTagsDialog)
			})

			if name != "" {
				components.Text(ctx, name).FontSize(12).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
			}
			components.Text(ctx, "Tags are saved to the catalog when you save. Press Enter in the field to add a tag.").
				FontSize(12).
				TextColor(t.TextMuted)

			ctx.Key("edit-tags-input")
			ui.Box(ctx).FillWidth().MinWidth(0).Children(func() {
				tagCtrl := components.TagInput(ctx, draftPtr)
				tagCtrl.Label("Tags for " + name)
				tagCtrl.Placeholder("Add tag…")
				tagCtrl.FillWidth()
			})

			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Spacer(ctx)
				components.Button(ctx, "Cancel", components.ButtonOutline).OnClick(c.CloseTagsDialog)
				components.Button(ctx, "Save tags", components.ButtonPrimary).
					Disabled(snap.ReadOnly).
					OnClick(c.SubmitTagsDialog)
			})
		})
	})
}

// moveListMaxRows caps rendered destination rows (the rest are reachable
// by refining the debounced search).
const moveListMaxRows = 150

func (c *Controller) buildMoveDialog(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()

	c.mu.Lock()
	openPtr := &c.moveOpen
	mediaID := c.moveMediaID
	c.mu.Unlock()

	name := ""
	for _, member := range snap.Media {
		if member.ID == mediaID {
			name = member.Name()
			break
		}
	}
	var albumID int64
	if snap.SelectedAlbum != nil {
		albumID = snap.SelectedAlbum.ID
	}
	destinations := otherAlbums(snap.Summaries, albumID)

	ctx.Key("move-member-dialog")
	components.Dialog(ctx, openPtr, components.DialogOptions{Label: "Move to Album"}, func(_ ui.Element) {
		ui.Column(ctx).FillWidth().Gap(14).Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				components.Text(ctx, "Move to album").FontSize(16).Bold().TextColor(t.Text)
				ui.Spacer(ctx)
				components.IconButton(ctx, lucide.X(), "Close", components.IconButtonPlain).OnClick(c.CloseMoveDialog)
			})

			if name != "" {
				components.Text(ctx, name).FontSize(12).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
			}
			components.Text(ctx, "Reassigns this item to another album in the catalog. The file on disk does not move.").
				FontSize(12).
				TextColor(t.TextMuted)

			c.mu.RLock()
			targetID := c.moveTargetID
			applied := c.moveSearchApplied
			c.mu.RUnlock()

			// Debounced search + bounded scrollable list: the previous
			// Select popup could not scroll through hundreds of albums.
			// Typing schedules an apply after a pause (see
			// scheduleMoveSearchDebounce); the list filters on the
			// applied term only.
			c.mu.Lock()
			searchPtr := &c.moveSearch
			c.mu.Unlock()

			ui.Column(ctx).FillWidth().Gap(6).Children(func() {
				components.Text(ctx, "Destination album").FontSize(12).FontWeight(600).TextColor(t.Text)

				ctx.Key("move-search")
				ui.Box(ctx).FillWidth().Children(func() {
					components.TextBox(ctx, searchPtr, components.TextBoxOptions{
						LeadingIcon: lucide.Search(),
					}).FillWidth().Placeholder("Search albums…").Label("Search albums")
				})
				c.scheduleMoveSearchDebounce()

				if len(destinations) == 0 {
					components.Text(ctx, "No other albums are available.").
						FontSize(12).
						TextColor(t.TextMuted)
				} else {
					matches := filterSummaries(destinations, applied)
					ctx.Key("move-album-list")
					ui.Box(ctx).FillWidth().Height(280).Radius(8).Background(t.Background).Border(1, t.Border).Clip().Children(func() {
						components.ScrollView(ctx, components.ScrollViewOptions{}).Fill().Children(func() {
							ui.Column(ctx).FillWidth().Gap(2).Padding(6).Children(func() {
								if len(matches) == 0 {
									components.Text(ctx, "No matching albums").FontSize(12).TextColor(t.TextMuted).Padding(8)
								}
								shown := min(len(matches), moveListMaxRows)
								for _, dest := range matches[:shown] {
									dest := dest
									label := fmt.Sprintf("%s (%s)", dest.Album.Name, formatItemCount(dest.ItemCount))
									variant := components.ButtonGhost
									if dest.Album.ID == targetID {
										variant = components.ButtonPrimary
									}
									btn := components.Button(ctx, label, variant).FillWidth().SingleLine()
									btn.OnClick(func() {
										c.mu.Lock()
										c.moveTargetID = dest.Album.ID
										c.mu.Unlock()
										c.emitChange()
									})
								}
								if len(matches) > shown {
									components.Text(ctx, fmt.Sprintf("… and %d more — refine your search", len(matches)-shown)).
										FontSize(11).
										TextColor(t.TextMuted).
										Padding(8, 8, 2, 8)
								}
							})
						})
					})
				}
			})

			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Spacer(ctx)
				components.Button(ctx, "Cancel", components.ButtonOutline).OnClick(c.CloseMoveDialog)
				components.Button(ctx, "Move", components.ButtonPrimary).
					Disabled(snap.ReadOnly || targetID <= 0 || len(destinations) == 0).
					OnClick(c.SubmitMoveDialog)
			})
		})
	})
}
