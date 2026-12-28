package logging

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"painless-new/internal/domain"
)

func TestLoggerRingBufferAndFilter(t *testing.T) {
	l := New(3)
	var changes atomic.Int32
	l.SetOnChange(func() { changes.Add(1) })

	l.Debug("scan", "debug 1")
	l.Info("drive", "opened usb")
	l.Warn("backup", "slow disk")
	l.Error("backup", "write failed")

	entries := l.Entries()
	if len(entries) != 3 {
		t.Fatalf("len(entries) = %d, want 3", len(entries))
	}
	if entries[0].Message != "opened usb" || entries[2].Message != "write failed" {
		t.Fatalf("unexpected ring order: %+v", entries)
	}
	if changes.Load() != 4 {
		t.Fatalf("onChange count = %d, want 4", changes.Load())
	}

	filtered := l.Filter("backup", domain.LogLevelError)
	if len(filtered) != 1 || filtered[0].Message != "write failed" {
		t.Fatalf("unexpected filtered entries: %+v", filtered)
	}

	plain := FormatPlain(filtered)
	if !strings.Contains(plain, "[ERROR]") || !strings.Contains(plain, "[backup]") || !strings.Contains(plain, "write failed") {
		t.Fatalf("unexpected FormatPlain output: %q", plain)
	}

	l.Clear()
	if got := l.Entries(); len(got) != 0 {
		t.Fatalf("expected empty after Clear, got %d", len(got))
	}
	if changes.Load() != 5 {
		t.Fatalf("expected onChange after Clear, got %d", changes.Load())
	}
}

func TestLoggerConcurrency(t *testing.T) {
	l := New(50)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 40; j++ {
				l.Info("worker", "id=%d iter=%d", id, j)
				_ = l.Filter("id=", domain.LogLevelDebug)
			}
		}(i)
	}
	wg.Wait()
	if got := len(l.Entries()); got != 50 {
		t.Fatalf("len(entries) = %d, want 50", got)
	}
}
