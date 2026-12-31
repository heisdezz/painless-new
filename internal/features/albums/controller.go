package albums

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/storage"
	"painless-new/internal/ui/components/mediacard"
)

const (
	queryTimeout    = 15 * time.Second
	readOnlyWarning = "Drive is read-only — album changes are disabled"
)

// Controller retains album gallery and detail state, coordinates generation-guarded
// async refreshes and folder renames with rollback, and enforces read-only guards
// before any disk or database mutation.
type Controller struct {
	mu     sync.RWMutex
	gen    uint64
	wg     sync.WaitGroup
	ctx    context.Context
	cancel context.CancelFunc

	drive      *domain.DriveInfo
	albumStore AlbumStore
	mediaStore MediaStore
	tagStore   TagStore
	cfg        driveconfig.Settings

	// Data snapshot fields (guarded by mu).
	summaries       []Summary
	selectedAlbumID int64
	selectedAlbum   *domain.Album
	media           []domain.MediaItem
	tags            map[int64][]domain.Tag
	loading         bool
	loadErr         string

	// ThumbProvider resolves member/cover thumbnails (shared catalog
	// ThumbService injected by internal/app; nil renders placeholders).
	thumbProvider func(item domain.MediaItem) (ui.ImageSource, mediacard.ThumbState)

	// Retained grid state for gallery/detail GridViews (UI thread owns;
	// never copy after first use).
	galleryGrid      components.GridState
	galleryCursor    int
	gallerySelection ui.Selection[any]
	galleryIDs       []int64 // filtered album IDs from the last gallery build
	detailGrid       components.GridState
	detailCursor     int
	detailSelection  ui.Selection[any]
	detailIDs        []int64 // filtered member IDs from the last detail build

	// Retained UI state (owned by UI thread; view builders bind directly).
	search              string
	detailSearch        string // bound TextBox draft (UI thread)
	detailSearchSeen    string // last draft the debounce was scheduled for
	detailSearchApplied string // debounced filter actually applied to the detail grid
	detailSearchGen     uint64
	detailKindTab       int
	detailTagChoice     string
	detailSortChoice    string
	detailAsc           bool
	memberTags          map[int64][]string
	moveTargets         map[int64]int64
	createOpen          bool
	createName          string
	createDesc          string
	renameOpen          bool
	renameName          string
	renameDesc          string
	mergeOpen           bool
	mergeTargetID       int64
	mergeSearch         string // bound TextBox value (UI thread)
	mergeSearchSeen     string // last value the debounce was scheduled for
	mergeSearchApplied  string // debounced filter actually applied to the list
	mergeSearchGen      uint64
	moveOpen            bool
	moveMediaIDs        []int64
	moveTargetID        int64
	moveSearch          string // bound TextBox value (UI thread)
	moveSearchSeen      string // last value the debounce was scheduled for
	moveSearchApplied   string // debounced filter actually applied to the list
	moveSearchGen       uint64
	tagsOpen            bool
	tagsMediaID         int64
	tagsDraft           []string
	deleteOpen          bool
	deleteConfirmed     bool
	dialogGen           uint64
	closeDialogsPending bool

	// Callbacks wired by internal/app.
	OnNotify       func(text, toastType string)
	OnStateChanged func()
	OnMediaChanged func()
	OnOpenItem     func(item domain.MediaItem, items []domain.MediaItem)
}

// Snapshot is an immutable copy of album controller state for rendering and tests.
type Snapshot struct {
	Drive         *domain.DriveInfo
	ReadOnly      bool
	Summaries     []Summary
	SelectedAlbum *domain.Album
	Media         []domain.MediaItem
	Tags          map[int64][]domain.Tag
	Loading       bool
	LoadErr       string
	Search        string
}

// NewController constructs an idle album controller with default configuration.
func NewController() *Controller {
	c := &Controller{
		cfg:              driveconfig.Defaults(),
		tags:             make(map[int64][]domain.Tag),
		memberTags:       make(map[int64][]string),
		moveTargets:      make(map[int64]int64),
		galleryCursor:    -1,
		detailCursor:     -1,
		detailTagChoice:  allTagsChoice,
		detailSortChoice: "Date",
	}
	c.galleryGrid.Selected = &c.galleryCursor
	c.galleryGrid.Selection = &c.gallerySelection
	c.galleryGrid.Key = func(i int) any {
		c.mu.RLock()
		defer c.mu.RUnlock()
		if i >= 0 && i < len(c.galleryIDs) {
			return c.galleryIDs[i]
		}
		return i
	}
	c.galleryGrid.Label = func(i int) string {
		c.mu.RLock()
		defer c.mu.RUnlock()
		if i >= 0 && i < len(c.galleryIDs) {
			for _, s := range c.summaries {
				if s.Album.ID == c.galleryIDs[i] {
					return s.Album.Name
				}
			}
		}
		return ""
	}
	c.galleryGrid.OnSubmit = func(i int) {
		c.openGalleryAt(i)
	}
	c.detailGrid.Selected = &c.detailCursor
	c.detailGrid.Selection = &c.detailSelection
	c.detailGrid.Key = func(i int) any {
		c.mu.RLock()
		defer c.mu.RUnlock()
		if i >= 0 && i < len(c.detailIDs) {
			return c.detailIDs[i]
		}
		if i >= 0 && i < len(c.media) {
			return c.media[i].ID
		}
		return i
	}
	c.detailGrid.Label = func(i int) string {
		c.mu.RLock()
		defer c.mu.RUnlock()
		if i >= 0 && i < len(c.detailIDs) {
			id := c.detailIDs[i]
			for _, m := range c.media {
				if m.ID == id {
					return m.Name()
				}
			}
		}
		if i >= 0 && i < len(c.media) {
			return c.media[i].Name()
		}
		return ""
	}
	c.detailGrid.OnSubmit = func(i int) {
		c.openDetailAt(i)
	}
	return c
}

