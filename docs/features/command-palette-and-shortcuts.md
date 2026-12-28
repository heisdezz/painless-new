# Global Command Palette & Shortcuts

- **Status:** Done
- **Completed:** 2026-12-28
- **Scope:** Vertical Slice (Logic + Onevra UI)
- **Tracker:** [Implementation Status](../implementation/status.md)
- **Flows:** [Browse & Organize](../flows/browse-and-organize.md#step-3-quick-jump-via-command-palette-live)
- **Components:** [Custom UI Components](../components/README.md) (reuses Onevra `components/command.CommandDialog`, `components.IconButton`, `icons/lucide`)

## Overview

Adds a global `Cmd/Ctrl+K` **Command Palette** backed by Onevra's `components/command` (`CommandDialog`) plus global navigation shortcuts (`Cmd/Ctrl+1..4`, `Cmd/Ctrl+,`). The palette indexes navigation screens, quick actions (`Start Scan`, `Refresh Dashboard`, `Refresh Drives`, `Toggle Theme`, `Disconnect Drive`), active-drive albums, and mounted drives. It also ships a toolbar search trigger button in the left sidebar for mouse discovery.

Upgrades original Painless by replacing sidebar-only navigation with instant fuzzy keyboard jumping across drives, screens, albums, and actions while keeping modal `Escape` scoping cleanly ahead of the Viewer's own `Escape` shortcut.

## Key files

### Logic & Data
- `internal/features/palette/items.go` — `Context`, `AlbumEntry`, `Action`/`ParseID`, platform-aware `ShortcutLabel`, and pure `BuildItems(ctx)` builder producing grouped `command.Item` slices (`Navigation`, `Quick Actions`, `Albums`, `Drives`).

### State & Controller
- `internal/features/palette/controller.go` — `Controller` owning modal open flag and retained `command.State`, `Open`/`Close`/`Toggle`/`Release`/`Activate`, and `View(ctx)`.
- `internal/app/palette_adapter.go` — adapts `Store`, `albums.Controller`, `drives`, `discover`, `viewer`, and `CycleAppearance` into `palette.Context` / `OnExecute`, and registers global shortcuts (`registerGlobalShortcuts`).
- `internal/app/events.go` — added `EventPaletteChanged`.
- `internal/app/app.go` — wires `a.palette`, calls `a.palette.Release()` in `Close()`, adds the sidebar toolbar palette trigger button, and mounts `a.registerGlobalShortcuts(c)` + `a.palette.View(c)` around `buildScreen` so the dialog and shortcuts remain active on every screen (including empty states, drive picker, and viewer). Also guards `mygo.Theme.SetSource` in `CycleAppearance` when running headless (`a.shell == nil`).

### UI (Onevra / MyGo)
- Onevra `components/command.CommandDialog` (always built every frame for smooth enter/exit transitions), virtualized grouped command list, keyboard Up/Down/Enter navigation, and `Cmd/Ctrl+K` close shortcut on the open dialog panel.
- Left sidebar toolbar `components.IconButton` (`lucide.Search`) opening the palette directly.

### Tests
- `internal/features/palette/palette_test.go` — `TestBuildItemsAndGroups`, `TestParseID`, and headless `ui.NewTester` `TestControllerOpenFilterActivateAndEscape`.
- `internal/app/app_test.go` — `TestAppCommandPaletteAndGlobalShortcuts` verifying `Cmd/Ctrl+1..4`, `Cmd/Ctrl+,`, `Cmd/Ctrl+K` toggle, toolbar button, `Toggle Theme`, album jump, `Escape` closing palette without exiting Viewer, and `Disconnect Drive`.

## Behavior & contracts

- **Global shortcuts** (via `ui.Context.OnWindowShortcut`, scoped safely behind modals):
  - `Cmd/Ctrl+K` — Toggle Command Palette
  - `Cmd/Ctrl+1` — Home / Dashboard
  - `Cmd/Ctrl+2` — Catalog
  - `Cmd/Ctrl+3` — Albums
  - `Cmd/Ctrl+4` — Discover
  - `Cmd/Ctrl+,` — Settings
- **Command IDs:** `screen:<screen>`, `drive:<id>`, `album:<id>`, `action:scan`, `action:refresh-dashboard`, `action:refresh-drives`, `action:toggle-theme`, `action:disconnect`.
- **Enablement rules:**
  - Drive-bound screens (`Catalog`, `Albums`, `Discover`) and `Refresh Dashboard` are disabled when no drive is active.
  - `Start Scan` is disabled when no drive is active or the active drive is read-only.
  - `Disconnect Drive` and `Albums` entries only appear when a drive is active.
- **Modal precedence:** Opening the palette over `ScreenViewer` traps the first `Escape` to close the palette while keeping the Viewer open; a second `Escape` exits the Viewer.
- **Dependency boundary:** `internal/features/palette` imports zero sibling feature packages and zero storage packages; `internal/app/palette_adapter.go` supplies all state and execution hooks.

## Verification

- `gofmt -l .` — clean
- `go tool mygo vet .` — passed
- `CGO_ENABLED=0 go test -timeout 60s ./...` — all packages passed
- `go test -race -timeout 120s ./internal/app ./internal/features/palette` — passed

## Related bugs

- None yet.

## Limitations & follow-ups

- `Create Backup` quick action will be added once **Slice 8 (`settings-backups-and-logs`)** ships atomic `VACUUM INTO` backups.
- `CycleAppearance` guards `mygo.Theme.SetSource` behind `a.shell != nil` so headless `ui.NewTester` runs do not block on `mygo.onMain`.
