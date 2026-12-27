package albums

import (
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/ui/components/emptystate"
)

// View renders the Albums screen inside the Onevra shell content area.
// It dispatches between the searchable album gallery and the selected album
// detail view while keeping all four dialog overlay roots alive every frame.
// View performs zero disk, SQLite, or background I/O.
func (c *Controller) View(ctx *ui.Context, topInset float32) {
	snap := c.Snapshot()
	if snap.Drive == nil {
		ctx.Key("albums-no-drive")
		ui.Box(ctx).Fill().Children(func() {
			emptystate.EmptyState(ctx, emptystate.Options{
				Icon:        lucide.HardDrive,
				Title:       "No drive selected",
				Description: "Select a drive from Home to manage albums.",
			})
		})
		c.buildDialogs(ctx, snap)
		return
	}

	topPad := max(float32(24), topInset+16)

	ui.Column(ctx).Fill().Padding(topPad, 28, 16, 28).Gap(12).Children(func() {
		if snap.SelectedAlbum != nil {
			c.buildDetailView(ctx, snap)
		} else {
			c.buildGalleryView(ctx, snap)
		}
	})

	// Always build dialog roots outside gallery/detail branches so Onevra
	// preserves overlay enter/exit transitions and focus restoration.
	c.buildDialogs(ctx, snap)
}
