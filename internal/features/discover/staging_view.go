package discover

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/domain"
	"painless-new/internal/lib/format"
)

var stagingColumns = []ui.TableColumn{
	{ID: "source", Title: "Source Path", Width: 260, MinWidth: 160},
	{ID: "size", Title: "Size", Width: 84, Align: ui.End},
	{ID: "action", Title: "Action", Width: 112},
	{ID: "target", Title: "Destination / Duplicate", Width: 200, MinWidth: 140},
	{ID: "status", Title: "Status", Width: 110},
}

func (c *Controller) buildStagingSection(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()

	ui.Column(ctx).
		FillWidth().
		Padding(16).
		Radius(12).
		Background(t.Surface).
		Border(1, t.Border).
		Gap(12).
		Children(func() {
			// Toolbar
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
				components.Text(ctx, "STAGING QUEUE").FontSize(10).Bold().TextColor(t.TextMuted)
				components.Badge(ctx, fmt.Sprintf("%d pending", snap.PendingCount), components.BadgeOptions{Tone: components.BadgeNeutral})
				if snap.DuplicateCount > 0 {
					components.Badge(ctx, fmt.Sprintf("%d duplicates", snap.DuplicateCount), components.BadgeOptions{Tone: components.BadgeWarning})
				}
				ui.Spacer(ctx)
				if snap.HasJournal {
					components.Button(ctx, "Rollback Last", components.ButtonOutline).
						Disabled(snap.ReadOnly || snap.ExecRunning).
						OnClick(func() {
							c.mu.Lock()
							c.rollbackOpen = true
							c.rollbackConfirm = false
							c.mu.Unlock()
						})
				}
				if len(snap.Ops) > 0 {
					components.Button(ctx, "Clear Queue", components.ButtonGhost).
						Disabled(snap.ExecRunning).
						OnClick(c.ClearStaging)
					components.Button(ctx, "Consolidate & Execute", components.ButtonPrimary).
						Disabled(snap.ReadOnly || snap.PendingCount == 0 || snap.ExecRunning).
						OnClick(func() {
							c.mu.Lock()
							c.confirmOpen = true
							c.deleteConfirmed = false
							c.mu.Unlock()
						})
				}
			})

			// Batch album assignment bar
			if snap.PendingCount > 0 {
				ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Box(ctx).Width(240).Children(func() {
						c.mu.Lock()
						box := components.TextBox(ctx, &c.batchAlbumName, components.TextBoxOptions{
							ReadOnly: snap.ReadOnly,
						}).FillWidth().Label("Batch album name").Placeholder("Assign album to pending moves…")
						c.mu.Unlock()
						if box.Submitted() {
							c.ApplyBatchAlbum()
						}
					})
					components.Button(ctx, "Apply Album", components.ButtonSecondary).
						Disabled(snap.ReadOnly).
						OnClick(c.ApplyBatchAlbum)
				})
			}

			if len(snap.Ops) == 0 {
				components.Text(ctx, "No staged operations yet. Run a scan to discover new media or review duplicates.").
					FontSize(12).
					TextColor(t.TextMuted).
					Padding(16, 0)
				return
			}

			// Virtualized staging table
			ops := snap.Ops
			ui.Box(ctx).FillWidth().Height(280).Border(1, t.Border).Radius(8).Children(func() {
				components.TableVirtualized(ctx, &c.tableState, stagingColumns, len(ops), func(row, col int) {
					if row < 0 || row >= len(ops) {
						return
					}
					op := ops[row]
					switch col {
					case 0:
						components.Text(ctx, op.SourceRelPath).FontSize(12).TextColor(t.Text).SingleLine().Ellipsis("…")
					case 1:
						components.Text(ctx, format.Bytes(uint64(max(int64(0), op.FileSize)))).FontSize(11).TextColor(t.TextMuted)
					case 2:
						c.stagingActionCell(ctx, op, snap.ReadOnly)
					case 3:
						c.stagingTargetCell(ctx, op)
					case 4:
						c.stagingStatusCell(ctx, op)
					}
				}).Fill()
			})

			if snap.LastReport != nil {
				r := snap.LastReport
				msg := fmt.Sprintf("Last run: %d succeeded, %d skipped, %d failed.", r.Succeeded, r.Skipped, r.Failed)
				col := t.Success
				if r.Failed > 0 {
					col = t.Warning
				}
				components.Text(ctx, msg).FontSize(12).TextColor(col)
			}
		})
}

func (c *Controller) stagingActionCell(ctx *ui.Context, op domain.StagedOperation, readOnly bool) {
	selected := op.Action
	ctx.Key("act:" + op.ID)
	sel := components.Select(ctx, &selected)
	sel.Trigger.Disabled(readOnly || op.Status == domain.StagedStatusDone).Children(func() {
		components.Text(ctx, string(selected)).FontSize(11)
	})
	sel.Popup(func(_ ui.Element) {
		for _, act := range []domain.StagedAction{domain.StagedActionMove, domain.StagedActionDelete, domain.StagedActionIgnore} {
			sel.Item(act).Children(func() {
				components.Text(ctx, string(act)).FontSize(12)
			})
		}
	})
	if sel.Trigger.Changed() {
		c.staging.SetAction(op.ID, selected)
		c.emitChange()
	}
}

func (c *Controller) stagingTargetCell(ctx *ui.Context, op domain.StagedOperation) {
	t := ctx.Theme()
	if op.IsDuplicate {
		ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			components.Text(ctx, op.DuplicateRelPath).FontSize(11).TextColor(t.Warning).Grow(1).Shrink(1).MinWidth(0).SingleLine().Ellipsis("…")
			btn := components.IconButton(ctx, lucide.Columns2(), "Compare duplicate side-by-side", components.IconButtonCompact)
			btn.OnClick(func() { c.OpenCompare(op) })
		})
		return
	}
	target := op.TargetAlbumName
	if target == "" {
		target = "unsorted"
	}
	components.Text(ctx, target).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
}

func (c *Controller) stagingStatusCell(ctx *ui.Context, op domain.StagedOperation) {
	tone := components.BadgeNeutral
	label := string(op.Status)
	switch op.Status {
	case domain.StagedStatusDone:
		tone = components.BadgeSuccess
	case domain.StagedStatusFailed:
		tone = components.BadgeDanger
	default:
		if op.IsDuplicate {
			tone = components.BadgeWarning
			label = "duplicate"
		}
	}
	components.Badge(ctx, label, components.BadgeOptions{Tone: tone})
}
