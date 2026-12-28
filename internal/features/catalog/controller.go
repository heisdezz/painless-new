package catalog

import (
	"context"
	"errors"
	"fmt"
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
	"painless-new/internal/ui/components/paginationbar"
)

const (
	allTagsChoice   = "All tags"
	maxThumbEntries = 1024
	queryTimeout    = 15 * time.Second
	// searchDebounceDelay is how long typing must pause before the
	// catalog search filter applies and reloads.
	searchDebounceDelay = 300 * time.Millisecond

	kindTabAll       = 0
	kindTabImages    = 1
	kindTabVideos    = 2
	kindTabFavorites = 3
)

var sortChoices = []string{"Date", "Added", "Name", "Size"}

// Controller retains portable catalog screen state, runs SQLite catalog queries
// and thumbnail decoding off the UI thread, and exposes UI callbacks.
// View builders read Snapshot() without performing disk, DB, or ffmpeg I/O.
type Controller struct {
	mu        sync.RWMutex
	drive     *domain.DriveInfo
	db        *storage.DB
	mediaRepo *storage.MediaRepo
	tagRepo   *storage.TagRepo
	config    driveconfig.Settings

	thumbs   *ThumbService
	gen      uint64
	thumbGen uint64
	wg       sync.WaitGroup

	// Data snapshot fields (guarded by mu)
	items            []domain.MediaItem
	total            int64
	totalAll         int64
	page             int
	pageSize         int
	tags             []domain.Tag
	loading          bool
	loadErr          string
	thumbImages      map[int64]ui.ImageSource
	thumbState       map[int64]mediacard.ThumbState
	videoWarned      bool
	prunePending     bool
	scrollTopPending bool

	// Retained widget/filter state (UI thread owns control mutations; never copy gridState after first use)
	gridState       components.GridState
	selection       ui.Selection[any]
	cursor          int
	search          string // TextBox draft (UI thread)
	appliedSearch   string // debounced term actually used in queries
	searchSeen      string // last draft the debounce was scheduled for
	searchGen       uint64
	kindTab         int
	tagChoice       string
	sortChoice      string
	asc             bool
	appliedSig      string
	pageSizeChoice  int
	appliedPageSize int

	// Callbacks wired by internal/app
	OnNotify       func(text, toastType string)
	OnStateChanged func()
	OnMediaChanged func()
	OnOpen         func(item domain.MediaItem, items []domain.MediaItem)
	OnDiscover     func()
}

// Snapshot is an immutable view of catalog controller state for rendering and tests.
type Snapshot struct {
	Drive       *domain.DriveInfo
	ReadOnly    bool
	LoadThumbs  bool
	Items       []domain.MediaItem
	Tags        []domain.Tag
	Total       int64
	TotalAll    int64
	Page        int
	PageSize    int
	TotalPages  int
	Loading     bool
	LoadErr     string
	SelectedIDs []int64
	HasFilters  bool
}

// NewController constructs an idle catalog controller with default filters and
// grid selection wired to item IDs.
func NewController() *Controller {
	c := &Controller{
		config:          driveconfig.Defaults(),
		page:            1,
		pageSize:        paginationbar.DefaultPageSize,
		thumbImages:     make(map[int64]ui.ImageSource),
		thumbState:      make(map[int64]mediacard.ThumbState),
		cursor:          -1,
		tagChoice:       allTagsChoice,
		sortChoice:      "Date",
		pageSizeChoice:  paginationbar.DefaultPageSize,
		appliedPageSize: paginationbar.DefaultPageSize,
	}
	c.gridState.Selected = &c.cursor
	c.gridState.Selection = &c.selection
	c.gridState.Key = func(i int) any {
		c.mu.RLock()
		defer c.mu.RUnlock()
		if i >= 0 && i < len(c.items) {
			return c.items[i].ID
		}
		return i
	}
	c.gridState.Label = func(i int) string {
		c.mu.RLock()
		defer c.mu.RUnlock()
		if i >= 0 && i < len(c.items) {
			return c.items[i].Name()
		}
		return ""
	}
	// Double-click / Enter activation is an intentional slice-4 deviation from
	// single-click opening so single click selects tiles for batch actions (SC-008).
	c.gridState.OnSubmit = func(i int) {
		c.openAt(i)
	}
	return c
}

