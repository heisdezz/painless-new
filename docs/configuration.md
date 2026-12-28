# Configuration & On-Drive Layout

- **Last updated:** 2026-12-28
- **Docs index:** [Documentation](README.md) · [Architecture](architecture.md) · [Implementation Status](implementation/status.md)

## Application Manifest (`mygo.json`)

Project metadata and build output settings live in the root `mygo.json`:

| Field | Current Value | Purpose |
| :--- | :--- | :--- |
| `name` | `"painless_new"` | Application bundle / binary name |
| `identifier` | `"com.example.painlessnew"` | Platform bundle identifier (macOS/Windows/Linux desktop entry) |
| `version` | `"0.1.0"` | Application SemVer version |
| `out` | `"build"` | Output directory for `go tool mygo build` (gitignored) |

## Portable On-Drive Layout

Because **the drive is the product boundary**, every indexed drive stores all library state at its mount root (`<drive-root>/`):

```text
<drive-root>/
├── .media_library.db           # Portable SQLite catalog (WAL mode, schema v1–v3 + tags/favorites)
├── .media_library.db-wal       # SQLite WAL journal (active while mounted)
├── .media_library.db-shm       # SQLite shared-memory index (active while mounted)
├── .media_thumbnails/          # Cached WebP thumbnails keyed by media hash
├── .painless/
│   ├── settings.json           # Per-drive preferences (atomic temp+rename write)
│   ├── backups/                # Local VACUUM INTO SQLite backup snapshots
│   └── staging-journal.json    # Rollback journal during active consolidation runs
└── albums/                     # Default consolidated album folders (configurable per drive)
```

> **Backward compatibility:** `.media_library.db`, `.media_thumbnails/`, and `.painless/settings.json` preserve the paths used by original Painless so existing external-drive libraries open directly without manual migration. Any schema additions run as additive forward migrations.

## Per-Drive Settings (`<drive-root>/.painless/settings.json`)

Each drive owns its own portable config file so preferences like where albums live, whether thumbnails auto-load, and video autoplay travel with the drive. Written atomically (temp file + rename); missing or corrupt files gracefully fall back to defaults and log a warning:

| Key | Type | Default | Description | Feature / Flow |
| :--- | :--- | :--- | :--- | :--- |
| `album_location` | `string` | `"albums"` | Relative (to drive root) or validated in-drive path where consolidated album folders live. When changed (or when a custom folder / `albums/.media_library.db` is configured), `.media_library.db` is resolved inside that folder — loading the existing DB if present or creating an empty one there. | [Discover & Staging](flows/discover-and-staging.md), [Browse & Organize](flows/browse-and-organize.md) |
| `load_thumbs` | `bool` | `true` | Whether Catalog/Dashboard automatically generate and load thumbnails (disable on slow USB drives to browse metadata-only) | [Browse & Organize](flows/browse-and-organize.md), [Drive Onboarding](flows/drive-onboarding.md) |
| `autoplay` | `bool` | `true` | Automatically start video playback when opening a video in the Viewer | [Media Viewing](flows/media-viewing.md) |
| `video_muted` | `bool` | `false` | Start video playback muted by default | [Media Viewing](flows/media-viewing.md) |
| `default_sort` | `string` | `"date"` | Default Catalog sort field (`"date"`, `"added"`, `"name"`, `"size"`) | [Browse & Organize](flows/browse-and-organize.md) |
| `default_sort_order` | `string` | `"desc"` | Default Catalog sort order (`"asc"`, `"desc"`) | [Browse & Organize](flows/browse-and-organize.md) |
| `ignore_patterns` | `[]string` | `[]` | Custom folder/path ignore rules layered on top of protected defaults | [Discover & Staging](flows/discover-and-staging.md) |
| `mobile_sync.port` | `int` | `51790` | Port for the LAN mobile companion HTTP server | [Backup, Sync & Exit](flows/backup-sync-and-exit.md) |
| `mobile_sync.token` | `string` | Auto-generated on first enable | Bearer/pairing token for mobile sync API | [Backup, Sync & Exit](flows/backup-sync-and-exit.md) |
| `gdrive.folder_id` | `string` | `""` | Target Google Drive folder ID for DB snapshot backups | [Backup, Sync & Exit](flows/backup-sync-and-exit.md) |
| `gdrive.credentials_json` | `string` | `""` | Service-account JSON credentials (never logged) | [Backup, Sync & Exit](flows/backup-sync-and-exit.md) |

*Note:* `mobile_sync.enabled` is intentionally **session-volatile** (off on app launch) so the LAN HTTP server never silently exposes a drive without explicit user action.

### Example `<drive-root>/.painless/settings.json`

```json
{
  "album_location": "albums",
  "load_thumbs": true,
  "autoplay": true,
  "video_muted": false,
  "default_sort": "date",
  "default_sort_order": "desc",
  "ignore_patterns": ["temp", "raw"],
  "mobile_sync": {
    "port": 51790,
    "token": ""
  },
  "gdrive": {
    "folder_id": "",
    "credentials_json": ""
  }
}
```

## Host-Local Preferences

Only non-library UI preferences live on the host machine (via MyGo's user-data store):

- **Window bounds & maximized state**: persisted automatically by MyGo using `StateKey: "main"` on the primary shell window.
- **Theme appearance**: `system` (default), `dark`, or `light`, applied via `mygo.Theme.SetSource` before `mygo.App.Run()`.

## Protected Scanner Ignore Rules

Always excluded during scans regardless of user ignore rules:

- `.media_library.db*`, `.media_thumbnails/`, `.painless/`
- Hidden dotfiles/dotdirs (`.*`), `lost+found`, `$RECYCLE.BIN`, `System Volume Information`, `node_modules`
- The configured `albums/` root when scanning for unstaged source media (rescannable explicitly via **Rescan Album Folder**)
