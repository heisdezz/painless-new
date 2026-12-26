# Browse & Organize

- **Status:** Planned
- **Actor:** User / Thumbnail Worker Pool
- **Last updated:** 2026-12-26
- **Previous flow:** [Drive Onboarding](drive-onboarding.md) · [Discover & Staging](discover-and-staging.md)
- **Next flow:** [Media Viewing](media-viewing.md)
- **Master map:** [App Flows](README.md) · [Implementation Status](../implementation/status.md)

## Preconditions

- Active drive opened in `LibrarySession` with an initialized `.media_library.db`.

## Steps

### Step 1: Browse & Filter Media Catalog *(Planned)*

- **Route / Trigger:** `ScreenCatalog` via sidebar, Dashboard link, or `Cmd/Ctrl+K`.
- **Action:** Render media items in a virtualized `components.GridView` using `MediaCard` tiles backed by the async ffmpeg/WebP thumbnail pipeline (`.media_thumbnails/` + in-memory LRU cache) when the drive's `load_thumbs` setting is enabled (falling back to lightweight typed placeholders when `load_thumbs` is off). Filter bar fits at `922px` window width: FTS5/LIKE search (`components.TextBox`), media-type segmented tabs (`All` / `Images` / `Videos` / `Favorites`), tag filter, and sort selector initialized from the drive's `default_sort` / `default_sort_order` (`Date`, `Added`, `Name`, `Size`, asc/desc).
- **Next / Branch:**
  - Single-click a card → opens [Media Viewing](media-viewing.md).
  - `Cmd/Ctrl`-click or `Shift`-click → builds multi-selection and reveals floating selection action bar (`components.FloatingButtonGroup`).
  - No matching items → render `EmptyState` with **Clear Filters** or **Go to Discover** action.
- **Feature:** `thumbnails-and-media-catalog` *(Pending)*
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

- **Missing thumbnail or missing ffmpeg:** Image thumbnails fall back to pure-Go decoding; video thumbnails degrade gracefully to a typed placeholder icon with a clear non-blocking warning in logs.
- **Read-only drive:** Search, filter, browse, and viewing stay fully enabled; album CRUD, tagging, move, and delete actions are hidden/disabled.