// SetThumbProvider injects the shared thumbnail resolver (catalog
// ThumbService via internal/app). Safe to call once at wiring time.
func (c *Controller) SetThumbProvider(fn func(item domain.MediaItem) (ui.ImageSource, mediacard.ThumbState)) {
	c.mu.Lock()
	c.thumbProvider = fn
	c.mu.Unlock()
}

// thumbFor resolves a thumbnail without ever blocking the UI thread: the
// provider starts off-thread work and returns the current state.
func (c *Controller) thumbFor(item domain.MediaItem) (ui.ImageSource, mediacard.ThumbState) {
	c.mu.RLock()
	fn := c.thumbProvider
	cfg := c.cfg
	c.mu.RUnlock()
	if fn == nil || !cfg.LoadThumbs {
		return nil, mediacard.ThumbNone
	}
	return fn(item)
}

func (c *Controller) openGalleryAt(i int) {
	c.mu.RLock()
	if i < 0 || i >= len(c.galleryIDs) {
		c.mu.RUnlock()
		return
	}
	id := c.galleryIDs[i]
	c.mu.RUnlock()
	c.OpenAlbum(id)
}

func (c *Controller) openDetailAt(i int) {
	c.mu.RLock()
	if c.OnOpenItem == nil {
		c.mu.RUnlock()
		return
	}
	var item domain.MediaItem
	var items []domain.MediaItem
	found := false
	if i >= 0 && i < len(c.detailIDs) {
		byID := make(map[int64]domain.MediaItem, len(c.media))
		for _, m := range c.media {
			byID[m.ID] = m
		}
		items = make([]domain.MediaItem, 0, len(c.detailIDs))
		for _, id := range c.detailIDs {
			if m, ok := byID[id]; ok {
				items = append(items, m)
			}
		}
		if m, ok := byID[c.detailIDs[i]]; ok {
			item = m
			found = true
		}
	} else if i >= 0 && i < len(c.media) {
		item = c.media[i]
		items = slices.Clone(c.media)
		found = true
	}
	cb := c.OnOpenItem
	c.mu.RUnlock()
	if !found {
		return
	}
	cb(item, items)
}

// syncGridSelection prunes grid selection/cursor to IDs still present
// (UI thread; called from View builders before rendering grids).
func (c *Controller) syncGridSelection(sel *ui.Selection[any], cursor *int, present []int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	set := make(map[int64]struct{}, len(present))
	for _, id := range present {
		set[id] = struct{}{}
	}
	var stale []any
	for key := range sel.All() {
		if id, ok := key.(int64); !ok || func() bool { _, ok := set[id]; return !ok }() {
			stale = append(stale, key)
		}
	}
	for _, key := range stale {
		sel.Remove(key)
	}
	if len(present) == 0 {
		*cursor = -1
	} else if *cursor >= len(present) {
		*cursor = len(present) - 1
	}
}

// Attach cancels and joins prior background work, binds drive/store dependencies
// and settings, resets state, and triggers an async refresh when albumStore is set.
func (c *Controller) Attach(drive *domain.DriveInfo, albumStore AlbumStore, mediaStore MediaStore, tagStore TagStore, cfg driveconfig.Settings) {
	c.CancelAndWait()

	c.mu.Lock()
	if drive != nil {
		cp := *drive
		c.drive = &cp
	} else {
		c.drive = nil
	}
	c.albumStore = albumStore
	c.mediaStore = mediaStore
	c.tagStore = tagStore
	c.cfg = cfg

	c.summaries = nil
	c.selectedAlbumID = 0
	c.selectedAlbum = nil
	c.media = nil
	c.tags = make(map[int64][]domain.Tag)
	c.loading = false
	c.loadErr = ""

	c.search = ""
	c.resetDetailFiltersLocked()
	c.detailSortChoice = detailSortChoiceFromConfig(cfg.DefaultSort)
	c.detailAsc = strings.EqualFold(cfg.DefaultSortOrder, "asc")
	c.memberTags = make(map[int64][]string)
	c.moveTargets = make(map[int64]int64)
	c.galleryIDs = nil
	c.detailIDs = nil
	c.gallerySelection.Clear()
	c.galleryCursor = -1
	c.detailSelection.Clear()
	c.detailCursor = -1
	c.closeDialogsLocked()

	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.gen++
	hasStore := albumStore != nil
	c.mu.Unlock()

	if hasStore {
		c.Refresh()
		return
	}
	c.emitChange()
}

// CancelAndWait invalidates in-flight refreshes, cancels the controller context,
// and waits for all controller-owned goroutines to finish.
func (c *Controller) CancelAndWait() {
	c.mu.Lock()
	c.gen++
	c.detailSearchGen++
	c.mergeSearchGen++
	c.moveSearchGen++
	cancel := c.cancel
	c.ctx = nil
	c.cancel = nil
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	c.wg.Wait()
}

// ReadOnly reports whether mutations must be rejected (no drive, read-only drive,
// or no album store attached).
func (c *Controller) ReadOnly() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.isReadOnlyLocked()
}

// Snapshot returns a cloned, race-safe snapshot of the current controller state.
func (c *Controller) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()

	var drv *domain.DriveInfo
	if c.drive != nil {
		cp := *c.drive
		drv = &cp
	}
	var sel *domain.Album
	if c.selectedAlbum != nil {
		cp := *c.selectedAlbum
		sel = &cp
	}
	var tagsCopy map[int64][]domain.Tag
	if len(c.tags) > 0 {
		tagsCopy = make(map[int64][]domain.Tag, len(c.tags))
		for mediaID, list := range c.tags {
			tagsCopy[mediaID] = slices.Clone(list)
		}
	}
	return Snapshot{
		Drive:         drv,
		ReadOnly:      c.isReadOnlyLocked(),
		Summaries:     slices.Clone(c.summaries),
		SelectedAlbum: sel,
		Media:         slices.Clone(c.media),
		Tags:          tagsCopy,
		Loading:       c.loading,
		LoadErr:       c.loadErr,
		Search:        c.search,
	}
}

