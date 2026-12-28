# BUG-003: LAN pairing showed 127.0.0.1 (unreachable) and QR carried no pairing token

- **Status:** Fixed
- **Severity:** High
- **Reported:** 2026-12-28
- **Fixed:** 2026-12-28
- **Fixed in:** Working tree (pending commit)
- **Tracker:** [Bugs Index](README.md) · [Implementation Status](../implementation/status.md)
- **Affected features:** [Mobile Companion LAN Sync & Byte-Range Streaming](../features/mobile-sync-and-streaming.md)
- **Affected flows:** [Backup, Sync & Exit](../flows/backup-sync-and-exit.md)

## Summary

With Mobile Sync enabled on a networked host, the LAN URL shown/copied was `http://127.0.0.1:<port>` — unreachable from a phone — and clicking **Show pairing QR** displayed a QR encoding only that loopback URL, with the pairing token shown nowhere.

## Reproduction steps

1. Connect a writable drive, open **Settings → Mobile Sync**, enable **Mobile LAN sync**.
2. Click **Copy LAN URL** (toast shows `127.0.0.1`) or open the URL from a phone on the same network (connection refused).
3. Click **Show pairing QR** and scan/inspect it: it encodes only the loopback URL; no pairing token is displayed or included.

## Expected vs actual behavior

- **Expected:** The server listens on all interfaces; the displayed/copied/QR URL uses the host's primary private LAN IP (loopback only as a no-network fallback), and pairing material includes the token (QR payload carries it as a query parameter; the dialog also shows it with a copy button).
- **Actual:** Server bound `127.0.0.1` only; `URL()`/`PairingURL()` hardcoded loopback; QR encoded the loopback URL without the token; token was never displayed.

## Root cause

`mobilesync.Server.Start` listened on `127.0.0.1:<port>` and `URL()` echoed the listener address; `PairingURL(port)` hardcoded `127.0.0.1` with no token parameter; the settings QR dialog rendered only the QR image.

## Fix summary

- `internal/features/mobilesync/server.go` — listen on `:<port>` (all interfaces); new `LANAddress(port)` (first private non-loopback IPv4, fallback any non-loopback IPv4 — ported from the reference app); `URL()` reports `http://<lan-ip>:<actual port>` with loopback fallback.
- `internal/features/mobilesync/qr.go` — `PairingURL(port, token)` uses `LANAddress` and appends `?token=…` when a token is given.
- `internal/app/mobile_sync.go` — pairing QR encodes `PairingURL(port, mobile.Token())`.
- `internal/features/settings/{types,mobile_view}.go` + `internal/app/settings_adapter.go` — new `PairingTokenFn`; the QR dialog shows the token (display-chunked every 16 chars for wrapping) with a **Copy token** button copying the raw token; copy/settings descriptions updated from `127.0.0.1` to LAN wording.

## Verification

- `qr_test.go`: `PairingURL` is loopback only when the host has no LAN address; token query present iff a token is given; `LANAddress` returns a routable IPv4 with the requested port (skipped off-network).
- `server_test.go` suite passes unchanged over the now-LAN base URL (health/auth/range/upload via `URL()`).
- New `TestPairingQRDialogShowsTokenAndCopiesRaw`: dialog shows the chunked token; Copy token puts the raw token on the clipboard.

## Notes

The companion app side of pairing (parsing `?token=`) is not built yet (Slice 9 server only); the QR payload format is the contract it should consume.
