// Package storagegauge renders a flat drive-capacity bar with Painless's
// semantic color thresholds (neutral <85%, warning >=85%, danger >=95%).
package storagegauge

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"painless-new/internal/lib/format"
)

// Tone identifies the semantic color band for a capacity percentage.
type Tone int

const (
	ToneNormal Tone = iota
	ToneWarning
	ToneDanger
)

// ToneForPercent returns the semantic threshold tone for a used percentage.
func ToneForPercent(usedPct float64) Tone {
	switch {
	case usedPct >= 95:
		return ToneDanger
	case usedPct >= 85:
		return ToneWarning
	default:
		return ToneNormal
	}
}

// Options configures a StorageGauge.
type Options struct {
	UsedBytes  uint64
	TotalBytes uint64
	// UsedPercent overrides UsedBytes/TotalBytes when > 0.
	UsedPercent float64
	// Compact hides the byte-count summary line for narrow sidebar slots.
	Compact bool
	Label   string
}

// Ratio returns the clamped [0, 1] fill ratio for opts.
func (o Options) Ratio() float64 {
	pct := o.Percent()
	if math.IsNaN(pct) || pct <= 0 {
		return 0
	}
	if pct >= 100 {
		return 1
	}
	return pct / 100
}

// Percent returns the effective used percentage in [0, 100].
func (o Options) Percent() float64 {
	if o.UsedPercent > 0 {
		return math.Min(100, o.UsedPercent)
	}
	if o.TotalBytes == 0 {
		return 0
	}
	used := o.UsedBytes
	if used > o.TotalBytes {
		used = o.TotalBytes
	}
	return float64(used) / float64(o.TotalBytes) * 100
}

// StorageGauge renders a capacity bar colored by semantic fullness thresholds.
// Use in drive picker cards, the sidebar active-drive card, and the dashboard.
func StorageGauge(c *ui.Context, opts Options) ui.Element {
	t := c.Theme()
	pct := opts.Percent()
	ratio := opts.Ratio()
	tone := ToneForPercent(pct)

	fillColor := t.Accent
	switch tone {
	case ToneWarning:
		fillColor = t.Warning
	case ToneDanger:
		fillColor = t.Danger
	}

	height := float32(6)
	if opts.Compact {
		height = 4
	}
	a11y := opts.Label
	if a11y == "" {
		a11y = fmt.Sprintf("Storage used %.0f%%", pct)
	}

	return ui.Column(c).FillWidth().Gap(4).Children(func() {
		if !opts.Compact {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				components.Text(c, fmt.Sprintf("%s / %s", format.Bytes(opts.UsedBytes), format.Bytes(opts.TotalBytes))).
					FontSize(11).
					TextColor(t.TextMuted)
				ui.Spacer(c)
				components.Text(c, fmt.Sprintf("%.0f%%", pct)).
					FontSize(11).
					FontWeight(600).
					TextColor(fillColor)
			})
		}
		bar := ui.Box(c).
			FillWidth().
			Height(height).
			Role(ui.RoleProgress).
			Range(0, 1, ratio).
			Label(a11y)
		bar.Draw(func(p *ui.Painter, r ui.Rect) {
			if r.W <= 0 || r.H <= 0 {
				return
			}
			rad := r.H / 2
			p.Fill(r, t.Border, rad)
			w := r.W * float32(ratio)
			if w > 0 {
				p.Clip(r, rad, func() {
					p.Fill(ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, fillColor, rad)
				})
			}
		})
	})
}
