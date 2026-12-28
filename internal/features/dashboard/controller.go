// Package dashboard is the drive home screen: header, storage gauge,
// library stats, Onevra treemap/chart breakdowns, and recent strips.
// It renders a retained snapshot supplied by the app session; the view
// builder performs no I/O.
package dashboard

import (
	"fmt"
	"sync"

	"github.com/oneo-me/onevra/source/components/chart"
	"github.com/oneo-me/onevra/source/components/treemap"
	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
)

// Controller retains dashboard snapshot data and chart interaction state
// across rebuilds. Safe for concurrent Set (background refresh) and View.
type Controller struct {
	mu      sync.RWMutex
	drive   *domain.DriveInfo
	config  driveconfig.Settings
	stats   domain.LibraryStats
	loading bool

	treeState  treemap.State
	chartState chart.State

	OnRefresh    func()
	OnDisconnect func()
	OnDiscover   func()
	OnOpenItem   func(item domain.MediaItem, items []domain.MediaItem)
}

// NewController creates an empty dashboard controller.
func NewController() *Controller {
	return &Controller{config: driveconfig.Defaults(), chartState: chart.State{Index: -1}}
}

// Set replaces the snapshot shown by the dashboard.
func (c *Controller) Set(drive *domain.DriveInfo, cfg driveconfig.Settings, stats domain.LibraryStats) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if drive != nil {
		cp := *drive
		c.drive = &cp
	} else {
		c.drive = nil
	}
	c.config = cfg
	c.stats = stats
	c.loading = false
	// Chart/treemap state keys on slice IDs; reset selection on drive change
	// is unnecessary — IDs are stable kinds/folders.
}

// SetLoading transitions the dashboard to a loading state for drive while
// clearing prior stats so the UI renders immediately without stale data.
func (c *Controller) SetLoading(drive *domain.DriveInfo, cfg driveconfig.Settings) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if drive != nil {
		cp := *drive
		c.drive = &cp
	} else {
		c.drive = nil
	}
	c.config = cfg
	c.stats = domain.LibraryStats{}
	c.loading = drive != nil
}

// Loading reports whether initial dashboard stats are still being computed.
func (c *Controller) Loading() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.loading
}

// UpdateDrive refreshes header metadata (capacity, read-only) from a fresh
// drive poll without touching stats/config.
func (c *Controller) UpdateDrive(d *domain.DriveInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d == nil {
		c.drive = nil
		return
	}
	cp := *d
	c.drive = &cp
}

// Snapshot returns copies for rendering.
func (c *Controller) Snapshot() (*domain.DriveInfo, driveconfig.Settings, domain.LibraryStats) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var d *domain.DriveInfo
	if c.drive != nil {
		cp := *c.drive
		d = &cp
	}
	return d, c.config, c.stats
}

// TreeNodes converts top-folder sizes to treemap nodes.
func TreeNodes(stats domain.LibraryStats) []treemap.Node {
	nodes := make([]treemap.Node, 0, len(stats.TopFolders))
	for _, f := range stats.TopFolders {
		if f.Bytes <= 0 {
			continue
		}
		name := f.Name
		if name == "." {
			name = "Drive root"
		}
		nodes = append(nodes, treemap.Node{
			ID:      "folder/" + f.Name,
			Label:   name,
			Caption: fmt.Sprintf("%d items", f.Count),
			Value:   float64(f.Bytes),
		})
	}
	return nodes
}

// KindSlices converts the kind breakdown to donut/bar slices.
func KindSlices(stats domain.LibraryStats) []chart.Slice {
	slices := make([]chart.Slice, 0, len(stats.ByKind))
	for _, b := range stats.ByKind {
		if b.Count <= 0 {
			continue
		}
		slices = append(slices, chart.Slice{
			ID:    "kind/" + string(b.Kind),
			Label: string(b.Kind),
			Value: float64(b.Count),
		})
	}
	return slices
}
