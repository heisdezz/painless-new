package discover

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/storage"
)

// Controller retains Discover screen state, coordinates off-thread scans,
// staging execution, rollback, duplicate comparison images, and UI callbacks.
// View builders read Snapshot() without performing disk or DB I/O.
type Controller struct {
	mu           sync.RWMutex
	drive        *domain.DriveInfo
	db           *storage.DB
	mediaRepo    *storage.MediaRepo
	albumRepo    *storage.AlbumRepo
	config       driveconfig.Settings
	catalogCount int64

	scanner *Scanner
	staging *StagingEngine
	scanCtx context.Context
	scanCan context.CancelFunc
	wg      sync.WaitGroup

	// Retained form & progress state
	progress       ScanProgress
	execRunning    bool
	execDone       int
	execTotal      int
	lastReport     *domain.ExecutionReport
	albumInput     string
	ignoreInput    string
	scanSubfolder  string
	batchAlbumName string
	hasJournal     bool

	// Retained Onevra widget states (never copied after first use)
	tableState      components.TableVirtualizedState
	tableSelected   int
	confirmOpen     bool
	deleteConfirmed bool
	rollbackOpen    bool
	rollbackConfirm bool

	// Duplicate ImageCompare modal state
	compareOpen    bool
	comparePos     float32
	compareTarget  *domain.StagedOperation
	compareSrcImg  ui.ImageSource
	compareDupImg  ui.ImageSource
	compareLoadErr string
	compareLoading bool

	// Native picker hooks (wired by internal/app.Open to mygo.Dialog.Open).
	// Always invoked in a background goroutine so the UI thread never blocks.
	DirectoryPicker  func(title, defaultPath string) (string, error)
	IgnorePathPicker func(title, defaultPath string, directory bool) ([]string, error)

	// Callbacks wired by internal/app
	OnNotify               func(text, toastType string)
	OnStateChanged         func()
	OnMediaChanged         func()
	OnConfigSaved          func(driveconfig.Settings)
	OnAlbumLocationChanged func(driveconfig.Settings) error
}

// NewController constructs an idle Discover controller.
func NewController() *Controller {
	c := &Controller{
		config:        driveconfig.Defaults(),
		scanner:       NewScanner(),
		staging:       NewStagingEngine(),
		progress:      ScanProgress{State: ScanIdle},
		tableSelected: -1,
		comparePos:    50,
	}
	c.tableState.List.Selected = &c.tableSelected
	c.tableState.List.Key = func(row int) any {
		ops := c.staging.List()
		if row >= 0 && row < len(ops) {
			return ops[row].ID
		}
		return row
	}
	return c
}

// Attach binds an active drive, catalog, and config to this controller.
// Cancels and waits for any prior scan/execution before swapping state.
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
	c.albumRepo = storage.NewAlbumRepo(db)
	c.config = cfg
	c.albumInput = cfg.AlbumLocation
	c.scanSubfolder = ""
	c.ignoreInput = ""
	c.batchAlbumName = ""
	c.progress = ScanProgress{State: ScanIdle}
	c.execRunning = false
	c.execDone = 0
	c.execTotal = 0
	c.lastReport = nil
	c.confirmOpen = false
	c.deleteConfirmed = false
	c.rollbackOpen = false
	c.rollbackConfirm = false
	c.compareOpen = false
	c.compareTarget = nil
	c.compareSrcImg = nil
	c.compareDupImg = nil
	c.compareLoadErr = ""
	c.compareLoading = false
	c.staging = NewStagingEngine()
	c.scanner = NewScanner()
	c.catalogCount = 0
	c.hasJournal = false
	c.mu.Unlock()

	if drive != nil {
		_ = c.staging.LoadJournal(drive.Path)
		c.mu.Lock()
		c.hasJournal = len(c.staging.Journal()) > 0
		repo := c.mediaRepo
		c.mu.Unlock()
		if repo != nil {
			c.wg.Add(1)
			go func() {
				defer c.wg.Done()
				c.refreshCatalogCount()
				c.emitChange()
			}()
		}
	}
	c.emitChange()
}

// CancelAndWait cancels any running scan or consolidation and waits for exit.
func (c *Controller) CancelAndWait() {
	c.mu.Lock()
	cancel := c.scanCan
	sc := c.scanner
	c.mu.Unlock()

	if sc != nil {
		sc.Stop()
	}
	if cancel != nil {
		cancel()
	}
	c.wg.Wait()
}

