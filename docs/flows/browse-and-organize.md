# Browse & Organize

- **Status:** Partial
- **Actor:** User / Thumbnail Worker Pool
- **Last updated:** 2026-12-27
- **Previous flow:** [Drive Onboarding](drive-onboarding.md) · [Discover & Staging](discover-and-staging.md)
- **Next flow:** [Media Viewing](media-viewing.md)
- **Master map:** [App Flows](README.md) · [Implementation Status](../implementation/status.md)

## Preconditions

- Active drive opened in `LibrarySession` with an initialized `.media_library.db`.

## Steps

### Step 1: Browse & Filter Media Catalog *(Live)*

- **Route / Trigger:** `ScreenCatalog` via sidebar, Dashboard link, or `Cmd/Ctrl+K` *(palette Planned in Slice 7)*.
- **Action:** Render media items in a virtualized `components.GridView` using [`MediaCard`](../components/mediacard.md) tiles backed by the async ffmpeg/WebP thumbnail pipeline (`.media_thumbnails/` + 256-entry in-memory LRU cache) when the drive's `load_thumbs` setting is enabled (falling back to lightweight typed placeholders when `load_thumbs` is off). Filter bar provides FTS5/LIKE search (`components.TextBox`), media-type segmented tabs (`All` / `Images` / `Videos` / `Favorites`), tag filter (`components.Select`), and sort selector initialized from the drive's `default_sort` / `default_sort_order` (`Date`, `Added`, `Name`, `Size`, asc/desc toggle).
- **Next / Branch:**
  - Single-click selects a tile; `Cmd/Ctrl`-click or `Shift`-click builds multi-selection and reveals the bottom-center floating selection bar (`components.FloatingButtonGroup`) with **Favorite / Unfavorite** (disabled and rejected with a warning on read-only drives) and **Clear selection**. Tag, Move, and Delete actions are deferred to Slice 5 (`albums-and-tags`).
  - Double-click or `Enter` (`OnSubmit`) opens the item via `OnOpen` → `ScreenViewer` (currently a placeholder until Slice 6).
  - Empty library → `EmptyState` with **Go to Discover** (or **Refresh** on read-only drives); no matching items → `EmptyState` with **Clear Filters**; query error → `EmptyState` with **Retry**.
- **Feature:** [Thumbnail Pipeline & Virtualized Media Catalog](../features/thumbnails-and-media-catalog.md) *(Done)*
- **Known bugs:** None.

### Step 2: Manage Albums & Tags *(Planned)*

- **Route / Trigger:** `ScreenAlbums` or batch selection bar / context menu in Catalog.
- **Action:**
  - In **Albums**, view album gallery cards with cover thumbnails and item counts; open an album to browse its members.
  - Create, rename, merge, or delete albums via Onevra `components.Dialog` / `HoldToConfirm` (keeping on-drive album folders and SQLite records in sync).
  - Assign/remove tags via `components.TagInput` and toggle favorites on single or multiple items.
  - Move selected items to an album or stage items for deletion (which queues them safely in [Discover & Staging](discover-and-staging.md)).
- **Next / Branch:** Changes emit `EventMediaChanged` so Dashboard, Catalog, and Albums stay synchronized.
- **Feature:** `albums-and-tags` *(Pending)*
- **Known bugs:** None.

### Step 3: Quick Jump via Command Palette *(Planned)*

- **Route / Trigger:** User presses `Cmd/Ctrl+K` anywhere in the main shell.
- **Action:** Open Onevra `components/command` palette indexing mounted drives, screens, albums, and quick actions (Start Scan, Refresh Drives, Toggle Theme, Create Backup).
- **Next / Branch:** Selecting a result executes the action or switches screen/drive immediately.
- **Feature:** `command-palette-and-shortcuts` *(Pending)*
- **Known bugs:** None.

## Exit & Terminal States

- User opens an item → transitions to [Media Viewing](media-viewing.md).
- User stages deletions → transitions to [Discover & Staging](discover-and-staging.md#step-3-review-staged-operations--compare-duplicates-planned).

## Edge Cases & Recovery

- **Missing thumbnail or missing ffmpeg:** Image thumbnails fall back to pure-Go JPEG decoding cached under the `.webp` filename and content-sniffed on decode (e.g., `ui.DecodeImage`); video thumbnails degrade gracefully to a typed placeholder icon with a single non-blocking warning toast per attach.
- **Read-only drive:** Search, filter, browse, and viewing stay fully enabled; album CRUD, tagging, move, and delete actions are hidden/disabled.
