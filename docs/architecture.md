# Architecture

- **Last updated:** 2026-12-26
- **Docs index:** [Documentation](README.md) · [Implementation Status](implementation/status.md) · [Custom UI Components](components/README.md)

## Product Invariants

Painless is a 100% native Go desktop media organizer for removable external drives. Five invariants govern every technical decision:

1. **The drive is the product boundary.** The SQLite catalog (`.media_library.db`), WebP thumbnail cache (`.media_thumbnails/`), and drive config (`.painless/settings.json`) live on the indexed drive itself so the library travels with the media.
2. **Logic and UI stay in sync (vertical slices).** Every feature ships real backend logic wired into live Onevra UI in the same increment so the app is always runnable and verifiable in `go tool mygo dev`.
3. **Safe against data loss.** Atomic file moves (`renameat2` `NOREPLACE` where supported), cross-device copy with SHA-256 verification, collision avoidance, rollback journals, and online `VACUUM INTO` backups protect the user's only copy.
4. **Pure Go, `CGO_ENABLED=0`.** All runtime dependencies stay CGo-free (`modernc.org/sqlite`, `purego`-backed MyGo/Onevra) for clean cross-platform builds on Linux, macOS, and Windows.
5. **Native theater aesthetic, never web-flavored.** Flat dark surfaces, 1px hairline dividers, zero shadows, monochrome primary chrome, and semantic-only color—re-lit cleanly for OS light mode.

## Upgrades Over Original Painless

The gitignored `painless/` directory is kept as a **read-only reference** for domain rules and edge cases. `painless-new` upgrades it structurally and experientially:

| Area | Original Painless (`painless/`) | Painless Remake (`painless-new`) |
| :--- | :--- | :--- |
| **UI Library** | `lobe-mygo` on MyGo `v0.9.2` | **Onevra** (`github.com/oneo-me/onevra/source`) on MyGo `v0.11.1+` with native `shells/sidebar` |
| **Dev Strategy** | Backend-first phases, then disconnected UI screens, then late wiring | **Vertical slices**: every feature wires real services + UI immediately for live `mygo dev` preview |
| **Drive Session Lifecycle** | Multiple independent DB connections (`libraryController` + `wiring`); backup restore left stale open DB handles | **Single-owner `LibrarySession`** in `internal/app`: atomically opens, swaps, and closes DB, thumbnails, scanner, and mobile server on drive switch or backup restore |
| **Inspector Rail** | Custom manual side column in viewer | Native collapsible right sidebar via Onevra `shells/sidebar` (`Right` / `RightHeader`) |
| **Navigation & Power UX** | Sidebar clicks only | Sidebar + global `Cmd/Ctrl+K` **Command Palette** (`components/command`) |
| **Storage Insights** | 3 plain stat numbers + progress bar | Stat cards + interactive **Storage Treemap** (`components/treemap`) & media breakdown **Charts** (`components/chart`) |
| **Duplicate Review** | Text-only staging table rows | Staging table + side-by-side visual **Image Compare** (`components/image_compare`) |
| **Destructive Safety** | Standard modal buttons | **Hold-to-Confirm** (`components.HoldToConfirm`) for irreversible deletes and DB restores |
| **Catalog & Tags** | Paginated grid; `Tag` entity barely surfaced | Virtualized `components.GridView` / `TableVirtualized`, first-class tagging (`components.TagInput`), and favorites |
| **Image Pan/Zoom** | Custom viewer input math | Onevra `components/gesture` (`Navigation.Handle`) for smooth wheel/pinch zoom and touchpad pan |

## Technology Stack

Prefer Go's standard library, MyGo, Onevra, and proven pure-Go packages over custom reimplementations:

| Concern | Package / Choice | Notes |
| :--- | :--- | :--- |
| Desktop runtime & GPU layout | `github.com/egoist/mygo` (`v0.11.1`) | Windowing, layout primitives (`ui.Column`, `ui.Row`, `ui.Box`), `ui.NewTester` |
| Native UI components & shell | `github.com/oneo-me/onevra/source` | `shells/sidebar`, `components/*`, `icons/lucide`, `theme` |
| Portable SQLite database | `modernc.org/sqlite` | Pure Go, `CGO_ENABLED=0`, WAL mode, FTS5 trigram search |
| Drive & mount introspection | `github.com/shirou/gopsutil/v4/disk` + OS mount helpers | Removable volume detection and capacity stats |
| MIME / file-type detection | `github.com/h2non/filetype` | Magic-byte sniffing instead of trusting extensions |
| EXIF metadata | `github.com/rwcarlsen/goexif/exif` | Camera, lens, exposure, date taken, GPS extraction |
| Image decoding & resizing | `golang.org/x/image` + stdlib `image/*` | Pure Go thumbnail fallback and image helpers |
| Video probing & thumbnails | External `ffmpeg` / `ffprobe` via worker pool | Throttled during active playback (`SIGSTOP`/`SIGCONT` on Unix, worker gating on Windows) |
| HTTP streaming & mobile API | Go stdlib `net/http` | Native HTTP 206 byte-range serving (`http.ServeContent`) |
| In-memory LRU cache | `github.com/hashicorp/golang-lru/v2` | Decoded thumbnail bitmap cache |
| Google Drive cloud backup | `google.golang.org/api/drive/v3` | Official SDK with service account auth |