func (c *Controller) refreshCatalogCount() {
	c.mu.RLock()
	repo := c.mediaRepo
	c.mu.RUnlock()
	if repo == nil {
		return
	}
	n, err := repo.Count(context.Background())
	if err != nil {
		return
	}
	c.mu.Lock()
	c.catalogCount = n
	c.mu.Unlock()
}

// Snapshot returns an immutable copy of Discover state for UI rendering.
type Snapshot struct {
	Drive          *domain.DriveInfo
	Config         driveconfig.Settings
	CatalogCount   int64
	Progress       ScanProgress
	Ops            []domain.StagedOperation
	PendingCount   int
	DeleteCount    int
	DuplicateCount int
	ExecRunning    bool
	ExecDone       int
	ExecTotal      int
	LastReport     *domain.ExecutionReport
	HasJournal     bool
	ReadOnly       bool
}

// Snapshot returns a race-free snapshot of Discover state.
func (c *Controller) Snapshot() Snapshot {
	c.mu.RLock()
	var drv *domain.DriveInfo
	if c.drive != nil {
		cp := *c.drive
		drv = &cp
	}
	cfg := c.config
	cfg.IgnorePatterns = slices.Clone(cfg.IgnorePatterns)
	prog := c.progress
	if c.scanner != nil {
		live := c.scanner.Status()
		if live.State != ScanIdle || prog.State == ScanIdle {
			prog.State = live.State
			prog.CurrentPath = live.CurrentPath
			prog.CheckedFiles = live.CheckedFiles
			prog.Discovered = live.Discovered
			prog.Inserted = live.Inserted
			prog.Duplicates = live.Duplicates
			prog.Errors = live.Errors
			prog.Elapsed = live.Elapsed
			prog.LastError = live.LastError
		}
	}
	var report *domain.ExecutionReport
	if c.lastReport != nil {
		r := *c.lastReport
		report = &r
	}
	snap := Snapshot{
		Drive:        drv,
		Config:       cfg,
		CatalogCount: c.catalogCount,
		Progress:     prog,
		ExecRunning:  c.execRunning,
		ExecDone:     c.execDone,
		ExecTotal:    c.execTotal,
		LastReport:   report,
		HasJournal:   c.hasJournal,
		ReadOnly:     drv == nil || drv.ReadOnly || c.db == nil,
	}
	c.mu.RUnlock()

	ops := c.staging.List()
	snap.Ops = ops
	for _, op := range ops {
		if op.Status == domain.StagedStatusPending {
			snap.PendingCount++
			if op.Action == domain.StagedActionDelete {
				snap.DeleteCount++
			}
		}
		if op.IsDuplicate {
			snap.DuplicateCount++
		}
	}
	return snap
}