// Refresh starts a generation-guarded asynchronous reload off the UI thread.
func (c *Controller) Refresh() {
	c.mu.Lock()
	if c.albumStore == nil {
		c.loading = false
		c.mu.Unlock()
		return
	}
	baseCtx := c.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	c.gen++
	gen := c.gen
	c.loading = true
	c.loadErr = ""
	c.wg.Add(1)
	c.mu.Unlock()

	c.emitChange()
	go func() {
		defer c.wg.Done()
		ctx, cancel := context.WithTimeout(baseCtx, queryTimeout)
		defer cancel()
		_ = c.loadWithGen(ctx, gen)
	}()
}

// RefreshSync synchronously reloads album summaries and, when an album is selected,
// its metadata, member media items, and per-member tags.
func (c *Controller) RefreshSync(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	if c.albumStore == nil {
		c.loading = false
		c.mu.Unlock()
		return nil
	}
	c.gen++
	gen := c.gen
	c.loading = true
	c.loadErr = ""
	c.mu.Unlock()

	return c.loadWithGen(ctx, gen)
}

func (c *Controller) loadWithGen(ctx context.Context, gen uint64) error {
	c.mu.RLock()
	if c.gen != gen || c.albumStore == nil {
		c.mu.RUnlock()
		return nil
	}
	albumStore := c.albumStore
	tagStore := c.tagStore
	selectedID := c.selectedAlbumID
	c.mu.RUnlock()

	summaries, err := albumStore.ListSummaries(ctx)
	if err != nil {
		c.finishLoadError(gen, err)
		return err
	}

	var (
		selectedAlbum  *domain.Album
		media          []domain.MediaItem
		tagsMap        map[int64][]domain.Tag
		memberTagNames map[int64][]string
		resetSelection bool
	)

	if selectedID > 0 {
		album, getErr := albumStore.GetByID(ctx, selectedID)
		if errors.Is(getErr, storage.ErrNotFound) {
			resetSelection = true
		} else if getErr != nil {
			c.finishLoadError(gen, getErr)
			return getErr
		} else {
			cp := album
			selectedAlbum = &cp
			media, err = albumStore.ListAlbumMedia(ctx, selectedID)
			if err != nil {
				c.finishLoadError(gen, err)
				return err
			}
			tagsMap = make(map[int64][]domain.Tag, len(media))
			memberTagNames = make(map[int64][]string, len(media))
			if tagStore != nil {
				for _, member := range media {
					itemTags, tagErr := tagStore.TagsForMedia(ctx, member.ID)
					if tagErr != nil {
						if ctx.Err() != nil {
							c.mu.Lock()
							if c.gen == gen {
								c.loading = false
							}
							c.mu.Unlock()
							return tagErr
						}
						continue
					}
					tagsMap[member.ID] = itemTags
					names := make([]string, len(itemTags))
					for i, tg := range itemTags {
						names[i] = tg.Name
					}
					memberTagNames[member.ID] = names
				}
			}
		}
	}

	c.mu.Lock()
	if c.gen != gen {
		c.mu.Unlock()
		return nil
	}
	c.summaries = summaries
	c.loading = false
	c.loadErr = ""
	if resetSelection {
		c.selectedAlbumID = 0
		c.selectedAlbum = nil
		c.media = nil
		c.tags = make(map[int64][]domain.Tag)
		c.memberTags = make(map[int64][]string)
		c.moveTargets = make(map[int64]int64)
	} else if selectedID > 0 {
		c.selectedAlbum = selectedAlbum
		c.media = media
		c.tags = tagsMap
		c.memberTags = memberTagNames
	} else {
		c.selectedAlbum = nil
		c.media = nil
		c.tags = make(map[int64][]domain.Tag)
		c.memberTags = make(map[int64][]string)
	}
	c.mu.Unlock()

	c.emitChange()
	return nil
}

func (c *Controller) finishLoadError(gen uint64, err error) {
	c.mu.Lock()
	if c.gen != gen {
		c.mu.Unlock()
		return
	}
	c.loading = false
	c.loadErr = err.Error()
	c.mu.Unlock()
	c.emitChange()
}

// OpenAlbum selects an album by ID, clears prior detail and dialog state,
// and triggers an asynchronous refresh to load its metadata, members, and tags.
func (c *Controller) OpenAlbum(id int64) {
	if id <= 0 {
		c.BackToGallery()
		return
	}

	c.mu.Lock()
	c.selectedAlbumID = id
	c.selectedAlbum = nil
	c.media = nil
	c.tags = make(map[int64][]domain.Tag)
	c.memberTags = make(map[int64][]string)
	c.moveTargets = make(map[int64]int64)
	c.detailIDs = nil
	c.resetDetailFiltersLocked()
	c.detailSelection.Clear()
	c.detailCursor = -1
	c.closeDialogsLocked()
	hasStore := c.albumStore != nil
	c.mu.Unlock()

	if hasStore {
		c.Refresh()
		return
	}
	c.emitChange()
}

