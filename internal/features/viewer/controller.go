package viewer

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	videoapi "github.com/egoist/mygo/ui/video"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/components/gesture"
	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/storage"
)

const queryTimeout = 15 * time.Second
const readOnlyWarning = "Drive is read-only — viewer edits are disabled"

// Throttler pauses/resumes background thumbnail work during video playback.
type Throttler interface {
	Pause()
	Resume()
}

// ImageLoader loads a full-res image from path (injectable for tests).
type ImageLoader func(path string) (ui.ImageSource, error)

// VideoOpener opens a video player for path (injectable for tests).
type VideoOpener func(path string) (*ui.VideoPlayer, error)

// DefaultImageLoader reads path and decodes it with ui.DecodeImage.
func DefaultImageLoader(path string) (ui.ImageSource, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ui.DecodeImage(data)
}

// DefaultVideoOpener opens path with the system media framework.
func DefaultVideoOpener(path string) (*ui.VideoPlayer, error) {
	return videoapi.Open(path)
}

// Controller retains viewer state (sequence, decoded image/player, zoom,
// inspector, seek/volume UI state), runs decode/tag work off the UI thread
// with generation guards so rapid scrubbing never flashes stale frames, and
// closes the player / resumes the thumbnail throttler on every exit path.
type Controller struct {
	mu        sync.RWMutex
	gen       uint64
	wg        sync.WaitGroup
	drive     *domain.DriveInfo
	db        *storage.DB
	mediaRepo *storage.MediaRepo
	tagRepo   *storage.TagRepo
	config    driveconfig.Settings
	throttler Throttler

	item          *domain.MediaItem
	seq           []domain.MediaItem
	index         int
	meta          domain.MediaMetadata
	tags          []string
	image         ui.ImageSource
	player        *ui.VideoPlayer
	loading       bool
	errText       string
	missing       string // resolved path when file is missing/escapes
	zoom          ZoomState
	nav           gesture.Navigation
	inspectorOpen bool
	throttled     bool

	stageW, stageH       float32 // captured from stage paint rect (UI thread)
	dragActive           bool
	dragLastX, dragLastY float32
	dragPanStartX        float32
	dragPanStartY        float32
	snapZoom             bool // next display must jump (gesture/drag), not animate

	// Retained transport UI state (UI thread owns slider mutations).
	seek   float64
	volume float64
	muted  bool

	// Injectable loaders (set before Open; defaults used when nil).
	ImageLoader ImageLoader
	VideoOpener VideoOpener

	OnNotify           func(text, toastType string)
	OnStateChanged     func()
	OnMediaChanged     func()
	OnExit             func()
	OnRescan           func()
	OnInspectorChanged func(open bool)
}

// Snapshot is an immutable copy of viewer state for rendering and tests.
type Snapshot struct {
	HasItem       bool
	Item          domain.MediaItem
	Index         int
	Total         int
	Counter       string
	Meta          domain.MediaMetadata
	Tags          []string
	ReadOnly      bool
	Loading       bool
	Error         string
	MissingPath   string
	Image         ui.ImageSource
	Player        *ui.VideoPlayer
	InspectorOpen bool
	Zoom          ZoomState
	Panning       bool
	Seek          float64
	Volume        float64
	Muted         bool
}

// NewController constructs an idle viewer, inspector open by default.
func NewController() *Controller {
	return &Controller{
		config:        driveconfig.Defaults(),
		zoom:          ZoomState{Scale: 1},
		inspectorOpen: true,
		volume:        1,
		gen:           1,
	}
}

