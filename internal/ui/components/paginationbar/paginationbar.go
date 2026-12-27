// Package paginationbar provides pure pagination math helpers and a reusable
// bottom pagination bar composed from Onevra/MyGo primitives.
// Use on catalog, album detail, and any other large media list/grid screen so
// pages load bounded slices from SQLite instead of materializing all rows.
package paginationbar

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// DefaultPageSize is the default number of media items per page.
// 60 divides evenly across 2, 3, 4, 5, and 6-column desktop grids.
const DefaultPageSize = 60

// PageSizeOptions are the default selectable page sizes shown in PaginationBar.
var PageSizeOptions = []int{60, 120, 240}

// TotalPages returns the 1-based page count for total rows and pageSize.
// It always returns at least 1 so empty or single-page states stay valid.
func TotalPages(total int64, pageSize int) int {
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	if total <= 0 {
		return 1
	}
	ps := int64(pageSize)
	pages := (total + ps - 1) / ps
	if pages < 1 {
		return 1
	}
	return int(pages)
}

// ClampPage clamps a 1-based page index into [1, TotalPages(total, pageSize)].
func ClampPage(page int, total int64, pageSize int) int {
	maxPage := TotalPages(total, pageSize)
	if page < 1 {
		return 1
	}
	if page > maxPage {
		return maxPage
	}
	return page
}

// Offset returns the zero-based SQL OFFSET for a 1-based page and pageSize.
func Offset(page, pageSize int) int {
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	if page < 1 {
		page = 1
	}
	return (page - 1) * pageSize
}

// ItemRange returns the 1-based inclusive start and end item indices displayed
// on page for total items. Returns (0, 0) when total <= 0.
func ItemRange(page, pageSize int, total int64) (start, end int64) {
	if total <= 0 {
		return 0, 0
	}
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	clamped := ClampPage(page, total, pageSize)
	start = int64(clamped-1)*int64(pageSize) + 1
	end = min(start+int64(pageSize)-1, total)
	return start, end
}

// FormatCount formats a non-negative integer with ASCII comma separators
// (for example, 10000 -> "10,000").
func FormatCount(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + (len(s)-1)/3 + 1)
	if neg {
		b.WriteByte('-')
	}
	lead := len(s) % 3
	if lead == 0 {
		lead = 3
	}
	b.WriteString(s[:lead])
	for i := lead; i < len(s); i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// Options configures PaginationBar.
type Options struct {
	// Page is the current 1-based page number.
	Page int
	// PageSize is the active number of items per page (defaults to DefaultPageSize when <= 0).
	PageSize int
	// PageSizeChoice, when non-nil, binds a Onevra Select dropdown for choosing
	// the page size directly on the UI thread. Callers watch *PageSizeChoice for
	// changes (mirroring FilterBar Select bindings) and reset to page 1.
	PageSizeChoice *int
	// PageSizeChoices overrides PageSizeOptions when non-empty.
	PageSizeChoices []int
	// Total is the total number of matching rows across all pages.
	Total int64
	// Disabled disables navigation buttons and the page-size dropdown while loading.
	Disabled bool
	// OnPage is invoked with the target 1-based page number when the user clicks
	// First, Previous, Next, or Last.
	OnPage func(page int)
}

// PaginationBar renders a compact hairline-topped footer bar with the active
// item range ("1–60 of 10,000"), an optional page-size Onevra Select, and
// First / Previous / Next / Last icon buttons.
// Use below virtualized media grids/lists so navigation stays visible while
// scrolling; callers should keep any floating selection overlay inside the grid
// container above this bar.
func PaginationBar(c *ui.Context, opts Options) ui.Element {
	t := c.Theme()
	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	totalPages := TotalPages(opts.Total, pageSize)
	page := ClampPage(opts.Page, opts.Total, pageSize)
	start, end := ItemRange(page, pageSize, opts.Total)

	rangeText := "0 items"
	if opts.Total > 0 {
		rangeText = fmt.Sprintf("%s–%s of %s", FormatCount(start), FormatCount(end), FormatCount(opts.Total))
	}

	canPrev := !opts.Disabled && opts.Total > 0 && page > 1
	canNext := !opts.Disabled && opts.Total > 0 && page < totalPages
	emitPage := func(target int) {
		if opts.OnPage == nil {
			return
		}
		clamped := ClampPage(target, opts.Total, pageSize)
		if clamped != page {
			opts.OnPage(clamped)
		}
	}

	choices := opts.PageSizeChoices
	if len(choices) == 0 {
		choices = PageSizeOptions
	}

	return ui.Row(c).
		FillWidth().
		Padding(8, 0, 0, 0).
		AlignItems(ui.Center).
		Gap(10).
		BorderWidth(1, 0, 0, 0).BorderColor(t.Border).
		Children(func() {
			components.Text(c, rangeText).
				FontSize(12).
				TextColor(t.TextMuted).
				Shrink(0)

			ui.Spacer(c)

			if opts.PageSizeChoice != nil {
				c.Key("pagination-page-size")
				ui.Box(c).Width(104).Shrink(0).Children(func() {
					activeLabel := fmt.Sprintf("%d / page", *opts.PageSizeChoice)
					sel := components.Select(c, opts.PageSizeChoice)
					sel.Trigger.FillWidth().Label("Items per page").Disabled(opts.Disabled).Children(func() {
						components.Text(c, activeLabel).SingleLine()
					})
					sel.Popup(func(panel ui.Element) {
						panel.MinWidth(116)
						for _, sz := range choices {
							sz := sz
							item := sel.Item(sz)
							item.Children(func() {
								components.Text(c, fmt.Sprintf("%d / page", sz)).SingleLine()
							})
						}
					})
				})
			}

			ui.Row(c).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
				c.Key("pagination-first")
				first := components.IconButton(c, lucide.ChevronFirst(), "First page", components.IconButtonCompact).
					Disabled(!canPrev)
				if first.Clicked() {
					emitPage(1)
				}

				c.Key("pagination-prev")
				prev := components.IconButton(c, lucide.ChevronLeft(), "Previous page", components.IconButtonCompact).
					Disabled(!canPrev)
				if prev.Clicked() {
					emitPage(page - 1)
				}

				components.Text(c, fmt.Sprintf("Page %s of %s", FormatCount(int64(page)), FormatCount(int64(totalPages)))).
					FontSize(12).
					TextColor(t.Text).
					Padding(0, 6).
					SingleLine()

				c.Key("pagination-next")
				next := components.IconButton(c, lucide.ChevronRight(), "Next page", components.IconButtonCompact).
					Disabled(!canNext)
				if next.Clicked() {
					emitPage(page + 1)
				}

				c.Key("pagination-last")
				last := components.IconButton(c, lucide.ChevronLast(), "Last page", components.IconButtonCompact).
					Disabled(!canNext)
				if last.Clicked() {
					emitPage(totalPages)
				}
			})
		})
}
