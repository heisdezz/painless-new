# App Flows (Onboarding → Final State)

Living map of how users and system processes move through Painless from launching the app and plugging in a drive to organizing, viewing, backing up, and safely disconnecting. Updated incrementally as each vertical slice ships.

- **Last updated:** 2026-12-26
- **Tracker:** [Implementation Status](../implementation/status.md)

## End-to-End Map

```text
[App Launch (go tool mygo dev / binary)]
   └─► [1. Drive Onboarding] (detect removable drives → pick drive → open .media_library.db)
             │
             ├─► [2. Discover & Staging] (scan volume → dedupe/compare → stage & consolidate)
             │            │
             │            ▼
             ├─► [3. Browse & Organize] (Catalog search/filter/tags · Albums CRUD · Cmd/Ctrl+K)
             │            │
             │            ▼
             ├─► [4. Media Viewing] (photo zoom/pan · native video playback · EXIF right rail)
             │
             └─► [5. Backup, Sync & Exit] (local DB backup/restore · LAN mobile sync · GDrive · safe disconnect/quit)
```

## Flow Index

| # | Flow | Actor | Status | Planned Slices | Known Bugs |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | [Drive Onboarding](drive-onboarding.md) | User / Drive Monitor | Planned | `app-shell-and-drives`, `portable-library-and-dashboard` | — |
| 2 | [Discover & Staging](discover-and-staging.md) | User / Scanner Worker | Planned | `discover-scanner-and-staging` | — |
| 3 | [Browse & Organize](browse-and-organize.md) | User / Thumb Worker | Planned | `thumbnails-and-media-catalog`, `albums-and-tags`, `command-palette-and-shortcuts` | — |
| 4 | [Media Viewing](media-viewing.md) | User / Media Decoder | Planned | `media-viewer-and-inspector` | — |
| 5 | [Backup, Sync & Exit](backup-sync-and-exit.md) | User / Sync & Backup Workers | Planned | `settings-backups-and-logs`, `mobile-sync-and-streaming`, `cloud-backup-gdrive` | — |

## State Legend

- **Planned** — journey mapped out, not yet implemented.
- **Partial** — mix of `Live` and `(Planned)` steps.
- **Live** — every step implemented and verified end to end.
