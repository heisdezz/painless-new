package viewer

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components/gesture"
	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/storage"
	"painless-new/internal/ui/theme"
)

type fakeThrottler struct{ pauses, resumes int }

func (f *fakeThrottler) Pause()  { f.pauses++ }
func (f *fakeThrottler) Resume() { f.resumes++ }

type fakeDecoder struct {
	idx    int
	closed bool
}

func (d *fakeDecoder) Next() (ui.VideoFrame, error) {
	if d.idx >= 3 {
		return ui.VideoFrame{}, io.EOF
	}
	d.idx++
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: uint8(d.idx * 60), A: 255})
		}
	}
	return ui.VideoFrame{Image: img, Duration: 40 * time.Second}, nil
}
func (d *fakeDecoder) Rewind() error           { d.idx = 0; return nil }
func (d *fakeDecoder) Duration() time.Duration { return 125 * time.Second }
func (d *fakeDecoder) Close() error            { d.closed = true; return nil }

func writePNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{G: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

type env struct {
	ctrl *Controller
	th   *fakeThrottler
	db   *storage.DB
	root string
}

func newEnv(t *testing.T, readOnly bool) *env {
	t.Helper()
	root := t.TempDir()
	lat, lon := 37.7749, -122.4194
	taken := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	metaJSON := `{"width":16,"height":12,"camera_make":"Canon","camera_model":"EOS R5","lens_model":"RF 24mm","focal_length":24,"aperture":2.8,"exposure_time":"1/250","iso":100,"gps_latitude":37.7749,"gps_longitude":-122.4194}`
	_ = lat
	_ = lon
	_ = taken
	db, err := storage.Open(root, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	items := []domain.MediaItem{
		{FileHash: "hash-one", OriginalRelativePath: "photos/one.png", CurrentRelativePath: "photos/one.png", FileSize: 1024, MIMEType: "image/png", MetadataJSON: metaJSON},
		{FileHash: "hash-two", OriginalRelativePath: "photos/two.png", CurrentRelativePath: "photos/two.png", FileSize: 2048, MIMEType: "image/png"},
		{FileHash: "hash-clip", OriginalRelativePath: "videos/clip.mp4", CurrentRelativePath: "videos/clip.mp4", FileSize: 4096, MIMEType: "video/mp4"},
	}
	saved, err := storage.NewMediaRepo(db).InsertBatch(context.Background(), items)
	if err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(root, "photos/one.png"))
	writePNG(t, filepath.Join(root, "photos/two.png"))
	if err := os.MkdirAll(filepath.Join(root, "videos"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "videos/clip.mp4"), []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	th := &fakeThrottler{}
	ctrl := NewController()
	drv := domain.DriveInfo{ID: root, Name: "TestDrive", Type: domain.DriveTypeExternal, Path: root, ReadOnly: readOnly}
	cfg := driveconfig.Defaults()
	ctrl.Attach(&drv, db, cfg, th)
	ctrl.VideoOpener = func(path string) (*ui.VideoPlayer, error) {
		return ui.NewVideoPlayer(&fakeDecoder{})
	}
	e := &env{ctrl: ctrl, th: th, db: db, root: root}
	_ = saved
	return e
}

func (e *env) items(t *testing.T) []domain.MediaItem {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Reuse catalog query via GetByID is per-item; order preserved by known IDs 1..3.
	var out []domain.MediaItem
	for id := int64(1); id <= 3; id++ {
		it, err := storage.NewMediaRepo(e.db).GetByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, it)
	}
	return out
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func tester(ctrl *Controller) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ui.Row(c).Fill().Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() { ctrl.View(c, 0) })
			if ctrl.InspectorOpen() {
				ui.Column(c).Width(300).FillHeight().Shrink(0).Children(func() { ctrl.InspectorView(c) })
			}
		})
	}, 1280, 800)
}

