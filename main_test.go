package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"painless-new/internal/app"
)

func TestAppViewLaunches(t *testing.T) {
	a := app.New(app.Options{})
	defer a.Close()

	tt := ui.NewTester(a.View, 1024, 740)
	if !tt.HasText("PAINLESS") || !tt.HasText("Select a Drive") {
		t.Fatalf("unexpected initial texts: %q", tt.Texts())
	}
}
