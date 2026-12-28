# Backup, Sync & Exit

- **Status:** Partial
- **Actor:** User / Backup & Mobile Sync Workers
- **Last updated:** 2026-12-28
- **Previous flow:** [Drive Onboarding](drive-onboarding.md) · [Browse & Organize](browse-and-organize.md)
- **Next flow:** Final state (drive disconnected or application quit)
- **Master map:** [App Flows](README.md) · [Implementation Status](../implementation/status.md)

## Preconditions

- App running; local backup, mobile sync, and cloud backup operations require an active drive (general preferences and system logs remain accessible even with no drive mounted).

## Steps

### Step 1: Local SQLite Backup, Integrity Check & Safe Restore *(Live)*

- **Route / Trigger:** `ScreenSettings` → **Backups** tab (or **Create Backup** via Command Palette).
- **Action:** Inspect DB path, size, and `PRAGMA integrity_check` status; trigger async online `VACUUM INTO` snapshot into `<drive-root>/.painless/backups/`; browse snapshot history; restore a snapshot via `HoldToConfirm`.
- **Next / Branch:** On restore, `LibrarySession` validates integrity, cancels active drive workers, checkpoints & closes the live SQLite connection, keeps a `.pre-restore` safety copy, swaps the DB atomically, and cleanly reopens the library so every screen immediately sees restored data with zero stale DB handles.
- **Feature:** [Drive Settings UI, Atomic DB Backup/Restore & Live System Logs](../features/settings-backups-and-logs.md) *(Done)*
- **Known bugs:** None.

### Step 2: Mobile Companion LAN Sync & Streaming *(Live)*

- **Route / Trigger:** `ScreenSettings` → **Mobile Sync** tab.
- **Action:** User toggles the token-authenticated LAN HTTP server on/off (default port `51790`, session-volatile so it starts off by default), configures port or regenerates auth token (`HoldToConfirm`), copies the LAN URL, or scans the pairing QR code. Mounted routes provide library sync, uploads into staging, `/thumbnail`, and HTTP 206 byte-range streaming.
- **Next / Branch:** Server auto-stops cleanly if the active drive switches or disconnects.
- **Feature:** [Mobile Companion LAN Sync & Byte-Range Streaming](../features/mobile-sync-and-streaming.md) *(Done)*
- **Known bugs:** None.

### Step 3: Google Drive Cloud Backup & Diagnostics *(Partial — Logs Live, Cloud Backup Planned)*

- **Route / Trigger:** `ScreenSettings` → **Cloud Backup** *(Slice 10)* and **Logs** *(Live)* tabs.
- **Action:**
  - Configure Google Drive service-account JSON credentials and target folder ID, run async **Test Connection**, and trigger **Backup Now** (uploads a fresh `VACUUM INTO` snapshot via Google Drive API v3) *(Planned in Slice 10)*.
  - Inspect live ring-buffer logs in the **Logs** tab with search, level filter (`All`/`INFO+`/`WARN+`/`ERROR`), auto-scroll toggle, clear, and plain-text export *(Live)*.
- **Next / Branch:** Success/error statuses surface inline and via shell toasts; credentials are never printed to logs.
- **Feature:** `cloud-backup-gdrive` *(Pending)* · [Drive Settings UI, Atomic DB Backup/Restore & Live System Logs](../features/settings-backups-and-logs.md) *(Done)*
- **Known bugs:** None.

### Step 4: Safe Drive Disconnect & App Exit *(Live)*

- **Route / Trigger:** User clicks **Disconnect** on Dashboard/sidebar, uses Command Palette **Disconnect Drive**, switches drives, unplugs drive, or closes main window.
- **Action:** `LibrarySession.Close()` cancels active scans/staging/decoders/backups, stops the mobile LAN server if running, flushes SQLite WAL checkpoint (`PRAGMA wal_checkpoint(TRUNCATE)`), and closes all DB/file handles before releasing the drive or calling `mygo.App.Quit()`.
- **Next / Branch:**
  - Disconnect → returns cleanly to [Drive Onboarding](drive-onboarding.md) Drive Picker.
  - Window closed → process terminates cleanly with zero leaked goroutines or open file locks on the external drive.
- **Feature:** [Onevra App Shell & Live Drive Detection](../features/app-shell-and-drives.md) *(Done)* · [Drive Settings UI, Atomic DB Backup/Restore & Live System Logs](../features/settings-backups-and-logs.md) *(Done)*
- **Known bugs:** None.

## Exit & Terminal States

- **Drive Disconnected:** External drive has zero open handles and can be safely ejected from the OS.
- **Application Quit:** Window bounds saved via MyGo `StateKey: "main"`, all workers terminated cleanly.

## Edge Cases & Recovery

- **Port already in use (`51790`):** Mobile sync server fails cleanly with actionable toast and keeps toggle off until port is changed.
- **Offline / bad credentials for Google Drive:** Connection test and backup fail with explicit error without blocking local operations.
- **Corrupt backup file during restore:** Restore validates integrity before replacing `.media_library.db` and keeps the pre-restore copy as a safety fallback.
