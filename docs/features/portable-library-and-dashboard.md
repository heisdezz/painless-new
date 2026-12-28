# Portable SQLite Library, Per-Drive Config & Dashboard

- **Status:** Done
- **Completed:** 2026-12-26
- **Scope:** Vertical Slice (Logic + Onevra UI)
- **Tracker:** [Implementation Status](../implementation/status.md)
- **Flows:** [Drive Onboarding](../flows/drive-onboarding.md)
- **Components:** [EmptyState](../components/README.md) · [StorageGauge](../components/README.md)

## Overview

Selecting a drive now opens its real portable library: `LibrarySession` creates/migrates `<drive>/.media_library.db` (pure-Go `modernc.org/sqlite`, WAL) and loads/persists `<drive>/.painless/settings.json`, then the Dashboard renders live catalog stats — storage gauge, stat cards, Onevra treemap by top-level folder, donut by media kind, and recent media/album strips. Upgrades original Painless's single-owner session problem: the DB handle is owned exclusively by `LibrarySession` and closed on disconnect, hot-unplug, or switch with LIFO hooks.

## Key files

### Logic & Data
- `internal/domain/media.go` — `MediaItem`, `Album`, `Tag`, `MediaKind`/`ClassifyMediaKind`, `LibraryStats`, `KindBreakdown`, `FolderSize`.
- `internal/storage/storage.go` — `Open` (WAL/pragmas, read-only fallback, `ErrLibraryMissing`), `OpenMemory`, `HasLibrary`, `Close`.
- `internal/storage/migrations.go` + `migrations/v1.sql|v2.sql|v3.sql` — embedded, tracked, additive migrations (baseline schema, FTS5 trigram + sync triggers, unique `file_hash` dedupe).
- `internal/storage/stats.go` — `Stats()`: counts, bytes, kind breakdown, top-folder sizes, recent media/albums.
- `internal/lib/driveconfig/driveconfig.go` — `Settings` per `docs/configuration.md` (`album_location`, `load_thumbs`, `autoplay`, `video_muted`, sorts, `ignore_patterns`, `mobile_sync`, `gdrive`), defaults on missing/corrupt, legacy flat-key compat, atomic temp+rename `Save`, in-drive-validated `AlbumDir`.

### State & Controller
- `internal/app/session.go` — `LibrarySession` now owns DB + config; `Open(d) (DriveInfo, error)`, `DB()`, `Config()`, `Stats()`.
- `internal/features/dashboard/controller.go` — retained snapshot + treemap/chart state, `TreeNodes`/`KindSlices` conversions.
- `internal/app/app.go` — `SelectDrive` opens the library (failure → error toast, stays on picker), `RefreshDashboardData`/`RefreshDashboard`, disconnect/hot-unplug clear the dashboard.

### UI (Onevra / MyGo)
- `internal/features/dashboard/view.go` — header (name, path, albums dir, Library/New/Read-Only badges, Refresh/Disconnect), `StorageGauge`, stat cards, `components/treemap.View`, `components/chart.Donut`, recent strips; empty-library `EmptyState` with Discover/Refresh action.

## Behavior & contracts

- Writable first open creates `.media_library.db` (migrations v1–v3) and persists default `.painless/settings.json`; reopening is idempotent via `schema_migrations`.
- Read-only mounts open existing catalogs with `mode=ro` (no migrations/writes); a read-only drive with no catalog opens an empty in-memory session state (no DB) instead of failing.
- Corrupt catalog → `SelectDrive` toasts the error and remains on the Drive Picker.
- `album_location` escaping the drive root (`../`, absolute outside path) falls back to `albums` via `AlbumDir`.
- FTS5 trigram index (`media_items_fts`) stays in sync via triggers from v2 onward.

## Verification

- `gofmt -l .`
- `go tool mygo vet .`
- `CGO_ENABLED=0 go test ./...` (storage migration/WAL/FTS/stats, driveconfig round-trip + traversal, dashboard `ui.NewTester`, app drive-select creates DB+settings)
- `go test -race ./internal/app ./internal/storage ./internal/features/dashboard`
- Live: `go tool mygo dev` — pick a drive, confirm dashboard stats/treemap/donut and `.media_library.db` + `.painless/settings.json` appear on it.

## Related bugs

- [BUG-001: Changing album directory did not reload or create its library DB](../bugs/BUG-001-album-directory-db-switch.md) — Fixed (2026-12-28).

## Limitations & follow-ups

- No media/album/tag write repos yet (scanner slice 3, albums slice 5); dashboard reads whatever a legacy or future catalog contains.
- Recent strips are metadata rows; thumbnail tiles arrive with slice 4 (`MediaCard`).
- Settings UI editing arrives in slice 8; this slice loads/persists defaults and validates paths only.
- Scan button deferred to slice 3 (Discover); empty-library action navigates there.
