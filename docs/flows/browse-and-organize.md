# Browse & Organize

- **Status:** Live
- **Actor:** User / Thumbnail Worker Pool
- **Last updated:** 2026-12-31
- **Previous flow:** [Drive Onboarding](drive-onboarding.md) · [Discover & Staging](discover-and-staging.md)
- **Next flow:** [Media Viewing](media-viewing.md)
- **Master map:** [App Flows](README.md) · [Implementation Status](../implementation/status.md)

## Preconditions

- Active drive opened in `LibrarySession` with an initialized `.media_library.db`.

## Steps

### Step 1: Browse & Filter Media Catalog *(Live)*

- **Route / Trigger:** `ScreenCatalog` via sidebar, Dashboard link, `Cmd/Ctrl+2`, or `Cmd/Ctrl+K` palette.
- **Action:** Render media items in a virtualized `components.GridView` using [`MediaCard`](../components/mediacard.md) tiles backed by the async ffmpeg/WebP thumbnail pipeline (`.media_thumbnails/` + 256-entry in-memory LRU cache) when the drive's `load_thumbs` setting is enabled (falling back to lightweight typed placeholders when `load_thumbs` is off). Filter bar provides FTS5/LIKE search (`components.TextBox`), media-type segmented tabs (`All` / `Images` / `Videos` / `Favorites`), tag filter (`components.Select`), and sort selector initialized from the drive's `default_sort` / `default_sort_order` (`Date`, `Added`, `Name`, `Size`, asc/desc toggle).
- **Next / Branch:**
  - Single-click selects a tile; `Cmd/Ctrl`-click or `Shift`-click builds multi-selection and reveals the bottom-center floating selection bar (`components.FloatingButtonGroup`) with **Favorite / Unfavorite** (disabled and rejected with a warning on read-only drives) and **Clear selection**. Bounded catalog pagination uses [`PaginationBar`](../components/paginationbar.md) (`3ce58dd`, `8a033d5`; see [thumbnails-and-media-catalog.md](../features/thumbnails-and-media-catalog.md)). Catalog grid multi-select **Tag**, **Move-to-Album**, and **Stage-Delete** floating toolbar actions are a deferred follow-up.
  - Double-click or `Enter` (`OnSubmit`) opens the item via `OnOpen` → `ScreenViewer` (currently a placeholder until Slice 6).
  - Empty library → `EmptyState` with **Go to Discover** (or **Refresh** on read-only drives); no matching items → `EmptyState` with **Clear Filters**; query error → `EmptyState` with **Retry**.
- **Feature:** [Thumbnail Pipeline & Virtualized Media Catalog](../features/thumbnails-and-media-catalog.md) *(Done)*
- **Known bugs:** None.

### Step 2: Manage Albums & Tags *(Live)*

- **Route / Trigger:** `ScreenAlbums` via sidebar.
- **Action:**
  - In the **Albums Gallery**, search albums (`components.TextBox`), view item counts and `format.Bytes` totals, open an album, or handle loading (`ProgressRing`), error, empty-library, and no-match `EmptyState` views.
  - In the **Album Detail View**, a compact single-row header (`IconButton` `Back`, `Rename`, `Merge`, `Delete`, inline path/description, combined count · size `Badge`) sits above a single wrapping filter/sort bar with debounced search (`components.TextBox`), media-type segmented tabs (`All` / `Images` / `Videos` / `Favorites`), album-scoped tag filter (`components.Select`), sort selector (`Date`, `Added`, `Name`, `Size`, initialized from the drive's `default_sort` / `default_sort_order`), and asc/desc toggle (`components.ToggleButton`), with inline `Showing X of Y` and `Clear`. Browse bare [`MediaCard`](../components/mediacard.md) tiles and use the flat right-click context menu to open an item (`OnOpenItem` → `ScreenViewer`), move single or multi-selected items via the searchable Move modal, edit tags via the `TagInput` modal, or remove members from the album.
  - Create, Rename, Merge (DB-only — physical files remain untouched on disk), or Delete albums via four always-built Onevra `components.Dialog` roots; Delete uses `components.HoldToConfirm` (`HoldDanger`) confirming that media files remain safe on disk.
  - Read-only drives disable write controls in the UI and enforce controller-level read-only guards emitting `components.ToastWarning`.
- **Next / Branch:** Album state updates emit `EventAlbumsChanged`, `discover.OnMediaChanged` refreshes albums, and `albums.OnMediaChanged` refreshes Dashboard data, calls `catalog.Refresh()`, and publishes `EventAlbumsChanged`. Catalog multi-select **Tag**, **Move-to-Album**, and **Stage-Delete** floating toolbar actions, member-row thumbnail bitmaps, and album detail pagination UI (backend `ListAlbumMediaPage` is already shipped) are deferred follow-ups.
- **Feature:** [Albums Gallery, Consolidation & First-Class Tags](../features/albums-and-tags.md) *(Done)*
- **Known bugs:** None.

### Step 3: Quick Jump via Command Palette *(Live)*

- **Route / Trigger:** User presses `Cmd/Ctrl+K` anywhere in the main shell (or clicks the Command Palette search button in the sidebar toolbar). Direct navigation shortcuts: `Cmd/Ctrl+1` (Home), `Cmd/Ctrl+2` (Catalog), `Cmd/Ctrl+3` (Albums), `Cmd/Ctrl+4` (Discover), `Cmd/Ctrl+,` (Settings).
- **Action:** Open Onevra `components/command` `CommandDialog` indexing Navigation screens, Quick Actions (`Start Scan`, `Refresh Dashboard`, `Refresh Drives`, `Toggle Theme`, `Disconnect Drive`), active-drive Albums, and mounted Drives. When opened over the Viewer, `Escape` closes the palette first without exiting the Viewer.
- **Next / Branch:** Selecting a result executes the action or switches screen/album/drive immediately.
- **Feature:** [Global Command Palette & Shortcuts](../features/command-palette-and-shortcuts.md) *(Done)*
- **Known bugs:** None.

## Exit & Terminal States

- User opens an item → transitions to [Media Viewing](media-viewing.md).
- User stages deletions → transitions to [Discover & Staging](discover-and-staging.md#step-3-review-staged-operations--compare-duplicates-live) *(catalog batch Stage-Delete toolbar action is a deferred follow-up)*.

## Edge Cases & Recovery

- **Missing thumbnail or missing ffmpeg:** Image thumbnails fall back to pure-Go JPEG decoding cached under the `.webp` filename and content-sniffed on decode (e.g., `ui.DecodeImage`); video thumbnails degrade gracefully to a typed placeholder icon with a single non-blocking warning toast per attach.
- **Read-only drive:** Search, filter, browse, and viewing stay fully enabled; album CRUD, tagging, move, and remove actions are disabled in the UI and rejected by controller guards with a warning toast, while member tags render as static `components.Badge` pills.
