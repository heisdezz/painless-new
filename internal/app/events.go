package app

import (
	"sync"
	"time"
)

// EventKind categorizes state notifications sent over the app Bus.
type EventKind string

const (
	EventDrivesChanged      EventKind = "drives_changed"
	EventActiveDriveChanged EventKind = "active_drive_changed"
	EventScreenChanged      EventKind = "screen_changed"
	EventAppearanceChanged  EventKind = "appearance_changed"
	EventDashboardChanged   EventKind = "dashboard_changed"
	EventDiscoverChanged    EventKind = "discover_changed"
	EventCatalogChanged     EventKind = "catalog_changed"
	EventAlbumsChanged      EventKind = "albums_changed"
	EventMediaChanged       EventKind = "media_changed"
	EventViewerChanged      EventKind = "viewer_changed"
	EventPaletteChanged     EventKind = "palette_changed"
	EventSettingsChanged    EventKind = "settings_changed"
	EventLogsChanged        EventKind = "logs_changed"
	EventToast              EventKind = "toast"
)

// ToastMessage describes a non-blocking status notification for the shell.
type ToastMessage struct {
	Text string
	Type string
}

// Event is a notification published through Bus.
type Event struct {
	Kind      EventKind
	Toast     *ToastMessage
	Timestamp time.Time
}

// Bus is a thread-safe in-process pub/sub channel for app state updates.
type Bus struct {
	mu     sync.RWMutex
	nextID int
	subs   map[int]func(Event)
}

// NewBus returns an initialized Event Bus.
func NewBus() *Bus {
	return &Bus{subs: make(map[int]func(Event))}
}

// Subscribe registers fn to receive published events and returns an unsubscribe function.
func (b *Bus) Subscribe(fn func(Event)) func() {
	if fn == nil {
		return func() {}
	}
	b.mu.Lock()
	id := b.nextID
	b.nextID++
	b.subs[id] = fn
	b.mu.Unlock()

	return func() {
		b.mu.Lock()
		delete(b.subs, id)
		b.mu.Unlock()
	}
}

// Publish dispatches evt to a snapshot of current subscribers without holding locks.
func (b *Bus) Publish(evt Event) {
	if evt.Timestamp.IsZero() {
		evt.Timestamp = time.Now().UTC()
	}
	b.mu.RLock()
	targets := make([]func(Event), 0, len(b.subs))
	for _, fn := range b.subs {
		targets = append(targets, fn)
	}
	b.mu.RUnlock()

	for _, fn := range targets {
		fn(evt)
	}
}
