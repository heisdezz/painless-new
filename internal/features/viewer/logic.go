// Package viewer implements slice 6: the full-bleed photo/video stage with
// gesture zoom/pan, native ui.Video playback throttling background thumbnail
// work, and the collapsible EXIF inspector rail wiring.
package viewer

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/oneo-me/onevra/source/components/gesture"
	"painless-new/internal/domain"
)

const (
	minZoom = 1.0
	maxZoom = 8.0
	// Zoom step curve: the per-notch increment starts at baseZoomStep
	// (15% at 1x — a gentler first step than a flat 25%) and tapers
	// hyperbolically toward maxZoom, so steps get finer the deeper you
	// zoom in and coarser again on the way back out.
	baseZoomStep = 0.15
	zoomCurveK   = 0.6
	// NarrowCollapseWidth is the window width below which the inspector
	// collapses in headless layout (shell min width is 820).
	NarrowCollapseWidth float32 = 900
)

// ResolveUnderDrive joins rel under root, rejecting absolute escapes and
// ".." traversal. Returns the cleaned absolute-ish path.
func ResolveUnderDrive(root, rel string) (string, error) {
	root = filepath.Clean(root)
	if root == "" || root == "." {
		return "", fmt.Errorf("no active drive")
	}
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", fmt.Errorf("missing file path")
	}
	var candidate string
	if filepath.IsAbs(rel) {
		candidate = filepath.Clean(rel)
	} else {
		candidate = filepath.Join(root, rel)
	}
	relToRoot, err := filepath.Rel(root, candidate)
	if err != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes drive: %s", rel)
	}
	return candidate, nil
}

// ParseMetadata decodes media_items.metadata_json; empty/invalid yields zero.
func ParseMetadata(raw string) domain.MediaMetadata {
	if strings.TrimSpace(raw) == "" {
		return domain.MediaMetadata{}
	}
	var m domain.MediaMetadata
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return domain.MediaMetadata{}
	}
	return m
}

// IndexOf returns the index of id in items, or -1.
func IndexOf(items []domain.MediaItem, id int64) int {
	return slices.IndexFunc(items, func(it domain.MediaItem) bool { return it.ID == id })
}

// Clock formats seconds as "mm:ss" (or "h:mm:ss" past an hour).
func Clock(seconds float64) string {
	if seconds < 0 || math.IsNaN(seconds) {
		seconds = 0
	}
	total := int(math.Round(seconds))
	if total >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", total/3600, (total%3600)/60, total%60)
	}
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

// ZoomIncrement is the fractional step size at zoom z: 15% at 1x falling
// to ~3% at 8x (0.15 / (1 + 0.6*(z-1))).
func ZoomIncrement(z float64) float64 {
	if z < minZoom || math.IsNaN(z) {
		z = minZoom
	}
	if z > maxZoom {
		z = maxZoom
	}
	return baseZoomStep / (1 + zoomCurveK*(z-1))
}

// ZoomStepIn returns the multiplicative factor for one zoom-in notch (or
// Zoom in press) at zoom z.
func ZoomStepIn(z float64) float64 { return 1 + ZoomIncrement(z) }

// ZoomStepOut returns the multiplicative factor (<1) for one zoom-out
// notch at zoom z. It mirrors ZoomStepIn: the step is sized at the
// destination zoom, so zooming out retraces zoom-in steps (one notch out
// from 1.15x lands exactly back at 1x) and steps grow as z approaches 1.
func ZoomStepOut(z float64) float64 {
	if z <= minZoom || math.IsNaN(z) {
		return 1
	}
	dest := z / ZoomStepIn(z)
	for range 12 {
		dest = z / ZoomStepIn(dest)
	}
	if dest < minZoom {
		dest = minZoom
	}
	return dest / z
}

// ZoomCurveScale normalizes ZoomIncrement to 1 at 1x, tapering toward 0
// at maxZoom. Continuous (touchpad) deltas are scaled by it so precision
// scrolling also slows down as zoom deepens.
func ZoomCurveScale(z float64) float64 { return ZoomIncrement(z) / baseZoomStep }

// ZoomState is the retained photo pan/zoom transform (identity at fit).
type ZoomState struct {
	Scale float64
	PanX  float32
	PanY  float32
}

// Reset returns to fit (scale 1, no pan).
func (z *ZoomState) Reset() { z.Scale, z.PanX, z.PanY = 1, 0, 0 }

// Apply folds a gesture navigation event into the zoom state. Zoom events
// anchor at the event cursor (stage-local coords, origin top-left).
func (z *ZoomState) Apply(ev gesture.Event) {
	switch ev.Kind {
	case gesture.Zoom:
		z.ZoomAt(ev.X, ev.Y, ev.Scale)
	case gesture.Pan:
		z.PanX += ev.DX
		z.PanY += ev.DY
	}
	if z.Scale <= minZoom {
		z.Scale = 1
		z.PanX, z.PanY = 0, 0
	}
}

// ZoomAt scales by factor around the stage-local point (x, y), matching the
// reference viewer's model (TransformOrigin 0,0; screen offset of a local
// point p is pan + zoom*p):
//   - zooming in keeps the picture point under the cursor fixed;
//   - zooming out retraces the existing zoom (pan scales by the change in
//     zoom-1) instead of re-anchoring at the cursor, so the frame returns
//     to center at 1x with no displacement jump.
func (z *ZoomState) ZoomAt(x, y float32, factor float64) {
	if factor <= 0 || factor == 1 || math.IsNaN(factor) {
		return
	}
	if z.Scale < minZoom {
		z.Scale = 1
	}
	old := z.Scale
	next := clamp(old*factor, minZoom, maxZoom)
	eff := next / old
	if eff == 1 {
		return
	}
	if eff < 1 {
		scale := 0.0
		if old > 1 {
			scale = (next - 1) / (old - 1)
		}
		z.PanX = float32(float64(z.PanX) * scale)
		z.PanY = float32(float64(z.PanY) * scale)
	} else {
		anchorX := float64(z.PanX) + old*float64(x)
		anchorY := float64(z.PanY) + old*float64(y)
		z.PanX = float32(anchorX - next*float64(x))
		z.PanY = float32(anchorY - next*float64(y))
	}
	z.Scale = next
	if z.Scale <= minZoom {
		z.Scale = 1
		z.PanX, z.PanY = 0, 0
	}
}

// PanBy adds a drag delta (ignored at fit scale).
func (z *ZoomState) PanBy(dx, dy float32) {
	if z.Scale > minZoom {
		z.PanX += dx
		z.PanY += dy
	}
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
