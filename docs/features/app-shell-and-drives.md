# Onevra App Shell & Live Drive Detection

- **Status:** Done
- **Completed:** 2026-12-26
- **Scope:** Vertical Slice (Logic + Onevra UI)
- **Tracker:** [Implementation Status](../implementation/status.md)
- **Flows:** [Drive Onboarding](../flows/drive-onboarding.md) · [Backup, Sync & Exit](../flows/backup-sync-and-exit.md)
- **Components:** [EmptyState](../components/README.md) · [StorageGauge](../components/README.md)

## Overview

Establishes the native desktop foundation for the Painless remake using **Onevra** (`github.com/oneo-me/onevra/source` on MyGo `v0.11.1`): the Painless "Black Box Theater" dark/light palette, `shells/sidebar` navigation shell, concurrency-safe `Store` + `Bus` + main-thread `Window.Update` bridge, single-owner `LibrarySession` for atomic active-drive lifecycle management, and real removable drive discovery with 3-second mount/unmount polling wired directly into the live Drive Picker UI.

## Key files

### Domain & Shared Utilities
- `internal/domain/drive.go` — `DriveType`, `DriveStatus`, `DriveInfo` (`UsedBytes`, `IsSystemBoot`), `DriveEvent`, `IsSystemBootPath`.
- `internal/domain/screen.go` — `Screen` enum, `SidebarScreens()`, `Label()`, `Valid()`, `RequiresDrive()`.
- `internal/lib/format/bytes.go` — `Bytes(uint64)` human-readable binary size formatting.

### Theme & Shared Reusable UI
- `internal/ui/theme/theme.go` — `LightPalette()`, `DarkPalette()`, `Painless(c)`, `Apply(c)`, `SignalBlue(t)`.
- `internal/ui/components/emptystate/emptystate.go` — reusable empty/disconnected placeholder widget.
- `internal/ui/components/storagegauge/storagegauge.go` — capacity bar with semantic thresholds (`<85%` neutral, `≥85%` amber, `≥95%` red).

### Drives Vertical Slice (`internal/features/drives`)
- `internal/features/drives/service.go` — `Detector` interface, `Service.ListDrives`, sorting (external → library → name), `HasLibrary`, `IsReadOnly`.
- `internal/features/drives/detect.go` — real OS volume enumeration via `gopsutil/v4/disk` filtering virtual filesystems and system boot mounts.
- `internal/features/drives/monitor.go` — `Monitor` (3s default poll interval, clean `Start`/`Stop`, mount/unmount/update reconciliation).
- `internal/features/drives/view.go` — Onevra `PickerView` and keyboard-accessible drive cards with library/read-only/type badges and `StorageGauge`.

### Application Shell & Session (`internal/app`)
- `internal/app/events.go` — `EventKind`, `ToastMessage`, concurrency-safe pub/sub `Bus`.
- `internal/app/state.go` — mutex-guarded `State`, immutable `Snapshot`, `Store` (drives, active drive, screen, appearance cycle, toasts).
- `internal/app/session.go` — single-owner `LibrarySession` with LIFO `OnClose` teardown hooks and read-only detection.
- `internal/app/app.go` — `Open()`, `shells/sidebar` layout, sidebar toolbar (appearance toggle + refresh), active-drive overview, hot-unplug handling, toast draining, and headless `View`.
- `main.go` / `main_test.go` — minimal entrypoint launching `app.Open()`.

## Behavior & contracts

- **Drive detection:** skips pseudo-filesystems (`tmpfs`, `squashfs`, `overlay`, `proc`, `sysfs`, etc.) and boot/system paths (`/boot`, `/efi`, `/sys`, `/Volumes/EFI`, `/System/Volumes/*`).
- **Sorting:** external drives (`/run/media/`, `/media/`, `/volumes/`) first, then network, then internal; within each group, drives containing `.media_library.db` sort first.
- **Hot-unplug safety:** when the active drive unmounts, `LibrarySession.Close()` runs LIFO teardown hooks, clears active drive state, navigates out of drive-dependent screens back to Dashboard, and emits a warning toast.
- **Appearance:** cycles `system → dark → light` via `mygo.Theme.SetSource` while keeping native chrome and Onevra surfaces synchronized.

## Verification

- `gofmt -l .`
- `go tool mygo vet .`
- `CGO_ENABLED=0 go test -v ./...`
- `go test -race ./internal/app ./internal/features/drives`
- Live preview: `go tool mygo dev`

## Related bugs

- None yet.

## Limitations & follow-ups

- SQLite catalog, per-drive config, and dashboard shipped in **Slice 2 (`portable-library-and-dashboard`)**.
- Appearance preference is currently session-only; persistence arrives with host preferences in Slice 8.