## Modular Directory Layout

Code is separated strictly by responsibility—no god-files mixing SQL, filesystem mutations, state, and UI rendering:

```text
painless_new/
├── main.go                       # Minimal entrypoint: mygo.App.WhenReady -> app.Open()
├── mygo.json                     # MyGo app manifest (name, identifier, version, out)
├── resources/
│   └── icon.png                  # App icon
├── docs/                         # Living documentation tree (features, flows, components, bugs, status)
└── internal/
    ├── app/                      # Thin orchestrator: sidebar.Shell hosting, AppState, event bus,
    │                             #   main-thread UI bridge (Window.Update), single-owner LibrarySession
    ├── domain/                   # Pure shared domain types (MediaItem, Album, Tag, DriveInfo, StagedOp, LogEntry)
    ├── storage/                  # Portable SQLite DB engine, SQL migrations, media/album/tag repos, VACUUM backups
    ├── lib/                      # Shared pure utilities & adapters (logging ring buffer, formatters, drive config)
    ├── ui/
    │   ├── theme/                # Painless dark/light ui.Theme built over Onevra theme tokens
    │   └── components/           # Shared custom reusable UI widgets (documented in docs/components/README.md)
    └── features/                 # Vertical feature slices (each owns its logic, state, and Onevra UI)
        ├── drives/               # Drive detection, 3s polling monitor, drive picker UI
        ├── dashboard/            # Drive home screen, storage stats, treemap & charts, recent carousels
        ├── discover/             # Scanner engine, ignorelist, atomic fileops/staging, image compare & staging UI
        ├── catalog/              # Thumbnail pipeline/cache, media grid, filter/search/tag bar, batch actions
        ├── albums/               # Album folder consolidation, album gallery/detail views, CRUD dialogs
        ├── viewer/               # Photo zoom/pan viewer, ffmpeg video player, collapsible EXIF right rail
        ├── palette/              # Global Cmd/Ctrl+K Command Palette indexing drives, screens, albums, actions
        ├── settings/             # General/theme, local DB backup/restore, searchable system logs UI
        ├── mobilesync/           # Token-auth LAN sync/upload + byte-range stream server & Settings tab
        └── cloudbackup/          # Google Drive backup client & Settings tab
```

### Internal Feature Sub-Structure

Within any non-trivial `internal/features/<name>/` package, keep layers cleanly separated into focused files (typically <250–300 lines each):

- `service.go` / `logic.go` — pure domain rules, I/O, or background workers (zero `mygo/ui` imports).
- `state.go` / `controller.go` — retained view state, mutex-guarded async result delivery, actions.
- `view.go` + focused sub-view files — Onevra/MyGo UI builders reading retained state and invoking controller callbacks.
- `*_test.go` — pure logic unit tests and headless `ui.NewTester` UI tests.

## Dependency Direction (No Cycles)

Imports flow strictly downward in one direction:

```text
main.go
  └──► internal/app (shell, session lifecycle, event bus, bridge)
         └──► internal/features/<feature> (vertical slices)
                └──► internal/ui/{theme,components}   (shared UI only; never imports features/)
                └──► internal/storage                 (SQLite repos & migrations)
                └──► internal/lib                     (pure utilities, logger, config)
                       └──► internal/domain           (pure data types; zero internal imports)
```

Rules:
- `internal/domain` imports only Go stdlib.
- `internal/ui/components` and `internal/ui/theme` **never** import `internal/features/*`, `internal/storage`, or `internal/app`.
- Feature packages **never** import each other directly; cross-feature navigation and shared state flow through narrow interfaces or `internal/app` events.
- Background workers **never** touch `*ui.Context` or `ui.Element`; they publish results back to the UI thread via `window.Update(...)` (or `c.Services()`).

## Threading & MyGo UI Lifetime Contract

All UI code must comply with `.agents/skills/mygo-maintenance/SKILL.md`:

- Builders run synchronously on the UI thread every frame—never perform disk I/O, SQL queries, or ffmpeg calls inside a view builder.
- `ui.Element` values expire before the next build pass; store persistent app data and `ui.Handle` (`.Bind(&h)`), never elements or `*ui.Context`.
- Give dynamic list/grid/stateful controls stable identity before construction (`c.Key(id)`).
- Keep the active drive's DB and worker pools owned exclusively by `internal/app.LibrarySession`, which cancels and awaits running workers before closing or swapping SQLite handles.
