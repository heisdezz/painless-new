# Discover & Staging

- **Status:** Live
- **Actor:** User / Scanner & Staging Workers
- **Last updated:** 2026-12-28
- **Previous flow:** [Drive Onboarding](drive-onboarding.md)
- **Next flow:** [Browse & Organize](browse-and-organize.md)
- **Master map:** [App Flows](README.md) · [Implementation Status](../implementation/status.md)

## Preconditions

- A writable drive is active in `LibrarySession`.
- User navigated to **Discover** via sidebar, Dashboard **Scan Volume**, or Command Palette.

## Steps

### Step 1: Configure Album Folder & Ignore Rules *(Live)*

- **Route / Trigger:** `ScreenDiscover` top configuration panels.
- **Action:** User reviews or changes the target album folder (`albums/` by default, via native folder picker or path input) and toggles ignorelist presets (`temp`, `cache`, `raw`, `backups`, `archive`) or custom path rules layered over protected defaults (`.media_library.db`, `.media_thumbnails/`, `.painless/`, hidden files, `lost+found`).
- **Next / Branch:** Settings persist atomically to `<drive-root>/.painless/settings.json`. Changing the album folder checks `<drive>/<album_location>/.media_library.db` — loading it if present or creating an empty migrated DB there — and re-attaches Dashboard, Catalog, Albums, and Discover (toast reports loaded vs created; corrupt DBs leave the prior session intact).
- **Feature:** `discover-scanner-and-staging` *(Done)*
- **Known bugs:** [BUG-001](../bugs/BUG-001-album-directory-db-switch.md) *(Fixed 2026-12-28)*.

### Step 2: Run Drive or Album Folder Scan *(Live)*

- **Route / Trigger:** User clicks **Start Scan** (drive root or validated subfolder) or **Rescan Album Folder**.
- **Action:** Concurrent walker scans media off the UI thread: magic-byte MIME sniffing (`filetype`), SHA-256 hashing (with sparse-hash fast path for large videos), EXIF/ffprobe metadata extraction, and duplicate detection against `.media_library.db`. Live `components.Progress` bar and scanner status panel (`IDLE` / `SCANNING` / `PAUSED`, checked files, cataloged count, active rules) update via `Window.Update`.
- **Next / Branch:**
  - User clicks **Pause** / **Resume** / **Stop** → worker responds cleanly without corrupting SQLite.
  - Scan completes → newly discovered items populate the virtualized staging review list.
- **Feature:** `discover-scanner-and-staging` *(Done)*
- **Known bugs:** None.

### Step 3: Review Staged Operations & Compare Duplicates *(Live)*

- **Route / Trigger:** Virtualized staging table (`components.TableVirtualized`) after scan or when items are staged for deletion from Catalog.
- **Action:** User reviews proposed moves/imports/deletions, assigns or batch-assigns destination albums (`components.Select`), and opens side-by-side visual **Image Compare** (`components/image_compare`) for duplicate/collision candidates before deciding what to keep.
- **Next / Branch:**
  - User adjusts destinations or removes operations from queue.
  - Ready to commit → proceed to Step 4.
- **Feature:** `discover-scanner-and-staging` *(Done)*
- **Known bugs:** None.

### Step 4: Consolidate & Execute Safely *(Live)*

- **Route / Trigger:** User confirms execution via `components.Dialog` + `components.HoldToConfirm` for destructive deletes.
- **Action:** Staging engine writes a rollback journal (`.painless/staging-journal.json`), scaffolds missing album folders, executes atomic moves (`renameat2` `NOREPLACE` on Linux; safe non-clobbering collision suffixes; cross-device `EXDEV` copy + SHA-256 verification before source removal), and updates SQLite atomically.
- **Next / Branch:**
  - All operations succeed → clear staging queue, emit `EventMediaChanged` to refresh Dashboard/Catalog/Albums, toast summary.
  - Partial failure → roll back incomplete step using journal, keep failed items visible with exact error message, log details.
- **Feature:** `discover-scanner-and-staging` *(Done)*
- **Known bugs:** None.

## Exit & Terminal States

- Consolidation completes → user moves to [Browse & Organize](browse-and-organize.md) to view the updated catalog and albums.
- User cancels scan/staging → no files are moved; drive remains untouched.

## Edge Cases & Recovery

- **Path traversal guard:** Target scan subfolders outside the active drive root are rejected before scanning starts.
- **Drive switch/window close during scan or execute:** `LibrarySession` cancels context and awaits worker teardown before closing SQLite.
- **Interrupted consolidation:** Rollback journal allows diagnosing or reverting partial batches on next open.
