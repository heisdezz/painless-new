// Package logging provides a thread-safe fixed-capacity ring-buffer logger
// for the live System Logs console in Settings.
package logging

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"painless-new/internal/domain"
)

// DefaultCapacity is the default number of entries retained in memory.
const DefaultCapacity = 1000

// Logger retains the most recent capacity log entries in FIFO ring order.
type Logger struct {
	mu       sync.RWMutex
	entries  []domain.LogEntry
	capacity int
	onChange func()
}

// New constructs a Logger with the given maximum entry count. Non-positive
// capacities use DefaultCapacity.
func New(capacity int) *Logger {
	if capacity <= 0 {
		capacity = DefaultCapacity
	}
	return &Logger{
		entries:  make([]domain.LogEntry, 0, min(capacity, 128)),
		capacity: capacity,
	}
}

// SetOnChange registers a callback invoked after entries are appended or
// cleared. It runs without holding the logger lock.
func (l *Logger) SetOnChange(fn func()) {
	l.mu.Lock()
	l.onChange = fn
	l.mu.Unlock()
}

// Log appends a formatted entry at level and source.
func (l *Logger) Log(level domain.LogLevel, source, format string, args ...any) {
	if l == nil {
		return
	}
	msg := format
	if len(args) > 0 {
		msg = fmt.Sprintf(format, args...)
	}
	entry := domain.LogEntry{
		Time:    time.Now(),
		Level:   level,
		Source:  source,
		Message: msg,
	}

	l.mu.Lock()
	if len(l.entries) >= l.capacity {
		copy(l.entries, l.entries[1:])
		l.entries[len(l.entries)-1] = entry
	} else {
		l.entries = append(l.entries, entry)
	}
	cb := l.onChange
	l.mu.Unlock()

	if cb != nil {
		cb()
	}
}

// Debug logs a DEBUG entry.
func (l *Logger) Debug(source, format string, args ...any) {
	l.Log(domain.LogLevelDebug, source, format, args...)
}

// Info logs an INFO entry.
func (l *Logger) Info(source, format string, args ...any) {
	l.Log(domain.LogLevelInfo, source, format, args...)
}

// Warn logs a WARN entry.
func (l *Logger) Warn(source, format string, args ...any) {
	l.Log(domain.LogLevelWarn, source, format, args...)
}

// Error logs an ERROR entry.
func (l *Logger) Error(source, format string, args ...any) {
	l.Log(domain.LogLevelError, source, format, args...)
}

// Entries returns a chronological copy of all retained entries.
func (l *Logger) Entries() []domain.LogEntry {
	if l == nil {
		return nil
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]domain.LogEntry, len(l.entries))
	copy(out, l.entries)
	return out
}

// Filter returns entries at or above minLevel matching query (case-insensitive
// across source, level, and message).
func (l *Logger) Filter(query string, minLevel domain.LogLevel) []domain.LogEntry {
	all := l.Entries()
	q := strings.ToLower(strings.TrimSpace(query))
	minRank := minLevel.Rank()
	out := make([]domain.LogEntry, 0, len(all))
	for _, e := range all {
		if e.Level.Rank() < minRank {
			continue
		}
		if q != "" {
			if !strings.Contains(strings.ToLower(e.Message), q) &&
				!strings.Contains(strings.ToLower(e.Source), q) &&
				!strings.Contains(strings.ToLower(string(e.Level)), q) {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

// Clear drops all retained log entries.
func (l *Logger) Clear() {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.entries = l.entries[:0]
	cb := l.onChange
	l.mu.Unlock()

	if cb != nil {
		cb()
	}
}

// FormatPlain renders entries as plain text suitable for saving to a log file.
func FormatPlain(entries []domain.LogEntry) string {
	var b strings.Builder
	for _, e := range entries {
		ts := e.Time.Local().Format("2006-01-02 15:04:05")
		src := e.Source
		if src == "" {
			src = "app"
		}
		fmt.Fprintf(&b, "%s [%-5s] [%s] %s\n", ts, e.Level, src, e.Message)
	}
	return b.String()
}
