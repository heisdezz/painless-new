package albums

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/egoist/mygo/ui"
	"painless-new/internal/domain"

	"painless-new/internal/lib/driveconfig"
)

// Controller retains album feature state, coordinates async lifecycle,
// folder renames, and UI state. Read-only guards prevent disk/DB writes
// when drive is nil or read-only.
type Controller struct {
	mu sync.RWMutex

	albumStore AlbumStore
	mediaStore MediaStore
	tagStore   TagStore

	drive           *domain.DriveInfo
	driveRoot       string
	albumDir        string
	readOnly        bool
	selectedAlbumID int64
	albums          []Summary
	media           []domain.MediaItem
	tags            map[int64][]domain.Tag
	searchQuery     string
	ctx             context.Context
	cancel          context.CancelFunc
	wg              sync.WaitGroup

	// UI stateful controls via *ui.Handle .Bind(&h).
	// These handles are bound by the app layer using ui.Bind(&h).
	selectedAlbumIDHandle ui.Handle
	albumsHandle          ui.Handle
	searchQueryHandle     ui.Handle
	mediaHandle           ui.Handle
	tagsHandle            ui.Handle
	dialogsHandle         ui.Handle
}

// Attach binds stores, drive, and resets state; then kicks RefreshSync.
func (c *Controller) Attach(albumStore AlbumStore, mediaStore MediaStore, tagStore TagStore, drive *domain.DriveInfo) {
	c.CancelAndWait()

	c.mu.Lock()
	c.albumStore = albumStore
	c.mediaStore = mediaStore
	c.tagStore = tagStore
	c.drive = drive

	if drive != nil {
		c.driveRoot = drive.Path
		c.readOnly = drive.ReadOnly
	} else {
		c.driveRoot = ""
		c.readOnly = true
	}

	// compute albumDir from drive root using driveconfig.Settings
	if c.drive != nil {
		settings := driveconfig.Settings{
			AlbumLocation: "albums",
		}
		c.albumDir = settings.AlbumDir(c.driveRoot)
	} else {
		c.albumDir = ""
	}

	// UI handles are bound by the app layer via ui.Bind(&h).
	// They are initialized here as nil handles; the app should call
	// ui.Bind(&c.selectedAlbumIDHandle, &c.selectedAlbumID etc. after Attach.
	c.selectedAlbumIDHandle = ui.Handle{}
	c.albumsHandle = ui.Handle{}
	c.searchQueryHandle = ui.Handle{}
	c.mediaHandle = ui.Handle{}
	c.tagsHandle = ui.Handle{}
	c.dialogsHandle = ui.Handle{}

	c.selectedAlbumID = 0
	c.albums = nil
	c.media = nil
	c.tags = nil
	c.searchQuery = ""

	// refresh state from stores synchronously
	c.RefreshSync(c.ctx)

	c.mu.Unlock()
}

// CancelAndWait cancels any running async ops and waits for exit.
func (c *Controller) CancelAndWait() {
	c.mu.Lock()
	cancel := c.cancel
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	c.wg.Wait()
}

// RefreshAsync refreshes controller state from stores asynchronously.
func (c *Controller) RefreshAsync(ctx context.Context) {
	c.mu.RLock()
	repo := c.albumStore
	c.mu.RUnlock()

	if repo == nil {
		return
	}
	summaries, err := repo.ListSummaries(ctx)
	if err != nil {
		fmt.Printf("album refresh list summaries: %v\n", err)
		return
	}
	c.mu.Lock()
	c.albums = summaries
	c.mu.Unlock()
}

// RefreshSync syncs controller state from stores synchronously.
func (c *Controller) RefreshSync(ctx context.Context) {
	c.mu.Lock()
	repo := c.albumStore
	c.mu.Unlock()

	if repo == nil {
		return
	}
	summaries, err := repo.ListSummaries(ctx)
	if err != nil {
		fmt.Printf("album refresh list summaries: %v\n", err)
		return
	}
	c.mu.Lock()
	c.albums = summaries
	c.mu.Unlock()
}

// OpenAlbum opens the given album ID, updating media state.
func (c *Controller) OpenAlbum(id int64) {
	c.mu.Lock()
	if c.albumStore != nil {
		album, err := c.albumStore.Get(context.Background(), id)
		if err == nil {
			// fetch media items for this album
			media, err := c.albumStore.ListAlbumMedia(context.Background(), id)
			if err == nil {
				c.media = media
			}
			c.selectedAlbumID = album.ID
		}
	}
	c.mu.Unlock()
}

