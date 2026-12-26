// Package theme provides Painless's "Black Box Theater" light and dark palettes
// compatible with MyGo and Onevra components.
package theme

import (
	"github.com/egoist/mygo/ui"
	onevratheme "github.com/oneo-me/onevra/source/theme"
)

// SignalBlue is reserved for informational tags (format badges) and links—never
// used decoratively or as large structural fills.
var (
	SignalBlueDark  = ui.Hex("#60b1ff")
	SignalBlueLight = ui.Hex("#0559ff")
)

// LightPalette returns Painless's studio light palette.
func LightPalette() *ui.Theme {
	t := onevratheme.LightPalette()
	t.Dark = false
	t.Background = ui.Hex("#ffffff")
	t.Surface = ui.Hex("#f8f8f8")
	t.SurfaceHover = ui.Hex("#eeeeee")
	t.SurfacePressed = ui.Hex("#e3e3e3")
	t.Border = ui.Hex("#e3e3e3")
	t.Text = ui.Hex("#1f1f1f")
	t.TextMuted = ui.Hex("#666666")
	t.Accent = ui.Hex("#222222")
	t.AccentHover = ui.Hex("#383838")
	t.AccentPressed = ui.Hex("#0f0f0f")
	t.AccentText = ui.Hex("#ffffff")
	t.Success = ui.Hex("#4d9114")
	t.Warning = ui.Hex("#b87500")
	t.Danger = ui.Hex("#c93734")
	t.Selection = SignalBlueLight.Alpha(0.14)
	t.Focus = SignalBlueLight.Alpha(0.65)
	t.Scrollbar = t.Text.Alpha(0.22)
	t.Radius = 8
	return t
}

// DarkPalette returns Painless's flagship "Black Box Theater" dark palette:
// flat black surfaces, hairline borders, and a monochrome stage-white primary.
func DarkPalette() *ui.Theme {
	t := onevratheme.DarkPalette()
	t.Dark = true
	t.Background = ui.Hex("#000000")
	t.Surface = ui.Hex("#0d0d0d")
	t.SurfaceHover = ui.Hex("#1a1a1a")
	t.SurfacePressed = ui.Hex("#2d2d2d")
	t.Border = ui.Hex("#202020")
	t.Text = ui.Hex("#e6e6e6")
	t.TextMuted = ui.Hex("#8f8f8f")
	t.Accent = ui.Hex("#eeeeee")
	t.AccentHover = ui.Hex("#ffffff")
	t.AccentPressed = ui.Hex("#cccccc")
	t.AccentText = ui.Hex("#000000")
	t.Success = ui.Hex("#80c933")
	t.Warning = ui.Hex("#ffbe45")
	t.Danger = ui.Hex("#e95350")
	t.Selection = SignalBlueDark.Alpha(0.20)
	t.Focus = SignalBlueDark.Alpha(0.75)
	t.Scrollbar = t.Text.Alpha(0.24)
	t.Radius = 8
	return t
}

// Palette returns DarkPalette when dark is true and LightPalette otherwise.
func Palette(dark bool) *ui.Theme {
	if dark {
		return DarkPalette()
	}
	return LightPalette()
}

// Painless returns the palette matching the frame's light or dark appearance
// and applies the desktop's high-contrast and text-scale preferences. Its
// signature satisfies Onevra's sidebar.ShellOptions.Theme.
func Painless(c *ui.Context) *ui.Theme {
	t := Palette(c.Theme().Dark)
	p := c.Preferences()
	if p.HighContrast {
		t.Border = t.Border.Mix(t.Text, 0.45)
		t.TextMuted = t.TextMuted.Mix(t.Text, 0.4)
		t.Focus.A = 255
		t.Scrollbar = t.Scrollbar.Alpha(1.6)
	}
	if s := p.TextScale; s > 0 && s != 1 {
		t.FontSize *= s
	}
	return t
}

// Apply installs the Painless theme for the current frame.
func Apply(c *ui.Context) {
	c.SetTheme(Painless(c))
}

// SignalBlue returns the semantic informational blue for the active theme.
func SignalBlue(t *ui.Theme) ui.Color {
	if t != nil && t.Dark {
		return SignalBlueDark
	}
	return SignalBlueLight
}
