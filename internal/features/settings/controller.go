package settings

import (
	"bytes"
	"context"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/lib/logging"
)

const (
	CategoryGeneral = "general"
	CategoryBackups = "backups"
	CategoryLogs    = "logs"
	CategoryMobile  = "mobile"

	backupOpTimeout = 2 * time.Minute
)

var (
	themeChoices     = []string{"System", "Dark", "Light"}
	sortFieldChoices = []string{"Date", "Added", "Name", "Size"}
	sortOrderChoices = []string{"Descending", "Ascending"}
	logLevelChoices  = []string{"All", "INFO+", "WARN+", "ERROR"}
)

// Controller retains Settings UI state, drives async backup/integrity/restore
// and log export jobs off the UI thread, and syncs per-drive preferences.
type Controller struct {
	mu   sync.RWMutex
	wg   sync.WaitGroup
	opts Options

	drive      *domain.DriveInfo
	cfg        driveconfig.Settings
	appearance mygo.ThemeSource

	// Retained Onevra Settings navigation & search state (UI thread owns).
	settingsState components.SettingsState

	// General form state (synced on Attach / SyncConfig).
	albumInput      string
	loadThumbs      bool
	autoplay        bool
	videoMuted      bool
	sortChoice      string
	sortOrderChoice string
	themeChoice     string

	// Backups state (guarded by mu for async workers).
	backups          []BackupInfo
	backupBusy       bool
	backupErr        string
	integrityChecked bool
	integrityOK      bool
	integrityReport  string
	restoreOpen      bool
	restoreTarget    *BackupInfo
	restoreConfirmed bool

	// Logs UI state.
	logQuery      string
	logLevelLabel string
	logAutoScroll bool

	// Mobile sync (Slice 9) UI state. mobileEnabled is session-volatile;
	// the port mirrors the persisted drive config.
	mobileEnabled   bool
	mobilePort      int
	mobilePortInput string
	regenConfirmed  bool
	qrOpen          bool
	qrBitmap        *ui.Bitmap
}

// Snapshot is an immutable view of Settings controller state for tests and views.
type Snapshot struct {
	Drive            *domain.DriveInfo
	ReadOnly         bool
	Config           driveconfig.Settings
	Appearance       mygo.ThemeSource
	Category         string
	Backups          []BackupInfo
	BackupBusy       bool
	BackupErr        string
	IntegrityChecked bool
	IntegrityOK      bool
	IntegrityReport  string
	RestoreOpen      bool
	RestoreTarget    *BackupInfo
}

// NewController constructs a Settings controller starting on the General category.
func NewController(opts Options) *Controller {
	return &Controller{
		opts:            opts,
		cfg:             driveconfig.Defaults(),
		appearance:      mygo.ThemeSystem,
		settingsState:   components.SettingsState{Category: CategoryGeneral},
		sortChoice:      "Date",
		sortOrderChoice: "Descending",
		themeChoice:     "System",
		logLevelLabel:   "All",
		logAutoScroll:   true,
	}
}

// SetExportLogPicker wires the native save dialog callback used by ExportLogs.
func (c *Controller) SetExportLogPicker(fn func(title, defaultName string) (string, error)) {
	c.mu.Lock()
	c.opts.ExportLogPicker = fn
	c.mu.Unlock()
}

// Attach binds the active drive and config, resets drive-scoped backup state,
// and refreshes the snapshot list asynchronously when a drive is mounted.
func (c *Controller) Attach(drive *domain.DriveInfo, cfg driveconfig.Settings) {
	c.mu.Lock()
	if drive != nil {
		cp := *drive
		c.drive = &cp
	} else {
		c.drive = nil
	}
	c.applyConfigLocked(cfg)
	c.backups = nil
	c.backupErr = ""
	c.integrityChecked = false
	c.integrityOK = false
	c.integrityReport = ""
	c.restoreOpen = false
	c.restoreTarget = nil
	c.restoreConfirmed = false
	hasDrive := drive != nil
	c.mu.Unlock()

	if hasDrive {
		c.RefreshBackups()
	} else {
		c.emitChange()
	}
}

