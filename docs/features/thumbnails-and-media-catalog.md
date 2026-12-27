# Thumbnail Pipeline & Virtualized Media Catalog

- **Status:** Done
- **Completed:** 2026-12-27
- **Scope:** Vertical Slice (Logic + Onevra UI)
- **Tracker:** [Implementation Status](../implementation/status.md)
- **Flows:** [Browse & Organize](../flows/browse-and-organize.md)
- **Components:** [Custom UI Components](../components/README.md) (new [`MediaCard`](../components/mediacard.md), [`PaginationBar`](../components/paginationbar.md); reuses [`EmptyState`](../components/README.md) and Onevra `GridView`, `TextBox`, `Tabs` / `TabsSegmented`, `Select`, `ToggleButton`, `FloatingButtonGroup`, `Skeleton`)

## Overview

Adds the portable SQLite catalog query and favorites schema, an async thumbnail generation/caching/throttling pipeline, the reusable [`MediaCard`](../components/mediacard.md) tile, and the virtualized **Media Catalog** screen (`ScreenCatalog`) wired end-to-end into `internal/app`.

### Upgrades Over Original Painless
- **Pure-Go image thumbnail fallback** (16 MP decode cap, JPEG/PNG/GIF/WebP decode, `ApproxBiLinear` resize fit to 320px with no upscale) when `ffmpeg` is missing or fails for images, with content-sniffed decode via `ui.DecodeImage`.
- **Hardened on-drive cache keys** (safe ASCII keys kept as `<hash[:2]>/<hash>.webp`; unsafe keys mapped deterministically via SHA-256) with atomic temp+rename writes that fail best-effort so read-only drives still serve in-memory thumbnails.
- **Bounded concurrency & CPU throttling:** 256-entry LRU memory cache, singleflight inflight deduplication, semaphore cap of 2, and a `Throttler` using `SIGSTOP`/`SIGCONT` on Unix (no-op signal hook on non-Unix) plus a 20ms `Wait` poll gate.
- **Generation-guarded async catalog UI:** background `Reload()` and thumbnail fetches never block or race with `GridView` traversal, with selection pruning deferred to the UI thread in `syncSelection()`.

## Key files

### Domain & Storage (`05c0dcb`)
- `internal/domain/media.go` — adds `MediaItem.IsFavorite`.
- `internal/storage/migrations/v4.sql` — adds `is_favorite INTEGER NOT NULL DEFAULT 0` and `idx_media_favorite` on `media_items`.
- `internal/storage/media_repo.go` — introduces shared `scanMediaItemRow` (using `sql.NullInt64`, `sql.NullTime`, and integer `fav`) and updates `GetByID` / `GetByHash`.
- `internal/storage/stats.go` — updates `d_recentMedia` to reuse `scanMediaItemRow`.
- `internal/storage/catalog_query.go` — adds `CatalogFilter`, `CatalogQuery`, `MediaRepo.CatalogList` (FTS5 trigram `>=3` runes phrase-quoted/quote-escaped, `1..2` rune escaped `LIKE` with `ESCAPE '\'` via UTF-8 rune-safe `escapeLike`, tag `EXISTS`, allowlisted sorts `date`/`added`/`name`/`size` defaulting to `created_at` with `id` tiebreak, `LIMIT`/`OFFSET`), and `SetFavoriteBatch`.
- `internal/storage/tag_repo.go` — adds `TagRepo.List` ordered by `name COLLATE NOCASE`.
- `internal/storage/catalog_query_test.go` — unit tests for catalog filtering, search, sorting, pagination, and batch favorites.