func TestLogicHelpers(t *testing.T) {
	root := t.TempDir()
	p, err := ResolveUnderDrive(root, "photos/a.jpg")
	if err != nil || p != filepath.Join(root, "photos/a.jpg") {
		t.Fatalf("resolve = %q, %v", p, err)
	}
	if _, err := ResolveUnderDrive(root, "../escape.jpg"); err == nil {
		t.Fatal("expected traversal rejection")
	}
	if _, err := ResolveUnderDrive(root, "/etc/passwd"); err == nil {
		t.Fatal("expected absolute escape rejection")
	}
	m := ParseMetadata(`{"width":10,"lens_model":"L","focal_length":24}`)
	if m.Width != 10 || m.LensModel != "L" || m.FocalLength != 24 {
		t.Fatalf("meta = %+v", m)
	}
	if got := Clock(125); got != "02:05" {
		t.Fatalf("Clock(125) = %q, want 02:05", got)
	}
	if got := Clock(0); got != "00:00" {
		t.Fatalf("Clock(0) = %q", got)
	}
	z := ZoomState{Scale: 1}
	z.Apply(gesture.Event{Kind: gesture.Zoom, Scale: 2})
	if z.Scale != 2 {
		t.Fatalf("zoom = %v, want 2", z.Scale)
	}
	z.Apply(gesture.Event{Kind: gesture.Pan, DX: 10, DY: -5})
	if z.PanX != 10 || z.PanY != -5 {
		t.Fatalf("pan = %v,%v", z.PanX, z.PanY)
	}
	z.Reset()
	if z.Scale != 1 || z.PanX != 0 {
		t.Fatalf("reset = %+v", z)
	}
	// Zooming in at cursor (200,100) (origin top-left model: screen
	// offset = pan + zoom*p) keeps that picture point stationary:
	// pan = anchor - new*p = (200,100) - 2*(200,100) = (-200,-100).
	z2 := ZoomState{Scale: 1}
	z2.Apply(gesture.Event{Kind: gesture.Zoom, Scale: 2, X: 200, Y: 100})
	if z2.Scale != 2 || z2.PanX != -200 || z2.PanY != -100 {
		t.Fatalf("cursor zoom = %+v, want scale2 pan(-200,-100)", z2)
	}
	z2.PanBy(10, 5)
	if z2.PanX != -190 || z2.PanY != -95 {
		t.Fatalf("PanBy = %+v", z2)
	}
	// Zooming out retraces: pan scales by (new-1)/(old-1) regardless of
	// cursor, returning exactly to center at 1x (no frame wandering).
	z2.ZoomAt(37, 91, 0.5)
	if z2.Scale != 1 || z2.PanX != 0 || z2.PanY != 0 {
		t.Fatalf("zoom-out retrace = %+v, want fit at origin", z2)
	}
	// Partial zoom-out keeps the anchor proportion.
	z3 := ZoomState{Scale: 1}
	z3.ZoomAt(100, 100, 3) // pan = (100,100)-3*(100,100) = (-200,-200)
	z3.ZoomAt(0, 0, 0.5)   // 3 -> 1.5: pan *= (0.5)/(2) = 0.25
	if z3.Scale != 1.5 || z3.PanX != -50 || z3.PanY != -50 {
		t.Fatalf("partial retrace = %+v, want scale1.5 pan(-50,-50)", z3)
	}
	// Curved step: 15% at 1x tapering down with zoom; zoom-out mirrors it.
	if got := ZoomStepIn(1); math.Abs(got-1.15) > 1e-9 {
		t.Fatalf("ZoomStepIn(1) = %v, want 1.15", got)
	}
	prev := math.Inf(1)
	for _, z := range []float64{1, 1.5, 2, 4, 8} {
		inc := ZoomIncrement(z)
		if inc >= prev {
			t.Fatalf("ZoomIncrement(%v) = %v, want decreasing", z, inc)
		}
		prev = inc
	}
	if got := ZoomIncrement(8); math.Abs(got-0.15/5.2) > 1e-9 {
		t.Fatalf("ZoomIncrement(8) = %v, want ~0.0288", got)
	}
	if got := ZoomStepOut(1); got != 1 {
		t.Fatalf("ZoomStepOut(1) = %v, want 1", got)
	}
	if got, want := ZoomStepOut(1.15), 1.0/1.15; math.Abs(got-want) > 1e-9 {
		t.Fatalf("ZoomStepOut(1.15) = %v, want %v (exact retrace)", got, want)
	}
	if ZoomStepOut(8) <= ZoomStepOut(2) {
		t.Fatalf("zoom-out step at 8x (%v) should be finer than at 2x (%v)", ZoomStepOut(8), ZoomStepOut(2))
	}
	for _, z := range []float64{1, 1.5, 2, 4, 7} {
		back := z * ZoomStepIn(z) * ZoomStepOut(z*ZoomStepIn(z))
		if math.Abs(back-z) > 1e-3 {
			t.Fatalf("round trip at %v = %v, want back to start", z, back)
		}
	}
	if ZoomCurveScale(1) != 1 || ZoomCurveScale(8) >= ZoomCurveScale(2) {
		t.Fatalf("curve scale tapers: 1x=%v 2x=%v 8x=%v", ZoomCurveScale(1), ZoomCurveScale(2), ZoomCurveScale(8))
	}
}