// Attach binds drive/db/config/throttler, closes any player, releases the
// throttle, and clears the current item. drive==nil detaches (exit path).
func (c *Controller) Attach(drive *domain.DriveInfo, db *storage.DB, cfg driveconfig.Settings, th Throttler) {
	c.mu.Lock()
	c.gen++
	c.closePlayerLocked()
	c.resumeThrottlerLocked()
	if drive != nil {
		cp := *drive
		c.drive = &cp
	} else {
		c.drive = nil
	}
	c.db = db
	c.mediaRepo = storage.NewMediaRepo(db)
	c.tagRepo = storage.NewTagRepo(db)
	c.config = cfg
	c.throttler = th
	c.item = nil
	c.seq = nil
	c.index = 0
	c.meta = domain.MediaMetadata{}
	c.tags = nil
	c.image = nil
	c.loading = false
	c.errText, c.missing = "", ""
	c.zoom = ZoomState{Scale: 1}
	c.seek = 0
	c.volume = 1
	c.muted = cfg.VideoMuted
	c.inspectorOpen = true
	c.snapZoom = true
	c.mu.Unlock()
	c.emitChange()
}

// CancelAndWait invalidates in-flight work, closes the player, resumes the
// throttler, and waits for owned goroutines. Used on disconnect/app close.
func (c *Controller) CancelAndWait() {
	c.mu.Lock()
	c.gen++
	c.closePlayerLocked()
	c.resumeThrottlerLocked()
	c.loading = false
	c.mu.Unlock()
	c.wg.Wait()
	c.emitChange()
}

// Open shows item within seq (filtered sequence). Generation-guarded: a
// stale decode for a superseded item is discarded, never rendered.
func (c *Controller) Open(item domain.MediaItem, seq []domain.MediaItem) {
	seq = slices.Clone(seq)
	idx := IndexOf(seq, item.ID)
	if idx < 0 {
		seq = append([]domain.MediaItem{item}, seq...)
		idx = 0
	}
	c.mu.Lock()
	c.closePlayerLocked()
	c.resumeThrottlerLocked()
	c.gen++
	gen := c.gen
	cp := item
	c.item = &cp
	c.seq = seq
	c.index = idx
	c.meta = ParseMetadata(item.MetadataJSON)
	c.tags = nil
	c.image = nil
	c.loading = true
	c.errText, c.missing = "", ""
	c.zoom = ZoomState{Scale: 1}
	c.zoom.Scale = 1
	c.snapZoom = true
	c.dragActive = false
	c.seek = 0
	it := seq[idx]
	c.wg.Add(1)
	c.mu.Unlock()
	go c.load(gen, it)
	c.loadTags(gen, it.ID)
	c.emitChange()
}

func (c *Controller) load(gen uint64, item domain.MediaItem) {
	defer c.wg.Done()
	loader := c.ImageLoader
	if loader == nil {
		loader = DefaultImageLoader
	}
	opener := c.VideoOpener
	if opener == nil {
		opener = DefaultVideoOpener
	}

	c.mu.RLock()
	root := ""
	if c.drive != nil {
		root = c.drive.Path
	}
	cfg := c.config
	c.mu.RUnlock()

	fail := func(msg, missing string) {
		c.mu.Lock()
		if c.gen != gen {
			c.mu.Unlock()
			return
		}
		c.loading = false
		c.errText = msg
		c.missing = missing
		c.image = nil
		c.mu.Unlock()
		c.emitChange()
	}

	path, err := ResolveUnderDrive(root, item.CurrentRelativePath)
	if err != nil {
		fail("File missing on this drive: "+item.CurrentRelativePath, item.CurrentRelativePath)
		return
	}
	if _, err := os.Stat(path); err != nil {
		fail("File missing on this drive: "+path, path)
		return
	}

	switch item.Kind() {
	case domain.MediaKindVideo:
		player, err := opener(path)
		if err != nil {
			if errors.Is(err, videoapi.ErrUnsupported) {
				fail("Video playback is not supported on this system: "+path, "")
			} else {
				fail("Could not open video: "+err.Error(), "")
			}
			return
		}
		c.mu.Lock()
		if c.gen != gen {
			c.mu.Unlock()
			player.Close()
			return
		}
		c.player = player
		c.loading = false
		c.pauseThrottlerLocked()
		c.mu.Unlock()
		player.SetMuted(cfg.VideoMuted)
		if cfg.Autoplay {
			player.Play()
		} else {
			player.Pause()
		}
		c.mu.Lock()
		if c.gen == gen {
			c.muted = cfg.VideoMuted
			if cfg.VideoMuted {
				c.volume = 0
			}
		}
		c.mu.Unlock()
		c.emitChange()
	case domain.MediaKindImage:
		img, err := loader(path)
		if err != nil {
			fail("Could not decode image: "+err.Error(), "")
			return
		}
		c.mu.Lock()
		if c.gen != gen {
			c.mu.Unlock()
			return
		}
		c.image = img
		c.loading = false
		c.mu.Unlock()
		c.emitChange()
	default:
		fail(fmt.Sprintf("Unsupported media type: %s (%s)", item.MIMEType, item.CurrentRelativePath), "")
	}
}