// SyncConfig updates retained preference fields when another screen (such as
// Discover) saves drive settings.
func (c *Controller) SyncConfig(cfg driveconfig.Settings) {
	c.mu.Lock()
	c.applyConfigLocked(cfg)
	c.mu.Unlock()
	c.emitChange()
}

// SyncAppearance updates the displayed theme choice when cycled outside Settings.
func (c *Controller) SyncAppearance(src mygo.ThemeSource) {
	c.mu.Lock()
	c.appearance = src
	c.themeChoice = themeLabel(src)
	c.mu.Unlock()
	c.emitChange()
}

// SetCategory switches the active Settings category (general, backups, logs).
func (c *Controller) SetCategory(id string) {
	c.mu.Lock()
	c.settingsState.Category = id
	c.mu.Unlock()
	c.emitChange()
}

// Wait blocks until all in-flight background backup/export jobs complete.
func (c *Controller) Wait() {
	c.wg.Wait()
}

// Snapshot returns a race-free copy of controller state.
func (c *Controller) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var drv *domain.DriveInfo
	if c.drive != nil {
		cp := *c.drive
		drv = &cp
	}
	var target *BackupInfo
	if c.restoreTarget != nil {
		cp := *c.restoreTarget
		target = &cp
	}
	return Snapshot{
		Drive:            drv,
		ReadOnly:         drv == nil || drv.ReadOnly,
		Config:           c.cfg,
		Appearance:       c.appearance,
		Category:         c.settingsState.Category,
		Backups:          slices.Clone(c.backups),
		BackupBusy:       c.backupBusy,
		BackupErr:        c.backupErr,
		IntegrityChecked: c.integrityChecked,
		IntegrityOK:      c.integrityOK,
		IntegrityReport:  c.integrityReport,
		RestoreOpen:      c.restoreOpen,
		RestoreTarget:    target,
	}
}

func (c *Controller) applyConfigLocked(cfg driveconfig.Settings) {
	c.cfg = cfg
	c.albumInput = cfg.AlbumLocation
	c.loadThumbs = cfg.LoadThumbs
	c.autoplay = cfg.Autoplay
	c.videoMuted = cfg.VideoMuted
	c.sortChoice = sortChoiceFromKey(cfg.DefaultSort)
	c.sortOrderChoice = sortOrderChoiceFromKey(cfg.DefaultSortOrder)
	port := cfg.MobileSync.Port
	if port <= 0 || port > 65535 {
		port = driveconfig.DefaultMobilePort
	}
	c.mobilePort = port
	c.mobilePortInput = strconv.Itoa(port)
}

// SavePreferences persists the current boolean/sort preferences to settings.json.
func (c *Controller) SavePreferences() {
	c.mu.Lock()
	if c.drive == nil || c.drive.ReadOnly {
		c.applyConfigLocked(c.cfg)
		c.mu.Unlock()
		c.notify("Connect a writable drive to change drive preferences", components.ToastWarning)
		return
	}
	cfg := c.cfg
	cfg.LoadThumbs = c.loadThumbs
	cfg.Autoplay = c.autoplay
	cfg.VideoMuted = c.videoMuted
	cfg.DefaultSort = sortKeyFromChoice(c.sortChoice)
	cfg.DefaultSortOrder = sortOrderKeyFromChoice(c.sortOrderChoice)
	saveFn := c.opts.OnSaveConfig
	prev := c.cfg
	c.mu.Unlock()

	if saveFn == nil {
		return
	}
	if err := saveFn(cfg); err != nil {
		c.mu.Lock()
		c.applyConfigLocked(prev)
		c.mu.Unlock()
		c.notify("Could not save settings: "+err.Error(), components.ToastError)
		c.emitChange()
		return
	}
	c.mu.Lock()
	c.cfg = cfg
	c.mu.Unlock()
	c.logInfo("settings", "saved drive preferences (thumbs=%t autoplay=%t muted=%t sort=%s/%s)",
		cfg.LoadThumbs, cfg.Autoplay, cfg.VideoMuted, cfg.DefaultSort, cfg.DefaultSortOrder)
	c.emitChange()
}

