# Concurrent Scanner, Duplicate Compare & Safe Staging

- **Status:** Done
- **Completed:** 2026-12-26
- **Scope:** Vertical Slice (Logic + Onevra UI)
- **Tracker:** [Implementation Status](../implementation/status.md)
- **Flows:** [Discover & Staging](../flows/discover-and-staging.md)
- **Components:** [Custom UI Components](../components/README.md) (reuses Onevra `TableVirtualized`, `Select`, `Dialog`, `ImageCompare`, `HoldToConfirm`, `Progress`, `Badge`, `TextBox`)

## Overview

Implements concurrent media discovery, magic-byte MIME sniffing, SHA-256 deduplication, pure-Go metadata extraction (image dimensions + WebP, JPEG/TIFF EXIF, MP4/MOV `moov`/`mvhd` duration), custom + protected ignore rules, atomic race-safe file staging (`renameat2` `RENAME_NOREPLACE` on Linux, exclusive-create copy + `fsync` + read-back SHA-256 fallback), and an on-disk rollback journal at `<drive-root>/.painless/staging-journal.json`.

Wired end-to-end into the live **Discover & Staging** screen in Onevra with side-by-side visual duplicate comparison (`components.ImageCompare`) and `HoldToConfirm` protection for irreversible deletes and rollbacks.

### Upgrades Over Original Painless
- **On-disk rollback journal** (`.painless/staging-journal.json`) persisted atomically after every moved file, preserving failed entries on partial rollback.
- **No silent duplicate deletion:** collision duplicates are flagged for side-by-side `ImageCompare` review and never deleted unless explicitly staged as `Delete`.
- **Deterministic staging order & truthful reporting:** failed moves mark `Failed` with error text and still report progress; hashes only commit after successful DB batch inserts.
- **64-bit MP4 extended atom size** & WebP dimension support in `ExtractMetadata`.
- **Size pre-check** in `ResolveCollision` before reading destination files for SHA-256 comparison.

## Key files

### Domain & Storage
- `internal/domain/staging.go` — `StagedAction`, `StagedStatus`, `StagedOperation`, `JournalEntry`, `ExecutionReport`, `MediaMetadata`.
- `internal/storage/media_repo.go` — `MediaRepo` (`InsertBatch`, `GetByID`, `GetByHash`, `ExistsByHash`, `Count`, `UpdatePath`, `MoveToAlbum`, `DeleteBatch`).
- `internal/storage/album_repo.go` — `AlbumRepo` (`List`, `GetByID`, `GetByName`, `Create`, `EnsureByName`).

### Logic & Background Workers (`internal/features/discover`)
- `internal/features/discover/ignore.go` — protected defaults, preset chips, trailing-`/` exact and substring matching.
- `internal/features/discover/mime.go` — extension allowlist + `filetype` magic-byte sniffing.
- `internal/features/discover/hasher.go` — `ComputeFullSHA256` + `ComputeSparseHash` (>50 MB threshold).
- `internal/features/discover/metadata.go` — image dimensions (`gif`/`jpeg`/`png`/`webp`), JPEG/TIFF EXIF (`goexif`), MP4/MOV duration.
- `internal/features/discover/scanner.go` — `Scanner` (walker → worker pool → single batch writer, pause/resume/cancel wake broadcast, traversal guard).
- `internal/features/discover/fileops.go` — `SanitizePathSegment`, `SanitizeFilename`, `ResolveCollision`, `MoveFileNoReplace`, `copyAndVerifyMove`.
- `internal/features/discover/move_linux.go` / `move_other.go` — `renameat2(RENAME_NOREPLACE)` on Linux and non-Linux fallback.
- `internal/features/discover/staging.go` — deterministic `StagingEngine` with atomic on-disk rollback journal.

### State & Controller
- `internal/features/discover/controller.go` — active-drive attach/cancel lifecycle, scan/execute/rollback goroutines, async duplicate image decoding, per-drive config persistence.
- `internal/app/app.go` / `session.go` / `events.go` — wires `discover.Controller` into `ScreenDiscover`, LIFO `OnClose` cancellation before SQLite close, dashboard refresh on `OnMediaChanged`, and `EventDiscoverChanged`.

### UI (Onevra / MyGo)
- `internal/features/discover/view.go` — header/scan controls, album folder & subfolder card, ignore presets/custom rules card, live scanner status card.
- `internal/features/discover/staging_view.go` — virtualized staging table (`TableVirtualized`), batch album assignment, per-row `Select` action, duplicate compare button.
- `internal/features/discover/compare_dialog.go` — `Dialog` + `HoldToConfirm` for execute/rollback + `ImageCompare` side-by-side duplicate preview.

## Verification

- `gofmt -l .` — clean
- `go tool mygo vet .` — passed
- `CGO_ENABLED=0 go test -timeout 60s ./...` — all packages passed
- `go test -race -timeout 120s ./internal/features/discover ./internal/storage ./internal/app` — passed

## Related bugs

- None yet.

## Limitations & follow-ups

- Native OS folder picker dialog button for album/scan path is planned alongside platform dialog polish; text input persists and validates in-drive paths today.
- Delete actions staged from the Media Catalog grid will feed into `discover.Controller`'s staging engine in **Slice 4 (`thumbnails-and-media-catalog`)**.
