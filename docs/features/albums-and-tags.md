# Albums Gallery, Consolidation & First-Class Tags

- **Status:** Done
- **Completed:** 2026-12-28
- **Scope:** Vertical Slice (Logic + Onevra UI)
- **Tracker:** [Implementation Status](../implementation/status.md)
- **Flows:** [Browse & Organize](../flows/browse-and-organize.md)
- **Components:** [Custom UI Components](../components/README.md) (reuses [`EmptyState`](../components/README.md) and [`MediaCard`](../components/mediacard.md); gallery tiles use [`AlbumCard`](../components/albumcard.md); Onevra `GridView`, `Dialog`, `TagInput`, `Select`, `Tabs`, `ToggleButton`, `HoldToConfirm`, `TextBox`, `Badge`, `Button`, `IconButton`, `ProgressRing`, `lucide.Trash`)

## Overview

Adds transactional album and tag repository operations, safe on-drive album folder helpers, a generation-guarded `albums.Controller`, and the **Albums** screen (`ScreenAlbums`) with searchable gallery cards, a compact member detail view with filters and sorting, inline tagging, move-to-album reassignment, and Onevra `Dialog` flows wired end-to-end into `internal/app`.

Gallery/detail views are virtualized `GridView` grids: albums render as [`AlbumCard`](../components/albumcard.md) tiles with cover thumbnails, members as bare [`MediaCard`](../components/mediacard.md) tiles (thumbnail + basic details only) with all actions in the card's flat right-click context menu — Open, Move to… (modal with debounced album search + scrollable destination list, capped at 150 rows; right-clicking a card inside a multi-selection moves the whole selection as one batch), Set tags (modal `TagInput` dialog), Delete (remove from album) — both resolving thumbnails through the shared catalog `ThumbService` provider injected at app wiring (no second thumbnail pipeline). Note that Slice 4 bounded catalog pagination (`3ce58dd`, `8a033d5`) is already on `main` and documented separately in [thumbnails-and-media-catalog.md](thumbnails-and-media-catalog.md) and [`PaginationBar`](../components/paginationbar.md).

## Key files

### Logic & Data
- `internal/storage/album_ops.go` / `internal/storage/album_ops_test.go` (`764a1a2`, `7fc4ac1`) — adds `AlbumSummary`, `ListSummaries`, transactional `Update` (exact `substr` prefix rewrite keeping `media_items_fts` synced via its `AFTER UPDATE` trigger), non-destructive `Delete` (preserving `media_items` via FK `ON DELETE SET NULL`), transactional `Merge` (rejecting self-merge and missing target without moving physical files), `ListAlbumMedia` (reusing `scanMediaItemRow`), and `ListAlbumMediaPage` (bounded `LIMIT`/`OFFSET` with total count, `max(0, offset)`, nil-safe).
- `internal/storage/tag_ops.go` / `internal/storage/tag_ops_test.go` (`2f82a3b`) — adds shared `ensureTagTx` helper (`COLLATE NOCASE` lookup preserving canonical DB casing, explicit `sql.ErrNoRows` checks, bounded retry on unique constraint error, documented `BINARY` collation + single-writer WAL assumption), `DeleteTag` (cascading `media_tags`), `TagsForMedia`, single-tx `SetMediaTags` (trim, drop blanks, `strings.EqualFold` dedupe), and single-tx `BatchAddTag`.
- `internal/features/albums/types.go` (`190cdb9`) — `Summary` alias and narrow `AlbumStore`, `MediaStore`, and `TagStore` interfaces with compile-time assertions against `*storage.AlbumRepo`, `*storage.MediaRepo`, and `*storage.TagRepo`.
- `internal/features/albums/folders.go` (`190cdb9`) — `SanitizeAlbumFolder` (replaces `< > : " / \ | ? *`, strips control chars), `AlbumRelPath` (defaults to `driveconfig.DefaultAlbumLocation`), `resolveUnderDriveRoot` traversal guard, `EnsureAlbumFolder`, and non-clobbering `RenameAlbumFolder`.

### State & Controller
- `internal/features/albums/controller.go` (`87f502e`) — generation-guarded async `Refresh`, `RefreshSync`, `Attach`/`CancelAndWait`, `Snapshot`, `OpenAlbum`/`BackToGallery`, dialog state helpers, `CreateAlbum` (empty-dir cleanup on DB failure), `UpdateAlbum` (aborts on disk rename collision, compensating rollback on DB failure with `errors.Join` on double failure), DB-only `MergeAlbums`, non-destructive `DeleteAlbum`, `RemoveMemberFromAlbum`, `MoveMediaToAlbum`, `SaveMediaTags`, dual read-only guards emitting `components.ToastWarning`, and `runAsync` submit helpers.
- `internal/app/events.go`, `internal/app/albums_adapter.go`, `internal/app/app.go` (`791b222`) — adds `EventAlbumsChanged`, `albums_adapter.go` (nil-db guard avoiding typed-nil interfaces), `SelectDrive` `session.OnClose` + `Close()` `CancelAndWait`, `DisconnectDrive` + active hot-unplug detach, `discover.OnMediaChanged` → `albums.Refresh()`, `albums.OnMediaChanged` → dashboard + catalog + `EventAlbumsChanged`, and `ScreenAlbums` routing.