// SaveAlbumLocation validates and delegates album directory switching to the host.
func (c *Controller) SaveAlbumLocation() {
	c.mu.Lock()
	if c.drive == nil || c.drive.ReadOnly {
		c.albumInput = c.cfg.AlbumLocation
		c.mu.Unlock()
		c.notify("Connect a writable drive to change the album folder", components.ToastWarning)
		return
	}
	raw := strings.TrimSpace(c.albumInput)
	if raw == "" {
		raw = driveconfig.DefaultAlbumLocation
	}
	cfg := c.cfg
	cfg.AlbumLocation = raw
	changeFn := c.opts.OnChangeAlbumDir
	c.mu.Unlock()

	if changeFn == nil {
		return
	}
	if err := changeFn(cfg); err != nil {
		c.mu.Lock()
		c.albumInput = c.cfg.AlbumLocation
		c.mu.Unlock()
		c.emitChange()
		return
	}
	c.mu.Lock()
	c.cfg = cfg
	c.albumInput = cfg.AlbumLocation
	c.mu.Unlock()
	c.emitChange()
}

// ApplyThemeChoice updates app appearance from the General theme selector.
func (c *Controller) ApplyThemeChoice() {
	c.mu.Lock()
	src := themeFromLabel(c.themeChoice)
	c.appearance = src
	fn := c.opts.OnSetAppearance
	c.mu.Unlock()

	if fn != nil {
		fn(src)
	}
	c.logInfo("settings", "appearance set to %s", themeLabel(src))
	c.emitChange()
}

// RefreshBackups lists snapshots in .painless/backups/ off the UI thread.
func (c *Controller) RefreshBackups() {
	c.mu.RLock()
	backend := c.opts.Backups
	hasDrive := c.drive != nil
	c.mu.RUnlock()
	if backend == nil || !hasDrive {
		return
	}

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		list, err := backend.ListBackups()
		c.mu.Lock()
		if err != nil {
			c.backupErr = err.Error()
		} else {
			c.backups = list
			c.backupErr = ""
		}
		c.mu.Unlock()
		c.emitChange()
	}()
}

// RunIntegrityCheck executes PRAGMA integrity_check off the UI thread.
func (c *Controller) RunIntegrityCheck() {
	c.mu.Lock()
	backend := c.opts.Backups
	if backend == nil || c.drive == nil || c.backupBusy {
		c.mu.Unlock()
		return
	}
	c.backupBusy = true
	c.mu.Unlock()
	c.emitChange()

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), backupOpTimeout)
		defer cancel()
		report, ok := backend.IntegrityCheck(ctx)

		c.mu.Lock()
		c.backupBusy = false
		c.integrityChecked = true
		c.integrityOK = ok
		c.integrityReport = report
		c.mu.Unlock()

		if ok {
			c.logInfo("backup", "integrity check passed: %s", report)
			c.notify("Database integrity check passed", components.ToastSuccess)
		} else {
			c.logWarn("backup", "integrity check failed: %s", report)
			c.notify("Integrity check reported: "+report, components.ToastWarning)
		}
		c.emitChange()
	}()
}

// CreateBackup runs an online VACUUM INTO snapshot off the UI thread.
func (c *Controller) CreateBackup() {
	c.mu.Lock()
	backend := c.opts.Backups
	if backend == nil || c.drive == nil || c.drive.ReadOnly || c.backupBusy {
		c.mu.Unlock()
		if c.drive == nil || c.drive.ReadOnly {
			c.notify("Connect a writable drive before creating a backup", components.ToastWarning)
		}
		return
	}
	c.backupBusy = true
	c.mu.Unlock()
	c.emitChange()

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), backupOpTimeout)
		defer cancel()
		info, err := backend.CreateBackup(ctx)
		var list []BackupInfo
		if err == nil {
			list, _ = backend.ListBackups()
		}

		c.mu.Lock()
		c.backupBusy = false
		if err != nil {
			c.backupErr = err.Error()
		} else {
			c.backupErr = ""
			c.backups = list
		}
		c.mu.Unlock()

		if err != nil {
			c.logError("backup", "create backup failed: %v", err)
			c.notify("Backup failed: "+err.Error(), components.ToastError)
		} else {
			c.logInfo("backup", "created snapshot %s (%d bytes)", info.Name, info.SizeBytes)
			c.notify("Backup created: "+info.Name, components.ToastSuccess)
		}
		c.emitChange()
	}()
}

