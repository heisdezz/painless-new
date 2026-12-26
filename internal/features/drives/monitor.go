package drives

import (
	"context"
	"sync"
	"time"

	"painless-new/internal/domain"
)

// DefaultPollInterval is how often Monitor checks mounted volumes.
const DefaultPollInterval = 3 * time.Second

// Monitor polls a Service and emits mount, unmount, and update events.
type Monitor struct {
	svc      *Service
	interval time.Duration
	onChange func(list []domain.DriveInfo, events []domain.DriveEvent)

	mu     sync.Mutex
	known  map[string]domain.DriveInfo
	cancel context.CancelFunc
	wg     sync.WaitGroup
	active bool
}

// NewMonitor creates a Monitor. onChange is invoked on the monitor's worker
// goroutine whenever the drive list or metadata changes (including initial seed).
func NewMonitor(svc *Service, interval time.Duration, onChange func([]domain.DriveInfo, []domain.DriveEvent)) *Monitor {
	if interval <= 0 {
		interval = DefaultPollInterval
	}
	return &Monitor{
		svc:      svc,
		interval: interval,
		onChange: onChange,
		known:    make(map[string]domain.DriveInfo),
	}
}

// Start seeds the initial drive list and begins polling until Stop or ctx cancel.
func (m *Monitor) Start(ctx context.Context) {
	m.mu.Lock()
	if m.active {
		m.mu.Unlock()
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	m.cancel = cancel
	m.active = true
	m.wg.Add(1)
	m.mu.Unlock()

	go m.run(runCtx)
}

// Stop cancels polling and waits for the background goroutine to exit.
func (m *Monitor) Stop() {
	m.mu.Lock()
	if !m.active {
		m.mu.Unlock()
		return
	}
	cancel := m.cancel
	m.cancel = nil
	m.active = false
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	m.wg.Wait()
}

// RefreshNow performs an immediate synchronous poll and notifies onChange.
func (m *Monitor) RefreshNow(ctx context.Context) ([]domain.DriveInfo, error) {
	list, err := m.svc.ListDrives(ctx)
	if err != nil {
		return nil, err
	}
	events := m.reconcile(list)
	if m.onChange != nil {
		m.onChange(list, events)
	}
	return list, nil
}

func (m *Monitor) run(ctx context.Context) {
	defer m.wg.Done()
	_, _ = m.RefreshNow(ctx)

	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = m.RefreshNow(ctx)
		}
	}
}

func (m *Monitor) reconcile(current []domain.DriveInfo) []domain.DriveEvent {
	now := time.Now().UTC()
	currentMap := make(map[string]domain.DriveInfo, len(current))
	for _, d := range current {
		currentMap[d.ID] = d
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	var events []domain.DriveEvent
	for id, d := range currentMap {
		prev, existed := m.known[id]
		if !existed {
			events = append(events, domain.DriveEvent{
				Type:      domain.DriveEventMounted,
				Drive:     d,
				Timestamp: now,
			})
			continue
		}
		if prev.HasLibrary != d.HasLibrary || prev.ReadOnly != d.ReadOnly || prev.FreeBytes != d.FreeBytes || prev.Name != d.Name {
			events = append(events, domain.DriveEvent{
				Type:      domain.DriveEventUpdated,
				Drive:     d,
				Timestamp: now,
			})
		}
	}
	for id, d := range m.known {
		if _, still := currentMap[id]; !still {
			unmounted := d
			unmounted.Status = domain.DriveStatusUnmounted
			events = append(events, domain.DriveEvent{
				Type:      domain.DriveEventUnmounted,
				Drive:     unmounted,
				Timestamp: now,
			})
		}
	}

	m.known = currentMap
	return events
}