### Logic & Background Workers (`2f13fe2`)
- `internal/features/catalog/thumb_service.go` — `ThumbService` resolving memory LRU → disk cache → inflight dedupe → semaphore(2) → `Throttler.Wait` → ffmpeg `libwebp` or pure-Go JPEG fallback; returns `ErrNoFFmpeg` for videos without ffmpeg and `ErrUnsupportedType` for audio/other.
- `internal/features/catalog/thumb_cache.go` — `<drive>/.media_thumbnails/<hash[:2]>/<hash>.webp` atomic disk cache (deterministic SHA-256 fallback for unsafe keys) and 256-entry `container/list` mutex-guarded memory LRU.
- `internal/features/catalog/throttler.go` — `Throttler` (`Pause`, `Resume`, `SetThrottled`, `IsThrottled`, `Wait` with 20ms poll interval) tracking active subprocesses.
- `internal/features/catalog/process_unix.go` / `process_other.go` — `SIGSTOP`/`SIGCONT` on `linux`/`darwin`; no-op hooks on other targets so `Throttler.Wait` still gates new work.
- `internal/features/catalog/thumb_service_test.go` — unit tests for caching, key sanitization, fallback, throttling, and cancellation.
- `internal/lib/format/duration.go` / `duration_test.go` — `DurationLabel` formatting seconds as `M:SS` or `H:MM:SS` (negative values clamped to `"0:00"`).

Note: the thumbnail pipeline files (`thumb_service.go`, `thumb_cache.go`, `throttler.go`, `process_unix.go`, `process_other.go`) have zero `mygo/ui` imports.

### State & Controller (`7ad2013`, `44a66cd`)
- `internal/features/catalog/controller.go` — `Controller` managing `Attach`/`CancelAndWait`/`Refresh`, generation-guarded async `Reload()` with bounded pagination (`60` default, shrink-clamping to last valid page), `SetPage`/`NextPage`/`PrevPage`/`SetPageSize`, deferred `syncSelection()` (including scroll-to-top), `checkFilterChange()` (resetting to page `1` on filter/sort/tag/page-size change), `requestThumb` (honoring `load_thumbs`), `ToggleFavoriteSelected()`, and `ClearSelection()`.
- `internal/app/events.go` — adds `EventCatalogChanged`.
- `internal/app/app.go` — adds `catalog.Controller` field, `Catalog()` accessor, callbacks (`OnNotify`, `OnStateChanged`, `OnOpen` → `ScreenViewer`, `OnDiscover` → `ScreenDiscover`), `Close()` `CancelAndWait`, `SelectDrive` `OnClose` + `Attach`, `DisconnectDrive` and unmount detach, `discover.OnMediaChanged` → `catalog.Refresh()`, and `ScreenCatalog` routing in `buildContent`.
- `internal/app/app_test.go` — adds `TestAppCatalogNavigationAndLifecycle`.

### UI (Onevra / MyGo) (`4c98475`, `7ad2013`)
- `internal/ui/components/mediacard/mediacard.go` / `mediacard_test.go` — reusable presentational tile ([`MediaCard`](../components/mediacard.md)).
- `internal/ui/components/paginationbar/paginationbar.go` / `paginationbar_test.go` — pure pagination math helpers and footer navigation bar ([`PaginationBar`](../components/paginationbar.md)).
- `internal/features/catalog/view.go` — filter bar (`TextBox` search, `TabsSegmented` All/Images/Videos/Favorites, tag `Select`, sort `Select` initialized from `driveconfig.DefaultSort`/`DefaultSortOrder`, `ToggleButton` asc/desc), virtualized `GridView` with `ui.Selection[any]` (`int64` IDs), loading skeleton grid, error + Retry, distinct empty-library (`Go to Discover` / `Refresh`) vs no-match (`Clear Filters`) `EmptyState`s, bottom-center floating `FloatingButtonGroup` selection overlay contained inside the grid box above the pagination bar, and [`PaginationBar`](../components/paginationbar.md) when `Total > 0`.
- `internal/features/catalog/catalog_test.go` — controller and `ui.NewTester` tests for catalog rendering, filtering, pagination, selection, and read-only handling.

## Behavior & contracts