// Attach binds a drive, catalog database, and per-drive configuration.
// Any prior queries and thumbnail workers are canceled and joined before resetting state.
func (c *Controller) Attach(drive *domain.DriveInfo, db *storage.DB, cfg driveconfig.Settings) {
	c.CancelAndWait()

	c.mu.Lock()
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

	c.items = nil
	c.total = 0
	c.totalAll = 0
	c.page = 1
	c.pageSize = paginationbar.DefaultPageSize
	c.tags = nil
	c.loading = false
	c.loadErr = ""
	clear(c.thumbImages)
	clear(c.thumbState)
	c.videoWarned = false
	c.prunePending = false
	c.scrollTopPending = false

	c.selection.Clear()
	c.cursor = -1
	c.search = ""
	c.appliedSearch = ""
	c.searchSeen = ""
	c.searchGen++
	c.kindTab = kindTabAll
	c.tagChoice = allTagsChoice
	c.sortChoice = sortChoiceFromConfig(cfg.DefaultSort)
	c.asc = strings.EqualFold(cfg.DefaultSortOrder, "asc")
	c.pageSizeChoice = paginationbar.DefaultPageSize
	c.appliedPageSize = paginationbar.DefaultPageSize
	_, sig := c.filterQueryLocked()
	c.appliedSig = sig

	c.gen++
	c.thumbGen++
	if drive != nil {
		c.thumbs = NewThumbService(drive.Path)
	} else {
		c.thumbs = nil
	}
	hasDB := db != nil
	c.mu.Unlock()

	if hasDB {
		c.Reload()
		return
	}
	c.emitChange()
}

// CancelAndWait invalidates in-flight results, closes the active ThumbService,
// and waits for all background goroutines owned by this controller to exit.
func (c *Controller) CancelAndWait() {
	c.mu.Lock()
	c.gen++
	c.thumbGen++
	c.searchGen++
	ts := c.thumbs
	c.thumbs = nil
	c.mu.Unlock()

	if ts != nil {
		ts.Close()
	}
	c.wg.Wait()
}

// Refresh reloads the catalog query using the current filter and sort state.
func (c *Controller) Refresh() {
	c.Reload()
}

// Throttler returns the active thumbnail service throttler, or nil when detached.
func (c *Controller) Throttler() *Throttler {
	c.mu.RLock()
	ts := c.thumbs
	c.mu.RUnlock()
	if ts == nil {
		return nil
	}
	return ts.Throttler()
}

// GetThumbnail returns encoded thumbnail bytes for item using the active
// ThumbService (checking memory cache, disk cache, and generating on demand).
func (c *Controller) GetThumbnail(ctx context.Context, item domain.MediaItem) ([]byte, error) {
	c.mu.RLock()
	ts := c.thumbs
	c.mu.RUnlock()
	if ts == nil {
		return nil, ErrNoHash
	}
	return ts.Get(ctx, item)
}

// Snapshot returns an immutable copy of controller state for UI rendering and tests.
func (c *Controller) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()

	var drv *domain.DriveInfo
	if c.drive != nil {
		cp := *c.drive
		drv = &cp
	}
	pageSize := c.pageSize
	if pageSize <= 0 {
		pageSize = paginationbar.DefaultPageSize
	}
	totalPages := paginationbar.TotalPages(c.total, pageSize)
	page := paginationbar.ClampPage(c.page, c.total, pageSize)
	return Snapshot{
		Drive:       drv,
		ReadOnly:    c.isReadOnlyLocked(),
		LoadThumbs:  c.config.LoadThumbs,
		Items:       slices.Clone(c.items),
		Tags:        slices.Clone(c.tags),
		Total:       c.total,
		TotalAll:    c.totalAll,
		Page:        page,
		PageSize:    pageSize,
		TotalPages:  totalPages,
		Loading:     c.loading,
		LoadErr:     c.loadErr,
		SelectedIDs: c.selectedIDsForItemsLocked(),
		HasFilters:  c.hasFiltersLocked(),
	}
}

// Reload starts a generation-guarded asynchronous query for media items and tags.
func (c *Controller) Reload() {
	c.mu.Lock()
	if c.db == nil || c.mediaRepo == nil {
		c.loading = false
		c.mu.Unlock()
		return
	}
	mediaRepo := c.mediaRepo
	tagRepo := c.tagRepo
	query, sig := c.filterQueryLocked()
	page := max(1, c.page)
	c.gen++
	gen := c.gen
	c.loading = true
	c.loadErr = ""
	c.appliedSig = sig
	c.wg.Add(1)
	c.mu.Unlock()

	c.emitChange()
	go func() {
		defer c.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
		defer cancel()

		items, total, err := mediaRepo.CatalogList(ctx, query)
		if err == nil {
			totalPages := paginationbar.TotalPages(total, query.Limit)
			if page > totalPages {
				page = totalPages
				query.Offset = paginationbar.Offset(page, query.Limit)
				items, total, err = mediaRepo.CatalogList(ctx, query)
			}
		}
		var totalAll int64
		if err == nil {
			totalAll, err = mediaRepo.Count(ctx)
		}
		var tags []domain.Tag
		if err == nil && tagRepo != nil {
			tags, _ = tagRepo.List(ctx)
		}

		c.mu.Lock()
		if c.gen != gen {
			c.mu.Unlock()
			return
		}
		c.loading = false
		if err != nil {
			c.loadErr = err.Error()
			c.mu.Unlock()
			c.emitChange()
			return
		}
		c.items = items
		c.total = total
		c.totalAll = totalAll
		c.page = page
		c.tags = tags
		c.loadErr = ""
		// Defer mutation of ui.Selection/cursor to the UI thread in syncSelection()
		// so background reloads never race with GridView traversal.
		c.prunePending = true
		c.mu.Unlock()
		c.emitChange()
	}()
}

