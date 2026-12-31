# Implementation Status

Single source of truth tracking every vertical-slice feature, active bug, app flow, and custom component for **Painless** (`painless-new`).

- **Last updated:** 2026-12-31
- **Indexes:** [Features](../features/README.md) · [Bugs](../bugs/README.md) · [App Flows](../flows/README.md) · [Custom UI Components](../components/README.md) · [Workflow](README.md)

## Features (Vertical Slices — Logic + Onevra UI in Sync)

| # | Feature | Status | Doc | Flow | Notes |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | Onevra App Shell & Live Drive Detection (`app-shell-and-drives`) | Done | [app-shell-and-drives.md](../features/app-shell-and-drives.md) | [drive-onboarding.md](../flows/drive-onboarding.md) | Installing Onevra, Black Box Theater theme, `shells/sidebar`, `LibrarySession`, real drive polling + Drive Picker |
| 2 | Portable SQLite Library, Per-Drive Config & Dashboard (`portable-library-and-dashboard`) | Done | [portable-library-and-dashboard.md](../features/portable-library-and-dashboard.md) | [drive-onboarding.md](../flows/drive-onboarding.md) | `.media_library.db` (`modernc.org/sqlite`), `<drive>/.painless/settings.json` (`album_location`, `load_thumbs`, `autoplay`), Dashboard + Onevra storage treemap/charts |
| 3 | Concurrent Scanner, Duplicate Compare & Safe Staging (`discover-scanner-and-staging`) | Done | [discover-scanner-and-staging.md](../features/discover-scanner-and-staging.md) | [discover-and-staging.md](../flows/discover-and-staging.md) | Walker, SHA-256 dedupe, ignorelist, atomic moves + on-disk journal, `TableVirtualized`, `ImageCompare`, `HoldToConfirm` |
| 4 | Thumbnail Pipeline & Virtualized Media Catalog (`thumbnails-and-media-catalog`) | Done | [thumbnails-and-media-catalog.md](../features/thumbnails-and-media-catalog.md) | [browse-and-organize.md](../flows/browse-and-organize.md) | ffmpeg WebP cache + pure-Go JPEG fallback + LRU + CPU throttler, `MediaCard`, bounded `PaginationBar` (`3ce58dd`, `8a033d5`), `GridView`, FTS5/LIKE search, filters, batch select & favorites |
| 5 | Albums Gallery, Consolidation & First-Class Tags (`albums-and-tags`) | Done | [albums-and-tags.md](../features/albums-and-tags.md) | [browse-and-organize.md](../flows/browse-and-organize.md) | Album folder sync, gallery + compact detail view (debounced search, kind/tag filters, drive-default sorting), Onevra `Dialog` CRUD, DB-only merge, `TagInput`, move-to-album modal, `ListAlbumMediaPage` backend (detail pagination UI & catalog batch Tag/Move/Stage-Delete toolbar deferred) |
| 6 | High-Res Photo Viewer, Video Player & EXIF Right Rail (`media-viewer-and-inspector`) | Done | [media-viewer-and-inspector.md](../features/media-viewer-and-inspector.md) | [media-viewing.md](../flows/media-viewing.md) | `components/gesture` zoom/pan, native `ui.Video`/`ui/video.Open` player + CPU throttler, collapsible `Right` `InspectorRail` (300px), immediate favorite/tag persistence |
| 7 | Global Command Palette & Shortcuts (`command-palette-and-shortcuts`) | Done | [command-palette-and-shortcuts.md](../features/command-palette-and-shortcuts.md) | [browse-and-organize.md](../flows/browse-and-organize.md) | `Cmd/Ctrl+K` via Onevra `components/command` across drives, screens, albums, quick actions + `Cmd/Ctrl+1..4`/`,` global shortcuts |
| 8 | Drive Settings UI, Atomic DB Backup/Restore & Live System Logs (`settings-backups-and-logs`) | Done | [settings-backups-and-logs.md](../features/settings-backups-and-logs.md) | [backup-sync-and-exit.md](../flows/backup-sync-and-exit.md) | `components.Settings` (General/Backups/Logs), ring-buffer logger + export, `VACUUM INTO` + `LibrarySession` atomic restore + WAL checkpoint, `Create Backup` palette action |
| 9 | Mobile Companion LAN Sync & Byte-Range Streaming (`mobile-sync-and-streaming`) | Done | [mobile-sync-and-streaming.md](../features/mobile-sync-and-streaming.md) | [backup-sync-and-exit.md](../flows/backup-sync-and-exit.md) | Token-auth HTTP server (`51790`), HTTP 206 streaming, uploads, pairing QR |
| 10 | Google Drive Cloud Backup (`cloud-backup-gdrive`) | Pending | [index](../features/README.md) | [backup-sync-and-exit.md](../flows/backup-sync-and-exit.md) | Google Drive API v3 service-account DB snapshot backup + async connection test |

## Active Bugs

None. See [Bugs Index](../bugs/README.md).

| ID | Summary | Severity | Status | Feature | Flow |
| :--- | :--- | :--- | :--- | :--- | :--- |
| — | — | — | — | — | — |

## App Flows

| Flow | Status | Doc |
| :--- | :--- | :--- |
| 1. Drive Onboarding | Live | [drive-onboarding.md](../flows/drive-onboarding.md) |
| 2. Discover & Staging | Live | [discover-and-staging.md](../flows/discover-and-staging.md) |
| 3. Browse & Organize | Live | [browse-and-organize.md](../flows/browse-and-organize.md) |
| 4. Media Viewing | Live | [media-viewing.md](../flows/media-viewing.md) |
| 5. Backup, Sync & Exit | Partial | [backup-sync-and-exit.md](../flows/backup-sync-and-exit.md) |
