// Package emptystate provides a reusable empty/disconnected placeholder
// combining a Lucide icon, title, description, and optional primary action.
package emptystate

import (
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
)

// Options configures an EmptyState placeholder.
type Options struct {
	Icon        func() *ui.SVG
	Title       string
	Description string
	ActionLabel string
	OnAction    func()
}

// EmptyState renders a centered empty-state placeholder using Onevra controls.
// Use for zero-drive, empty-library, no-search-results, and planned-slice views
// instead of ad-hoc inline empty screens.
func EmptyState(c *ui.Context, opts Options) ui.Element {
	t := c.Theme()
	return ui.Column(c).Fill().Center().Gap(12).Padding(32).Children(func() {
		if opts.Icon != nil {
			ui.Box(c).
				Size(52, 52).
				Center().
				Radius(14).
				Background(t.Surface).
				Border(1, t.Border).
				Children(func() {
					components.Icon(c, opts.Icon).Size(24, 24).TextColor(t.TextMuted)
				})
		}
		if opts.Title != "" {
			components.Text(c, opts.Title).FontSize(18).Bold().TextColor(t.Text)
		}
		if opts.Description != "" {
			components.Text(c, opts.Description).
				FontSize(13).
				TextColor(t.TextMuted).
				TextAlign(ui.Center).
				MaxWidth(420)
		}
		if opts.ActionLabel != "" {
			btn := components.Button(c, opts.ActionLabel, components.ButtonPrimary)
			if opts.OnAction != nil {
				btn.OnClick(opts.OnAction)
			}
		}
	})
}
