// Package palette provides the global Cmd/Ctrl+K command palette backed by
// Onevra's components/command, indexing mounted drives, screens, albums, and
// quick actions without importing sibling feature packages.
package palette

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"

	"github.com/oneo-me/onevra/source/components/command"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/domain"
)

const (
	prefixScreen = "screen:"
	prefixDrive  = "drive:"
	prefixAlbum  = "album:"

	// Action command IDs.
	IDActionScan             = "action:scan"
	IDActionBackup           = "action:backup"
	IDActionRefreshDashboard = "action:refresh-dashboard"
	IDActionRefreshDrives    = "action:refresh-drives"
	IDActionToggleTheme      = "action:toggle-theme"
	IDActionDisconnect       = "action:disconnect"
)

// AlbumEntry is the minimal album metadata indexed by the palette.
type AlbumEntry struct {
	ID         int64
	Name       string
	MediaCount int
}

// Context is the immutable snapshot used to build palette commands for a frame.
type Context struct {
	Drives      []domain.DriveInfo
	ActiveDrive *domain.DriveInfo
	Screen      domain.Screen
	Albums      []AlbumEntry
	Appearance  string // "System", "Dark", or "Light"
}

// ActionKind identifies the target type parsed from a command ID.
type ActionKind uint8

const (
	ActionUnknown ActionKind = iota
	ActionScreen
	ActionDrive
	ActionAlbum
	ActionQuick
)

// Action is the decoded result of activating a palette command ID.
type Action struct {
	Kind    ActionKind
	Screen  domain.Screen
	DriveID string
	AlbumID int64
	ID      string
}

// ScreenID returns the palette command ID for navigating to screen.
func ScreenID(screen domain.Screen) string { return prefixScreen + string(screen) }

// DriveID returns the palette command ID for opening or switching to driveID.
func DriveID(driveID string) string { return prefixDrive + driveID }

// AlbumID returns the palette command ID for opening albumID.
func AlbumID(albumID int64) string { return prefixAlbum + strconv.FormatInt(albumID, 10) }

// ParseID decodes a palette command ID into a structured Action.
func ParseID(id string) Action {
	switch {
	case strings.HasPrefix(id, prefixScreen):
		s := domain.Screen(strings.TrimPrefix(id, prefixScreen))
		if !s.Valid() {
			return Action{Kind: ActionUnknown, ID: id}
		}
		return Action{Kind: ActionScreen, Screen: s, ID: id}
	case strings.HasPrefix(id, prefixDrive):
		driveID := strings.TrimPrefix(id, prefixDrive)
		if driveID == "" {
			return Action{Kind: ActionUnknown, ID: id}
		}
		return Action{Kind: ActionDrive, DriveID: driveID, ID: id}
	case strings.HasPrefix(id, prefixAlbum):
		albumID, err := strconv.ParseInt(strings.TrimPrefix(id, prefixAlbum), 10, 64)
		if err != nil || albumID <= 0 {
			return Action{Kind: ActionUnknown, ID: id}
		}
		return Action{Kind: ActionAlbum, AlbumID: albumID, ID: id}
	case id == IDActionScan,
		id == IDActionBackup,
		id == IDActionRefreshDashboard,
		id == IDActionRefreshDrives,
		id == IDActionToggleTheme,
		id == IDActionDisconnect:
		return Action{Kind: ActionQuick, ID: id}
	default:
		return Action{Kind: ActionUnknown, ID: id}
	}
}

// ShortcutLabel formats a platform-appropriate modifier shortcut string.
func ShortcutLabel(key string) string {
	if runtime.GOOS == "darwin" {
		return "⌘" + key
	}
	return "Ctrl+" + key
}