// BackToGallery clears the selected album and detail state and notifies listeners.
func (c *Controller) BackToGallery() {
	c.mu.Lock()
	c.gen++
	c.loading = false
	c.loadErr = ""
	c.selectedAlbumID = 0
	c.selectedAlbum = nil
	c.media = nil
	c.tags = make(map[int64][]domain.Tag)
	c.memberTags = make(map[int64][]string)
	c.moveTargets = make(map[int64]int64)
	c.detailIDs = nil
	c.resetDetailFiltersLocked()
	c.closeDialogsLocked()
	c.mu.Unlock()

	c.emitChange()
}

func (c *Controller) resetDetailSearchLocked() {
	c.detailSearch = ""
	c.detailSearchSeen = ""
	c.detailSearchApplied = ""
	c.detailSearchGen++
}

func (c *Controller) resetDetailFiltersLocked() {
	c.resetDetailSearchLocked()
	c.detailKindTab = detailKindAll
	c.detailTagChoice = allTagsChoice
}

// ClearDetailSearch clears the album detail search immediately and cancels any pending debounce.
func (c *Controller) ClearDetailSearch() {
	c.mu.Lock()
	c.resetDetailSearchLocked()
	c.mu.Unlock()
	c.emitChange()
}

// ClearDetailFilters resets album detail search, kind tab, and tag filter while keeping sort order.
func (c *Controller) ClearDetailFilters() {
	c.mu.Lock()
	c.resetDetailFiltersLocked()
	c.mu.Unlock()
	c.emitChange()
}

// scheduleDetailSearchDebounce watches detailSearch drafts and applies the
// filter after a short pause so typing doesn't churn grid layout/selection.
func (c *Controller) scheduleDetailSearchDebounce() {
	c.mu.Lock()
	if c.detailSearch == c.detailSearchSeen {
		c.mu.Unlock()
		return
	}
	draft := c.detailSearch
	c.detailSearchSeen = draft
	c.detailSearchGen++
	gen := c.detailSearchGen
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.wg.Done()
		time.Sleep(moveSearchDebounceDelay)
		c.mu.Lock()
		current := c.detailSearchGen == gen
		if current {
			c.detailSearchApplied = draft
		}
		c.mu.Unlock()
		if current {
			c.emitChange()
		}
	}()
}

// OpenCreateDialog opens the create-album dialog when the controller is writable.
func (c *Controller) OpenCreateDialog() {
	c.mu.Lock()
	if c.isReadOnlyLocked() {
		c.mu.Unlock()
		c.notify(readOnlyWarning, components.ToastWarning)
		return
	}
	c.closeDialogsLocked()
	c.createOpen = true
	c.createName = ""
	c.createDesc = ""
	c.mu.Unlock()
	c.emitChange()
}

// OpenRenameDialog opens the rename-album dialog prefilled from the selected album.
func (c *Controller) OpenRenameDialog() {
	c.mu.Lock()
	if c.isReadOnlyLocked() {
		c.mu.Unlock()
		c.notify(readOnlyWarning, components.ToastWarning)
		return
	}
	if c.selectedAlbum == nil {
		c.mu.Unlock()
		return
	}
	c.closeDialogsLocked()
	c.renameOpen = true
	c.renameName = c.selectedAlbum.Name
	c.renameDesc = c.selectedAlbum.Description
	c.mu.Unlock()
	c.emitChange()
}

// OpenMergeDialog opens the merge-album dialog, defaulting the destination to
// the first other album summary when available.
func (c *Controller) OpenMergeDialog() {
	c.mu.Lock()
	if c.isReadOnlyLocked() {
		c.mu.Unlock()
		c.notify(readOnlyWarning, components.ToastWarning)
		return
	}
	if c.selectedAlbum == nil {
		c.mu.Unlock()
		return
	}
	c.closeDialogsLocked()
	c.mergeOpen = true
	c.mergeTargetID = 0
	c.mergeSearch = ""
	c.mergeSearchSeen = ""
	c.mergeSearchApplied = ""
	c.mergeSearchGen++
	for _, summary := range c.summaries {
		if summary.Album.ID != c.selectedAlbum.ID {
			c.mergeTargetID = summary.Album.ID
			break
		}
	}
	c.mu.Unlock()
	c.emitChange()
}

// OpenDeleteDialog opens the delete-album confirmation dialog with confirmation reset.
func (c *Controller) OpenDeleteDialog() {
	c.mu.Lock()
	if c.isReadOnlyLocked() {
		c.mu.Unlock()
		c.notify(readOnlyWarning, components.ToastWarning)
		return
	}
	if c.selectedAlbum == nil {
		c.mu.Unlock()
		return
	}
	c.closeDialogsLocked()
	c.deleteOpen = true
	c.deleteConfirmed = false
	c.mu.Unlock()
	c.emitChange()
}

// CloseDialogs closes all album dialogs and clears delete confirmation.
func (c *Controller) CloseDialogs() {
	c.mu.Lock()
	c.closeDialogsLocked()
	c.mu.Unlock()
	c.emitChange()
}

// OpenMoveDialog opens the move-to-album modal (from the card context
// menu) for one or more media IDs (a multi-selection moves as a batch),
// preselecting any previously chosen target for the first item.
func (c *Controller) OpenMoveDialog(mediaIDs []int64) {
	c.mu.Lock()
	if c.isReadOnlyLocked() {
		c.mu.Unlock()
		c.notify(readOnlyWarning, components.ToastWarning)
		return
	}
	if len(mediaIDs) == 0 {
		c.mu.Unlock()
		return
	}
	c.closeDialogsLocked()
	c.moveMediaIDs = slices.Clone(mediaIDs)
	c.moveTargetID = c.moveTargets[mediaIDs[0]]
	c.moveSearch = ""
	c.moveSearchSeen = ""
	c.moveSearchApplied = ""
	c.moveSearchGen++
	c.moveOpen = true
	c.mu.Unlock()
	c.emitChange()
}