// StartScan begins an asynchronous scan (drive root or album folder).
func (c *Controller) StartScan(includeAlbums bool) {
	c.mu.Lock()
	if c.drive == nil || c.db == nil || c.drive.ReadOnly {
		c.mu.Unlock()
		c.notify("Connect a writable drive before scanning", components.ToastWarning)
		return
	}
	if c.scanner.Status().State == ScanRunning || c.scanner.Status().State == ScanPaused {
		c.mu.Unlock()
		return
	}
	driveRoot := c.drive.Path
	albumsDir := c.config.AlbumLocation
	ignore := slices.Clone(c.config.IgnorePatterns)
	subfolder := strings.TrimSpace(c.scanSubfolder)
	scanRoot := driveRoot
	if includeAlbums {
		scanRoot = c.config.AlbumDir(driveRoot)
	} else if subfolder != "" {
		scanRoot = subfolder
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.scanCtx = ctx
	c.scanCan = cancel
	c.lastReport = nil
	mediaRepo := c.mediaRepo
	albumRepo := c.albumRepo
	sc := c.scanner
	c.wg.Add(1)
	c.mu.Unlock()

	c.emitChange()
	go func() {
		defer c.wg.Done()
		defer cancel()
		final, err := sc.Scan(ctx, ScanConfig{
			DriveRoot:      driveRoot,
			ScanRoot:       scanRoot,
			AlbumsRelDir:   albumsDir,
			IncludeAlbums:  includeAlbums,
			IgnorePatterns: ignore,
			Media:          mediaRepo,
			Albums:         albumRepo,
			OnProgress: func(p ScanProgress) {
				c.mu.Lock()
				c.progress = p
				c.mu.Unlock()
				c.emitChange()
			},
		})
		// Stage newly inserted items and duplicates for review.
		for _, it := range final.NewItems {
			c.staging.Stage(domain.StagedOperation{
				MediaID:       it.ID,
				FileHash:      it.FileHash,
				SourceRelPath: it.CurrentRelativePath,
				Action:        domain.StagedActionMove,
				Status:        domain.StagedStatusPending,
				FileSize:      it.FileSize,
				MIMEType:      it.MIMEType,
			})
		}
		for _, dup := range final.DuplicateItems {
			c.staging.Stage(domain.StagedOperation{
				ID:               "dup:" + dup.SourceRelPath,
				FileHash:         dup.FileHash,
				SourceRelPath:    dup.SourceRelPath,
				Action:           domain.StagedActionIgnore,
				Status:           domain.StagedStatusPending,
				IsDuplicate:      true,
				DuplicateRelPath: dup.ExistingRelPath,
				FileSize:         dup.FileSize,
				MIMEType:         dup.MIMEType,
			})
		}
		c.refreshCatalogCount()
		c.mu.Lock()
		c.progress = final
		c.mu.Unlock()

		if err != nil {
			c.notify("Scan failed: "+err.Error(), components.ToastError)
		} else if final.State == ScanCanceled {
			c.notify("Scan canceled", components.ToastInfo)
		} else {
			c.notify(fmt.Sprintf("Scan complete: %d new, %d duplicates", final.Inserted, final.Duplicates), components.ToastSuccess)
			if c.OnMediaChanged != nil && final.Inserted > 0 {
				c.OnMediaChanged()
			}
		}
		c.emitChange()
	}()
}

// PauseOrResume toggles between paused and running scan states.
func (c *Controller) PauseOrResume() {
	switch c.scanner.Status().State {
	case ScanRunning:
		c.scanner.Pause()
	case ScanPaused:
		c.scanner.Resume()
	}
	c.emitChange()
}

// StopScan stops an active scan.
func (c *Controller) StopScan() {
	c.scanner.Stop()
	c.emitChange()
}

// SaveAlbumLocation validates and persists album_location to the drive's settings.json.
// When OnAlbumLocationChanged is wired, it owns persisting cfg and reopening the
// active library session against the chosen directory (loading an existing DB or
// creating an empty one there).
func (c *Controller) SaveAlbumLocation() {
	c.mu.Lock()
	if c.drive == nil || c.drive.ReadOnly {
		c.mu.Unlock()
		return
	}
	raw := strings.TrimSpace(c.albumInput)
	if raw == "" {
		raw = driveconfig.DefaultAlbumLocation
	} else {
		rel, err := relativeInDrive(c.drive.Path, raw)
		if err != nil {
			c.mu.Unlock()
			c.notify("Album folder must stay inside the active drive", components.ToastWarning)
			return
		}
		if rel == "" {
			c.mu.Unlock()
			c.notify("Choose a subfolder for albums rather than the drive root", components.ToastWarning)
			return
		}
		raw = rel
	}
	cfg := c.config
	cfg.AlbumLocation = raw
	drivePath := c.drive.Path
	onChanged := c.OnAlbumLocationChanged
	c.mu.Unlock()

	if onChanged != nil {
		if err := onChanged(cfg); err != nil {
			c.mu.Lock()
			c.albumInput = c.config.AlbumLocation
			c.mu.Unlock()
			c.emitChange()
		}
		return
	}

	if err := driveconfig.Save(drivePath, cfg); err != nil {
		c.notify("Could not save album folder: "+err.Error(), components.ToastError)
		return
	}
	c.mu.Lock()
	c.config = cfg
	c.albumInput = cfg.AlbumLocation
	c.mu.Unlock()
	if c.OnConfigSaved != nil {
		c.OnConfigSaved(cfg)
	}
	c.notify("Album folder saved", components.ToastSuccess)
	c.emitChange()
}

// ToggleIgnorePreset adds or removes a quick ignore preset and persists it.
func (c *Controller) ToggleIgnorePreset(preset string) {
	c.mu.RLock()
	cfg := c.config
	c.mu.RUnlock()

	idx := slices.IndexFunc(cfg.IgnorePatterns, func(s string) bool {
		return strings.EqualFold(strings.TrimSpace(s), preset)
	})
	if idx >= 0 {
		cfg.IgnorePatterns = slices.Delete(cfg.IgnorePatterns, idx, idx+1)
	} else {
		cfg.IgnorePatterns = append(cfg.IgnorePatterns, preset)
	}
	c.saveIgnorePatterns(cfg.IgnorePatterns)
}

// AddCustomIgnore appends ignoreInput to ignore_patterns and persists it.
func (c *Controller) AddCustomIgnore() {
	c.mu.Lock()
	raw := strings.TrimSpace(c.ignoreInput)
	if raw == "" {
		c.mu.Unlock()
		return
	}
	patterns := slices.Clone(c.config.IgnorePatterns)
	c.ignoreInput = ""
	c.mu.Unlock()

	for _, existing := range patterns {
		if strings.EqualFold(strings.TrimSpace(existing), raw) {
			c.emitChange()
			return
		}
	}
	patterns = append(patterns, raw)
	c.saveIgnorePatterns(patterns)
}

// ResetIgnorePatterns clears custom ignore rules (protected defaults remain active).
func (c *Controller) ResetIgnorePatterns() {
	c.saveIgnorePatterns([]string{})
}

// RemoveIgnorePattern removes a single custom ignore rule and persists it.
func (c *Controller) RemoveIgnorePattern(pattern string) {
	c.mu.RLock()
	patterns := slices.Clone(c.config.IgnorePatterns)
	c.mu.RUnlock()

	idx := slices.IndexFunc(patterns, func(s string) bool {
		return strings.EqualFold(strings.TrimSpace(s), strings.TrimSpace(pattern))
	})
	if idx < 0 {
		return
	}
	patterns = slices.Delete(patterns, idx, idx+1)
	c.saveIgnorePatterns(patterns)
}

// PickAlbumFolder opens the configured DirectoryPicker off the UI thread,
// validates the chosen path lies inside the active drive, and saves it.
func (c *Controller) PickAlbumFolder() {
	c.mu.RLock()
	picker := c.DirectoryPicker
	drv := c.drive
	if drv == nil || drv.ReadOnly || picker == nil {
		c.mu.RUnlock()
		if picker == nil {
			c.notify("Folder picker unavailable in this session", components.ToastWarning)
		}
		return
	}
	driveRoot := drv.Path
	defaultDir := c.config.AlbumDir(driveRoot)
	c.mu.RUnlock()

	go func() {
		picked, err := picker("Choose Album Folder", defaultDir)
		if err != nil {
			c.notify("Could not open folder picker: "+err.Error(), components.ToastError)
			return
		}
		if strings.TrimSpace(picked) == "" {
			return
		}
		rel, err := relativeInDrive(driveRoot, picked)
		if err != nil {
			c.notify("Album folder must be inside the active drive", components.ToastWarning)
			return
		}
		if rel == "" {
			c.notify("Choose a subfolder for albums rather than the drive root", components.ToastWarning)
			return
		}
		c.mu.Lock()
		c.albumInput = rel
		c.mu.Unlock()
		c.SaveAlbumLocation()
	}()
}

// PickScanSubfolder opens the configured DirectoryPicker off the UI thread and
// sets scanSubfolder to a validated drive-relative path (empty for drive root).
func (c *Controller) PickScanSubfolder() {
	c.mu.RLock()
	picker := c.DirectoryPicker
	drv := c.drive
	if drv == nil || drv.ReadOnly || picker == nil {
		c.mu.RUnlock()
		if picker == nil {
			c.notify("Folder picker unavailable in this session", components.ToastWarning)
		}
		return
	}
	driveRoot := drv.Path
	defaultDir := driveRoot
	if sub := strings.TrimSpace(c.scanSubfolder); sub != "" {
		if abs, err := ValidateScanRoot(driveRoot, sub); err == nil {
			defaultDir = abs
		}
	}
	c.mu.RUnlock()

	go func() {
		picked, err := picker("Choose Scan Subfolder", defaultDir)
		if err != nil {
			c.notify("Could not open folder picker: "+err.Error(), components.ToastError)
			return
		}
		if strings.TrimSpace(picked) == "" {
			return
		}
		rel, err := relativeInDrive(driveRoot, picked)
		if err != nil {
			c.notify("Scan subfolder must be inside the active drive", components.ToastWarning)
			return
		}
		c.mu.Lock()
		c.scanSubfolder = rel
		c.mu.Unlock()
		c.emitChange()
	}()
}

// PickIgnorePaths opens the configured IgnorePathPicker (folders or files) off
// the UI thread, validates each selection lies inside the active drive, and
// persists newly added relative paths to ignore_patterns.
func (c *Controller) PickIgnorePaths(directory bool) {
	c.mu.RLock()
	picker := c.IgnorePathPicker
	drv := c.drive
	if drv == nil || drv.ReadOnly || picker == nil {
		c.mu.RUnlock()
		if picker == nil {
			c.notify("File/folder picker unavailable in this session", components.ToastWarning)
		}
		return
	}
	driveRoot := drv.Path
	c.mu.RUnlock()

	title := "Ignore Files"
	if directory {
		title = "Ignore Folders"
	}
	go func() {
		picked, err := picker(title, driveRoot, directory)
		if err != nil {
			c.notify("Could not open picker: "+err.Error(), components.ToastError)
			return
		}
		if len(picked) == 0 {
			return
		}

		c.mu.RLock()
		patterns := slices.Clone(c.config.IgnorePatterns)
		c.mu.RUnlock()

		var added, rejected int
		for _, p := range picked {
			if strings.TrimSpace(p) == "" {
				continue
			}
			rel, err := relativeInDrive(driveRoot, p)
			if err != nil || rel == "" {
				rejected++
				continue
			}
			rule := rel
			if directory && !strings.HasSuffix(rule, "/") {
				rule += "/"
			}
			exists := slices.ContainsFunc(patterns, func(s string) bool {
				return strings.EqualFold(strings.TrimSpace(s), rule)
			})
			if !exists {
				patterns = append(patterns, rule)
				added++
			}
		}
		if rejected > 0 {
			c.notify(fmt.Sprintf("Skipped %d path(s) outside active drive", rejected), components.ToastWarning)
		}
		if added > 0 {
			c.saveIgnorePatterns(patterns)
			c.notify(fmt.Sprintf("Added %d ignore rule(s)", added), components.ToastSuccess)
		}
	}()
}

// relativeInDrive converts picked into a clean slash-separated path relative to
// driveRoot. Returns "" for the drive root itself and an error if picked lies
// outside driveRoot.
func relativeInDrive(driveRoot, picked string) (string, error) {
	abs, err := ValidateScanRoot(driveRoot, picked)
	if err != nil {
		return "", err
	}
	rootAbs, err := filepath.Abs(driveRoot)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(rootAbs, abs)
	if err != nil {
		return "", err
	}
	if rel == "." {
		return "", nil
	}
	return filepath.ToSlash(rel), nil
}

func (c *Controller) saveIgnorePatterns(patterns []string) {
	c.mu.Lock()
	if c.drive == nil || c.drive.ReadOnly {
		c.mu.Unlock()
		return
	}
	cfg := c.config
	cfg.IgnorePatterns = patterns
	drivePath := c.drive.Path
	c.mu.Unlock()

	if err := driveconfig.Save(drivePath, cfg); err != nil {
		c.notify("Could not save ignore rules: "+err.Error(), components.ToastError)
		return
	}
	c.mu.Lock()
	c.config = cfg
	c.mu.Unlock()
	if c.OnConfigSaved != nil {
		c.OnConfigSaved(cfg)
	}
	c.emitChange()
}

// ApplyBatchAlbum assigns batchAlbumName to all pending Move operations.
func (c *Controller) ApplyBatchAlbum() {
	c.mu.RLock()
	name := strings.TrimSpace(c.batchAlbumName)
	c.mu.RUnlock()
	if name == "" {
		return
	}
	for _, op := range c.staging.List() {
		if op.Status == domain.StagedStatusPending && op.Action == domain.StagedActionMove {
			c.staging.SetAlbum(op.ID, name)
		}
	}
	c.notify("Assigned album \""+name+"\" to pending moves", components.ToastInfo)
	c.emitChange()
}

// ClearStaging clears the staging queue.
func (c *Controller) ClearStaging() {
	c.staging.Clear()
	c.mu.Lock()
	c.tableSelected = -1
	c.lastReport = nil
	c.mu.Unlock()
	c.emitChange()
}

// ExecuteStaging runs all pending staged operations off the UI thread.
func (c *Controller) ExecuteStaging() {
	c.mu.Lock()
	if c.drive == nil || c.drive.ReadOnly || c.execRunning {
		c.mu.Unlock()
		return
	}
	driveRoot := c.drive.Path
	albumsDir := c.config.AlbumLocation
	mediaRepo := c.mediaRepo
	albumRepo := c.albumRepo
	c.execRunning = true
	c.execDone = 0
	c.execTotal = 0
	c.confirmOpen = false
	c.deleteConfirmed = false
	c.wg.Add(1)
	c.mu.Unlock()

	c.emitChange()
	go func() {
		defer c.wg.Done()
		report, err := c.staging.Execute(context.Background(), driveRoot, albumsDir, mediaRepo, albumRepo, func(done, total int) {
			c.mu.Lock()
			c.execDone = done
			c.execTotal = total
			c.mu.Unlock()
			c.emitChange()
		})
		c.refreshCatalogCount()
		c.mu.Lock()
		c.execRunning = false
		c.lastReport = &report
		c.hasJournal = len(c.staging.Journal()) > 0
		c.mu.Unlock()

		if err != nil {
			c.notify("Consolidation failed: "+err.Error(), components.ToastError)
		} else if report.Failed > 0 {
			c.notify(fmt.Sprintf("Executed %d, %d failed (review rows)", report.Succeeded, report.Failed), components.ToastWarning)
		} else {
			c.notify(fmt.Sprintf("Consolidated %d items (%d skipped)", report.Succeeded, report.Skipped), components.ToastSuccess)
		}
		if c.OnMediaChanged != nil && report.Succeeded > 0 {
			c.OnMediaChanged()
		}
		c.emitChange()
	}()
}

// RollbackLast reverts the persisted journal from the last consolidation run.
func (c *Controller) RollbackLast() {
	c.mu.Lock()
	if c.drive == nil || c.drive.ReadOnly || c.execRunning {
		c.mu.Unlock()
		return
	}
	driveRoot := c.drive.Path
	mediaRepo := c.mediaRepo
	c.rollbackOpen = false
	c.rollbackConfirm = false
	c.execRunning = true
	c.wg.Add(1)
	c.mu.Unlock()

	c.emitChange()
	go func() {
		defer c.wg.Done()
		reverted, errs := c.staging.Rollback(context.Background(), driveRoot, mediaRepo)
		c.refreshCatalogCount()
		c.mu.Lock()
		c.execRunning = false
		c.hasJournal = len(c.staging.Journal()) > 0
		c.mu.Unlock()
		if len(errs) > 0 {
			c.notify(fmt.Sprintf("Reverted %d, %d errors remain in journal", reverted, len(errs)), components.ToastWarning)
		} else {
			c.notify(fmt.Sprintf("Reverted %d moved files", reverted), components.ToastSuccess)
		}
		if c.OnMediaChanged != nil && reverted > 0 {
			c.OnMediaChanged()
		}
		c.emitChange()
	}()
}

// OpenCompare opens the ImageCompare dialog for op and decodes both files off-thread.
func (c *Controller) OpenCompare(op domain.StagedOperation) {
	c.mu.Lock()
	if c.drive == nil || !op.IsDuplicate || op.DuplicateRelPath == "" {
		c.mu.Unlock()
		return
	}
	driveRoot := c.drive.Path
	cp := op
	c.compareOpen = true
	c.comparePos = 50
	c.compareTarget = &cp
	c.compareSrcImg = nil
	c.compareDupImg = nil
	c.compareLoadErr = ""
	c.compareLoading = true
	c.mu.Unlock()

	c.emitChange()
	go func() {
		srcPath := filepath.Join(driveRoot, filepath.FromSlash(op.SourceRelPath))
		dupPath := filepath.Join(driveRoot, filepath.FromSlash(op.DuplicateRelPath))
		srcImg, srcErr := loadUIImage(srcPath)
		dupImg, dupErr := loadUIImage(dupPath)

		c.mu.Lock()
		if c.compareTarget != nil && c.compareTarget.ID == op.ID {
			c.compareSrcImg = srcImg
			c.compareDupImg = dupImg
			c.compareLoading = false
			if srcErr != nil || dupErr != nil {
				c.compareLoadErr = "Preview unavailable for one or both files (format unsupported or missing)."
			}
		}
		c.mu.Unlock()
		c.emitChange()
	}()
}

func loadUIImage(path string) (ui.ImageSource, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ui.DecodeImage(data)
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