### UI (Onevra / MyGo) & Tests
- `internal/features/albums/view.go` (`602038a`) — top-level `Controller.View` handling no-drive `EmptyState`, dispatching gallery vs compact-headroom detail view (`topPad := max(10, topInset)`, `Padding(topPad, 20, 10, 20)`, `Gap(8)`), and keeping all six dialog overlay roots built every frame.
- `internal/features/albums/gallery_view.go` (`602038a`) — searchable gallery with `TextBox`, `Badge` counts, `format.Bytes`, `ProgressRing` loading state, `EmptyState` variants (error, empty library, no match), and a virtualized `components.GridView` of `AlbumCard` tiles (cover thumbnails via the shared catalog `ThumbService` provider; `AlbumSummary` carries cover id/hash/MIME).
- `internal/features/albums/detail_filter.go` — pure filtering, tag-collection (`availableTags`), config-to-sort mapping (`detailSortChoiceFromConfig`), and deterministic sorting (`filterAndSortAlbumMedia`: `Date`, `Added`, `Name`, `Size` asc/desc with ID tie-breaker) with zero `mygo/ui` imports.
- `internal/features/albums/detail_view.go` (`602038a`) — compact single-row album detail header (`IconButton` `Back`, `Rename`, `Merge`, `Delete` with `lucide.Trash`, inline path/description, combined count · size `Badge`), single-row wrapping filter/sort bar (debounced search `TextBox`, `TabsSegmented` kind tabs `All` / `Images` / `Videos` / `Favorites`, album-scoped tag `Select`, sort `Select`, order `ToggleButton`, inline `Showing X of Y` and `Clear`), and virtualized `components.GridView` of bare member `MediaCard`s with a flat Onevra `ContextMenu` per card.
- `internal/features/albums/detail_filter_test.go` — unit and headless `ui.NewTester` tests covering `filterAndSortAlbumMedia`, `availableTags`, drive-config sort initialization, filter reset preservation, compact header headroom, kind tabs, tag `Select`, sort `Select`/order toggle, and empty/clear states.
- `internal/features/albums/dialogs.go` (`602038a`) — six always-built Onevra `components.Dialog` roots (Create, Rename, Merge, Delete with `HoldToConfirm` `HoldDanger`, Set tags with `TagInput`, Move to album) sharing `buildDestinationAlbumPicker` for Merge/Move, with UI-thread-deferred `applyPendingDialogClose()` to avoid racing bound dialog flags.
- `internal/features/albums/albums_test.go` (`cfaf432`) — 12 test functions + subtests covering folder helpers, rollback/collision/double-failure, read-only guards for all 7 write methods, lifecycle, and headless `ui.NewTester` gallery/dialog/detail/`TagInput`/`HoldToConfirm` flows.
- `internal/app/app_test.go` (`791b222`) — adds `TestAppAlbumsNavigationAndLifecycle`.

## Behavior & contracts

- **SQLite album operations:**
  - `ListSummaries` orders albums by `name COLLATE NOCASE ASC` with member count, total bytes, and newest member `CoverRelPath` plus `CoverID`/`CoverHash`/`CoverMIME` for cover thumbnails.
  - `Update` rewrites member `current_relative_path` prefixes inside a transaction using exact `substr` matching (avoiding `LIKE` wildcard hazards) so `media_items_fts` stays synced via trigger.
  - `Delete` deletes only the album row; `media_items` rows remain intact with `album_id` cleared by FK `ON DELETE SET NULL`.
  - `Merge` rejects self-merge and missing target inside one transaction, reassigns `album_id`, and deletes the source album row without moving physical files on disk.
  - `ListAlbumMediaPage` supports bounded `LIMIT`/`OFFSET` with total count, clamps negative offsets via `max(0, offset)`, and returns safely on nil receiver/DB; `limit <= 0` returns all rows for compatibility with `ListAlbumMedia`.
- **SQLite tag operations:**
  - `tags.name` in `migrations/v1.sql` uses SQLite's default `BINARY` collation; `EnsureTag`, `SetMediaTags`, and `BatchAddTag` serialize lookup + insert through `ensureTagTx` inside a single transaction under the single-writer WAL assumption.
  - `ensureTagTx` matches via `COLLATE NOCASE` (preserving canonical DB casing), checks `sql.ErrNoRows` explicitly, and `EnsureTag` retries up to bounded attempts only on SQLite UNIQUE constraint errors.
  - `SetMediaTags` trims whitespace, drops blanks, and deduplicates case-insensitively with `strings.EqualFold` (matching Onevra `TagInput`) in a single transaction.
  - `DeleteTag` deletes by ID and relies on `media_tags` cascade; `BatchAddTag` ensures and attaches one tag to multiple media IDs in a single transaction.