func (c *Controller) loadTags(gen uint64, mediaID int64) {
	c.mu.RLock()
	tagRepo := c.tagRepo
	c.mu.RUnlock()
	if tagRepo == nil {
		return
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
		defer cancel()
		tags, err := tagRepo.TagsForMedia(ctx, mediaID)
		if err != nil {
			return
		}
		names := make([]string, len(tags))
		for i, tg := range tags {
			names[i] = tg.Name
		}
		c.mu.Lock()
		if c.gen != gen {
			c.mu.Unlock()
			return
		}
		c.tags = names
		c.mu.Unlock()
		c.emitChange()
	}()
}

// Next advances within the sequence (no wrap). Prev goes back.
func (c *Controller) Next() { c.step(1) }
func (c *Controller) Prev() { c.step(-1) }

func (c *Controller) step(delta int) {
	c.mu.RLock()
	if c.item == nil {
		c.mu.RUnlock()
		return
	}
	seq, idx := c.seq, c.index
	c.mu.RUnlock()
	next := idx + delta
	if next < 0 || next >= len(seq) {
		return
	}
	c.Open(seq[next], seq)
}

// CloseViewer stops playback, releases the throttle, and asks the app to
// restore the previous screen.
func (c *Controller) CloseViewer() {
	c.mu.Lock()
	c.gen++
	c.closePlayerLocked()
	c.resumeThrottlerLocked()
	c.loading = false
	c.mu.Unlock()
	if c.OnExit != nil {
		c.OnExit()
	}
	c.emitChange()
}

// CloseQuiet stops playback/throttle without navigating (app navigates).
func (c *Controller) CloseQuiet() {
	c.mu.Lock()
	c.gen++
	c.closePlayerLocked()
	c.resumeThrottlerLocked()
	c.loading = false
	c.mu.Unlock()
}

// ToggleInspector flips the inspector rail and notifies the shell sync.
func (c *Controller) ToggleInspector() {
	c.mu.Lock()
	c.inspectorOpen = !c.inspectorOpen
	open := c.inspectorOpen
	cb := c.OnInspectorChanged
	c.mu.Unlock()
	if cb != nil {
		cb(open)
	}
	c.emitChange()
}

// SetInspector sets the inspector state (used on open/narrow collapse).
func (c *Controller) SetInspector(open bool) {
	c.mu.Lock()
	c.inspectorOpen = open
	cb := c.OnInspectorChanged
	c.mu.Unlock()
	if cb != nil {
		cb(open)
	}
	c.emitChange()
}

