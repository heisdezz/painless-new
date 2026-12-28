# Media Viewing

- **Status:** Live
- **Actor:** User / Media Decoder & CPU Throttler
- **Last updated:** 2026-12-28
- **Previous flow:** [Browse & Organize](browse-and-organize.md) · [Drive Onboarding](drive-onboarding.md)
- **Next flow:** Return to Catalog / Album / Dashboard
- **Master map:** [App Flows](README.md) · [Implementation Status](../implementation/status.md)

## Preconditions

- User clicked a media item in Catalog, Album detail view, or Dashboard recent media strip.
- Active drive contains the referenced file at `CurrentRelativePath`.

## Steps

### Step 1: Open Full-Bleed Theater Stage

- **Route / Trigger:** `ScreenViewer` (transient view hosted inside shell; hides chrome distractions, preserves unboxed 52px top bar with back arrow, filename, `"n of m"` counter, prev/next, favorite, inspector toggle, and close).
- **Action:** Load the target item's full-resolution source directly from the local drive path (no local HTTP listener needed for desktop playback).
- **Next / Branch:**
  - Image item → render Step 2A (Photo Viewer).
  - Video item → render Step 2B (Video Player).
  - File missing on disk → display clear recovery message with path and option to return or rescan.
- **Feature:** `media-viewer-and-inspector` *(Done)*
- **Known bugs:** None.

### Step 2A: Inspect & Zoom High-Res Photo

- **Route / Trigger:** Image opened on stage.
- **Action:** Display high-res image fitted (`Contain`) on stage black (`#000000`). User zooms and pans smoothly via Onevra `components/gesture` (`Navigation.Handle` for wheel/pinch zoom + touchpad/drag pan), double-click to reset fit.
- **Next / Branch:** `←` / `→` navigates previous/next item in the current filtered sequence; `Esc` closes viewer.
- **Feature:** `media-viewer-and-inspector` *(Done)*
- **Known bugs:** None.

### Step 2B: Play Video with Background CPU Throttling

- **Route / Trigger:** Video opened on stage.
- **Action:** Respect the drive's `autoplay` and `video_muted` settings on open. Pause background thumbnail encoding via the CPU throttler (`SIGSTOP` on Unix / worker gating on Windows) while playback runs so frames never stutter. Playback uses MyGo's native `ui.Video` / `ui/video.Open` (system media framework) instead of a custom ffmpeg player. Render letterboxed video frame (`Contain`) with slim unboxed transport controls at the stage foot (play/pause, `"00:00 / 02:05"` time, seek slider, mute/volume). `Space` toggles play/pause.
- **Next / Branch:** Leaving video or closing viewer stops decoder cleanly and resumes throttled background thumbnail workers (`SIGCONT`).
- **Feature:** `media-viewer-and-inspector` *(Done)*
- **Known bugs:** None.

### Step 3: Toggle Collapsible EXIF & Metadata Inspector Rail

- **Route / Trigger:** Info toggle button in viewer top bar or keyboard shortcut `I` (defaults open at 300px on wide windows; collapses cleanly on narrow `820×740` windows).
- **Action:** Render `InspectorRail` inside Onevra's native `shells/sidebar` `Right` sidebar slot: format badge (`JPEG`, `MP4`), file size, File Attributes, Dimensions & Format, EXIF Camera Details (camera/lens/focal length/aperture/exposure/ISO/date taken), GPS Location, Tags (`components.TagInput`), and one-click copy buttons for SHA-256 hash and GPS coordinates.
- **Next / Branch:** Tag/favorite edits persist immediately to SQLite and emit `EventMediaChanged`.
- **Feature:** `media-viewer-and-inspector` *(Done)*
- **Known bugs:** None.

## Exit & Terminal States

- User clicks Back / Close or presses `Esc` → stops active video decoder, releases CPU throttle, restores previous screen (`Catalog`, `Albums`, or `Dashboard`) with scroll/selection intact.

## Edge Cases & Recovery

- **Portrait video/photo:** Decoded at source aspect ratio with `Contain` letterboxing; never stretched.
- **Rapid next/prev scrubbing:** Cancels in-flight decode jobs for superseded item IDs so stale frames never flash onto the stage.
- **Active drive unplugged while viewing:** Decoder stops immediately, throttle releases, and shell returns to Drive Picker.