// CloseMoveDialog closes only the move modal.
func (c *Controller) CloseMoveDialog() {
	c.mu.Lock()
	c.moveOpen = false
	c.mu.Unlock()
	c.emitChange()
}

// SubmitMoveDialog moves the queued member(s) to the selected album and
// closes. Multi-item moves run as one sequential batch (single refresh).
func (c *Controller) SubmitMoveDialog() {
	c.mu.Lock()
	ids, target := slices.Clone(c.moveMediaIDs), c.moveTargetID
	c.moveOpen = false
	if target > 0 {
		for _, id := range ids {
			c.moveTargets[id] = target
		}
	}
	c.mu.Unlock()
	if len(ids) > 0 && target > 0 {
		c.SubmitMoveMediaBatch(ids, target)
	}
	c.emitChange()
}

// moveSearchDebounceDelay is how long typing must pause before the move
// modal's album filter applies.
const moveSearchDebounceDelay = 300 * time.Millisecond

// scheduleMoveSearchDebounce notice a new search text (called from the
// move dialog build, UI thread) and, after a short pause with no further
// edits, applies it as the list filter and requests a redraw. Superseded
// timers are generation-guarded so only the latest text applies.
func (c *Controller) scheduleMergeSearchDebounce() {
	c.mu.Lock()
	if c.mergeSearch == c.mergeSearchSeen {
		c.mu.Unlock()
		return
	}
	draft := c.mergeSearch
	c.mergeSearchSeen = draft
	c.mergeSearchGen++
	gen := c.mergeSearchGen
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.wg.Done()
		time.Sleep(moveSearchDebounceDelay)
		c.mu.Lock()
		current := c.mergeSearchGen == gen
		if current {
			c.mergeSearchApplied = draft
		}
		c.mu.Unlock()
		if current {
			c.emitChange()
		}
	}()
}

func (c *Controller) scheduleMoveSearchDebounce() {
	c.mu.Lock()
	if c.moveSearch == c.moveSearchSeen {
		c.mu.Unlock()
		return
	}
	draft := c.moveSearch
	c.moveSearchSeen = draft
	c.moveSearchGen++
	gen := c.moveSearchGen
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.wg.Done()
		time.Sleep(moveSearchDebounceDelay)
		c.mu.Lock()
		current := c.moveSearchGen == gen
		if current {
			c.moveSearchApplied = draft
		}
		c.mu.Unlock()
		if current {
			c.emitChange()
		}
	}()
}

// OpenTagsDialog opens the member tag editor modal (from the card context
// menu), seeding the draft from the cached member tags.
func (c *Controller) OpenTagsDialog(mediaID int64) {
	c.mu.Lock()
	if c.isReadOnlyLocked() {
		c.mu.Unlock()
		c.notify(readOnlyWarning, components.ToastWarning)
		return
	}
	c.closeDialogsLocked()
	draft := slices.Clone(c.memberTags[mediaID])
	if len(draft) == 0 {
		for _, tg := range c.tags[mediaID] {
			draft = append(draft, tg.Name)
		}
	}
	c.tagsMediaID = mediaID
	c.tagsDraft = draft
	c.tagsOpen = true
	c.mu.Unlock()
	c.emitChange()
}

// CloseTagsDialog closes only the tag editor modal.
func (c *Controller) CloseTagsDialog() {
	c.mu.Lock()
	c.tagsOpen = false
	c.mu.Unlock()
	c.emitChange()
}

// SubmitTagsDialog persists the modal draft via SubmitSaveTags and closes.
func (c *Controller) SubmitTagsDialog() {
	c.mu.Lock()
	id := c.tagsMediaID
	draft := slices.Clone(c.tagsDraft)
	c.tagsOpen = false
	c.mu.Unlock()
	if id > 0 {
		c.SubmitSaveTags(id, draft)
	}
	c.emitChange()
}

// CreateAlbum sanitizes the album name, ensures its folder exists under the drive's
// configured album location, persists the DB row, and removes a newly created empty
// folder if the DB insert fails.
func (c *Controller) CreateAlbum(ctx context.Context, name, description string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	driveRoot, albumLocation, albumStore, _, _, err := c.guardWritable("create album")
	if err != nil {
		return err
	}

	trimmedName := strings.TrimSpace(name)
	trimmedDesc := strings.TrimSpace(description)
	sanitized, err := SanitizeAlbumFolder(trimmedName)
	if err != nil {
		c.notify("Invalid album name: "+err.Error(), components.ToastError)
		return fmt.Errorf("sanitize album folder: %w", err)
	}
	relPath, err := AlbumRelPath(albumLocation, sanitized)
	if err != nil {
		c.notify("Invalid album folder path: "+err.Error(), components.ToastError)
		return fmt.Errorf("compute album path: %w", err)
	}

	absPath, err := resolveUnderDriveRoot(driveRoot, relPath)
	if err != nil {
		c.notify("Invalid album folder path: "+err.Error(), components.ToastError)
		return err
	}
	_, statErr := os.Stat(absPath)
	createdDir := errors.Is(statErr, os.ErrNotExist)

	if err := EnsureAlbumFolder(driveRoot, relPath); err != nil {
		c.notify("Could not create album folder: "+err.Error(), components.ToastError)
		return fmt.Errorf("ensure album folder: %w", err)
	}

	_, err = albumStore.Create(ctx, domain.Album{
		Name:         trimmedName,
		RelativePath: relPath,
		Description:  trimmedDesc,
	})
	if err != nil {
		if createdDir {
			_ = os.Remove(absPath)
		}
		c.notify("Could not create album: "+err.Error(), components.ToastError)
		return fmt.Errorf("create album: %w", err)
	}

	_ = c.RefreshSync(ctx)
	c.emitMediaChanged()
	c.notify("Album \""+trimmedName+"\" created", components.ToastSuccess)
	return nil
}