// ToggleFavorite flips and persists is_favorite immediately.
func (c *Controller) ToggleFavorite() {
	c.mu.Lock()
	if c.item == nil {
		c.mu.Unlock()
		return
	}
	if c.isReadOnlyLocked() {
		c.mu.Unlock()
		c.notify(readOnlyWarning, components.ToastWarning)
		return
	}
	c.item.IsFavorite = !c.item.IsFavorite
	fav := c.item.IsFavorite
	id := c.item.ID
	if c.index >= 0 && c.index < len(c.seq) {
		c.seq[c.index].IsFavorite = fav
	}
	repo := c.mediaRepo
	c.wg.Add(1)
	c.mu.Unlock()
	c.emitMediaChanged()
	c.emitChange()
	go func() {
		defer c.wg.Done()
		if repo == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
		defer cancel()
		if err := repo.SetFavoriteBatch(ctx, []int64{id}, fav); err != nil {
			c.notify("Could not save favorite: "+err.Error(), components.ToastError)
			c.mu.Lock()
			if c.item != nil && c.item.ID == id {
				c.item.IsFavorite = !fav
				if c.index >= 0 && c.index < len(c.seq) {
					c.seq[c.index].IsFavorite = !fav
				}
			}
			c.mu.Unlock()
			c.emitChange()
			return
		}
		c.emitMediaChanged()
	}()
}

// SaveTags persists tags immediately and adopts canonical DB casing.
func (c *Controller) SaveTags(names []string) {
	c.mu.Lock()
	if c.item == nil {
		c.mu.Unlock()
		return
	}
	if c.isReadOnlyLocked() {
		c.mu.Unlock()
		c.notify(readOnlyWarning, components.ToastWarning)
		return
	}
	id := c.item.ID
	c.tags = slices.Clone(names)
	repo := c.tagRepo
	c.wg.Add(1)
	c.mu.Unlock()
	c.emitChange()
	go func() {
		defer c.wg.Done()
		if repo == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
		defer cancel()
		saved, err := repo.SetMediaTags(ctx, id, names)
		if err != nil {
			c.notify("Could not save tags: "+err.Error(), components.ToastError)
			return
		}
		canonical := make([]string, len(saved))
		for i, tg := range saved {
			canonical[i] = tg.Name
		}
		c.mu.Lock()
		if c.item != nil && c.item.ID == id {
			c.tags = canonical
		}
		c.mu.Unlock()
		c.emitMediaChanged()
		c.emitChange()
	}()
}

// --- transport ---

// TogglePlay pauses or resumes the video player.
func (c *Controller) TogglePlay() {
	c.mu.RLock()
	p := c.player
	c.mu.RUnlock()
	if p == nil {
		return
	}
	if p.Playing() {
		p.Pause()
	} else {
		p.Play()
	}
	c.emitChange()
}

// Seek seeks the player to seconds.
func (c *Controller) Seek(seconds float64) {
	c.mu.RLock()
	p := c.player
	c.mu.RUnlock()
	if p == nil || seconds < 0 {
		return
	}
	p.Seek(time.Duration(seconds * float64(time.Second)))
	c.mu.Lock()
	c.seek = seconds
	c.mu.Unlock()
}

// SetMuted mutes/unmutes the player.
func (c *Controller) SetMuted(m bool) {
	c.mu.Lock()
	c.muted = m
	p := c.player
	c.mu.Unlock()
	if p != nil {
		p.SetMuted(m)
	}
}

// SetVolume sets player volume 0..1 (unmutes when raised above 0 via UI).
func (c *Controller) SetVolume(v float64) {
	v = clamp(v, 0, 1)
	c.mu.Lock()
	c.volume = v
	if v == 0 {
		c.muted = true
	}
	p := c.player
	c.mu.Unlock()
	if p != nil {
		p.SetVolume(v)
		if v > 0 && p.Muted() {
			p.SetMuted(false)
			c.mu.Lock()
			c.muted = false
			c.mu.Unlock()
		}
	}
}

// ApplyGesture folds a gesture navigation event into retained zoom state.
// Gesture-driven changes snap the display (no animation lag).
func (c *Controller) ApplyGesture(ev gesture.Event) {
	c.mu.Lock()
	before := c.zoom
	c.zoom.Apply(ev)
	if c.zoom != before {
		c.snapZoom = true
	}
	c.mu.Unlock()
	if before != c.zoom {
		c.emitChange()
	}
}

