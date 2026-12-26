package mediacard

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/egoist/mygo/ui"
	"painless-new/internal/domain"
	"painless-new/internal/ui/theme"
)

func TestMediaCardVideoFavoriteAndDuration(t *testing.T) {
	duration := 65
	item := domain.MediaItem{
		ID:                  1,
		CurrentRelativePath: "trips/clip.mp4",
		FileSize:            4 * 1024 * 1024,
		MIMEType:            "video/mp4",
		DurationSeconds:     &duration,
		IsFavorite:          true,
	}

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ui.Box(c).Size(CardWidth, CardHeight).Children(func() {
			MediaCard(c, Options{Item: item, State: ThumbNone})
		})
	}, 240, 240)

	if !tt.HasText("clip.mp4") {
		t.Fatalf("missing video filename, texts: %q", tt.Texts())
	}
	if !tt.HasText("1:05") {
		t.Fatalf("missing duration badge, texts: %q", tt.Texts())
	}
}

func TestMediaCardPendingPlaceholder(t *testing.T) {
	item := domain.MediaItem{
		ID:                  2,
		CurrentRelativePath: "photos/photo.jpg",
		FileSize:            512 * 1024,
		MIMEType:            "image/jpeg",
	}

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ui.Box(c).Size(CardWidth, CardHeight).Children(func() {
			MediaCard(c, Options{Item: item, State: ThumbPending})
		})
	}, 240, 240)

	if !tt.HasText("photo.jpg") {
		t.Fatalf("missing image filename, texts: %q", tt.Texts())
	}
}

func TestMediaCardSelectedFailedPlaceholder(t *testing.T) {
	item := domain.MediaItem{
		ID:                  3,
		CurrentRelativePath: "photos/selected.png",
		FileSize:            2 * 1024 * 1024,
		MIMEType:            "image/png",
	}

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ui.Box(c).Size(CardWidth, CardHeight).Children(func() {
			MediaCard(c, Options{Item: item, State: ThumbFailed, Selected: true})
		})
	}, 240, 240)

	if !tt.HasText("selected.png") {
		t.Fatalf("missing selected filename, texts: %q", tt.Texts())
	}
}

func TestMediaCardReadyThumbnail(t *testing.T) {
	thumb := decodeTinyJPEG(t)
	item := domain.MediaItem{
		ID:                  4,
		CurrentRelativePath: "photos/ready.jpg",
		FileSize:            1024 * 1024,
		MIMEType:            "image/jpeg",
	}

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ui.Box(c).Size(CardWidth, CardHeight).Children(func() {
			MediaCard(c, Options{Item: item, Thumb: thumb, State: ThumbReady})
		})
	}, 240, 240)

	if !tt.HasText("ready.jpg") {
		t.Fatalf("missing ready filename, texts: %q", tt.Texts())
	}
}

func decodeTinyJPEG(t *testing.T) ui.ImageSource {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.Set(x, y, color.RGBA{R: 60, G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	src, err := ui.DecodeImage(buf.Bytes())
	if err != nil {
		t.Fatalf("decode jpeg: %v", err)
	}
	return src
}