// UpdateAlbum renames the album folder on disk when its relative path changes and
// updates the DB row. If the DB update fails after renaming on disk, it compensates
// by renaming the folder back and joins both errors if rollback fails.
func (c *Controller) UpdateAlbum(ctx context.Context, id int64, name, description string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	driveRoot, albumLocation, albumStore, _, _, err := c.guardWritable("update album")
	if err != nil {
		return err
	}

	trimmedName := strings.TrimSpace(name)
	trimmedDesc := strings.TrimSpace(description)
	sanitized, err := SanitizeAlbumFolder(trimmedName)
	if err != nil {
		c.notify("Invalid album name: "+err.Error(), components.ToastError)
		return fmt.Errorf("sanitize album folder: %w", err)
	}
	newRel, err := AlbumRelPath(albumLocation, sanitized)
	if err != nil {
		c.notify("Invalid album folder path: "+err.Error(), components.ToastError)
		return fmt.Errorf("compute album path: %w", err)
	}

	existing, err := albumStore.GetByID(ctx, id)
	if err != nil {
		c.notify("Could not load album: "+err.Error(), components.ToastError)
		return fmt.Errorf("get album %d: %w", id, err)
	}

	oldRel := strings.ReplaceAll(strings.TrimSpace(existing.RelativePath), "\\", "/")
	renamedOnDisk := false
	if oldRel != "" && newRel != "" && oldRel != newRel {
		renameErr := RenameAlbumFolder(driveRoot, oldRel, newRel)
		if renameErr != nil && !errors.Is(renameErr, os.ErrNotExist) {
			c.notify("Could not rename album folder: "+renameErr.Error(), components.ToastError)
			return fmt.Errorf("rename album folder %s -> %s: %w", oldRel, newRel, renameErr)
		}
		renamedOnDisk = renameErr == nil
	}

	if updateErr := albumStore.Update(ctx, id, trimmedName, newRel, trimmedDesc); updateErr != nil {
		if renamedOnDisk {
			if backErr := RenameAlbumFolder(driveRoot, newRel, oldRel); backErr != nil {
				joined := errors.Join(updateErr, fmt.Errorf("rollback folder rename %s -> %s: %w", newRel, oldRel, backErr))
				c.notify("Album update failed and folder rollback failed — reconciliation may be needed: "+joined.Error(), components.ToastError)
				return joined
			}
		}
		c.notify("Could not update album: "+updateErr.Error(), components.ToastError)
		return fmt.Errorf("update album %d: %w", id, updateErr)
	}

	_ = c.RefreshSync(ctx)
	c.emitMediaChanged()
	c.notify("Album \""+trimmedName+"\" updated", components.ToastSuccess)
	return nil
}

// MergeAlbums reassigns member rows from sourceID to targetID in SQLite only;
// media files remain in place on disk.
func (c *Controller) MergeAlbums(ctx context.Context, sourceID, targetID int64) error {
	if ctx == nil {
		ctx = context.Background()
	}
	_, _, albumStore, _, _, err := c.guardWritable("merge albums")
	if err != nil {
		return err
	}
	if sourceID <= 0 || targetID <= 0 || sourceID == targetID {
		err := errors.New("choose two different albums to merge")
		c.notify(err.Error(), components.ToastWarning)
		return err
	}

	if err := albumStore.Merge(ctx, sourceID, targetID); err != nil {
		c.notify("Could not merge albums: "+err.Error(), components.ToastError)
		return fmt.Errorf("merge albums %d -> %d: %w", sourceID, targetID, err)
	}

	c.mu.Lock()
	if c.selectedAlbumID == sourceID {
		c.selectedAlbumID = targetID
		c.selectedAlbum = nil
		c.media = nil
		c.tags = make(map[int64][]domain.Tag)
		c.memberTags = make(map[int64][]string)
		c.moveTargets = make(map[int64]int64)
	}
	c.mu.Unlock()

	_ = c.RefreshSync(ctx)
	c.emitMediaChanged()
	c.notify("Albums merged (files kept in place)", components.ToastSuccess)
	return nil
}

// DeleteAlbum removes only the album row in SQLite; all media files on disk are preserved.
func (c *Controller) DeleteAlbum(ctx context.Context, id int64) error {
	if ctx == nil {
		ctx = context.Background()
	}
	_, _, albumStore, _, _, err := c.guardWritable("delete album")
	if err != nil {
		return err
	}

	if err := albumStore.Delete(ctx, id); err != nil {
		c.notify("Could not delete album: "+err.Error(), components.ToastError)
		return fmt.Errorf("delete album %d: %w", id, err)
	}

	c.mu.Lock()
	if c.selectedAlbumID == id {
		c.selectedAlbumID = 0
		c.selectedAlbum = nil
		c.media = nil
		c.tags = make(map[int64][]domain.Tag)
		c.memberTags = make(map[int64][]string)
		c.moveTargets = make(map[int64]int64)
	}
	c.mu.Unlock()

	_ = c.RefreshSync(ctx)
	c.emitMediaChanged()
	c.notify("Album deleted (files preserved on disk)", components.ToastSuccess)
	return nil
}

// RemoveMemberFromAlbum clears the media item's album assignment without touching disk files.
func (c *Controller) RemoveMemberFromAlbum(ctx context.Context, mediaID int64) error {
	if ctx == nil {
		ctx = context.Background()
	}
	_, _, _, mediaStore, _, err := c.guardWritable("remove media from album")
	if err != nil {
		return err
	}
	if mediaStore == nil {
		err := errors.New("media store not attached")
		c.notify("Could not remove item from album: "+err.Error(), components.ToastError)
		return err
	}

	if err := mediaStore.MoveToAlbum(ctx, mediaID, nil); err != nil {
		c.notify("Could not remove item from album: "+err.Error(), components.ToastError)
		return fmt.Errorf("remove media %d from album: %w", mediaID, err)
	}

	_ = c.RefreshSync(ctx)
	c.emitMediaChanged()
	c.notify("Removed item from album (file preserved)", components.ToastInfo)
	return nil
}

