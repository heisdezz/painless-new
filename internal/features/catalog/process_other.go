//go:build !linux && !darwin

package catalog

import "os/exec"

// Windows and other non-Unix targets lack SIGSTOP/SIGCONT. Throttler.Wait
// prevents new generation work from starting while paused.
func pauseProcess(cmd *exec.Cmd) error  { return nil }
func resumeProcess(cmd *exec.Cmd) error { return nil }
