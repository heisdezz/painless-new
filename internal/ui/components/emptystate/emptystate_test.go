package emptystate

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/ui/theme"
)

func TestEmptyStateRendersAndClicksAction(t *testing.T) {
	clicked := false
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		EmptyState(c, Options{
			Icon:        lucide.HardDrive,
			Title:       "No drives detected",
			Description: "Plug in an external drive to get started.",
			ActionLabel: "Refresh Drives",
			OnAction:    func() { clicked = true },
		})
	}, 640, 480)

	if !tt.HasText("No drives detected") {
		t.Fatalf("missing title, texts: %q", tt.Texts())
	}
	if err := tt.Click("Refresh Drives"); err != nil {
		t.Fatal(err)
	}
	if !clicked {
		t.Error("expected OnAction to be called when clicking action button")
	}
}