// ClearFilters resets search, kind tab, and tag filter while keeping sort order,
// then reloads the catalog.
func (c *Controller) ClearFilters() {
	c.mu.Lock()
	c.search = ""
	c.appliedSearch = ""
	c.searchSeen = ""
	c.searchGen++
	c.kindTab = kindTabAll
	c.tagChoice = allTagsChoice
	c.page = 1
	c.scrollTopPending = true
	c.mu.Unlock()
	c.Reload()
}

// SetPage navigates to the given 1-based page clamped to the current total and page size.
func (c *Controller) SetPage(page int) {
	c.mu.Lock()
	pageSize := c.pageSize
	if pageSize <= 0 {
		pageSize = paginationbar.DefaultPageSize
	}
	target := paginationbar.ClampPage(page, c.total, pageSize)
	if target == c.page {
		c.mu.Unlock()
		return
	}
	c.page = target
	c.scrollTopPending = true
	c.prunePending = true
	c.mu.Unlock()
	c.Reload()
}

// NextPage advances to the next catalog page if one exists.
func (c *Controller) NextPage() {
	c.mu.RLock()
	next := c.page + 1
	c.mu.RUnlock()
	c.SetPage(next)
}

// PrevPage moves back to the previous catalog page if one exists.
func (c *Controller) PrevPage() {
	c.mu.RLock()
	prev := c.page - 1
	c.mu.RUnlock()
	c.SetPage(prev)
}

// SetPageSize updates the catalog page size, resets to page 1, and reloads.
func (c *Controller) SetPageSize(size int) {
	if size <= 0 {
		return
	}
	c.mu.Lock()
	if size == c.pageSize && size == c.pageSizeChoice && size == c.appliedPageSize {
		c.mu.Unlock()
		return
	}
	c.pageSize = size
	c.pageSizeChoice = size
	c.appliedPageSize = size
	c.page = 1
	c.scrollTopPending = true
	c.prunePending = true
	c.mu.Unlock()
	c.Reload()
}

// ClearSelection empties the current tile selection and resets the keyboard cursor.
func (c *Controller) ClearSelection() {
	c.selection.Clear()
	c.cursor = -1
	c.emitChange()
}

// ToggleFavoriteSelected toggles is_favorite for all selected items off the UI thread.
// Read-only drives emit a warning notification and perform no write.
func (c *Controller) ToggleFavoriteSelected() {
	c.mu.RLock()
	readOnly := c.isReadOnlyLocked()
	mediaRepo := c.mediaRepo
	ids := c.selectedIDsForItemsLocked()
	items := slices.Clone(c.items)
	gen := c.gen
	inFavoritesTab := c.kindTab == kindTabFavorites
	c.mu.RUnlock()

	if len(ids) == 0 {
		return
	}
	if readOnly || mediaRepo == nil {
		c.notify("Drive is read-only — favorites cannot be changed", components.ToastWarning)
		return
	}

	target := !allSelectedFavorited(items, ids)
	idSet := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		idSet[id] = struct{}{}
	}

	c.mu.Lock()
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
		defer cancel()

		if err := mediaRepo.SetFavoriteBatch(ctx, ids, target); err != nil {
			c.notify("Could not update favorites: "+err.Error(), components.ToastError)
			return
		}

		var needReload bool
		c.mu.Lock()
		if c.gen == gen {
			for i := range c.items {
				if _, ok := idSet[c.items[i].ID]; ok {
					c.items[i].IsFavorite = target
				}
			}
			needReload = inFavoritesTab
		}
		c.mu.Unlock()

		if needReload {
			c.Reload()
			return
		}
		c.emitChange()
	}()
}