- **On-drive folder helpers:**
  - `SanitizeAlbumFolder` trims, replaces `< > : " / \ | ? *` with `_`, strips control characters, and trims leading/trailing spaces and dots.
  - `AlbumRelPath` defaults blank `albumLocation` to `driveconfig.DefaultAlbumLocation` and rejects absolute/drive-prefixed or `..` traversal paths.
  - `resolveUnderDriveRoot` guards filesystem operations against escaping the drive root; `RenameAlbumFolder` refuses to overwrite an existing destination (`ErrDestinationExists`).
- **Controller & rollback contracts:**
  - `CreateAlbum` removes the newly created empty directory if the DB insert fails.
  - `UpdateAlbum` aborts on disk rename collision and attempts a compensating rename rollback if the DB update fails, returning `errors.Join` on double failure.
  - All 7 write methods enforce dual read-only guards (controller state + UI disabled state) emitting `components.ToastWarning`.
  - Async state updates are generation-guarded and stopped via `CancelAndWait` on `session.OnClose` and `App.Close()`.
- **Album detail filters, sorting & headroom:**
  - Detail view uses a reduced `topPad := max(10, topInset)` with `20px` horizontal / `10px` bottom padding and `8px` vertical gap, plus a single-row `IconButton` header (inline path/description and combined count · size `Badge`) and a single wrapping filter/sort bar with inline `Showing X of Y`.
  - Filtering runs in-memory on `snap.Media` via `filterAndSortAlbumMedia` (never mutating the input slice): debounced text search (name, path, MIME/kind, metadata JSON, tag names), kind tabs (`All` / `Images` / `Videos` / `Favorites`), and tag `Select` (scoped to distinct tags present on members in the album, disabled when none exist).
  - Sorting (`Date`, `Added`, `Name`, `Size` with `Ascending` / `Descending` toggle and deterministic `ID` tie-breaker) initializes from the active drive's `default_sort` / `default_sort_order` on `Attach`.
  - `ClearDetailFilters`, `OpenAlbum`, and `BackToGallery` clear search, kind tab, and tag filter while preserving the current sort order; `Attach` resets sort to the new drive's defaults.
  - Because `detailIDs` tracks the filtered & sorted slice, grid keys, selection, batch move, and viewer `items` navigation all follow the visible order.
- **Events & cross-refresh:**
  - `EventAlbumsChanged` notifies shell views when albums state changes.
  - `albums.OnMediaChanged` refreshes dashboard data, calls `catalog.Refresh()`, and publishes `EventAlbumsChanged`.
  - `discover.OnMediaChanged` triggers `albums.Refresh()`.
  - `albums_adapter.go` checks `db == nil` before constructing repos so typed-nil interfaces are never passed into `albums.Attach`.

## Verification

Verified on `main` at `791b222`:
- `gofmt -l .` — exit 0 (clean)
- `go tool mygo vet .` — exit 0
- `CGO_ENABLED=0 go test -timeout 120s ./...` — exit 0 (all 16 packages pass)
- `go test -race -timeout 120s ./...` — exit 0 (all 16 packages pass, zero races)

Not yet run:
- Manual live `go tool mygo dev` smoke check and narrow-window visual check.

## Related bugs

- [BUG-002](../bugs/BUG-002-album-batch-move-only-moved-right-clicked.md) — Multi-select move in album detail only moved the right-clicked item (Fixed)

## Limitations & follow-ups

- **Catalog batch toolbar actions deferred:** Catalog grid multi-select **Tag**, **Move-to-Album**, and **Stage-Delete** floating toolbar actions are a deferred follow-up.
- **Physical file moves on merge excluded:** Moving physical files on disk during `MergeAlbums` is intentionally excluded (DB-only so existing `current_relative_path` stays valid and zero files risk loss).
- **Local path sanitizer:** Extracting `SanitizePathSegment` from `discover/fileops.go` into `internal/lib/` is deferred; kept local to `albums/folders.go` to leave Slice 3 untouched.
- **Member row thumbnails deferred:** Thumbnail bitmap rendering inside album member rows is deferred (currently uses typed kind badges until shared thumb cache promotion).
- **Album detail pagination UI deferred:** Backend `AlbumRepo.ListAlbumMediaPage` already exists in `internal/storage/album_ops.go`; the UI currently loads the full member list.
- **Manual visual check pending:** Run live `go tool mygo dev` smoke check and narrow-window visual check.