// OpenRestoreDialog opens the HoldToConfirm restore modal for backup b.
func (c *Controller) OpenRestoreDialog(b BackupInfo) {
	c.mu.Lock()
	if c.drive == nil || c.drive.ReadOnly {
		c.mu.Unlock()
		c.notify("Connect a writable drive to restore a backup", components.ToastWarning)
		return
	}
	cp := b
	c.restoreTarget = &cp
	c.restoreConfirmed = false
	c.restoreOpen = true
	c.mu.Unlock()
	c.emitChange()
}

// CloseRestoreDialog dismisses the restore modal and resets confirmation state.
func (c *Controller) CloseRestoreDialog() {
	c.mu.Lock()
	c.restoreOpen = false
	c.restoreConfirmed = false
	c.restoreTarget = nil
	c.mu.Unlock()
	c.emitChange()
}

// ConfirmRestore validates and atomically restores the selected snapshot off-thread.
func (c *Controller) ConfirmRestore() {
	c.mu.Lock()
	backend := c.opts.Backups
	target := c.restoreTarget
	if backend == nil || target == nil || c.drive == nil || c.drive.ReadOnly || c.backupBusy {
		c.mu.Unlock()
		return
	}
	cp := *target
	c.restoreOpen = false
	c.restoreConfirmed = false
	c.restoreTarget = nil
	c.backupBusy = true
	c.mu.Unlock()
	c.emitChange()

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		err := backend.RestoreBackup(cp.Path)
		list, _ := backend.ListBackups()

		c.mu.Lock()
		c.backupBusy = false
		if err != nil {
			c.backupErr = err.Error()
		} else {
			c.backupErr = ""
			c.backups = list
			c.integrityChecked = false
		}
		c.mu.Unlock()

		if err != nil {
			c.logError("backup", "restore %s failed: %v", cp.Name, err)
			c.notify("Restore failed: "+err.Error(), components.ToastError)
		} else {
			c.logInfo("backup", "restored library from %s", cp.Name)
			c.notify("Restored library from "+cp.Name, components.ToastSuccess)
		}
		c.emitChange()
	}()
}

// FilteredLogs returns log entries matching the retained search query and level filter.
func (c *Controller) FilteredLogs() []domain.LogEntry {
	c.mu.RLock()
	logger := c.opts.Logger
	query := c.logQuery
	level := minLogLevelFromLabel(c.logLevelLabel)
	c.mu.RUnlock()
	if logger == nil {
		return nil
	}
	return logger.Filter(query, level)
}

// ClearLogs empties the in-memory ring-buffer console.
func (c *Controller) ClearLogs() {
	if c.opts.Logger != nil {
		c.opts.Logger.Clear()
	}
	c.emitChange()
}

// ExportLogs opens ExportLogPicker off-thread and writes filtered logs as plain text.
func (c *Controller) ExportLogs() {
	c.mu.RLock()
	picker := c.opts.ExportLogPicker
	entries := c.FilteredLogs()
	c.mu.RUnlock()
	if picker == nil {
		c.notify("File save dialog unavailable in this session", components.ToastWarning)
		return
	}

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defaultName := "painless-logs-" + time.Now().Format("20060102-150405") + ".txt"
		dest, err := picker("Export System Logs", defaultName)
		if err != nil {
			c.notify("Could not open save dialog: "+err.Error(), components.ToastError)
			return
		}
		if strings.TrimSpace(dest) == "" {
			return
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			c.notify("Could not export logs: "+err.Error(), components.ToastError)
			return
		}
		if err := os.WriteFile(dest, []byte(logging.FormatPlain(entries)), 0o644); err != nil {
			c.notify("Could not export logs: "+err.Error(), components.ToastError)
			return
		}
		c.logInfo("logs", "exported %d log entries to %s", len(entries), dest)
		c.notify("Logs exported", components.ToastSuccess)
	}()
}

