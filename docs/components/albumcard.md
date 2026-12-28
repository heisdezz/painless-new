# AlbumCard

- **Path:** `internal/ui/components/albumcard`
- **Last updated:** 2026-12-28
- **Index:** [Custom UI Components](README.md)
- **Used in:** [Albums Gallery, Consolidation & First-Class Tags](../features/albums-and-tags.md) · [Browse & Organize](../flows/browse-and-organize.md)

## Purpose

Presentational album tile for grid layouts: cover thumbnail (the album's
newest member), name, item-count/size badges, relative path, and description.
Use it inside Onevra `components.GridView` cells (as the Albums gallery does)
instead of assembling ad-hoc album rows; it mirrors `MediaCard`'s contract.

## Constants & Types

- `CardWidth float32 = 210`
- `CardHeight float32 = 232`
- `PreviewHeight float32 = 118`

## Props / Parameters / Callbacks

`AlbumCard(c *ui.Context, opts Options) ui.Element`

| Name | Type | Required / Default | Description |
| :--- | :--- | :--- | :--- |
| `Name` | `string` | Required | Album display name (also the card's accessible label) |
| `RelativePath` | `string` | Optional | Muted path line under the badges |
| `Description` | `string` | Optional | Muted single-line description |
| `ItemCount` | `int64` | `0` | Rendered as `"N item(s)"` badge |
| `TotalBytes` | `int64` | `0` | Rendered via `format.Bytes` next to the count badge |
| `Cover` | `ui.ImageSource` | Optional (`nil`) | Decoded cover thumbnail, shown cover-fit when `CoverState == ThumbReady` |
| `CoverState` | `mediacard.ThumbState` | `ThumbNone` | `ThumbPending` shows a skeleton; `ThumbNone`/`ThumbFailed` show a `FolderOpen` placeholder |
| `CoverKind` | `domain.MediaKind` | Optional | Cover media kind (reserved for typed placeholder overlays) |
| `Selected` | `bool` | `false` | Renders a `2px` `t.Accent` outline instead of the default `1px` `t.Border` |

## States & Variants

- **Ready cover:** cover-fit image in the 118px preview well.
- **Pending:** two-line `components.Skeleton` while the shared catalog thumbnail loads.
- **No cover / failed / thumbnails off:** muted `FolderOpen` icon placeholder.
- **Selected:** accent outline only; selection background/focus stays with the enclosing grid cell.

## Usage

```go
ctx.Key(fmt.Sprintf("album-card-%d", summary.Album.ID))
albumcard.AlbumCard(ctx, albumcard.Options{
	Name:         summary.Album.Name,
	RelativePath: summary.Album.RelativePath,
	Description:  summary.Album.Description,
	ItemCount:    summary.ItemCount,
	TotalBytes:   summary.TotalBytes,
	Cover:        thumb,
	CoverState:   state,
	Selected:     selected,
})
```

## Notes

- **No interaction handlers:** callers own clicks/selection (grid `OnSubmit`, an explicit Open button, etc.) and stable identity via `c.Key` before calling.
- **Cover identity comes from storage:** `AlbumSummary` carries the newest member's `CoverID`/`CoverHash`/`CoverRelPath`/`CoverMIME`; thumbnails resolve through the catalog `ThumbService` provider injected into the albums controller, so no second thumbnail pipeline runs.
- **MyGo lifetime:** do not retain `*ui.Context` or the returned element beyond the current build pass.
