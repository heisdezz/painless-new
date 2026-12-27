# PaginationBar

- **Path:** `internal/ui/components/paginationbar`
- **Last updated:** 2026-12-27
- **Index:** [Custom UI Components](README.md)
- **Used in:** [Thumbnail Pipeline & Virtualized Media Catalog](../features/thumbnails-and-media-catalog.md) *(future: Albums)*

## Purpose

Pure pagination math helpers and a compact, hairline-topped footer bar composed from Onevra/MyGo primitives (`components.Text`, `components.Select`, `components.IconButton`, and `lucide` chevron icons). Use it below virtualized media grids and lists so screens load bounded SQLite pages instead of materializing all rows at once.

## Constants & Helpers

- `DefaultPageSize = 60` — default items per page (divides evenly across 2, 3, 4, 5, and 6-column desktop grids).
- `PageSizeOptions = []int{60, 120, 240}` — default selectable page sizes.
- `TotalPages(total int64, pageSize int) int` — 1-based page count, always returning at least `1`.
- `ClampPage(page int, total int64, pageSize int) int` — clamps a 1-based page into `[1, TotalPages(total, pageSize)]`.
- `Offset(page, pageSize int) int` — zero-based SQL `OFFSET` for a 1-based page and page size.
- `ItemRange(page, pageSize int, total int64) (start, end int64)` — 1-based inclusive item range displayed on `page` (`(0, 0)` when `total <= 0`).
- `FormatCount(n int64) string` — ASCII comma-separated integer formatting (e.g. `10000` -> `"10,000"`).

## Props / Parameters / Callbacks

`PaginationBar(c *ui.Context, opts Options) ui.Element`

| Name | Type | Required / Default | Description |
| :--- | :--- | :--- | :--- |
| `Page` | `int` | Required | Current 1-based page number (clamped to `[1, TotalPages]`) |
| `PageSize` | `int` | Optional (`DefaultPageSize`) | Active number of items per page |
| `PageSizeChoice` | `*int` | Optional (`nil`) | When non-nil, renders a Onevra `Select` dropdown bound directly on the UI thread; callers watch `*PageSizeChoice` for changes and reset to page `1` |
| `PageSizeChoices` | `[]int` | Optional (`PageSizeOptions`) | Overrides the selectable page sizes when non-empty |
| `Total` | `int64` | Required | Total matching rows across all pages |
| `Disabled` | `bool` | Optional (`false`) | Disables navigation buttons and the page-size dropdown while loading |
| `OnPage` | `func(page int)` | Optional (`nil`) | Called with the clamped target 1-based page when First, Previous, Next, or Last is clicked and changes the page |

## States & Variants

- **Empty (`Total <= 0`):** Displays `"0 items"` and `"Page 1 of 1"` with all navigation buttons disabled.
- **First page (`Page == 1`):** First and Previous buttons are disabled; Next and Last are enabled when `TotalPages > 1`.
- **Last page (`Page == TotalPages`):** Next and Last buttons are disabled; First and Previous are enabled when `TotalPages > 1`.
- **Loading (`Disabled: true`):** Navigation buttons and the page-size `Select` trigger are disabled so users cannot stack conflicting page transitions.
- **Without page-size selector (`PageSizeChoice == nil`):** Omits the `Select` dropdown while keeping the range label and navigation controls.

## Usage

```go
ctx.Key("catalog-pagination-bar")
paginationbar.PaginationBar(ctx, paginationbar.Options{
	Page:           snap.Page,
	PageSize:       snap.PageSize,
	PageSizeChoice: &c.pageSizeChoice,
	Total:          snap.Total,
	Disabled:       snap.Loading,
	OnPage:         c.SetPage,
})
```

## Notes

- **`PageSizeChoice` binding:** Mirrors `FilterBar`'s Onevra `components.Select` binding—the dropdown writes directly to `*PageSizeChoice` on the UI thread. Callers should inspect `*PageSizeChoice` after rendering (for example, `c.checkFilterChange()`), apply the new size, reset to page `1`, and reload.
- **Floating selection bar placement:** Render `PaginationBar` as a sibling *below* the growing grid container (`ui.Box(...).Grow(1)`), and place any absolute-positioned floating selection overlay *inside* that grid container so it never overlaps the pagination footer.
- **Stable identity:** Keys child controls internally (`pagination-page-size`, `pagination-first`, `pagination-prev`, `pagination-next`, `pagination-last`); callers should still apply an outer `c.Key(...)` when multiple bars can appear.
- **MyGo lifetime:** Do not retain `*ui.Context` or the returned `ui.Element` beyond the current build pass.
