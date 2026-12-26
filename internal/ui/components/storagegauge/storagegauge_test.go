package storagegauge

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"painless-new/internal/ui/theme"
)

func TestToneForPercent(t *testing.T) {
	if got := ToneForPercent(40); got != ToneNormal {
		t.Errorf("40%% = %v, want ToneNormal", got)
	}
	if got := ToneForPercent(85); got != ToneWarning {
		t.Errorf("85%% = %v, want ToneWarning", got)
	}
	if got := ToneForPercent(95); got != ToneDanger {
		t.Errorf("95%% = %v, want ToneDanger", got)
	}
}

func TestStorageGaugeRenders(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		StorageGauge(c, Options{
			UsedBytes:  88 * 1024 * 1024 * 1024,
			TotalBytes: 100 * 1024 * 1024 * 1024,
		})
	}, 360, 120)

	if !tt.HasText("88%") {
		t.Fatalf("expected 88%% label, texts: %q", tt.Texts())
	}
}