// syncSelection applies deferred selection pruning, cursor clamping, and scroll-to-top on the UI thread.
func (c *Controller) syncSelection() {
	c.mu.Lock()
	scrollTop := c.scrollTopPending
	c.scrollTopPending = false
	if !c.prunePending {
		c.mu.Unlock()
		if scrollTop {
			c.gridState.ScrollTo(0, ui.Start)
		}
		return
	}
	present := make(map[int64]struct{}, len(c.items))
	for _, item := range c.items {
		present[item.ID] = struct{}{}
	}
	itemCount := len(c.items)
	c.prunePending = false
	c.mu.Unlock()

	var removeKeys []any
	for key := range c.selection.All() {
		id, ok := key.(int64)
		if !ok {
			removeKeys = append(removeKeys, key)
			continue
		}
		if _, exists := present[id]; !exists {
			removeKeys = append(removeKeys, key)
		}
	}
	for _, key := range removeKeys {
		c.selection.Remove(key)
	}
	if itemCount == 0 {
		c.cursor = -1
	} else if c.cursor >= itemCount {
		c.cursor = itemCount - 1
	}
	if scrollTop {
		c.gridState.ScrollTo(0, ui.Start)
	}
}

// scheduleSearchDebounce notices a new search draft (called from View via
// checkFilterChange, UI thread) and, after a pause with no further edits,
// applies it and requests a redraw — which then reloads via the normal
// sig-diff path. Superseded timers are generation-guarded.
func (c *Controller) scheduleSearchDebounce() {
	c.mu.Lock()
	if c.search == c.searchSeen {
		c.mu.Unlock()
		return
	}
	c.searchSeen = c.search
	c.searchGen++
	gen := c.searchGen
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.wg.Done()
		time.Sleep(searchDebounceDelay)
		c.mu.Lock()
		current := c.searchGen == gen
		if current {
			c.appliedSearch = c.search
		}
		c.mu.Unlock()
		if current {
			c.emitChange()
		}
	}()
}

func (c *Controller) checkFilterChange() {
	c.scheduleSearchDebounce()
	c.mu.Lock()
	_, sig := c.filterQueryLocked()
	filterChanged := sig != c.appliedSig
	sizeChanged := c.pageSizeChoice > 0 && c.pageSizeChoice != c.appliedPageSize
	if !filterChanged && !sizeChanged {
		c.mu.Unlock()
		return
	}
	if sizeChanged {
		c.pageSize = c.pageSizeChoice
		c.appliedPageSize = c.pageSizeChoice
	}
	c.page = 1
	c.scrollTopPending = true
	c.mu.Unlock()
	c.Reload()
}

// ThumbFor returns the thumbnail image/state for item, starting an
// off-thread load on first request. Exported so other features (Albums
// grid cards) share this controller's ThumbService instead of running a
// second thumbnail pipeline against the same drive.
func (c *Controller) ThumbFor(item domain.MediaItem) (ui.ImageSource, mediacard.ThumbState) {
	c.requestThumb(item)
	return c.thumbFor(item)
}

func (c *Controller) thumbFor(item domain.MediaItem) (ui.ImageSource, mediacard.ThumbState) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.thumbImages[item.ID], c.thumbState[item.ID]
}

// requestThumb starts non-blocking off-thread thumbnail loading and decoding.
// It never emits state changes synchronously because it is invoked from GridView build passes.
func (c *Controller) requestThumb(item domain.MediaItem) {
	c.mu.Lock()
	if !c.config.LoadThumbs || c.thumbs == nil || item.FileHash == "" {
		c.mu.Unlock()
		return
	}
	if state := c.thumbState[item.ID]; state == mediacard.ThumbPending || state == mediacard.ThumbReady || state == mediacard.ThumbFailed {
		c.mu.Unlock()
		return
	}
	if len(c.thumbImages) > maxThumbEntries {
		clear(c.thumbImages)
		clear(c.thumbState)
	}
	c.thumbState[item.ID] = mediacard.ThumbPending
	ts := c.thumbs
	tgen := c.thumbGen
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.wg.Done()
		encoded, err := ts.Get(context.Background(), item)
		var img ui.ImageSource
		var decodeErr error
		if err == nil && len(encoded) > 0 {
			img, decodeErr = ui.DecodeImage(encoded)
		}

		var warnNoFFmpeg bool
		c.mu.Lock()
		if c.thumbGen != tgen {
			c.mu.Unlock()
			return
		}
		if err == nil && decodeErr == nil && img != nil {
			c.thumbImages[item.ID] = img
			c.thumbState[item.ID] = mediacard.ThumbReady
		} else {
			c.thumbState[item.ID] = mediacard.ThumbFailed
			if errors.Is(err, ErrNoFFmpeg) && item.Kind() == domain.MediaKindVideo && !c.videoWarned {
				c.videoWarned = true
				warnNoFFmpeg = true
			}
		}
		c.mu.Unlock()

		if warnNoFFmpeg {
			c.notify("ffmpeg is not available — video thumbnails are disabled", components.ToastWarning)
		}
		c.emitChange()
	}()
}