// BuildItems builds the ordered, grouped list of palette commands from ctx.
// Groups appear in order: Navigation, Quick Actions, Albums, Drives.
func BuildItems(ctx Context) []command.Item {
	hasDrive := ctx.ActiveDrive != nil
	readOnly := hasDrive && ctx.ActiveDrive.ReadOnly

	items := make([]command.Item, 0, 10+len(ctx.Albums)+len(ctx.Drives))

	// Navigation
	items = append(items,
		command.Item{
			ID:          ScreenID(domain.ScreenDashboard),
			Title:       "Go to Home",
			Description: "Drive overview, storage breakdown, and picker",
			Group:       "Navigation",
			Shortcut:    ShortcutLabel("1"),
			Icon:        lucide.House(),
			Keywords:    []string{"dashboard", "home", "overview", "drives"},
		},
		command.Item{
			ID:          ScreenID(domain.ScreenCatalog),
			Title:       "Go to Catalog",
			Description: navDescription(hasDrive, "Browse, search, and filter photos and videos"),
			Group:       "Navigation",
			Shortcut:    ShortcutLabel("2"),
			Icon:        lucide.Images(),
			Keywords:    []string{"catalog", "media", "photos", "videos", "grid", "browse"},
			Disabled:    !hasDrive,
		},
		command.Item{
			ID:          ScreenID(domain.ScreenAlbums),
			Title:       "Go to Albums",
			Description: navDescription(hasDrive, "Manage albums, folders, and tags"),
			Group:       "Navigation",
			Shortcut:    ShortcutLabel("3"),
			Icon:        lucide.FolderOpen(),
			Keywords:    []string{"albums", "folders", "collections", "tags"},
			Disabled:    !hasDrive,
		},
		command.Item{
			ID:          ScreenID(domain.ScreenDiscover),
			Title:       "Go to Discover",
			Description: navDescription(hasDrive, "Scan media, compare duplicates, and stage moves"),
			Group:       "Navigation",
			Shortcut:    ShortcutLabel("4"),
			Icon:        lucide.Compass(),
			Keywords:    []string{"discover", "scan", "staging", "duplicates", "import"},
			Disabled:    !hasDrive,
		},
		command.Item{
			ID:          ScreenID(domain.ScreenSettings),
			Title:       "Go to Settings",
			Description: "Drive configuration, backups, and system logs",
			Group:       "Navigation",
			Shortcut:    ShortcutLabel(","),
			Icon:        lucide.Settings(),
			Keywords:    []string{"settings", "preferences", "config", "backup", "logs"},
		},
	)

	// Quick Actions
	scanDesc := "Scan the active drive for new media"
	backupDesc := "Snapshot .media_library.db via VACUUM INTO"
	switch {
	case !hasDrive:
		scanDesc = "Select a writable drive first"
		backupDesc = "Select a writable drive first"
	case readOnly:
		scanDesc = "Disabled on read-only drive"
		backupDesc = "Disabled on read-only drive"
	}
	appearance := ctx.Appearance
	if appearance == "" {
		appearance = "System"
	}

	items = append(items,
		command.Item{
			ID:          IDActionScan,
			Title:       "Start Scan",
			Description: scanDesc,
			Group:       "Quick Actions",
			Icon:        lucide.ScanSearch(),
			Keywords:    []string{"scan", "index", "discover", "import"},
			Disabled:    !hasDrive || readOnly,
		},
		command.Item{
			ID:          IDActionBackup,
			Title:       "Create Backup",
			Description: backupDesc,
			Group:       "Quick Actions",
			Icon:        lucide.Database(),
			Keywords:    []string{"backup", "snapshot", "vacuum", "database", "sqlite"},
			Disabled:    !hasDrive || readOnly,
		},
		command.Item{
			ID:          IDActionRefreshDashboard,
			Title:       "Refresh Dashboard",
			Description: navDescription(hasDrive, "Recompute library stats from SQLite"),
			Group:       "Quick Actions",
			Icon:        lucide.RefreshCw(),
			Keywords:    []string{"refresh", "reload", "stats", "dashboard"},
			Disabled:    !hasDrive,
		},
		command.Item{
			ID:          IDActionRefreshDrives,
			Title:       "Refresh Drives",
			Description: "Poll mounted storage volumes now",
			Group:       "Quick Actions",
			Icon:        lucide.HardDrive(),
			Keywords:    []string{"refresh", "drives", "mounts", "usb", "poll"},
		},
		command.Item{
			ID:          IDActionToggleTheme,
			Title:       "Toggle Theme",
			Description: fmt.Sprintf("Current: %s (cycles System → Dark → Light)", appearance),
			Group:       "Quick Actions",
			Icon:        lucide.SunMoon(),
			Keywords:    []string{"theme", "appearance", "dark", "light", "system", "mode"},
		},
	)
	if hasDrive {
		items = append(items, command.Item{
			ID:          IDActionDisconnect,
			Title:       "Disconnect Drive",
			Description: fmt.Sprintf("Close %s and return to Drive Picker", ctx.ActiveDrive.Name),
			Group:       "Quick Actions",
			Icon:        lucide.Unplug(),
			Keywords:    []string{"disconnect", "eject", "unmount", "close", ctx.ActiveDrive.Name},
		})
	}

	// Albums (active drive only)
	if hasDrive {
		for _, a := range ctx.Albums {
			if a.ID <= 0 || a.Name == "" {
				continue
			}
			items = append(items, command.Item{
				ID:          AlbumID(a.ID),
				Title:       a.Name,
				Description: formatAlbumCount(a.MediaCount),
				Group:       "Albums",
				Icon:        lucide.FolderOpen(),
				Keywords:    []string{"album", "folder", a.Name},
			})
		}
	}

	// Mounted drives
	for _, d := range ctx.Drives {
		if d.ID == "" {
			continue
		}
		isActive := hasDrive && ctx.ActiveDrive.ID == d.ID
		desc := fmt.Sprintf("%s · %s", d.Path, d.Type)
		if isActive {
			desc += " · Active"
		}
		if d.ReadOnly {
			desc += " · Read-Only"
		}
		if d.HasLibrary {
			desc += " · Library Found"
		}
		items = append(items, command.Item{
			ID:          DriveID(d.ID),
			Title:       d.Name,
			Description: desc,
			Group:       "Drives",
			Icon:        lucide.HardDrive(),
			Keywords:    []string{"drive", "volume", "mount", d.Name, d.Path, string(d.Type)},
		})
	}

	return items
}

func navDescription(hasDrive bool, enabled string) string {
	if !hasDrive {
		return "Select a drive first"
	}
	return enabled
}

func formatAlbumCount(n int) string {
	switch n {
	case 0:
		return "Empty album"
	case 1:
		return "1 item"
	default:
		return fmt.Sprintf("%d items", n)
	}
}
