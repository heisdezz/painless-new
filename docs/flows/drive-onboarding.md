# Drive Onboarding

- **Status:** Planned
- **Actor:** User / Background Drive Monitor
- **Last updated:** 2026-12-26
- **Previous flow:** Entry point
- **Next flow:** [Discover & Staging](discover-and-staging.md) · [Browse & Organize](browse-and-organize.md)
- **Master map:** [App Flows](README.md) · [Implementation Status](../implementation/status.md)

## Preconditions

- Desktop app launched (`mygo.App.WhenReady` initializes `shells/sidebar` window with `StateKey: "main"`, minimum `820×740`).
- Zero, one, or multiple removable/external drives may be mounted at startup.

## Steps

### Step 1: Detect Mounted Drives *(Planned)*

- **Route / Trigger:** App startup + 3-second background volume poll (`internal/features/drives`).
- **Action:** Poll mounted removable drives via `gopsutil` and OS mount introspection; publish drive attach/detach events to `internal/app` event bus and repaint via `Window.Update`.
- **Next / Branch:**
  - Zero drives detected → display `EmptyState` waiting for drive insertion with a manual **Refresh** action.
  - One or more drives detected → render Drive Picker cards with mount path, filesystem, and `StorageGauge`.
- **Feature:** `app-shell-and-drives` *(Pending)*
- **Known bugs:** None.

### Step 2: Select Drive & Open Portable Library *(Planned)*

- **Route / Trigger:** User clicks a drive card in the Drive Picker or switches drives from the sidebar drive switcher (or `Cmd/Ctrl+K`).
- **Action:** `internal/app.LibrarySession` cleanly closes any previously active drive's workers/DB, then opens `<drive-root>/.media_library.db` (creating and migrating schema if new; falling back cleanly to read-only mode if the mount is read-only) and loads `<drive-root>/.painless/settings.json` (`album_location`, `load_thumbs`, `autoplay`, `ignore_patterns`, etc.; creating defaults in memory if absent).
- **Next / Branch:**
  - Read-write open succeeds → proceed to Step 3 (Dashboard).
  - Read-only mount → open in read-only mode, show non-blocking info banner, disable mutating actions (Scan/Stage/Edit/Delete).
  - Corrupt or inaccessible DB → toast error, log diagnostic entry, remain on Drive Picker.
- **Feature:** `portable-library-and-dashboard` *(Pending)*
- **Known bugs:** None.

### Step 3: View Drive Home Dashboard *(Planned)*

- **Route / Trigger:** Active drive session ready (`ScreenDashboard`).
- **Action:** Display drive header (name, mount path, configured albums folder, quick actions: **Scan Volume**, **Refresh**, **Disconnect**), library stats (total media, albums, storage used), interactive Onevra storage treemap/breakdown chart, and recent media/albums strips.
- **Next / Branch:**
  - Empty library (`0` items) → prompt user directly into [Discover & Staging](discover-and-staging.md).
  - Populated library → user jumps into [Browse & Organize](browse-and-organize.md), clicks a recent item into [Media Viewing](media-viewing.md), or triggers a new scan.
- **Feature:** `portable-library-and-dashboard` *(Pending)*
- **Known bugs:** None.

## Exit & Terminal States

- Active drive selected and Dashboard live → continues into any core loop flow.
- User clicks **Disconnect** or physically unplugs active drive → transitions to [Backup, Sync & Exit](backup-sync-and-exit.md#step-4-safe-drive-disconnect--app-exit-planned).

## Edge Cases & Recovery

- **Hot-unplug while active:** 3s monitor detects removal, cancels running workers, closes SQLite handles cleanly, notifies via toast, and returns to Drive Picker.
- **Read-only SD card:** Opens for full browsing and viewing; hides/disables scan, staging, album mutations, and backups.
- **Legacy Painless drive:** Existing `.media_library.db` from original Painless runs additive migrations non-destructively.
