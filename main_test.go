package main

import (
	"bytes"
	"strings"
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

func TestCLIVersion(t *testing.T) {
	for _, flag := range []string{"--version", "-version", "-v"} {
		var buf bytes.Buffer
		if !handleCLI([]string{flag}, &buf) {
			t.Fatalf("handleCLI(%q) = false, want true", flag)
		}
		got := strings.TrimSpace(buf.String())
		if !strings.HasPrefix(got, "painless ") || len(got) <= len("painless ") {
			t.Fatalf("handleCLI(%q) output = %q, want 'painless <version>'", flag, got)
		}
	}

	var buf bytes.Buffer
	if handleCLI([]string{"--unknown"}, &buf) {
		t.Fatal("expected unknown flag not to exit via version handler")
	}
}
