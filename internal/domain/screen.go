package domain

// Screen identifies the active view inside the application shell.
type Screen string

const (
	ScreenDashboard Screen = "dashboard"
	ScreenCatalog   Screen = "catalog"
	ScreenAlbums    Screen = "albums"
	ScreenDiscover  Screen = "discover"
	ScreenSettings  Screen = "settings"
	ScreenViewer    Screen = "viewer"
)

// SidebarScreens returns the primary navigation destinations in display order.
func SidebarScreens() []Screen {
	return []Screen{
		ScreenDashboard,
		ScreenCatalog,
		ScreenAlbums,
		ScreenDiscover,
	}
}

// Label returns the human-readable screen name.
func (s Screen) Label() string {
	switch s {
	case ScreenDashboard:
		return "Home"
	case ScreenCatalog:
		return "Catalog"
	case ScreenAlbums:
		return "Albums"
	case ScreenDiscover:
		return "Discover"
	case ScreenSettings:
		return "Settings"
	case ScreenViewer:
		return "Viewer"
	default:
		return "Home"
	}
}

// Valid reports whether s is a known application screen.
func (s Screen) Valid() bool {
	switch s {
	case ScreenDashboard, ScreenCatalog, ScreenAlbums, ScreenDiscover, ScreenSettings, ScreenViewer:
		return true
	default:
		return false
	}
}

// RequiresDrive reports whether the screen needs an active drive to show content.
func (s Screen) RequiresDrive() bool {
	switch s {
	case ScreenCatalog, ScreenAlbums, ScreenDiscover, ScreenViewer:
		return true
	default:
		return false
	}
}