- **SQLite schema (v4):** `media_items.is_favorite` (`INTEGER NOT NULL DEFAULT 0`) indexed by `idx_media_favorite`.
- **Search contract:** Trimmed queries with `>=3` UTF-8 runes run FTS5 phrase-quoted queries (`"` stripped from input); `1..2` rune queries run `LIKE ... ESCAPE '\'` over `current_relative_path` and `metadata_json` with `\`, `%`, and `_` escaped via `escapeLike`.
- **Sort contract:** Allowlisted keys `date` (`created_at`), `added` (`id`), `name` (`current_relative_path COLLATE NOCASE`), and `size` (`file_size`), defaulting unknown values to `created_at`, with `id` tiebreak in the same direction.
- **Pagination contract:** Queries always pass bounded `LIMIT` and `OFFSET` via [`PaginationBar`](../components/paginationbar.md) (`60` default, selectable `60 / 120 / 240`). Changing search, kind tab, tag, sort, sort direction, or page size resets to page `1` and scrolls the grid to the top. If a reload shrinks total pages below the current page (for example, unfavoriting the last item on the final Favorites page), `Reload()` clamps back to the last valid page and re-queries once. Selection and favorite actions operate only on IDs present on the current page, and the floating selection overlay renders inside the grid container so it never overlaps the pagination footer.
- **Thumbnail format contract:** Disk cache always writes `<drive>/.media_thumbnails/<prefix>/<key>.webp` for on-drive compatibility. When `ffmpeg` is unavailable or fails for an image, pure-Go JPEG fallback bytes are stored under that same `.webp` filename; readers must content-sniff bytes on decode (e.g., `ui.DecodeImage`) rather than trusting the extension.
- **Read-only drives:** Browsing, search, filtering, and in-memory thumbnail generation remain enabled; the selection bar disables **Favorite / Unfavorite** and `ToggleFavoriteSelected()` rejects writes with a warning toast.
- **Missing ffmpeg:** Image thumbnails fall back to pure-Go decoding; video thumbnails return `ErrNoFFmpeg`, render a typed Lucide placeholder, and emit a single non-blocking warning toast per attach.
- **Events:** `EventCatalogChanged` triggers UI redraws on the main thread when catalog queries, thumbnails, or selection state update.
- **Open interaction (Slice 4 deviation):** Double-click / Enter (`GridState.OnSubmit`) opens the item via `OnOpen` → `ScreenViewer` (currently a placeholder until Slice 6) so plain single-click remains dedicated to tile selection for batch actions.

## Verification

Verified locally at `44a66cd`:
- `gofmt -l .` — exit 0 (clean)
- `go tool mygo vet .` — exit 0
- `CGO_ENABLED=0 go test ./...` — exit 0 (all 14 packages pass)
- `go test -race ./internal/app/... ./internal/features/catalog/... ./internal/storage/...` — exit 0
- `GOOS=windows CGO_ENABLED=0 go build ./internal/features/catalog/` — exit 0 (verified at `2f13fe2`)

Security / static-analysis note:
- Tier-A SAST false positive: `sast/go-shell-injection` flagged `exec.CommandContext(tctx, s.ffmpeg, args...)` in `internal/features/catalog/thumb_service.go:314`. Arguments are passed separately without a shell, and source paths are validated relative to `driveRoot`.

Not yet run by agent:
- Manual live `go tool mygo dev` smoke check.
- Narrow-window visual check (including filter bar fit at `922px` width).

## Related bugs

- None yet.

## Limitations & follow-ups

- **Viewer placeholder:** `OnOpen` navigates to `ScreenViewer`, which remains a placeholder until **Slice 6 (`media-viewer-and-inspector`)**.
- **Selection bar scope:** Currently exposes **Favorite / Unfavorite** and **Clear selection**; Tag, Move to Album, and stage Delete actions arrive in **Slice 5 (`albums-and-tags`)**.
- **Manual visual check pending:** Run live `go tool mygo dev` preview and narrow-window check before shipping.
