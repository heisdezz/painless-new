package discover

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/domain"
)

func (c *Controller) buildConfirmDialog(ctx *ui.Context, snap Snapshot) {
	t := ctx.Theme()
	c.mu.Lock()
	openPtr := &c.confirmOpen
	delPtr := &c.deleteConfirmed
	c.mu.Unlock()

	ctx.Key("confirm-execute-dialog")
	components.Dialog(ctx, openPtr, components.DialogOptions{Label: "Confirm staging execution"}, func(panel ui.Element) {
		ui.Column(ctx).Padding(20).Gap(14).FillWidth().Children(func() {
			components.Text(ctx, "Consolidate & Execute").FontSize(16).Bold().TextColor(t.Text)
			summary := fmt.Sprintf("Execute %d pending operation(s)? Files move atomically with a rollback journal saved in .painless/staging-journal.json.", snap.PendingCount)
			if snap.DeleteCount > 0 {
				summary += fmt.Sprintf(" Warning: %d file(s) will be permanently deleted.", snap.DeleteCount)
			}
			components.Text(ctx, summary).FontSize(13).TextColor(t.TextMuted)

			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Spacer(ctx)
				components.Button(ctx, "Cancel", components.ButtonOutline).OnClick(func() {
					c.mu.Lock()
					c.confirmOpen = false
					c.deleteConfirmed = false
					c.mu.Unlock()
				})
				if snap.DeleteCount > 0 {
					hold := components.HoldToConfirm(ctx, delPtr, "Hold to Execute & Delete", components.HoldToConfirmOptions{
						ConfirmedLabel: "Executing…",
						Tone:           components.HoldDanger,
					})
					if hold.Changed() {
						c.ExecuteStaging()
					}
				} else {
					components.Button(ctx, "Execute Now", components.ButtonPrimary).OnClick(c.ExecuteStaging)
				}
			})
		})
	})
}

func (c *Controller) buildRollbackDialog(ctx *ui.Context, _ Snapshot) {
	t := ctx.Theme()
	c.mu.Lock()
	openPtr := &c.rollbackOpen
	confirmPtr := &c.rollbackConfirm
	c.mu.Unlock()

	ctx.Key("rollback-dialog")
	components.Dialog(ctx, openPtr, components.DialogOptions{Label: "Confirm rollback"}, func(_ ui.Element) {
		ui.Column(ctx).Padding(20).Gap(14).FillWidth().Children(func() {
			components.Text(ctx, "Rollback Last Execution").FontSize(16).Bold().TextColor(t.Text)
			components.Text(ctx, "Moves recorded files back to their original paths and restores their previous catalog album assignments.").FontSize(13).TextColor(t.TextMuted)
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Spacer(ctx)
				components.Button(ctx, "Cancel", components.ButtonOutline).OnClick(func() {
					c.mu.Lock()
					c.rollbackOpen = false
					c.rollbackConfirm = false
					c.mu.Unlock()
				})
				hold := components.HoldToConfirm(ctx, confirmPtr, "Hold to Rollback", components.HoldToConfirmOptions{
					ConfirmedLabel: "Rolling back…",
					Icon:           lucide.Undo2(),
					Tone:           components.HoldAccent,
				})
				if hold.Changed() {
					c.RollbackLast()
				}
			})
		})
	})
}

func (c *Controller) buildCompareDialog(ctx *ui.Context) {
	t := ctx.Theme()
	c.mu.Lock()
	openPtr := &c.compareOpen
	posPtr := &c.comparePos
	target := c.compareTarget
	srcImg := c.compareSrcImg
	dupImg := c.compareDupImg
	loading := c.compareLoading
	loadErr := c.compareLoadErr
	c.mu.Unlock()

	ctx.Key("compare-duplicate-dialog")
	components.Dialog(ctx, openPtr, components.DialogOptions{Label: "Compare duplicate files"}, func(_ ui.Element) {
		ui.Column(ctx).Padding(20).Gap(12).FillWidth().Children(func() {
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				components.Text(ctx, "Duplicate Comparison").FontSize(16).Bold().TextColor(t.Text)
				ui.Spacer(ctx)
				components.IconButton(ctx, lucide.X(), "Close comparison", components.IconButtonPlain).OnClick(func() {
					c.mu.Lock()
					c.compareOpen = false
					c.mu.Unlock()
				})
			})
			if target == nil {
				return
			}
			components.Text(ctx, fmt.Sprintf("New: %s  ·  Existing: %s", target.SourceRelPath, target.DuplicateRelPath)).
				FontSize(12).
				TextColor(t.TextMuted)

			switch {
			case loading:
				ui.Box(ctx).FillWidth().Height(220).Center().Children(func() {
					components.ProgressRing(ctx, -1).Label("Loading preview")
				})
			case loadErr != "":
				components.Text(ctx, loadErr).FontSize(12).TextColor(t.Warning)
			default:
				components.ImageCompare(ctx, posPtr,
					func() {
						if srcImg != nil {
							ui.Image(ctx, srcImg).Fill().Fit(ui.Contain)
						}
					},
					func() {
						if dupImg != nil {
							ui.Image(ctx, dupImg).Fill().Fit(ui.Contain)
						}
					},
					components.ImageCompareOptions{
						BeforeLabel: "Discovered",
						AfterLabel:  "Existing",
						AspectRatio: 16.0 / 10.0,
					},
				).Label("Duplicate visual comparison").FillWidth()
			}

			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				components.Button(ctx, "Keep Both (Ignore)", components.ButtonOutline).OnClick(func() {
					c.staging.SetAction(target.ID, domain.StagedActionIgnore)
					c.mu.Lock()
					c.compareOpen = false
					c.mu.Unlock()
					c.emitChange()
				})
				ui.Spacer(ctx)
				components.Button(ctx, "Stage Duplicate for Delete", components.ButtonSecondary).OnClick(func() {
					c.staging.SetAction(target.ID, domain.StagedActionDelete)
					c.mu.Lock()
					c.compareOpen = false
					c.mu.Unlock()
					c.emitChange()
				})
			})
		})
	})
}
