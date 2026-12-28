# Custom UI Components

Index of reusable custom UI components built for Painless under `internal/ui/components/`. **Always check this index and Onevra's built-in catalog before creating a new UI component.**

- **Last updated:** 2026-12-28
- **Tracker:** [Implementation Status](../implementation/status.md) · [Architecture](../architecture.md)

## Reuse-First Policy (Onevra Before Custom)

Use **Onevra** (`github.com/oneo-me/onevra/source`) or MyGo layout primitives first. Only create a custom component under `internal/ui/components/` when composing a product-specific pattern reused across 2+ features:

| UI Need | Use Existing Onevra / MyGo Primitive | Do NOT Rebuild |
| :--- | :--- | :--- |
| Window shell & left/right collapsible sidebars | `shells/sidebar` (`Left`, `Content`, `Right`, `LeftToolbar`) | Custom window chrome or split sidebars |
| Buttons, icon buttons, toggles, floating toolbars | `components.Button`, `IconButton`, `ToggleButton`, `FloatingButtonGroup` | Ad-hoc clickable boxes |
| Destructive confirmation | `components.HoldToConfirm`, `components.AlertDialog`, `components.Dialog` | Custom modal overlays |
| Search, text inputs, selects, switches, sliders | `components.TextBox`, `Select`, `Switch`, `Slider`, `NumberInput` | Custom text fields |
| Tags & free-form labels | `components.TagInput`, `components.Badge` | Custom chip inputs |
| Tabs, breadcrumbs, context menus, popovers | `components.Tabs` (`TabsSegmented` / `TabsUnderline`), `Breadcrumbs`, `ContextMenu`, `Popover`, `Tooltip` | Custom tab bars or menus |
| Grids, lists, trees, tables, scrollbars | `components.GridView`, `List`, `TableVirtualized`, `TreeVirtualized`, `ScrollView`, `ScrollEdgeBar` | Manual viewport scroll math |
| Progress, spinners, skeletons, toasts | `components.Progress`, `Spinner`, `Skeleton`, `components.Toasts` (`c.Toast`) | Custom toast managers |
| Icons & file icons | `icons/lucide`, `components.FileIcon` | Raw inline SVG paths |
| Settings screens | `components.Settings` | Hand-rolled settings row stacks |
| Command palette (`Cmd/Ctrl+K`) | `components/command` | Custom fuzzy launcher overlay |
| Storage treemap & breakdown charts | `components/treemap`, `components/chart` | Custom canvas bar/box charts |
| Duplicate side-by-side comparison | `components/image_compare` | Custom split-wipe image canvas |
| Image pan & zoom gestures | `components/gesture` (`Navigation.Handle`) | Manual pinch/wheel math |
| Layout primitives | MyGo `ui.Column`, `ui.Row`, `ui.Box`, `ui.Spacer`, `ui.Overlay` | — |

Verify exact Onevra signatures against the pinned module before coding:

```sh
go list -m -f '{{.Dir}}' github.com/oneo-me/onevra/source
```

## Custom Component Index

Reusable custom widgets are registered here as their vertical slices ship:

| Component | Path | Status | Purpose | Key Props / Params | Used In | Doc |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `EmptyState` | `internal/ui/components/emptystate` | Live | Consistent empty/disconnected placeholder with Lucide icon, title, subtitle, and optional action | `Icon`, `Title`, `Description`, `ActionLabel`, `OnAction` | [App Shell & Drives](../features/app-shell-and-drives.md) | — |
| `StorageGauge` | `internal/ui/components/storagegauge` | Live | Drive capacity bar with semantic color thresholds (neutral <85%, amber ≥85%, red ≥95%) | `UsedBytes`, `TotalBytes`, `UsedPercent`, `Compact`, `Label` | [App Shell & Drives](../features/app-shell-and-drives.md) | — |
| `MediaCard` | `internal/ui/components/mediacard` | Live | Presentational thumbnail tile with selection outline, favorite badge, video duration pill, and skeleton/icon states | `Item`, `Thumb`, `State`, `Selected` | [Catalog](../features/thumbnails-and-media-catalog.md), [Albums](../features/albums-and-tags.md) (detail members) | [mediacard.md](mediacard.md) |
| `PaginationBar` | `internal/ui/components/paginationbar` | Live | Pure pagination math helpers and hairline-topped footer bar with item range, optional page-size `Select`, and First/Prev/Next/Last buttons | `Page`, `PageSize`, `PageSizeChoice`, `PageSizeChoices`, `Total`, `Disabled`, `OnPage` | [Catalog](../features/thumbnails-and-media-catalog.md) *(future: Albums)* | [paginationbar.md](paginationbar.md) |
| `AlbumCard` | `internal/ui/components/albumcard` | Live | Presentational album grid tile with cover thumbnail (newest member), folder placeholder/skeleton states, count/size badges, path and description | `Name`, `RelativePath`, `Description`, `ItemCount`, `TotalBytes`, `Cover`, `CoverState`, `Selected` | [Albums](../features/albums-and-tags.md) | [albumcard.md](albumcard.md) |
| `InspectorRail` | `internal/ui/components/inspectorrail` | Live | Hairline-divided key/value metadata rail (File Attributes, Dimensions & Format, EXIF Camera, GPS, Tags) with SignalBlue format badge and SHA-256/GPS copy actions | `Item`, `Meta`, `Tags *[]string`, `ReadOnly`, `OnTagsChanged`, `OnCopyHash`, `OnCopyGPS` | [Viewer](../features/media-viewer-and-inspector.md) | [inspectorrail.md](inspectorrail.md) |

## Documentation Rules for Custom Components

1. **In-code Go doc comment (required):** Every exported component constructor must have a `//` doc comment stating what it does, when to use it, and any non-obvious inputs or MyGo lifetime requirements.
2. **Index registration:** Add/update the row in the table above in the same commit that introduces the component.
3. **Detail spec (`docs/components/<component-slug>.md`):** Create a dedicated doc for non-trivial composite components (e.g. `MediaCard`, `InspectorRail`) using the template below.

### Detailed Component Doc Template (`docs/components/<component-slug>.md`)

```markdown
# <ComponentName>

- **Path:** `internal/ui/components/<pkg>`
- **Last updated:** YYYY-MM-DD
- **Index:** [Custom UI Components](README.md)
- **Used in:** [<Feature Name>](../features/<feature-slug>.md) · [<Flow Name>](../flows/<flow-slug>.md)

## Purpose

One-to-two sentences on what this component solves and when to use it instead of a raw Onevra control.

## Props / Parameters / Callbacks

| Name | Type | Required / Default | Description |
| :--- | :--- | :--- | :--- |
| `Title` | `string` | Required | Heading text |

## States & Variants

- **Default / Selected / Loading / Disabled:** how each renders under dark and light themes.

## Usage

```go
// Minimal snippet showing typical invocation inside a MyGo/Onevra builder.
```

## Notes

Keyboard/focus behavior, `c.Key(...)` requirements, wrapped Onevra primitives, or known limitations.
```
