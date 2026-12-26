# MediaCard

- **Path:** `internal/ui/components/mediacard`
- **Last updated:** 2026-12-27
- **Index:** [Custom UI Components](README.md)
- **Used in:** [Thumbnail Pipeline & Virtualized Media Catalog](../features/thumbnails-and-media-catalog.md) · [Browse & Organize](../flows/browse-and-organize.md) *(future: Dashboard, Albums)*

## Purpose

Presentational tile displaying a media item's thumbnail (or loading/typed placeholder), optional favorite and video duration overlays, file name, formatted byte size, and media kind. Use it inside grid layouts (such as Onevra `components.GridView`) instead of assembling ad-hoc image/metadata card stacks.

## Constants & Types

- `CardWidth float32 = 168`
- `CardHeight float32 = 188`
- `PreviewHeight float32 = 110`
- `ThumbState` enum: `ThumbNone`, `ThumbPending`, `ThumbReady`, `ThumbFailed`

## Props / Parameters / Callbacks

`MediaCard(c *ui.Context, opts Options) ui.Element`

| Name | Type | Required / Default | Description |
| :--- | :--- | :--- | :--- |
| `Item` | `domain.MediaItem` | Required | Media metadata providing display name (`Item.Name()`), `FileSize`, `Kind()`, `IsFavorite`, and optional `DurationSeconds` |
| `Thumb` | `ui.ImageSource` | Optional (`nil`) | Decoded thumbnail image rendered when `State == ThumbReady` |
| `State` | `ThumbState` | Optional (`ThumbNone`) | Controls preview rendering (`ThumbPending` skeleton, `ThumbReady` cover-fit image, `ThumbNone`/`ThumbFailed` typed Lucide icon) |
| `Selected` | `bool` | Optional (`false`) | Renders a `2px` `t.Accent` outline instead of the default `1px` `t.Border` without adding a duplicate background fill |

## States & Variants

- **Default (`ThumbNone` / `ThumbFailed`):** `t.Surface` card with `1px` `t.Border`, `t.Background` preview well, and muted `28x28` Lucide placeholder icon (`Image`, `Clapperboard`, `AudioLines`, or `File`).
- **Pending (`ThumbPending`):** Renders a 2-line Onevra `components.Skeleton` (`Label: "Loading preview"`) inside the preview area.
- **Ready (`ThumbReady` + non-nil `Thumb`):** Renders `components.Image` cover-fit with `8px` radius. Falls back to the typed Lucide icon if `Thumb` is `nil`.
- **Selected (`Selected: true`):** Uses `Border(2, t.Accent)` outline only; leaves background fill/tinting to the enclosing grid container so selections do not double-fill.
- **Favorite overlay (`Item.IsFavorite`):** Top-right `22x22` circular chip with `t.Surface.Alpha(0.88)`, `Border(1, t.Border)`, and `14x14` `lucide.Heart` in `t.Accent` for crisp contrast in both dark and light themes.
- **Video duration pill (`MediaKindVideo` and `DurationSeconds > 0`):** Bottom-right translucent pill (`ui.RGBA(0, 0, 0, 0.7)`) with `ui.RGB(255, 255, 255)` text formatted by `format.DurationLabel`.

## Usage

```go
ctx.Key(fmt.Sprintf("media-card-%d", item.ID))
mediacard.MediaCard(ctx, mediacard.Options{
	Item:     item,
	Thumb:    thumb,
	State:    state,
	Selected: selected,
})
```

## Notes

- **No interaction handlers:** `MediaCard` does not attach click, double-click, or selection callbacks and does not paint a selection background fill. Callers (typically Onevra `components.GridView`) own interaction, selection tinting, and stable identity via `c.Key("media-card-<id>")`.
- **MyGo lifetime:** Do not retain `*ui.Context` or the returned `ui.Element` beyond the current build pass.
- **Metadata formatting:** Uses `format.Bytes` for file size and `format.DurationLabel` (`M:SS` / `H:MM:SS`) for video duration.