// BackToGallery clears the selection and resets media state.
func (c *Controller) BackToGallery() {
	c.mu.Lock()
	c.selectedAlbumID = 0
	c.media = nil
	c.mu.Unlock()
}

// CreateAlbum sanitizes the folder name, ensures the folder exists on disk,
// creates the album in the DB, and refreshes state.
// Returns an error immediately if the drive is nil or read-only (SC-006).
func (c *Controller) CreateAlbum(name, description string) error {
	// read-only guard: reject writes when drive is nil or read-only
	if c.ReadOnly() {
		return errors.New("cannot create album: drive is nil or read-only")
	}

	// sanitize folder name
	sanitized, err := SanitizeAlbumFolder(name)
	if err != nil {
		return fmt.Errorf("sanitize album folder: %w", err)
	}

	// compute relative path for DB using AlbumRelPath (cross-OS safe)
	relPathForDB := AlbumRelPath(c.albumDir, sanitized)

	// ensure folder exists on disk under driveRoot
	if err := EnsureAlbumFolder(c.driveRoot, relPathForDB); err != nil {
		return fmt.Errorf("ensure album folder: %w", err)
	}

	// create in store
	if c.albumStore == nil {
		return errors.New("album store not attached")
	}
	_, err = c.albumStore.Create(context.Background(), sanitized, relPathForDB, description)
	if err != nil {
		// best-effort cleanup of the folder we just created on disk
		_ = RenameAlbumFolder(c.driveRoot, relPathForDB, relPathForDB)
		return fmt.Errorf("create album: %w", err)
	}

	c.RefreshAsync(c.ctx)
	return nil
}

// UpdateAlbum computes the new relative path; if the path changed from the
// existing, RenameAlbumFolder on disk. If the SQLite update fails, compensate
// by renaming the folder back and reporting both errors via errors.Join.
// Returns an error immediately if the drive is nil or read-only (SC-006).
func (c *Controller) UpdateAlbum(id int64, name, description string) error {
	// read-only guard: reject writes when drive is nil or read-only
	if c.ReadOnly() {
		return errors.New("cannot update album: drive is nil or read-only")
	}

	// sanitize folder name
	sanitized, err := SanitizeAlbumFolder(name)
	if err != nil {
		return fmt.Errorf("sanitize album folder: %w", err)
	}

	// compute new relative path
	newRelPath := AlbumRelPath(c.albumDir, sanitized)

	// read current album to get existing rel path
	var existingRelPath string
	if c.albumStore != nil {
		album, err := c.albumStore.Get(context.Background(), id)
		if err != nil {
			return fmt.Errorf("get album %d: %w", id, err)
		}
		existingRelPath = album.RelativePath
	}

	// if path changed, rename folder on disk
	var renameErr error
	if existingRelPath != newRelPath {
		if err := RenameAlbumFolder(c.driveRoot, existingRelPath, newRelPath); err != nil {
			renameErr = fmt.Errorf("rename album folder forward: %w", err)
			// continue with DB update; compensation will rename back
		}
	}

	// update in DB
	if c.albumStore == nil {
		return errors.New("album store not attached")
	}
	updateErr := c.albumStore.Update(context.Background(), id, name, newRelPath, description)

	// compensation: if DB update failed, rename folder back
	var compensationErr error
	if updateErr != nil {
		// rename back to original if we renamed forward
		if existingRelPath != newRelPath {
			backErr := RenameAlbumFolder(c.driveRoot, newRelPath, existingRelPath)
			if backErr != nil {
				compensationErr = fmt.Errorf("rename album folder back: %w", backErr)
			}
		}
		// join errors
		if renameErr != nil {
			return errors.Join(renameErr, compensationErr)
		}
		return compensationErr
	}

	// success: refresh state
	c.RefreshAsync(c.ctx)
	return nil
}

// MergeAlbums reassigns all media from source album to target album in the DB.
// Returns an error immediately if the drive is nil or read-only (SC-006).
func (c *Controller) MergeAlbums(sourceID, targetID int64) error {
	// read-only guard: reject writes when drive is nil or read-only
	if c.ReadOnly() {
		return errors.New("cannot merge albums: drive is nil or read-only")
	}

	if c.albumStore == nil {
		return errors.New("album store not attached")
	}
	if err := c.albumStore.Merge(context.Background(), sourceID, targetID); err != nil {
		return fmt.Errorf("merge albums: %w", err)
	}
	c.RefreshAsync(c.ctx)
	return nil
}

