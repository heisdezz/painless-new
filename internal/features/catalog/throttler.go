package catalog

import (
	"context"
	"os/exec"
	"sync"
	"time"
)

const throttlePollInterval = 20 * time.Millisecond

// Throttler suspends active thumbnail subprocesses and gates new work while
// paused (for example during video playback).
type Throttler struct {
	mu     sync.Mutex
	paused bool
	active map[int]*exec.Cmd
}

// NewThrottler returns an unpaused Throttler.
func NewThrottler() *Throttler {
	return &Throttler{active: make(map[int]*exec.Cmd)}
}

// Pause suspends all registered subprocesses and closes the gate for new work.
// It is idempotent.
func (t *Throttler) Pause() {
	t.mu.Lock()
	if t.paused {
		t.mu.Unlock()
		return
	}
	t.paused = true
	commands := make([]*exec.Cmd, 0, len(t.active))
	for _, cmd := range t.active {
		commands = append(commands, cmd)
	}
	t.mu.Unlock()

	for _, cmd := range commands {
		_ = pauseProcess(cmd)
	}
}

// Resume continues all suspended subprocesses and opens the gate for new work.
// It is idempotent.
func (t *Throttler) Resume() {
	t.mu.Lock()
	if !t.paused {
		t.mu.Unlock()
		return
	}
	t.paused = false
	commands := make([]*exec.Cmd, 0, len(t.active))
	for _, cmd := range t.active {
		commands = append(commands, cmd)
	}
	t.mu.Unlock()

	for _, cmd := range commands {
		_ = resumeProcess(cmd)
	}
}

// SetThrottled pauses when throttled is true and resumes otherwise.
func (t *Throttler) SetThrottled(throttled bool) {
	if throttled {
		t.Pause()
		return
	}
	t.Resume()
}

// IsThrottled reports whether generation is currently paused.
func (t *Throttler) IsThrottled() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.paused
}

// Wait blocks while paused, returning ctx.Err() if ctx is canceled first.
func (t *Throttler) Wait(ctx context.Context) error {
	for {
		if !t.IsThrottled() {
			return nil
		}
		timer := time.NewTimer(throttlePollInterval)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// register records a started subprocess and immediately pauses it if the
// throttler is already paused. The returned cleanup removes the entry.
func (t *Throttler) register(cmd *exec.Cmd) func() {
	if cmd == nil || cmd.Process == nil {
		return func() {}
	}
	pid := cmd.Process.Pid
	t.mu.Lock()
	t.active[pid] = cmd
	paused := t.paused
	t.mu.Unlock()

	if paused {
		_ = pauseProcess(cmd)
	}
	return func() {
		t.mu.Lock()
		delete(t.active, pid)
		t.mu.Unlock()
	}
}
