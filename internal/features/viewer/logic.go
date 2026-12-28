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
