package app

import (
	"sync"

	"github.com/egoist/mygo"
	"painless-new/internal/domain"
)

// State holds the mutex-guarded snapshot of UI-facing application state.
// Background workers update it through Store methods; UI builders read snapshots.
type State struct {
	mu          sync.RWMutex
	drives      []domain.DriveInfo
	activeDrive *domain.DriveInfo
	screen      domain.Screen
	prevScreen  domain.Screen
	appearance  mygo.ThemeSource
	refreshing  bool
}

// Snapshot is an immutable point-in-time copy of State for rendering.
type Snapshot struct {
	Drives      []domain.DriveInfo
	ActiveDrive *domain.DriveInfo
	Screen      domain.Screen
	PrevScreen  domain.Screen
	Appearance  mygo.ThemeSource
	Refreshing  bool
}

// Store owns State and publishes change notifications on Bus.
type Store struct {
	state State
	bus   *Bus
}

// NewStore creates a Store starting on the Dashboard in system appearance mode.
func NewStore() *Store {
	return &Store{
		state: State{
			screen:     domain.ScreenDashboard,
			appearance: mygo.ThemeSystem,
		},
		bus: NewBus(),
	}
}

// Bus returns the store's event bus.
func (s *Store) Bus() *Bus { return s.bus }

// Snapshot returns a race-free copy of current application state.
func (s *Store) Snapshot() Snapshot {
	s.state.mu.RLock()
	defer s.state.mu.RUnlock()

	drivesCopy := make([]domain.DriveInfo, len(s.state.drives))
	copy(drivesCopy, s.state.drives)

	var activeCopy *domain.DriveInfo
	if s.state.activeDrive != nil {
		d := *s.state.activeDrive
		activeCopy = &d
	}

	return Snapshot{
		Drives:      drivesCopy,
		ActiveDrive: activeCopy,
		Screen:      s.state.screen,
		PrevScreen:  s.state.prevScreen,
		Appearance:  s.state.appearance,
		Refreshing:  s.state.refreshing,
	}
}

// SetDrives replaces the detected drive list and notifies subscribers.
func (s *Store) SetDrives(list []domain.DriveInfo) {
	s.state.mu.Lock()
	copied := make([]domain.DriveInfo, len(list))
	copy(copied, list)
	s.state.drives = copied
	s.state.refreshing = false

	// Keep activeDrive metadata fresh when the same mount is still present.
	if s.state.activeDrive != nil {
		for _, d := range copied {
			if d.ID == s.state.activeDrive.ID {
				updated := d
				s.state.activeDrive = &updated
				break
			}
		}
	}
	s.state.mu.Unlock()

	s.bus.Publish(Event{Kind: EventDrivesChanged})
}

// SetRefreshing marks whether a manual drive refresh is in flight.
func (s *Store) SetRefreshing(refreshing bool) {
	s.state.mu.Lock()
	s.state.refreshing = refreshing
	s.state.mu.Unlock()

	s.bus.Publish(Event{Kind: EventDrivesChanged})
}

// SetActiveDrive sets the active drive and notifies subscribers.
func (s *Store) SetActiveDrive(d domain.DriveInfo) {
	s.state.mu.Lock()
	copied := d
	s.state.activeDrive = &copied
	s.state.mu.Unlock()

	s.bus.Publish(Event{Kind: EventActiveDriveChanged})
}

// ClearActiveDrive clears the active drive, returns to Dashboard, and notifies subscribers.
func (s *Store) ClearActiveDrive() {
	s.state.mu.Lock()
	s.state.activeDrive = nil
	if s.state.screen.RequiresDrive() {
		s.state.screen = domain.ScreenDashboard
	}
	s.state.mu.Unlock()

	s.bus.Publish(Event{Kind: EventActiveDriveChanged})
}

// Navigate switches the active screen if valid.
func (s *Store) Navigate(screen domain.Screen) {
	if !screen.Valid() {
		return
	}
	s.state.mu.Lock()
	if s.state.screen == screen {
		s.state.mu.Unlock()
		return
	}
	if screen == domain.ScreenViewer && s.state.screen != domain.ScreenViewer {
		s.state.prevScreen = s.state.screen
	}
	s.state.screen = screen
	s.state.mu.Unlock()

	s.bus.Publish(Event{Kind: EventScreenChanged})
}

// SetAppearance updates the theme preference (system, dark, light).
func (s *Store) SetAppearance(src mygo.ThemeSource) {
	switch src {
	case mygo.ThemeDark, mygo.ThemeLight, mygo.ThemeSystem:
	default:
		src = mygo.ThemeSystem
	}
	s.state.mu.Lock()
	s.state.appearance = src
	s.state.mu.Unlock()

	s.bus.Publish(Event{Kind: EventAppearanceChanged})
}

// CycleAppearance rotates system → dark → light → system.
func (s *Store) CycleAppearance() mygo.ThemeSource {
	snap := s.Snapshot()
	var next mygo.ThemeSource
	switch snap.Appearance {
	case mygo.ThemeSystem:
		next = mygo.ThemeDark
	case mygo.ThemeDark:
		next = mygo.ThemeLight
	default:
		next = mygo.ThemeSystem
	}
	s.SetAppearance(next)
	return next
}

// Notify publishes a toast notification for display by the shell.
func (s *Store) Notify(text, toastType string) {
	if text == "" {
		return
	}
	s.bus.Publish(Event{
		Kind:  EventToast,
		Toast: &ToastMessage{Text: text, Type: toastType},
	})
}
