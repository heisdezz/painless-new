package theme

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPalettes(t *testing.T) {
	dark := DarkPalette()
	if !dark.Dark {
		t.Error("expected DarkPalette to set Dark=true")
	}
	if dark.Background != ui.Hex("#000000") {
		t.Errorf("dark background = %v, want #000000", dark.Background)
	}

	light := LightPalette()
	if light.Dark {
		t.Error("expected LightPalette to set Dark=false")
	}
	if light.Background != ui.Hex("#ffffff") {
		t.Errorf("light background = %v, want #ffffff", light.Background)
	}
}

func TestPainlessInView(t *testing.T) {
	var applied *ui.Theme
	tt := ui.NewTester(func(c *ui.Context) {
		Apply(c)
		applied = c.Theme()
		ui.Text(c, "ok")
	}, 320, 200)

	if !tt.HasText("ok") {
		t.Fatal("expected view to render text")
	}
	if applied == nil || applied.Radius != 8 {
		t.Fatalf("unexpected applied theme: %+v", applied)
	}
}