// MoveMediaToAlbum assigns mediaID to targetAlbumID in SQLite without touching disk files.
func (c *Controller) MoveMediaToAlbum(ctx context.Context, mediaID, targetAlbumID int64) error {
	if ctx == nil {
		ctx = context.Background()
	}
	_, _, _, mediaStore, _, err := c.guardWritable("move media to album")
	if err != nil {
		return err
	}
	if mediaStore == nil {
		err := errors.New("media store not attached")
		c.notify("Could not move item to album: "+err.Error(), components.ToastError)
		return err
	}
	if targetAlbumID <= 0 {
		err := errors.New("select a destination album")
		c.notify(err.Error(), components.ToastWarning)
		return err
	}

	target := targetAlbumID
	if err := mediaStore.MoveToAlbum(ctx, mediaID, &target); err != nil {
		c.notify("Could not move item to album: "+err.Error(), components.ToastError)
		return fmt.Errorf("move media %d to album %d: %w", mediaID, targetAlbumID, err)
	}

	_ = c.RefreshSync(ctx)
	c.emitMediaChanged()
	c.notify("Moved item to album", components.ToastSuccess)
	return nil
}

// MoveMediaBatch assigns every id in ids to targetAlbumID in SQLite
// without touching disk files: sequential moves, then one refresh and one
// notification. Best-effort per item; the first error is returned after
// the refresh so the view always reflects what actually moved.
func (c *Controller) MoveMediaBatch(ctx context.Context, ids []int64, targetAlbumID int64) error {
	if ctx == nil {
		ctx = context.Background()
	}
	_, _, _, mediaStore, _, err := c.guardWritable("move media to album")
	if err != nil {
		return err
	}
	if mediaStore == nil {
		err := errors.New("media store not attached")
		c.notify("Could not move items to album: "+err.Error(), components.ToastError)
		return err
	}
	if targetAlbumID <= 0 {
		err := errors.New("select a destination album")
		c.notify(err.Error(), components.ToastWarning)
		return err
	}

	target := targetAlbumID
	var firstErr error
	moved := 0
	for _, id := range ids {
		if err := mediaStore.MoveToAlbum(ctx, id, &target); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("move media %d to album %d: %w", id, targetAlbumID, err)
			continue
		}
		moved++
	}

	_ = c.RefreshSync(ctx)
	c.emitMediaChanged()
	switch {
	case moved == 0:
		c.notify("Could not move items to album: "+firstErr.Error(), components.ToastError)
	case moved == 1:
		c.notify("Moved item to album", components.ToastSuccess)
	default:
		c.notify(fmt.Sprintf("Moved %d items to album", moved), components.ToastSuccess)
	}
	return firstErr
}

// SaveMediaTags persists tags for mediaID and updates cached tag slices with the
// canonical casing returned by tagStore.
func (c *Controller) SaveMediaTags(ctx context.Context, mediaID int64, names []string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	_, _, _, _, tagStore, err := c.guardWritable("save tags")
	if err != nil {
		return err
	}
	if tagStore == nil {
		err := errors.New("tag store not attached")
		c.notify("Could not save tags: "+err.Error(), components.ToastError)
		return err
	}

	saved, err := tagStore.SetMediaTags(ctx, mediaID, names)
	if err != nil {
		c.notify("Could not save tags: "+err.Error(), components.ToastError)
		return fmt.Errorf("save tags for media %d: %w", mediaID, err)
	}

	canonicalNames := make([]string, len(saved))
	for i, tg := range saved {
		canonicalNames[i] = tg.Name
	}

	c.mu.Lock()
	if c.tagStore == tagStore {
		nextTags := make(map[int64][]domain.Tag, len(c.tags)+1)
		for id, list := range c.tags {
			nextTags[id] = list
		}
		nextTags[mediaID] = slices.Clone(saved)
		c.tags = nextTags

		nextMemberTags := make(map[int64][]string, len(c.memberTags)+1)
		for id, list := range c.memberTags {
			nextMemberTags[id] = list
		}
		nextMemberTags[mediaID] = canonicalNames
		c.memberTags = nextMemberTags
	}
	c.mu.Unlock()

	c.emitChange()
	c.emitMediaChanged()
	return nil
}

// SubmitCreate runs CreateAlbum off the UI thread and closes dialogs on success.
func (c *Controller) SubmitCreate() {
	c.mu.RLock()
	name := c.createName
	desc := c.createDesc
	dgen := c.dialogGen
	c.mu.RUnlock()

	c.runAsync(func(ctx context.Context) {
		if err := c.CreateAlbum(ctx, name, desc); err == nil {
			c.requestCloseDialogs(dgen)
		}
	})
}

// SubmitRename runs UpdateAlbum off the UI thread and closes dialogs on success.
func (c *Controller) SubmitRename() {
	c.mu.RLock()
	var id int64
	if c.selectedAlbum != nil {
		id = c.selectedAlbum.ID
	}
	name := c.renameName
	desc := c.renameDesc
	dgen := c.dialogGen
	c.mu.RUnlock()
	if id <= 0 {
		return
	}

	c.runAsync(func(ctx context.Context) {
		if err := c.UpdateAlbum(ctx, id, name, desc); err == nil {
			c.requestCloseDialogs(dgen)
		}
	})
}