func (c *Controller) openAt(i int) {
	c.mu.RLock()
	if i < 0 || i >= len(c.items) || c.OnOpen == nil {
		c.mu.RUnlock()
		return
	}
	item := c.items[i]
	items := slices.Clone(c.items)
	onOpen := c.OnOpen
	c.mu.RUnlock()
	onOpen(item, items)
}

func (c *Controller) isSelected(id int64) bool {
	return c.selection.Has(id)
}

func (c *Controller) isReadOnlyLocked() bool {
	return c.drive == nil || c.drive.ReadOnly || c.db == nil
}

func (c *Controller) hasFiltersLocked() bool {
	return strings.TrimSpace(c.search) != "" ||
		c.kindTab != kindTabAll ||
		(c.tagChoice != "" && c.tagChoice != allTagsChoice)
}

func (c *Controller) selectedIDsLocked() []int64 {
	if c.selection.Len() == 0 {
		return nil
	}
	ids := make([]int64, 0, c.selection.Len())
	for key := range c.selection.All() {
		if id, ok := key.(int64); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

func (c *Controller) selectedIDsForItemsLocked() []int64 {
	raw := c.selectedIDsLocked()
	if len(raw) == 0 || len(c.items) == 0 {
		return nil
	}
	present := make(map[int64]struct{}, len(c.items))
	for _, item := range c.items {
		present[item.ID] = struct{}{}
	}
	ids := make([]int64, 0, len(raw))
	for _, id := range raw {
		if _, ok := present[id]; ok {
			ids = append(ids, id)
		}
	}
	return ids
}

func (c *Controller) filterQueryLocked() (storage.CatalogQuery, string) {
	search := strings.TrimSpace(c.appliedSearch)
	filter := storage.CatalogFilterAll
	switch c.kindTab {
	case kindTabImages:
		filter = storage.CatalogFilterImages
	case kindTabVideos:
		filter = storage.CatalogFilterVideos
	case kindTabFavorites:
		filter = storage.CatalogFilterFavorites
	}

	var tagID *int64
	tagKey := ""
	if c.tagChoice != "" && c.tagChoice != allTagsChoice {
		for _, tg := range c.tags {
			if tg.Name == c.tagChoice {
				id := tg.ID
				tagID = &id
				tagKey = fmt.Sprintf("%d", id)
				break
			}
		}
	}

	sortKey := sortKeyFromChoice(c.sortChoice)
	page := max(1, c.page)
	pageSize := c.pageSize
	if pageSize <= 0 {
		pageSize = paginationbar.DefaultPageSize
	}
	query := storage.CatalogQuery{
		Search: search,
		Filter: filter,
		TagID:  tagID,
		Sort:   sortKey,
		Asc:    c.asc,
		Limit:  pageSize,
		Offset: paginationbar.Offset(page, pageSize),
	}
	sig := fmt.Sprintf("%q|%d|%s|%s|%t", search, filter, tagKey, sortKey, c.asc)
	return query, sig
}

func (c *Controller) notify(text, toastType string) {
	if c.OnNotify != nil {
		c.OnNotify(text, toastType)
	}
}

func (c *Controller) emitChange() {
	if c.OnStateChanged != nil {
		c.OnStateChanged()
	}
}

func sortChoiceFromConfig(sortKey string) string {
	switch strings.ToLower(strings.TrimSpace(sortKey)) {
	case "date":
		return "Date"
	case "added":
		return "Added"
	case "name":
		return "Name"
	case "size":
		return "Size"
	default:
		return "Date"
	}
}

func sortKeyFromChoice(choice string) string {
	switch choice {
	case "Added":
		return "added"
	case "Name":
		return "name"
	case "Size":
		return "size"
	default:
		return "date"
	}
}

func allSelectedFavorited(items []domain.MediaItem, selectedIDs []int64) bool {
	if len(selectedIDs) == 0 {
		return false
	}
	selected := make(map[int64]struct{}, len(selectedIDs))
	for _, id := range selectedIDs {
		selected[id] = struct{}{}
	}
	matched := 0
	for _, item := range items {
		if _, ok := selected[item.ID]; !ok {
			continue
		}
		matched++
		if !item.IsFavorite {
			return false
		}
	}
	return matched > 0
}