func TestImageOpenZoomPanResetAndNavigate(t *testing.T) {
	e := newEnv(t, false)
	items := e.items(t)
	exited := false
	e.ctrl.OnExit = func() { exited = true }
	e.ctrl.Open(items[0], items[:2])
	waitFor(t, "image load", func() bool {
		s := e.ctrl.Snapshot()
		return s.Image != nil && !s.Loading
	})
	if s := e.ctrl.Snapshot(); s.Counter != "1 of 2" || s.Item.Name() != "one.png" {
		t.Fatalf("snap counter=%q name=%q", s.Counter, s.Item.Name())
	}
	tt := tester(e.ctrl)
	tt.Frame()
	if !tt.HasText("one.png") || !tt.HasText("1 of 2") || !tt.HasText("JPEG") && !tt.HasText("PNG") {
		t.Fatalf("texts: %q", tt.Texts())
	}
	if !tt.HasText("Canon EOS R5") && !tt.HasText("EOS R5") {
		t.Fatalf("expected camera in inspector, texts: %q", tt.Texts())
	}
	// Wheel zoom over the stage.
	rect, ok := tt.Find("Photo stage")
	if !ok {
		t.Fatalf("stage not found, texts %q", tt.Texts())
	}
	tt.Wheel(rect.X+rect.W/2, rect.Y+rect.H/2, 0, -120)
	tt.Frame()
	if s := e.ctrl.Snapshot(); s.Zoom.Scale <= 1 {
		t.Fatalf("expected zoom > 1 after wheel, got %+v", s.Zoom)
	}
	// Double-click resets (two rapid clicks -> Clicks: 2 handled by tester).
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	if s := e.ctrl.Snapshot(); s.Zoom.Scale != 1 {
		t.Fatalf("expected reset after double-click, got %+v", s.Zoom)
	}
	// Pinch zoom (touchpad) then drag-pan with the primary button.
	tt.Pinch(rect.X+rect.W/2, rect.Y+rect.H/2, 2)
	tt.Frame()
	if s := e.ctrl.Snapshot(); s.Zoom.Scale != 2 {
		t.Fatalf("expected pinch zoom 2, got %+v", s.Zoom)
	}
	cx, cy := rect.X+rect.W/2, rect.Y+rect.H/2
	base := e.ctrl.Snapshot().Zoom
	tt.Advance(2 * time.Second) // exit the double-click window so Press is a drag, not a 3rd click
	tt.Press(cx, cy)
	tt.Move(cx+60, cy+30)
	tt.Release(cx+60, cy+30)
	tt.Frame()
	if s := e.ctrl.Snapshot(); s.Zoom.PanX-base.PanX < 40 || s.Zoom.PanY-base.PanY < 20 {
		t.Fatalf("expected drag pan delta >(40,20) from %+v, got %+v", base, s.Zoom)
	}
	// Zoom buttons + percentage, then keyboard zoom out and reset key.
	if err := tt.Click("Zoom in"); err != nil {
		t.Fatalf("click Zoom in: %v texts %q", err, tt.Texts())
	}
	wantAfterIn := 2 * ZoomStepIn(2) // curved step: ~9.4% at 2x, not a flat 25%
	if s := e.ctrl.Snapshot(); math.Abs(s.Zoom.Scale-wantAfterIn) > 1e-9 {
		t.Fatalf("Zoom in from 2 = %v, want %v", s.Zoom.Scale, wantAfterIn)
	}
	tt.Frame()
	if pct := fmt.Sprintf("%d%%", int(wantAfterIn*100+0.5)); !tt.HasText(pct) {
		t.Fatalf("expected %s indicator, texts %q", pct, tt.Texts())
	}
	tt.Key(0, ui.KeyEqual)
	wantAfterKeyIn := wantAfterIn * ZoomStepIn(wantAfterIn)
	if s := e.ctrl.Snapshot(); math.Abs(s.Zoom.Scale-wantAfterKeyIn) > 1e-9 {
		t.Fatalf("KeyEqual ZoomIn = %v, want %v", s.Zoom.Scale, wantAfterKeyIn)
	}
	tt.Key(0, ui.KeyMinus)
	if s := e.ctrl.Snapshot(); math.Abs(s.Zoom.Scale-wantAfterIn) > 1e-3 {
		t.Fatalf("KeyMinus ZoomOut = %v, want back near %v", s.Zoom.Scale, wantAfterIn)
	}
	if err := tt.Click("Reset view"); err != nil {
		t.Fatalf("click Reset view: %v texts %q", err, tt.Texts())
	}
	if s := e.ctrl.Snapshot(); s.Zoom.Scale != 1 || s.Zoom.PanX != 0 {
		t.Fatalf("Reset view = %+v, want fit", s.Zoom)
	}
	// Keyboard next/prev.
	tt.Key(0, ui.KeyRight)
	waitFor(t, "next item", func() bool { return e.ctrl.Snapshot().Item.Name() == "two.png" })
	tt.Key(0, ui.KeyLeft)
	waitFor(t, "prev item", func() bool { return e.ctrl.Snapshot().Item.Name() == "one.png" })
	// Esc closes.
	tt.Key(0, ui.KeyEscape)
	if !exited {
		t.Fatal("expected OnExit after Esc")
	}
	e.ctrl.CancelAndWait()
}