// SubmitMerge runs MergeAlbums off the UI thread and closes dialogs on success.
func (c *Controller) SubmitMerge() {
	c.mu.RLock()
	var sourceID int64
	if c.selectedAlbum != nil {
		sourceID = c.selectedAlbum.ID
	}
	targetID := c.mergeTargetID
	dgen := c.dialogGen
	c.mu.RUnlock()
	if sourceID <= 0 {
		return
	}

	c.runAsync(func(ctx context.Context) {
		if err := c.MergeAlbums(ctx, sourceID, targetID); err == nil {
			c.requestCloseDialogs(dgen)
		}
	})
}

// SubmitDelete runs DeleteAlbum off the UI thread when confirmed and closes dialogs on success.
func (c *Controller) SubmitDelete() {
	c.mu.RLock()
	if c.isReadOnlyLocked() {
		c.mu.RUnlock()
		c.notify(readOnlyWarning, components.ToastWarning)
		return
	}
	var id int64
	if c.selectedAlbum != nil {
		id = c.selectedAlbum.ID
	}
	confirmed := c.deleteConfirmed
	dgen := c.dialogGen
	c.mu.RUnlock()
	if id <= 0 || !confirmed {
		return
	}

	c.runAsync(func(ctx context.Context) {
		if err := c.DeleteAlbum(ctx, id); err == nil {
			c.requestCloseDialogs(dgen)
		}
	})
}

// SubmitRemoveMember runs RemoveMemberFromAlbum off the UI thread.
func (c *Controller) SubmitRemoveMember(mediaID int64) {
	c.runAsync(func(ctx context.Context) {
		_ = c.RemoveMemberFromAlbum(ctx, mediaID)
	})
}

// SubmitMoveMediaBatch runs MoveMediaBatch off the UI thread.
func (c *Controller) SubmitMoveMediaBatch(ids []int64, targetAlbumID int64) {
	cloned := slices.Clone(ids)
	c.runAsync(func(ctx context.Context) {
		_ = c.MoveMediaBatch(ctx, cloned, targetAlbumID)
	})
}

// SubmitMoveMember runs MoveMediaToAlbum off the UI thread.
func (c *Controller) SubmitMoveMember(mediaID, targetAlbumID int64) {
	c.runAsync(func(ctx context.Context) {
		_ = c.MoveMediaToAlbum(ctx, mediaID, targetAlbumID)
	})
}

// SubmitSaveTags runs SaveMediaTags off the UI thread with a cloned copy of names.
func (c *Controller) SubmitSaveTags(mediaID int64, names []string) {
	cloned := slices.Clone(names)
	c.runAsync(func(ctx context.Context) {
		_ = c.SaveMediaTags(ctx, mediaID, cloned)
	})
}

func (c *Controller) runAsync(fn func(ctx context.Context)) {
	c.mu.Lock()
	baseCtx := c.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.wg.Done()
		ctx, cancel := context.WithTimeout(baseCtx, queryTimeout)
		defer cancel()
		fn(ctx)
	}()
}

func (c *Controller) guardWritable(action string) (driveRoot, albumLocation string, albumStore AlbumStore, mediaStore MediaStore, tagStore TagStore, err error) {
	c.mu.RLock()
	if c.isReadOnlyLocked() {
		c.mu.RUnlock()
		c.notify(readOnlyWarning, components.ToastWarning)
		return "", "", nil, nil, nil, fmt.Errorf("cannot %s: drive is read-only or detached", action)
	}
	driveRoot = c.drive.Path
	albumLocation = c.albumLocationLocked()
	albumStore = c.albumStore
	mediaStore = c.mediaStore
	tagStore = c.tagStore
	c.mu.RUnlock()
	return driveRoot, albumLocation, albumStore, mediaStore, tagStore, nil
}

func (c *Controller) isReadOnlyLocked() bool {
	return c.drive == nil || c.drive.ReadOnly || c.albumStore == nil
}

func (c *Controller) albumLocationLocked() string {
	loc := strings.TrimSpace(c.cfg.AlbumLocation)
	if loc == "" {
		return driveconfig.DefaultAlbumLocation
	}
	return loc
}

// requestCloseDialogs schedules dialog closure on the UI thread so background
// submit goroutines never mutate booleans bound to components.Dialog during View.
func (c *Controller) requestCloseDialogs(dgen uint64) {
	c.mu.Lock()
	current := c.dialogGen == dgen
	if current {
		c.closeDialogsPending = true
	}
	c.mu.Unlock()
	if current {
		c.emitChange()
	}
}

// applyPendingDialogClose applies any deferred async dialog close on the UI thread
// before buildDialogs reads the dialog open pointers.
func (c *Controller) applyPendingDialogClose() {
	c.mu.Lock()
	if c.closeDialogsPending {
		c.closeDialogsLocked()
	}
	c.mu.Unlock()
}

func (c *Controller) closeDialogsLocked() {
	c.dialogGen++
	c.closeDialogsPending = false
	c.createOpen = false
	c.renameOpen = false
	c.mergeOpen = false
	c.mergeSearch = ""
	c.mergeSearchSeen = ""
	c.mergeSearchApplied = ""
	c.mergeSearchGen++
	c.tagsOpen = false
	c.moveOpen = false
	c.deleteOpen = false
	c.deleteConfirmed = false
}

func (c *Controller) notify(text, toastType string) {
	c.mu.RLock()
	cb := c.OnNotify
	c.mu.RUnlock()
	if cb != nil {
		cb(text, toastType)
	}
}

func (c *Controller) emitChange() {
	c.mu.RLock()
	cb := c.OnStateChanged
	c.mu.RUnlock()
	if cb != nil {
		cb()
	}
}

func (c *Controller) emitMediaChanged() {
	c.mu.RLock()
	cb := c.OnMediaChanged
	c.mu.RUnlock()
	if cb != nil {
		cb()
	}
}