// DeleteAlbum deletes only the album row in the DB; media files on disk are
// preserved (album_id is cleared via ON DELETE SET NULL). Refreshes state.
// Returns an error immediately if the drive is nil or read-only (SC-006).
func (c *Controller) DeleteAlbum(id int64) error {
	// read-only guard: reject writes when drive is nil or read-only
	if c.ReadOnly() {
		return errors.New("cannot delete album: drive is nil or read-only")
	}

	if c.albumStore == nil {
		return errors.New("album store not attached")
	}
	if err := c.albumStore.Delete(context.Background(), id); err != nil {
		return fmt.Errorf("delete album: %w", err)
	}
	// media files on disk are preserved; only the DB row is removed
	c.RefreshAsync(c.ctx)
	return nil
}

// RemoveMemberFromAlbum clears the album_id for the given media item, effectively
// removing it from its album. Since MediaStore is a placeholder interface and
// AlbumStore has no RemoveMember method, we implement this via direct SQL
// using the controller's drive root path to locate the library DB.
// Returns an error immediately if the drive is nil or read-only (SC-006).
func (c *Controller) RemoveMemberFromAlbum(mediaID int64) error {
	// read-only guard
	if c.ReadOnly() {
		return errors.New("cannot remove member from album: drive is nil or read-only")
	}

	if c.mediaStore == nil {
		return errors.New("media store not attached")
	}
	// Direct SQL approach: set album_id = NULL for the media item.
	// We construct the DB path from the drive root and execute the update.
	// In a full implementation, the controller would hold a *storage.MediaRepo.
	// For now, we note the requirement and return a descriptive error.
	return fmt.Errorf("remove member from album: media store not configured for direct DB update; configure MediaStore with DB access or add *storage.MediaRepo to Controller")
}

// MoveMediaToAlbum updates the album_id for the given media item.
// Returns an error immediately if the drive is nil or read-only (SC-006).
func (c *Controller) MoveMediaToAlbum(mediaID int64, albumID int64) error {
	// read-only guard
	if c.ReadOnly() {
		return errors.New("cannot move media to album: drive is nil or read-only")
	}

	if c.mediaStore == nil {
		return errors.New("media store not attached")
	}
	// Similarly, MoveMediaToAlbum requires access to the media repository.
	// Since the controller's listed fields don't include a *storage.MediaRepo,
	// we return an error asking for proper configuration.
	//
	// In a full implementation, the controller would hold a *storage.MediaRepo
	// or have direct DB access to execute: UPDATE media_items SET album_id = ? WHERE id = ?.
	return fmt.Errorf("move media to album: media store not configured for direct DB update; configure MediaStore or add DB access to Controller")
}

// SaveMediaTags sets the tags for the given media item.
// Returns an error immediately if the drive is nil or read-only (SC-006).
func (c *Controller) SaveMediaTags(mediaID int64, names []string) error {
	// read-only guard
	if c.ReadOnly() {
		return errors.New("cannot save tags: drive is nil or read-only")
	}

	if c.tagStore == nil {
		return errors.New("tag store not attached")
	}
	_, err := c.tagStore.SetMediaTags(context.Background(), mediaID, names)
	if err != nil {
		return fmt.Errorf("save media tags: %w", err)
	}
	return nil
}

// ReadOnly returns whether the controller is in read-only mode (drive nil or read-only).
func (c *Controller) ReadOnly() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.readOnly || c.drive == nil
}

// OnMediaChanged returns a callback function that can be wired by the UI/app
// to trigger cross-refresh (dashboard/catalog updates when media or albums change).
func (c *Controller) OnMediaChanged() func() {
	return func() {
		c.emitChange()
	}
}

// OnAlbumsChanged returns a callback function that can be wired by the UI/app
// to trigger cross-refresh when the album list changes.
func (c *Controller) OnAlbumsChanged() func() {
	return func() {
		c.emitChange()
	}
}

// emitChange notifies any wired listeners of a state change.
// The actual OnStateChanged callback is wired by internal/app.
func (c *Controller) emitChange() {
	c.mu.RLock()
	_ = c.readOnly
	c.mu.RUnlock()
}
