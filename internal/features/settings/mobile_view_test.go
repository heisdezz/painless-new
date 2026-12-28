package settings

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/egoist/mygo/ui"
	"painless-new/internal/ui/theme"
)

func TestMobileCategoryItems(t *testing.T) {
	ctrl := NewController(Options{})
	snap := ctrl.Snapshot()
	cat := ctrl.mobileCategory(snap)
	if cat.ID != CategoryMobile || cat.Title != "Mobile Sync" {
		t.Fatalf("unexpected category: %+v", cat)
	}
	var ids []string
	for _, g := range cat.Groups {
		for _, item := range g.Items {
			ids = append(ids, item.ID)
		}
	}
	want := []string{"mobile-sync", "mobile-port", "copy-url", "pairing-qr", "regen-token"}
	if len(ids) != len(want) {
		t.Fatalf("item ids: %v", ids)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("item ids: %v", ids)
		}
	}
}

func TestPairingQRDialogShowsTokenAndCopiesRaw(t *testing.T) {
	const token = "tok-abcdefghijklmnopqrstuv"
	ctrl := NewController(Options{
		PairingQRFn: func() ([]byte, error) {
			var buf bytes.Buffer
			img := image.NewRGBA(image.Rect(0, 0, 8, 8))
			if err := png.Encode(&buf, img); err != nil {
				return nil, err
			}
			return buf.Bytes(), nil
		},
		PairingTokenFn: func() string { return token },
	})
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ctrl.buildPairingQRDialog(c)
	}, 800, 600)

	ctrl.ShowPairingQR()
	tt.Frame()
	if !tt.HasText("Pairing token") {
		t.Fatalf("expected pairing token label in QR dialog, texts: %q", tt.Texts())
	}
	if !tt.HasText(chunkToken(token)) {
		t.Fatalf("expected chunked token %q in dialog, texts: %q", chunkToken(token), tt.Texts())
	}
	if err := tt.Click("Copy token"); err != nil {
		t.Fatalf("click Copy token: %v (texts %q)", err, tt.Texts())
	}
	if clip := tt.Clipboard(); clip != token {
		t.Fatalf("clipboard = %q, want raw token %q", clip, token)
	}
}