func (c *Controller) logInfo(source, format string, args ...any) {
	if c.opts.Logger != nil {
		c.opts.Logger.Info(source, format, args...)
	}
}

func (c *Controller) logWarn(source, format string, args ...any) {
	if c.opts.Logger != nil {
		c.opts.Logger.Warn(source, format, args...)
	}
}

func (c *Controller) logError(source, format string, args ...any) {
	if c.opts.Logger != nil {
		c.opts.Logger.Error(source, format, args...)
	}
}

func (c *Controller) notify(text, toastType string) {
	if c.opts.OnNotify != nil {
		c.opts.OnNotify(text, toastType)
	}
}

func (c *Controller) emitChange() {
	if c.opts.OnStateChanged != nil {
		c.opts.OnStateChanged()
	}
}

// ToggleMobileSync applies the session-volatile mobile LAN sync toggle to
// the host (start/stop the token-auth server).
func (c *Controller) ToggleMobileSync(enabled bool) {
	if fn := c.opts.OnMobileSyncEnabled; fn != nil {
		fn(enabled)
	}
}

// SetMobilePort updates the LAN port and notifies the host.
func (c *Controller) SetMobilePort(p int) {
	c.mu.Lock()
	c.mobilePort = p
	c.mobilePortInput = strconv.Itoa(p)
	c.mu.Unlock()
	if fn := c.opts.OnMobileSyncPortChanged; fn != nil {
		fn(p)
	}
}

// RegenerateToken requests a new pairing token from the host.
func (c *Controller) RegenerateToken() {
	if fn := c.opts.OnRegenerateToken; fn != nil {
		fn()
	}
}

// CopyLanURL asks the host to copy the mobile sync LAN URL.
func (c *Controller) CopyLanURL() {
	if fn := c.opts.OnCopyLanURL; fn != nil {
		fn()
	}
}

// ShowPairingQR generates the pairing QR via PairingQRFn and opens the QR dialog.
func (c *Controller) ShowPairingQR() {
	if c.opts.PairingQRFn == nil {
		c.notify("Pairing QR unavailable", components.ToastWarning)
		return
	}
	png, err := c.opts.PairingQRFn()
	if err != nil {
		c.notify("Could not generate pairing QR: "+err.Error(), components.ToastError)
		return
	}
	img, _, err := image.Decode(bytes.NewReader(png))
	if err != nil {
		c.notify("Could not decode pairing QR", components.ToastError)
		return
	}
	c.mu.Lock()
	c.qrBitmap = ui.NewBitmap(img)
	c.qrOpen = true
	c.mu.Unlock()
	c.emitChange()
}

// ClosePairingQR dismisses the pairing QR dialog.
func (c *Controller) ClosePairingQR() {
	c.mu.Lock()
	c.qrBitmap = nil
	c.qrOpen = false
	c.mu.Unlock()
	c.emitChange()
}

func themeLabel(src mygo.ThemeSource) string {
	switch src {
	case mygo.ThemeDark:
		return "Dark"
	case mygo.ThemeLight:
		return "Light"
	default:
		return "System"
	}
}

func themeFromLabel(label string) mygo.ThemeSource {
	switch label {
	case "Dark":
		return mygo.ThemeDark
	case "Light":
		return mygo.ThemeLight
	default:
		return mygo.ThemeSystem
	}
}

func sortChoiceFromKey(key string) string {
	switch strings.ToLower(strings.TrimSpace(key)) {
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

func sortOrderChoiceFromKey(key string) string {
	if strings.EqualFold(strings.TrimSpace(key), "asc") {
		return "Ascending"
	}
	return "Descending"
}

func sortOrderKeyFromChoice(choice string) string {
	if choice == "Ascending" {
		return "asc"
	}
	return "desc"
}

func minLogLevelFromLabel(label string) domain.LogLevel {
	switch label {
	case "INFO+":
		return domain.LogLevelInfo
	case "WARN+":
		return domain.LogLevelWarn
	case "ERROR":
		return domain.LogLevelError
	default:
		return domain.LogLevelDebug
	}
}
