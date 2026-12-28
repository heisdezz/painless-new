# InspectorRail

- **Path:** `internal/ui/components/inspectorrail`
- **Last updated:** 2026-12-28
- **Index:** [Custom UI Components](README.md)
- **Used in:** [Media Viewer & Inspector](../features/media-viewer-and-inspector.md) · [Media Viewing](../flows/media-viewing.md)

## Purpose

Presentational metadata rail for the shell's right sidebar: format badge, file
attributes, dimensions & format, EXIF camera details, GPS location, editable
tags, and one-click copy actions. Use it instead of assembling ad-hoc
key/value stacks in feature views; it performs no I/O and imports no feature
packages.

## Props / Parameters / Callbacks

`InspectorRail(c *ui.Context, opts Options) ui.Element`

| Name | Type | Required / Default | Description |
| :--- | :--- | :--- | :--- |
| `Item` | `domain.MediaItem` | Required | Name/path/size/MIME/hash/favorite shown in File Attributes and Library sections |
| `Meta` | `domain.MediaMetadata` | Optional (zero) | Parsed EXIF: dimensions, camera/lens/focal/aperture/exposure/ISO/date, GPS, duration |
| `Tags` | `*[]string` | Optional | Caller-owned slice edited in place by Onevra `TagInput`; `OnTagsChanged(clone)` fires on change |
| `ReadOnly` | `bool` | `false` | Renders tags as `Badge` chips instead of an editable `TagInput` |
| `OnTagsChanged` | `func([]string)` | Optional | Persistence hook (viewer saves to SQLite and emits `EventMediaChanged`) |
| `OnCopyHash` | `func()` | Optional | Enables the "Copy SHA-256 hash" button (caller writes the clipboard) |
| `OnCopyGPS` | `func()` | Optional | Enables the "Copy GPS coordinates" button (caller writes the clipboard) |

Also exports pure helpers `FormatLabel(item) string` (`JPEG`, `PNG`, `MP4`,
`MOV`, …) and `GPSString(meta) string` (`"lat, lon"` at 6dp, or `""`).

## States & Variants

- **Format badge:** neutral `Badge` whose text is tinted `theme.SignalBlue` (informational blue is reserved for format badges/tags).
- **Sections with no data** (no camera EXIF, no GPS, no duration) are omitted entirely rather than rendered empty.
- **Read-only:** tags render as badges; copy buttons still work when callbacks are set.

## Usage

```go
inspectorrail.InspectorRail(ctx, inspectorrail.Options{
	Item: item, Meta: meta, Tags: &tags, ReadOnly: readOnly,
	OnTagsChanged: func(names []string) { ctrl.SaveTags(names) },
	OnCopyHash:    func() { ctx.WriteClipboard(item.FileHash) },
	OnCopyGPS:     func() { ctx.WriteClipboard(inspectorrail.GPSString(meta)) },
})
```

## Notes

- **Lifetime:** do not retain `*ui.Context` or the returned element beyond the build pass; `Tags` must point at caller-owned storage that outlives the build (the viewer clones its snapshot tags per build and saves on `Changed`).
- **Stable identity:** give the parent a `ctx.Key(...)` before calling so `TagInput` state survives rebuilds.
- Sizes/durations use `internal/lib/format`; GPS uses 6 decimal places.
