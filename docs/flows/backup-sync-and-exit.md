# Backup, Sync & Exit

- **Status:** Planned
- **Actor:** User / Backup & Mobile Sync Workers
- **Last updated:** 2026-12-26
- **Previous flow:** [Drive Onboarding](drive-onboarding.md) · [Browse & Organize](browse-and-organize.md)
- **Next flow:** Final state (drive disconnected or application quit)
- **Master map:** [App Flows](README.md) · [Implementation Status](../implementation/status.md)

## Preconditions

- App running; local backup, mobile sync, and cloud backup operations require an active drive (general preferences and system logs remain accessible even with no drive mounted).

## Steps

### Step 1: Local SQLite Backup, Integrity Check & Safe Restore *(Planned)*

- **Route / Trigger:** `ScreenSettings` → **Backups** tab.
- **Action:** Inspect DB path, size, and `PRAGMA integrity_check` status; trigger async online `VACUUM INTO` snapshot into `<drive-root>/.painless/backups/`; browse snapshot history; restore a snapshot via `HoldToConfirm`.
- **Next / Branch:** On restore, `LibrarySession` cancels active drive workers, closes the live SQLite connection, swaps the DB atomically, and cleanly reopens the library so every screen immediately sees restored data with zero stale DB handles.
- **Feature:** `settings-backups-and-logs` *(Pending)*
- **Known bugs:** None.

### Step 2: Mobile Companion LAN Sync & Streaming *(Planned)*

- **Route / Trigger:** `ScreenSettings` → **Mobile Sync** tab.
- **Action:** User toggles the token-authenticated LAN HTTP server on/off (default port `51790`, session-volatile so it starts off by default), configures port or regenerates auth token (`HoldToConfirm`), copies the LAN URL, or scans the pairing QR code. Mounted routes provide library sync, uploads into staging, `/thumbnail`, and HTTP 206 byte-range streaming.
- **Next / Branch:** Server auto-stops cleanly if the active drive switches or disconnects.
- **Feature:** `mobile-sync-and-streaming` *(Pending)*
- **Known bugs:** None.

### Step 3: Google Drive Cloud Backup & Diagnostics *(Planned)*

- **Route / Trigger:** `ScreenSettings` → **Cloud Backup** and **Logs** tabs.
- **Action:**
  - Configure Google Drive service-account JSON credentials and target folder ID, run async **Test Connection**, and trigger **Backup Now** (uploads a fresh `VACUUM INTO` snapshot via Google Drive API v3).
  - Inspect live ring-buffer logs in the **Logs** tab with search, level filter (`DEBUG`/`INFO`/`WARN`/`ERROR`), auto-scroll toggle, and plain-text export.
- **Next / Branch:** Success/error statuses surface inline and via shell toasts; credentials are never printed to logs.
- **Feature:** `cloud-backup-gdrive` *(Pending)* · `settings-backups-and-logs` *(Pending)*
- **Known bugs:** None.

### Step 4: Safe Drive Disconnect & App Exit *(Planned)*

- **Route / Trigger:** User clicks **Disconnect** on Dashboard/sidebar, switches drives, unplugs drive, or closes main window.
- **Action:** `LibrarySession.Close()` cancels active scans/staging/decoders/backups, stops the mobile LAN server if running, flushes SQLite WAL checkpoint, and closes all DB/file handles before releasing the drive or calling `mygo.App.Quit()`.
- **Next / Branch:**
  - Disconnect → returns cleanly to [Drive Onboarding](drive-onboarding.md) Drive Picker.
  - Window closed → process terminates cleanly with zero leaked goroutines or open file locks on the external drive.
- **Feature:** `app-shell-and-drives` *(Pending)* · `settings-backups-and-logs` *(Pending)*
- **Known bugs:** None.

## Exit & Terminal States

- **Drive Disconnected:** External drive has zero open handles and can be safely ejected from the OS.
- **Application Quit:** Window bounds saved via MyGo `StateKey: "main"`, all workers terminated cleanly.

## Edge Cases & Recovery

- **Port already in use (`51790`):** Mobile sync server fails cleanly with actionable toast and keeps toggle off until port is changed.
- **Offline / bad credentials for Google Drive:** Connection test and backup fail with explicit error without blocking local operations.
- **Corrupt backup file during restore:** Restore validates integrity before replacing `.media_library.db` and keeps the pre-restore copy as a safety fallback.
