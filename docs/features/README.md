# Features

Index of vertical-slice features for Painless (`painless-new`). Every feature ships **both logic and Onevra UI wired together** so it can be previewed live in `go tool mygo dev`.

- **Last updated:** 2026-12-28
- **Tracker:** [Implementation Status](../implementation/status.md) · [App Flows](../flows/README.md) · [Custom UI Components](../components/README.md)

## Feature Index

Each row gets its dedicated `docs/features/<feature-slug>.md` document as soon as the slice is completed.

| # | Slug | Feature | Status | Logic + UI Slice Scope | Flow | Doc |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | `app-shell-and-drives` | Onevra App Shell & Live Drive Detection | Done | `internal/domain`, `internal/ui/theme`, `internal/app` (`shells/sidebar`, `LibrarySession`, event bus, UI bridge), `internal/features/drives` (`gopsutil` + 3s poll + Drive Picker UI) | [Drive Onboarding](../flows/drive-onboarding.md) | [app-shell-and-drives.md](app-shell-and-drives.md) |
| 2 | `portable-library-and-dashboard` | Portable SQLite Library, Per-Drive Config & Dashboard | Done | `internal/storage` (`.media_library.db`, `modernc.org/sqlite`, WAL, migrations v1–v3, FTS5), `internal/lib/driveconfig` (`<drive>/.painless/settings.json`: `album_location`, `load_thumbs`, `autoplay`, etc.), `internal/features/dashboard` (header, `StorageGauge`, Onevra `treemap`/`chart` breakdown, recent strips) | [Drive Onboarding](../flows/drive-onboarding.md) | [portable-library-and-dashboard.md](portable-library-and-dashboard.md) |
| 3 | `discover-scanner-and-staging` | Concurrent Scanner, Duplicate Compare & Safe Staging | Done | `internal/features/discover` (walker, `filetype`, EXIF/ffprobe, SHA-256 + sparse-hash dedupe, ignorelist, atomic `renameat2`/EXDEV staging + journal, `TableVirtualized`, `image_compare`, `HoldToConfirm`) | [Discover & Staging](../flows/discover-and-staging.md) | [discover-scanner-and-staging.md](discover-scanner-and-staging.md) |
| 4 | `thumbnails-and-media-catalog` | Thumbnail Pipeline & Virtualized Media Catalog | Done | `internal/features/catalog` (ffmpeg WebP cache + pure-Go JPEG fallback + LRU + CPU throttler, `MediaCard`, `GridView`, FTS5/LIKE search, type/tag/favorite filters, multi-select + `FloatingButtonGroup`) | [Browse & Organize](../flows/browse-and-organize.md) | [thumbnails-and-media-catalog.md](thumbnails-and-media-catalog.md) |
| 5 | `albums-and-tags` | Albums Gallery, Consolidation & First-Class Tags | Done | `internal/storage` album/tag repos + `internal/features/albums` (folder sync, gallery + detail views, Onevra `Dialog` CRUD, DB-only merge, `TagInput`, move-to-album `Select`) | [Browse & Organize](../flows/browse-and-organize.md) | [albums-and-tags.md](albums-and-tags.md) |
| 6 | `media-viewer-and-inspector` | High-Res Photo Viewer, Video Player & EXIF Right Rail | Done | `internal/features/viewer` (`components/gesture` zoom/pan, native `ui.Video` player + throttler, unboxed top/transport bars, collapsible `shells/sidebar` `Right` `InspectorRail`) | [Media Viewing](../flows/media-viewing.md) | [media-viewer-and-inspector.md](media-viewer-and-inspector.md) |
| 7 | `command-palette-and-shortcuts` | Global Command Palette (`Cmd/Ctrl+K`) & Shortcuts | Done | `internal/features/palette` (Onevra `components/command` indexing drives, screens, albums, quick actions + global shortcut dispatch) | [Browse & Organize](../flows/browse-and-organize.md) | [command-palette-and-shortcuts.md](command-palette-and-shortcuts.md) |
| 8 | `settings-backups-and-logs` | Drive Settings UI, Atomic DB Backup/Restore & Live System Logs | Done | `internal/lib/logging` (ring-buffer logger), `VACUUM INTO` backup + `LibrarySession` atomic restore, `internal/features/settings` (`components.Settings` editor for per-drive `album_location`/`load_thumbs`/`autoplay`/sort + host theme, `HoldToConfirm` restore, log search/export) | [Backup, Sync & Exit](../flows/backup-sync-and-exit.md) | [settings-backups-and-logs.md](settings-backups-and-logs.md) |
| 9 | `mobile-sync-and-streaming` | Mobile Companion LAN Sync & Byte-Range Streaming | Done | `internal/features/mobilesync` (token-auth `net/http` server port `51790`, HTTP 206 `ServeContent`, `/thumbnail`, upload-to-staging, Settings Mobile tab + pairing QR) | [Backup, Sync & Exit](../flows/backup-sync-and-exit.md) | [mobile-sync-and-streaming.md](mobile-sync-and-streaming.md) |
| 10 | `cloud-backup-gdrive` | Google Drive Cloud Backup | Pending | `internal/features/cloudbackup` (Google Drive API v3 service-account snapshot uploader, async connection test, Settings Cloud Backup tab) | [Backup, Sync & Exit](../flows/backup-sync-and-exit.md) | — |

## Feature Doc Template (`docs/features/<feature-slug>.md`)

```markdown
# <Feature Name>

- **Status:** Done
- **Completed:** YYYY-MM-DD
- **Scope:** Vertical Slice (Logic + Onevra UI)
- **Tracker:** [Implementation Status](../implementation/status.md)
- **Flows:** [<Flow Name>](../flows/<flow-slug>.md)
- **Components:** [Custom UI Components](../components/README.md) (list reused/new components)

## Overview

Brief description of what the feature does, why it exists, and how it upgrades over original Painless.

## Key files

### Logic & Data
- `path/to/file` — what it does

### State & Controller
- `path/to/file` — what it does

### UI (Onevra / MyGo)
- `path/to/file` — what it does

## Behavior & contracts

Domain types, SQLite migrations/repos, events, keyboard shortcuts, UI states, or config keys introduced.

## Verification

Commands (`go tool mygo vet .`, `CGO_ENABLED=0 go test ./...`, `go test -race ...`), live `go tool mygo dev` checks, theme & narrow-window checks.

## Related bugs

- None yet. (Link as `- [BUG-NNN](../bugs/BUG-NNN-<slug>.md) — <short title> (<Status>)`)

## Limitations & follow-ups

Known gaps or next steps not included in this slice.
```
