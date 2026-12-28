# BUG-004: Pairing QR dialog crashed on nil mobile server (init-order)

- **Status:** Fixed
- **Severity:** High
- **Reported:** 2026-12-28
- **Fixed:** 2026-12-28
- **Fixed in:** Working tree (pending commit)
- **Tracker:** [Bugs Index](README.md) · [Implementation Status](../implementation/status.md)
- **Affected features:** [Mobile Companion LAN Sync & Byte-Range Streaming](../features/mobile-sync-and-streaming.md)
- **Affected flows:** [Backup, Sync & Exit](../flows/backup-sync-and-exit.md)

## Summary

Opening Settings (pairing QR dialog built every frame) after the BUG-003 token display landed crashed the app with a nil-pointer dereference in `mobilesync.(*Server).currentToken` via `Token()`, called from `buildPairingQRDialog`.

## Reproduction steps

1. Launch the app (`go tool mygo dev`) and navigate to **Settings**.
2. Observe panic: `runtime error: invalid memory address or nil pointer dereference` at `server.go` `currentToken` ← `Token` ← `buildPairingQRDialog`.

## Expected vs actual behavior

- **Expected:** Settings renders normally; the pairing dialog shows the token from the initialized server.
- **Actual:** Crash on entering Settings.

## Root cause

Initialization-order bug in `internal/app/app.go` `New`: `initSettings()` wired `PairingTokenFn: a.mobile.Token` (a method value capturing the receiver) **before** `a.mobile = a.newMobileServer()` ran later in `New`. The captured receiver was a nil `*mobilesync.Server`, so the first `Token()` call dereferenced nil. Headless tests missed it because the settings test injected a fake token func and the app tests never built the pairing dialog with the real wiring.

## Fix summary

- `internal/app/app.go` — create the mobile server before `initAlbums()`/`initSettings()` wiring that captures it.
- `internal/features/mobilesync/server.go` — nil-receiver guards on `Token`/`currentToken`/`URL`/`Start`/`Stop` so a nil server degrades to empty/error instead of panicking (defense in depth for method-value captures).

## Verification

- New `TestAppMobileServerInitializedBeforeSettingsWiring` (app): after `New`, `a.mobile` is non-nil, `Token()` is non-empty, and `mobilePairingQR()` succeeds.
- New `TestNilServerAccessorsDoNotPanic` (mobilesync): nil `*Server` token/URL return empty, `Stop` is a no-op, `Start` errors.
- `go vet`, mobilesync/settings/app suites, and race runs pass.

## Notes

Any future method value captured from a not-yet-initialized app field has the same hazard — initialize captured dependencies before wiring callbacks.