func TestVideoAutoplayThrottlerTransportAndExit(t *testing.T) {
	e := newEnv(t, false)
	items := e.items(t)
	var openedPlayer *ui.VideoPlayer
	e.ctrl.VideoOpener = func(path string) (*ui.VideoPlayer, error) {
		d := &fakeDecoder{}
		p, err := ui.NewVideoPlayer(d)
		openedPlayer = p
		return p, err
	}
	e.ctrl.Open(items[2], items)
	waitFor(t, "player", func() bool { return e.ctrl.Snapshot().Player != nil })
	if e.th.pauses == 0 {
		t.Fatal("expected throttler paused during video")
	}
	p := e.ctrl.Snapshot().Player
	if p != openedPlayer {
		t.Fatal("snapshot player mismatch")
	}
	if !p.Playing() {
		t.Fatal("expected autoplay playing")
	}
	tt := tester(e.ctrl)
	tt.Frame()
	if !tt.HasText("00:00 / 02:05") {
		t.Fatalf("expected transport time, texts: %q", tt.Texts())
	}
	// Video stage zooms/pans/resets like photos.
	vrect, ok := tt.Find("Video stage")
	if !ok {
		t.Fatalf("video stage not found, texts %q", tt.Texts())
	}
	tt.Wheel(vrect.X+vrect.W/2, vrect.Y+vrect.H/2, 0, -120)
	tt.Frame()
	if s := e.ctrl.Snapshot(); s.Zoom.Scale != 1.15 {
		t.Fatalf("video wheel zoom = %+v, want 1.15 (first curved notch)", s.Zoom)
	}
	vcx, vcy := vrect.X+vrect.W/2, vrect.Y+vrect.H/2
	vbase := e.ctrl.Snapshot().Zoom
	tt.Press(vcx, vcy)
	tt.Move(vcx+40, vcy+20)
	tt.Release(vcx+40, vcy+20)
	tt.Frame()
	if s := e.ctrl.Snapshot(); s.Zoom.PanX-vbase.PanX < 30 || s.Zoom.PanY-vbase.PanY < 10 {
		t.Fatalf("video drag pan delta from %+v, got %+v", vbase, s.Zoom)
	}
	tt.Key(0, ui.Key0)
	if s := e.ctrl.Snapshot(); s.Zoom.Scale != 1 || s.Zoom.PanX != 0 {
		t.Fatalf("video Key0 reset = %+v, want fit", s.Zoom)
	}
	// Space toggles pause.
	tt.Key(0, ui.KeySpace)
	if p.Playing() {
		t.Fatal("expected paused after Space")
	}
	tt.Key(0, ui.KeySpace)
	if !p.Playing() {
		t.Fatal("expected playing after second Space")
	}
	e.ctrl.CloseViewer()
	if e.th.resumes == 0 {
		t.Fatal("expected throttler resumed on close")
	}
	e.ctrl.CancelAndWait()
}

