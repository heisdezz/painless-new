# Drive Settings UI, Atomic DB Backup/Restore & Live System Logs

- **Status:** Done
- **Completed:** 2026-12-28
- **Scope:** Vertical Slice (Logic + Onevra UI)
- **Tracker:** [Implementation Status](../implementation/status.md)
- **Flows:** [Backup, Sync & Exit](../flows/backup-sync-and-exit.md)
- **Components:** [Custom UI Components](../components/README.md) (reuses Onevra `components.Settings`, `components.Switch`, `components.Select`, `components.TextBox`, `components.Dialog`, `components.HoldToConfirm`, `components.Badge`, `components.ScrollView`)

## Overview

Replaces the `ScreenSettings` placeholder with a searchable Onevra `components.Settings` screen organized into three categories: **General** (host theme + per-drive preferences), **Backups** (SQLite health, `PRAGMA integrity_check`, online `VACUUM INTO` snapshots, and `HoldToConfirm` atomic restore), and **Logs** (thread-safe ring-buffer diagnostics console with search, level filtering, clear, and plain-text export). Also adds WAL checkpointing on `LibrarySession.Close()` and wires the **Create Backup** quick action into the Command Palette.

Upgrades original Painless by routing restore through the single-owner `LibrarySession`, validating every snapshot with `PRAGMA integrity_check` before touching disk, preserving a `.pre-restore` safety copy, draining all workers (LIFO) before closing SQLite, and rolling back cleanly if reopening fails.

## Key files

### Logic & Data
- `internal/domain/log.go` — `LogLevel` (`DEBUG`/`INFO`/`WARN`/`ERROR` + `Rank()`) and `LogEntry`.
- `internal/lib/logging/logger.go` — thread-safe fixed-capacity ring-buffer `Logger` (`DefaultCapacity = 1000`), `Filter`, `Clear`, `FormatPlain`, and lock-free `OnChange` hook.
- `internal/storage/backup.go` — `BackupDir` (`.painless/backups`), `BackupInfo`, `(DB).CreateBackup` (`VACUUM INTO`), `ListBackups`, `(DB).IntegrityCheck`, `CheckFileIntegrity`, and `(DB).Checkpoint` (`PRAGMA wal_checkpoint(TRUNCATE)`).
- `internal/app/session.go` — WAL checkpoint on `Close()`, and atomic `RestoreBackup` (integrity check → staged copy → LIFO worker drain → checkpoint & close → `.pre-restore` safety copy → atomic rename → reopen with rollback on error).

### State & Controller
- `internal/features/settings/types.go` — `BackupInfo`, narrow `BackupsBackend` interface, and `Options`.
- `internal/features/settings/controller.go` — retained General/Backups/Logs state, immediate preference persistence, album-dir delegation, async integrity check / backup / restore / log export jobs.
- `internal/app/settings_adapter.go` — `sessionBackupsBackend` and `saveDriveConfig` (updates `session`, `catalog`, `viewer`, and `dashboard` without wiping `discover` staging state).
- `internal/app/events.go` — added `EventSettingsChanged` and `EventLogsChanged`.
- `internal/app/app.go` — owns `logs *logging.Logger` and `settings *settings.Controller`, wires `mygo.Dialog.Save` for log export, logs drive/library lifecycle events, syncs config/appearance both ways, waits on `settings.Wait()` in `Close()`, and mounts `a.settings.View(c, topInset)`.
- `internal/features/palette/items.go` & `internal/app/palette_adapter.go` — added `IDActionBackup` (`Create Backup`).

### UI (Onevra / MyGo)
- `internal/features/settings/view.go` — searchable `components.Settings` surface covering:
  - **General:** Theme selector (`System`/`Dark`/`Light`), Album folder (`TextBox` + `Save Folder`), `Generate thumbnails`, `Autoplay videos`, `Mute videos by default`, and `Default catalog sort` (field + direction).
  - **Backups:** DB health card (path, size, integrity badge, **Check Integrity**, **Create Backup**), snapshot history list, and always-built `components.Dialog` + `components.HoldToConfirm` (`HoldDanger`) restore modal.
  - **Logs:** Search input, level filter (`All`, `INFO+`, `WARN+`, `ERROR`), `Auto-scroll` toggle, **Export…**, **Clear**, and scrollable leveled log rows.

### Tests
- `internal/lib/logging/logger_test.go` — ring-buffer eviction, filtering, `FormatPlain`, `Clear`, and concurrency.
- `internal/storage/backup_test.go` — `CreateBackup` uniqueness, `ListBackups`, live & file `IntegrityCheck` (including corrupt file), and `Checkpoint`.
- `internal/features/settings/settings_test.go` — headless `ui.NewTester` coverage of General, Backups (integrity/create/restore dialog), and Logs (render/export/clear).
- `internal/app/app_test.go` — `TestAppSettingsBackupRestoreAndLogs` end-to-end backup, post-backup insert, corrupt restore rejection, atomic restore + `.pre-restore` verification, log capture, and Backups UI rendering.

## Behavior & contracts

- **Backups directory:** `<drive-root>/.painless/backups/` containing timestamped `media_library-YYYYMMDD-HHMMSS.db` snapshots (with collision suffix if taken within the same second).
- **Restore safety:**
  - Read-only drives disable all preference edits, backup creation, and restore actions in the UI and guard them in controllers.
  - Corrupt snapshots fail `CheckFileIntegrity` before any worker stops or DB closes.
  - Valid restores save `<dbPath>.pre-restore` next to the catalog DB, remove stale `-wal`/`-shm`, swap atomically, reopen `LibrarySession`, and call `attachSession(opened)` so Dashboard, Catalog, Albums, Discover, and Viewer immediately show restored data.
- **No-drive availability:** Theme appearance and the System Logs console stay usable with no drive mounted.
- **Palette integration:** `Create Backup` opens Settings → Backups and triggers an online snapshot immediately (disabled when no writable drive is active).

## Verification

- `gofmt -l .` — clean
- `go tool mygo vet .` — passed
- `CGO_ENABLED=0 go test -timeout 60s ./...` — all packages passed (after updating `TestAppCommandPaletteAndGlobalShortcuts` for the added `Create Backup` row)
- `go test -race -timeout 120s ./internal/app ./internal/storage ./internal/lib/logging ./internal/features/settings ./internal/features/palette` — passed

## Related bugs

- None yet.

## Limitations & follow-ups

- **Mobile Sync** and **Cloud Backup** categories will plug into the same `components.Settings` surface in **Slice 9 (`mobile-sync-and-streaming`)** and **Slice 10 (`cloud-backup-gdrive`)**.
- `Auto-scroll` switch state is wired in the Logs toolbar; pinning scroll position to the bottom on new log arrivals can be wired with a tracked `ui.ScrollState` if desired.
