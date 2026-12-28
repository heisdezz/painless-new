# BUG-001: Changing album directory did not reload or create its library DB

- **Status:** Fixed
- **Severity:** High
- **Reported:** 2026-12-28
- **Fixed:** 2026-12-28
- **Fixed in:** Working tree (pending commit)
- **Tracker:** [Bugs Index](README.md) · [Implementation Status](../implementation/status.md)
- **Affected features:** [Portable SQLite Library, Per-Drive Config & Dashboard](../features/portable-library-and-dashboard.md) · [Concurrent Scanner, Duplicate Compare & Safe Staging](../features/discover-scanner-and-staging.md)
- **Affected flows:** [Discover & Staging](../flows/discover-and-staging.md)

## Summary

Changing the default album directory in Discover persisted `album_location` to `.painless/settings.json` and refreshed dashboard text, but did not check the target folder for `.media_library.db`, switch to an existing DB or create an empty one there, or re-attach Catalog, Albums, and Discover to it.

## Reproduction steps

1. Open a writable drive containing media in its root `.media_library.db`.
2. Navigate to **Discover & Staging**.
3. Change **Album folder path** to another subfolder (either one containing an existing `.media_library.db` or a new empty folder) and click **Save Folder** (or pick one with **Browse…**).
4. Inspect **Home**, **Catalog**, **Albums**, and **Discover**.

## Expected vs actual behavior

- **Expected:** Check whether `<drive>/<album_location>/.media_library.db` exists. Load it if present, or create and open an empty migrated DB there otherwise, then reflect that library across Dashboard, Catalog, Albums, and Discover (and reopen it when reconnecting the drive).
- **Actual:** `LibrarySession.Open` always opened `<drive>/.media_library.db`. `OnConfigSaved` only called `session.UpdateConfig(cfg)` and `RefreshDashboardData`, leaving Catalog, Albums, Discover, and dashboard stats bound to the previous DB handle.

## Root cause

1. `internal/app/session.go` hardcoded `storage.Open(opened.Path, ...)` with no library-root resolution or `SwitchLibraryRoot` operation.
2. `internal/app/app.go` handled `discover.OnConfigSaved` without reopening `LibrarySession` or re-attaching `discover`, `catalog`, and `albums`.
3. `internal/features/discover/controller.go` saved raw `albumInput` before switching (which could persist an absolute in-drive path or leave `settings.json` pointing at a corrupt DB if opening failed).

## Fix summary

- Added `ResolveLibraryRoot`, `LibraryRoot()`, `openDBAt`, and atomic `SwitchLibraryRoot(cfg)` in `internal/app/session.go`:
  - Custom `album_location` folders (or a default `albums/` folder that already contains `.media_library.db`) resolve their catalog DB inside that folder; untouched default drives keep using `<drive>/.media_library.db`.
  - `SwitchLibraryRoot` opens the target folder's DB (existing or newly migrated empty DB) and persists `settings.json` *before* draining prior workers (`OnClose` hooks) and closing the old DB handle, keeping the active session intact on error.
- Added `ChangeAlbumLocation` and shared `attachSession` in `internal/app/app.go` to re-attach `discover`, `catalog`, and `albums`, update active drive state, refresh `dashboard`, and toast whether an existing DB was loaded or an empty DB was created.
- Added `OnAlbumLocationChanged` in `internal/features/discover/controller.go`, normalized typed paths via `relativeInDrive` (rejecting outside paths and drive root), and reverted `albumInput` if switching fails.
- Added regression tests in `internal/app/app_test.go` (`TestAppChangeAlbumLocationLoadsExistingOrCreatesEmptyDB`) and `internal/features/discover/discover_ui_test.go` (`TestDiscoverSaveAlbumLocationNormalizesAndRevertsOnError`).

## Verification

- `gofmt -l .` — clean
- `go tool mygo vet .` — passed
- `CGO_ENABLED=0 go test -timeout 60s ./...` — all packages passed
- `go test -race -timeout 120s ./internal/app ./internal/features/discover` — passed

## Notes

`docs/configuration.md` updated to document that a custom `album_location` (or a default `albums/` folder with its own DB) hosts `.media_library.db` while untouched drives continue to use `<drive-root>/.media_library.db`.