func TestMissingFileRecovery(t *testing.T) {
	e := newEnv(t, false)
	items := e.items(t)
	missing := items[0]
	missing.CurrentRelativePath = "photos/gone.png"
	e.ctrl.Open(missing, []domain.MediaItem{missing})
	waitFor(t, "missing error", func() bool { return e.ctrl.Snapshot().Error != "" })
	tt := tester(e.ctrl)
	tt.Frame()
	wantPath := filepath.Join(e.root, "photos/gone.png")
	if !tt.HasText("File missing on this drive: " + wantPath) {
		t.Fatalf("expected missing recovery with path, texts: %q", tt.Texts())
	}
	if err := tt.Click("Return"); err != nil {
		t.Fatalf("click Return: %v (texts %q)", err, tt.Texts())
	}
	e.ctrl.CancelAndWait()
}

func TestInspectorFavoriteTagsCopyAndReadOnly(t *testing.T) {
	e := newEnv(t, false)
	items := e.items(t)
	e.ctrl.Open(items[0], items[:2])
	waitFor(t, "image load", func() bool { return e.ctrl.Snapshot().Image != nil })
	tt := tester(e.ctrl)
	tt.Frame()
	// Favorite persists.
	if err := tt.Click("Favorite"); err != nil {
		t.Fatalf("click Favorite: %v texts %q", err, tt.Texts())
	}
	waitFor(t, "favorite", func() bool { return e.ctrl.Snapshot().Item.IsFavorite })
	got, err := storage.NewMediaRepo(e.db).GetByID(context.Background(), items[0].ID)
	if err != nil || !got.IsFavorite {
		t.Fatalf("favorite not persisted: %+v err=%v", got, err)
	}
	// Copy hash.
	if err := tt.Click("Copy SHA-256 hash"); err != nil {
		t.Fatalf("click copy hash: %v texts %q", err, tt.Texts())
	}
	if clip := tt.Clipboard(); clip != "hash-one" {
		t.Fatalf("clipboard = %q, want hash-one", clip)
	}
	// Copy GPS.
	if err := tt.Click("Copy GPS coordinates"); err != nil {
		t.Fatalf("click copy GPS: %v texts %q", err, tt.Texts())
	}
	if clip := tt.Clipboard(); !strings.Contains(clip, "37.774900") {
		t.Fatalf("GPS clipboard = %q", clip)
	}
	// Tags via TagInput.
	if err := tt.Click("Inspector tags"); err != nil {
		t.Fatalf("focus Tags: %v texts %q", err, tt.Texts())
	}
	tt.Type("Beach")
	tt.Key(0, ui.KeyEnter)
	waitFor(t, "tags saved", func() bool {
		tags, err := storage.NewTagRepo(e.db).TagsForMedia(context.Background(), items[0].ID)
		return err == nil && len(tags) == 1 && tags[0].Name == "Beach"
	})
	e.ctrl.CancelAndWait()

	// Read-only guard.
	e2 := newEnv(t, true)
	items2 := e2.items(t)
	notified := ""
	e2.ctrl.OnNotify = func(text, toastType string) { notified = text }
	e2.ctrl.ToggleFavorite() // no item yet: no-op
	e2.ctrl.Open(items2[0], items2[:1])
	waitFor(t, "ro image", func() bool { return e2.ctrl.Snapshot().Image != nil })
	e2.ctrl.ToggleFavorite()
	if e2.ctrl.Snapshot().Item.IsFavorite {
		t.Fatal("read-only favorite must not flip")
	}
	_ = notified
	e2.ctrl.CancelAndWait()
}

