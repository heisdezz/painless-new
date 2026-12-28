# Media Viewer & Inspector

- **Status:** Done
- **Completed:** 2026-12-28
- **Scope:** Vertical Slice (Logic + Onevra UI)
- **Tracker:** [Implementation Status](../implementation/status.md)
- **Flows:** [Media Viewing](../flows/media-viewing.md)
- **Components:** [Custom UI Components](../components/README.md) (`InspectorRail`)

## Overview

Full-bleed theater stage for cataloged media: high-res photos with gesture
zoom/pan, videos played through MyGo's native `ui.Video` system decoder with
the thumbnail CPU throttler engaged, and a collapsible EXIF right rail in the
Onevra sidebar shell's `Right` slot. Opened from Catalog (filtered sequence),
Album detail members, and Dashboard recent media. Favorite and tag edits in
the viewer persist immediately to SQLite and emit `EventMediaChanged`.

## Key files

### Logic & Data
- `internal/features/viewer/logic.go` — pure helpers: drive-root traversal-safe path resolution, `metadata_json` parsing, `Clock` (`mm:ss`), and the retained `ZoomState` folded from `components/gesture` events.
- `internal/domain/staging.go`, `internal/features/discover/metadata.go` — `MediaMetadata` extended with `LensModel`, `FocalLength`, `Aperture` extracted via goexif.

### State & Controller
- `internal/features/viewer/controller.go` — generation-guarded `Open(item, seq)` / `Next` / `Prev`; injectable image loader and `VideoOpener`; pauses the catalog `Throttler` while a video is open and always closes the player + resumes on item change, exit, detach, and app close; missing-file and unsupported-video error states; optimistic favorite toggle and tag persistence with read-only guards.
- `internal/app/app.go`, `state.go`, `events.go`, `albums_adapter.go` — viewer wiring, previous-screen restore (`PrevScreen`), `EventMediaChanged`/`EventViewerChanged`, shell `Right`/`RightHeader` (300px) sync via `SetRightExpanded`, headless ~300px right column (collapses below 900px window width), and teardown on disconnect/hot-unplug/library switch.

### UI (Onevra / MyGo)
- `internal/features/viewer/view.go` — unboxed 52px top bar (back, filename, `n of m`, prev/next, favorite, inspector, close); `#000000` stage; `zoomableStage` shared by photo and video, ported from the reference viewer's smoothness model: custom stage input handler (wheel notch = curved step `ZoomStepIn/Out`: 15% at 1x tapering hyperbolically to ~3% at 8x, zoom-out mirroring so steps retrace and grow again near fit; touchpad precise scroll = continuous `exp(-DY/240 * ZoomCurveScale)` zoom, pinch = `InputZoom` scale, sideways wheel = pan, primary-drag pan, double-click toggle / `0` reset), `TransformOrigin(0,0)` cursor-anchored zoom-in with zoom-out pan retrace (`pan *= (new-1)/(old-1)`, no frame wandering), grab/grabbing cursors, and a display transform that snaps for gesture/drag but animates 160ms (`AnimateTo`/`Jump`) for top-bar Zoom in/out/Reset view controls with `%` readout (`+`/`-` keys); letterboxed `ui.Video` with slim transport (play/pause, `mm:ss / mm:ss`, seek `Slider`, mute/volume `Slider`); window shortcuts `←`/`→`/`Esc`/`I`/`Space`; missing-file recovery with path + Return/Rescan.
- `internal/ui/components/inspectorrail` — reusable presentational rail (see [inspectorrail.md](../components/inspectorrail.md)).

## Behavior & contracts

- **Sequence:** Catalog passes its current filtered page items; Albums passes detail members; Dashboard recent passes `Stats.Recent`. Prev/next stay within that sequence (no wrap).
- **Video config:** `autoplay` and `video_muted` drive settings are applied on open; `Space` toggles play/pause. Leaving a video stops the decoder and resumes throttled thumbnail workers.
- **Rapid scrubbing:** each `Open` bumps a generation; stale image/player/tag results are discarded or closed, never flashed.
- **Inspector:** default open at 300px; toggled by the top-bar button or `I`; collapses on narrow windows. Tag/favorite edits persist immediately and emit `EventMediaChanged`; SHA-256 and GPS copy buttons write to the clipboard via the view context.
- **Exit:** Back/Close/`Esc` restores the previous screen (Catalog/Albums/Dashboard) with its state intact; hot-unplug stops playback and returns to the Drive Picker.

## Verification

- `gofmt -l .`, `go tool mygo vet .`, `CGO_ENABLED=0 go test ./...`, `go test -race ./...`
- Headless `ui.NewTester` coverage in `internal/features/viewer/viewer_test.go` (logic helpers incl. cursor-anchored zoom math and the curved step/taper + zoom-out round-trip, image pinch zoom, drag pan, zoom buttons/keys/percentage, video-stage zoom/pan/reset, prev/next + shortcuts, fake-decoder video autoplay/throttler/transport/exit, missing-file recovery, inspector favorite/tags/copy + read-only guard, rapid-scrub stale discard) and `internal/app/viewer_test.go` (Catalog → viewer → Back restore, hot-unplug while viewing).
- Manual `go tool mygo dev` check recommended for live video decode and narrow-window collapse.

## Related bugs

- None yet.

## Limitations & follow-ups

- Live video decode depends on the OS media framework (`ui/video.Open`); systems without one show an unsupported-playback message (headless tests inject a fake `VideoDecoder` player).
- Inspector rail width follows the shell `Right` slot (240–420px, default 300px).