// zoomAt applies a factor zoom around stage-local (x, y). snap=true makes
// the next display jump straight to the target (wheel/pinch/drag);
// snap=false animates toward it (buttons, keys, double-click).
func (c *Controller) zoomAt(x, y float32, factor float64, snap bool) {
	c.mu.Lock()
	before := c.zoom
	c.zoom.ZoomAt(x, y, factor)
	if c.zoom != before {
		c.snapZoom = snap
	}
	c.mu.Unlock()
	if before != c.zoom {
		c.emitChange()
	}
}

// ZoomIn steps zoom in by 25% around the stage center (animated).
// ZoomOut steps back toward fit along the retrace path.
func (c *Controller) ZoomIn() {
	cx, cy := c.stageCenter()
	c.mu.RLock()
	f := ZoomStepIn(c.zoom.Scale)
	c.mu.RUnlock()
	c.zoomAt(cx, cy, f, false)
}
func (c *Controller) ZoomOut() {
	cx, cy := c.stageCenter()
	c.mu.RLock()
	f := ZoomStepOut(c.zoom.Scale)
	c.mu.RUnlock()
	c.zoomAt(cx, cy, f, false)
}

func (c *Controller) stageCenter() (float32, float32) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.stageW > 0 && c.stageH > 0 {
		return c.stageW / 2, c.stageH / 2
	}
	return 320, 240
}

// ResetZoom returns the stage to fit (animated; double-click toggles, 0).
func (c *Controller) ResetZoom() {
	c.mu.Lock()
	c.zoom.Reset()
	c.dragActive = false
	c.snapZoom = false
	c.mu.Unlock()
	c.emitChange()
}

// PanByDrag pans by a drag delta in screen space (ignored at fit scale).
// The picture follows the cursor exactly: pointer moves arrive in stage
// coordinates, and pan is a screen-space offset in the transform.
func (c *Controller) PanByDrag(dx, dy float32) {
	c.mu.Lock()
	before := c.zoom
	c.zoom.PanBy(dx, dy)
	if c.zoom != before {
		c.snapZoom = true
	}
	c.mu.Unlock()
	if before != c.zoom {
		c.emitChange()
	}
}

// consumeSnap reports and clears the snap flag: the view jumps the display
// transform to its target instead of animating toward it.
func (c *Controller) consumeSnap() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	snap := c.snapZoom
	c.snapZoom = false
	return snap
}