func TestRapidScrubDiscardsStaleDecode(t *testing.T) {
	e := newEnv(t, false)
	items := e.items(t)
	gate := make(chan struct{})
	e.ctrl.ImageLoader = func(path string) (ui.ImageSource, error) {
		if strings.HasSuffix(path, "one.png") {
			<-gate
		}
		return DefaultImageLoader(path)
	}
	e.ctrl.Open(items[0], items[:2])
	e.ctrl.Open(items[1], items[:2]) // supersede before first decode finishes
	close(gate)
	waitFor(t, "second image", func() bool {
		s := e.ctrl.Snapshot()
		return s.Item.Name() == "two.png" && s.Image != nil && !s.Loading
	})
	time.Sleep(50 * time.Millisecond)
	if s := e.ctrl.Snapshot(); s.Item.Name() != "two.png" {
		t.Fatalf("stale frame won: %+v", s.Item)
	}
	e.ctrl.CancelAndWait()
}

func TestLoadingOverlayIsCentered(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		ui.Box(c).Fill().Background(stageBlack).Label("StageBox").Children(func() {
			loadingOverlay(c)
		})
	}, 400, 300)
	tt.Frame()
	stage, ok := tt.Find("StageBox")
	if !ok {
		t.Fatalf("stage not found, texts %q", tt.Texts())
	}
	spin, ok := tt.Find("Loading video")
	if !ok {
		t.Fatalf("spinner not found, texts %q", tt.Texts())
	}
	scx, scy := spin.X+spin.W/2, spin.Y+spin.H/2
	ccx, ccy := stage.X+stage.W/2, stage.Y+stage.H/2
	if diff := scx - ccx; diff < -2 || diff > 2 {
		t.Fatalf("spinner center X %v, stage center X %v (off by %v)", scx, ccx, diff)
	}
	// The spinner+label column is centered as a group: its midpoint
	// (spinner top to label bottom) must sit at the stage center, not
	// just the spinner itself (it sits above center by half the label).
	lbl, ok := tt.Find("Loading…")
	if !ok {
		t.Fatalf("loading label not found, texts %q", tt.Texts())
	}
	groupCY := (spin.Y + lbl.Y + lbl.H) / 2
	if diff := groupCY - ccy; diff < -2 || diff > 2 {
		t.Fatalf("spinner group center Y %v, stage center Y %v (off by %v)", groupCY, ccy, diff)
	}
	_ = scy
}
