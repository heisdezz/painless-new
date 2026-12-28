# Mobile Companion LAN Sync & Byte-Range Streaming

- **Status:** Done
- **Completed:** 2026-12-28
- **Scope:** Vertical Slice (Logic + Onevra UI)
- **Tracker:** [Implementation Status](../implementation/status.md)
- **Flows:** [Backup, Sync & Exit](../flows/backup-sync-and-exit.md)
- **Components:** [Custom UI Components](../components/README.md) (reuses Onevra `components.Settings`, `components.Switch`, `components.TextBox`, `components.Button`, `components.HoldToConfirm`, `components.Dialog`, `components.Image`)

## Overview

Adds the token-authenticated LAN HTTP server that exposes the active drive to a mobile companion: `GET /api/albums`, `GET /api/media` (library sync), `GET /thumbnail/{key}` (thumbnail cache), `GET /file/{path}` (media file serving with HTTP 206 byte-range support via `http.ServeContent`), and `POST /upload` (uploads stored in the drive's staging directory). The Settings → **Mobile Sync** category adds a session-volatile on/off toggle, LAN port configuration, copy-LAN-URL, pairing-QR display (QR + visible/copyable token), and token regeneration (`HoldToConfirm`). The server listens on all interfaces (`:<port>`, default `51790`) and reports its primary private LAN address for pairing (`LANAddress`, loopback fallback — BUG-003); it is off by default, auto-stops on drive switch/disconnect, and uses a Bearer token auto-generated on first enable. The pairing QR encodes the LAN URL plus `?token=…`, and the QR dialog also shows the token with a Copy button.

## Key files

### Logic & Data
- `internal/features/mobilesync/server.go` — `Server` (listener lifecycle, `Start`/`Stop`/`URL`), constant-time Bearer token auth (`Authorization: Bearer <token>` or `X-Painless-Token`), mux routes for health, albums, media, thumbnail, file (range-capable), and multipart upload; traversal-safe path resolution; uploads saved into the stage directory.
- `internal/features/mobilesync/store.go` — `Store` (`ListAlbums`, `ListMedia`) and optional `SyncStore` (`ListMediaPage`, `MediaPageQuery`, `MediaPage`) and `ThumbProvider` (`GenerateThumbnail`) so the server does not depend on storage or catalog directly.
- `internal/storage/migrations/v5.sql` — adds `updated_at`, `idx_media_updated_id`, narrowed `media_items_au` FTS5 update trigger, insert/update timestamp triggers, and `deleted_media` tombstone table + delete trigger.
- `internal/storage/sync_query.go` — `MediaSyncQuery`, `MediaSyncPage`, `EncodeSyncCursor`/`DecodeSyncCursor`, and keyset-paginated `MediaRepo.SyncMediaPage`.
- `internal/features/mobilesync/token.go` — `EnsureToken` (32-byte hex token, auto-generated when empty).
- `internal/features/mobilesync/qr.go` — `PairingURL(port, token)` (HTTP LAN URL), `PairingURI(port, token)` (`painless://pair?url=http://<lan-ip>:<port>&token=<token>` deep link for QR scanning), and `GeneratePairingQR` (PNG via `github.com/skip2/go-qrcode`).
- `internal/app/mobile_store.go` — `mobileStore` adapter over the active `storage.DB` (`AlbumRepo.List`, `MediaRepo.CatalogList`, `MediaRepo.SyncMediaPage`).

### State & Controller
- `internal/features/settings/controller.go` & `types.go` — Mobile Sync category state (session-volatile `mobileEnabled`, `mobilePort`, `regenConfirmed`, QR dialog state) and new `Options` callbacks (`OnMobileSyncEnabled`, `OnMobileSyncPortChanged`, `OnRegenerateToken`, `OnCopyLanURL`, `PairingQRFn`).
- `internal/app/mobile_sync.go` — app wiring: server creation, drive-root/stage/store/token binding in `attachMobileSync`, start/stop on the settings toggle, port persistence, token regeneration, LAN URL copy, pairing QR generation.

### UI (Onevra / MyGo)
- `internal/features/settings/mobile_view.go` — Mobile Sync settings category (LAN Server switch, LAN port `TextBox`, Copy LAN URL, Show pairing QR, Regenerate token via `HoldToConfirm`) and the pairing-QR `Dialog` with `components.Image`.

### Tests
- `internal/features/mobilesync/server_test.go` — auth (401 without/wrong token), health, album/media listing (legacy + paginated/delta + `400` validation), HTTP 206 range on `/file/...`, thumbnail serving (disk hit + on-demand `ThumbProvider` generation + 404 fallback), upload into the stage dir, and port-conflict failure.
- `internal/storage/sync_query_test.go` — keyset pagination, `album_id` filter, `since` delta updates via `updated_at` trigger, `deleted_ids` tombstones, and invalid cursor handling.
- `internal/features/mobilesync/qr_test.go` — `PairingURL`, QR PNG signature, `EnsureToken` stability.

## Behavior & contracts

- **Auth:** every request must carry `Authorization: Bearer <token>` (or `X-Painless-Token`); comparison is constant-time. Missing/wrong token returns `401` with `WWW-Authenticate: Bearer realm="painless"`.
- **Library sync:** `GET /api/albums` returns the JSON album array. `GET /api/media` with no query params returns the legacy JSON array; when any of `limit` (`1..500`, default `200`), `cursor` (`<updated_at>,<id>`), `since` (RFC3339/RFC3339Nano), or `album_id` is passed, it returns `{ items, next_cursor, has_more, total, limit, deleted_ids, server_time }` ordered by `(updated_at ASC, id ASC)` for incremental mobile SQLite/Room caching. Invalid query parameters return `400 Bad Request`.
- **Thumbnails:** `GET /thumbnail/<key>` checks `<drive-root>/.media_thumbnails/` first (path-validated, served via `http.ServeContent`). On a disk cache miss, it strips `.webp` from the basename to extract `file_hash` and invokes the optional `ThumbProvider` (wired to desktop `catalog.ThumbService.Get`), which shares the LRU cache, single-flight dedupe, concurrency limit, ffmpeg WebP encoder, pure-Go JPEG fallback, and disk cache writes — returning `200 OK` with detected `Content-Type` and `Cache-Control: private, max-age=86400`. Unsupported items or generation errors return `404 Not Found` so the mobile client can display a placeholder.
- **Media files:** `GET /file/<relpath>` serves files under the drive root; `Range` requests are answered with `206 Partial Content` + `Content-Range` via `http.ServeContent`.
- **Uploads:** `POST /upload` (multipart field `file`) stores the file in `<drive-root>/.painless/mobile_stage/` (temp file + rename, filename sanitized).
- **Lifecycle:** the server is started from the Settings → Mobile Sync toggle; it auto-stops when the active drive switches or disconnects. `mobile_sync.enabled` is intentionally session-volatile and never persisted; port and token persist in `<drive>/.painless/settings.json` (`mobile_sync.port`, `mobile_sync.token`), and the token is persisted when the server is first enabled.
- **Port conflict:** `Start` fails cleanly; the UI shows an actionable toast and keeps the toggle off.

## Verification

- `gofmt -l .` — clean
- `go tool mygo vet .` — passed
- `CGO_ENABLED=0 go test -timeout 60s ./...` — all packages passed
- Manual: connect a drive, Settings → Mobile Sync → toggle **Mobile LAN sync** → open `http://<lan-ip>:51790/api/health` with the token → request a media file with a `Range` header (expect `206`) → upload a file via the mobile companion.

## Related bugs

- [BUG-003](../bugs/BUG-003-lan-pairing-address-and-token.md) — LAN pairing showed 127.0.0.1 (unreachable) and QR carried no pairing token (Fixed)
- [BUG-004](../bugs/BUG-004-pairing-dialog-nil-mobile-server.md) — Pairing QR dialog crashed on nil mobile server (init-order) (Fixed)

## Limitations & follow-ups

- The mobile companion client (iOS/Android app) is out of scope; endpoints are plain HTTP on localhost.
- Uploads land in the staging directory only; they are not yet registered in the catalog or staged operations.
