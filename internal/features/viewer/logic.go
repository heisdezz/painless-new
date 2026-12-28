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

// Apply folds a gesture navigation event into the zoom state, zooming
// around the stage center.
func (z *ZoomState) Apply(ev gesture.Event) { z.ApplySized(ev, 0, 0) }

// ApplySized folds a gesture event given the stage size in DIPs, keeping
// the media point under the gesture cursor stationary while zooming.
// A zero size falls back to zooming around the center.
func (z *ZoomState) ApplySized(ev gesture.Event, stageW, stageH float32) {
	if z.Scale < minZoom {
		z.Scale = 1
	}
	switch ev.Kind {
	case gesture.Zoom:
		if ev.Scale > 0 {
			next := clamp(z.Scale*ev.Scale, minZoom, maxZoom)
			if f := next / z.Scale; f != 1 {
				rx := float64(ev.X - stageW/2)
				ry := float64(ev.Y - stageH/2)
				z.PanX, z.PanY = float32(z.PanX), float32(z.PanY)
				z.PanX = float32(rx - f*(rx-float64(z.PanX)))
				z.PanY = float32(ry - f*(ry-float64(z.PanY)))
			}
			z.Scale = next
		}
	case gesture.Pan:
		z.PanX += ev.DX
		z.PanY += ev.DY
	}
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