// handleStageInput is the stage's unified zoom/pan handler (reference
// viewer semantics): wheel notch = one curved step (see ZoomStepIn/Out),
// touchpad precise scroll =
// continuous exp(-DY/240) zoom at the cursor, pinch = ev.Scale, sideways
// wheel = horizontal pan, primary-drag = pan while zoomed, double-click =
// reset when zoomed else zoom 2x at the cursor. Gesture-driven changes
// snap the display; everything here returns whether it consumed the event.
func (c *Controller) handleStageInput(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		if ev.Clicks >= 2 {
			c.mu.RLock()
			zoomed := c.zoom.Scale > 1.01
			c.mu.RUnlock()
			if zoomed {
				c.ResetZoom()
			} else {
				c.zoomAt(ev.X, ev.Y, 2, false)
			}
			return true
		}
		// Take the press so the stage keeps receiving moves/release even
		// after the pointer leaves it.
		c.mu.Lock()
		c.dragActive = true
		c.dragLastX, c.dragLastY = ev.X, ev.Y
		c.dragPanStartX, c.dragPanStartY = c.zoom.PanX, c.zoom.PanY
		c.mu.Unlock()
		return true
	case ui.InputPointerMove:
		c.mu.RLock()
		down := c.dragActive
		c.mu.RUnlock()
		if !down || ev.Button != 0 {
			return false
		}
		c.mu.Lock()
		dx, dy := ev.X-c.dragLastX, ev.Y-c.dragLastY
		c.dragLastX, c.dragLastY = ev.X, ev.Y
		c.mu.Unlock()
		c.PanByDrag(dx, dy)
		return true
	case ui.InputPointerUp:
		c.mu.RLock()
		down := c.dragActive
		c.mu.RUnlock()
		if !down || ev.Button != 0 {
			return false
		}
		c.mu.Lock()
		c.dragActive = false
		if ev.Canceled {
			c.zoom.PanX, c.zoom.PanY = c.dragPanStartX, c.dragPanStartY
			c.snapZoom = true
		}
		c.mu.Unlock()
		c.emitChange()
		return true
	case ui.InputZoom:
		if ev.Scale > 0 {
			c.zoomAt(ev.X, ev.Y, float64(ev.Scale), true)
			return true
		}
	case ui.InputScroll:
		if ev.DY == 0 {
			if ev.DX != 0 {
				c.PanByDrag(-ev.DX, 0)
				return true
			}
			return false
		}
		c.mu.RLock()
		curZoom := c.zoom.Scale
		c.mu.RUnlock()
		var factor float64
		switch {
		case ev.Precise:
			// Touchpad: many small continuous deltas -> smooth zoom,
			// scaled by the same curve so it slows as zoom deepens.
			factor = math.Exp(-float64(ev.DY) / 240 * ZoomCurveScale(curZoom))
		case ev.DY < 0:
			factor = ZoomStepIn(curZoom)
		default:
			factor = ZoomStepOut(curZoom)
		}
		c.zoomAt(ev.X, ev.Y, factor, true)
		return true
	}
	return false
}

// Snapshot returns a race-safe copy for rendering and tests.
func (c *Controller) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := Snapshot{
		Meta:          c.meta,
		Tags:          slices.Clone(c.tags),
		ReadOnly:      c.isReadOnlyLocked(),
		Loading:       c.loading,
		Error:         c.errText,
		MissingPath:   c.missing,
		Image:         c.image,
		Player:        c.player,
		InspectorOpen: c.inspectorOpen,
		Zoom:          c.zoom,
		Panning:       c.dragActive && c.zoom.Scale > 1,
		Seek:          c.seek,
		Volume:        c.volume,
		Muted:         c.muted,
	}
	if c.item != nil {
		s.HasItem = true
		s.Item = *c.item
		s.Index = c.index
		s.Total = len(c.seq)
		if s.Total > 0 {
			s.Counter = fmt.Sprintf("%d of %d", c.index+1, s.Total)
		}
	}
	if s.Tags == nil {
		s.Tags = []string{}
	}
	return s
}

// InspectorOpen reports whether the rail is open.
func (c *Controller) InspectorOpen() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.inspectorOpen
}

// HasItem reports whether an item is currently open.
func (c *Controller) HasItem() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.item != nil
}

func (c *Controller) isReadOnlyLocked() bool {
	return c.drive == nil || c.drive.ReadOnly || c.db == nil
}

func (c *Controller) closePlayerLocked() {
	if c.player != nil {
		c.player.Close()
		c.player = nil
	}
}

func (c *Controller) pauseThrottlerLocked() {
	if c.throttler != nil && !c.throttled {
		c.throttler.Pause()
		c.throttled = true
	}
}

func (c *Controller) resumeThrottlerLocked() {
	if c.throttler != nil && c.throttled {
		c.throttler.Resume()
	}
	c.throttled = false
}

func (c *Controller) notify(text, toastType string) {
	if c.OnNotify != nil && text != "" {
		c.OnNotify(text, toastType)
	}
}

func (c *Controller) emitChange() {
	if c.OnStateChanged != nil {
		c.OnStateChanged()
	}
}

func (c *Controller) emitMediaChanged() {
	if c.OnMediaChanged != nil {
		c.OnMediaChanged()
	}
}
