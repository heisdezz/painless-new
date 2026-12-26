package format

import "fmt"

// DurationLabel formats a duration in seconds as "M:SS", or "H:MM:SS" when an
// hour or longer. Negative values are clamped to "0:00".
func DurationLabel(seconds int) string {
	if seconds < 0 {
		seconds = 0
	}
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	secs := seconds % 60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, secs)
	}
	return fmt.Sprintf("%d:%02d", minutes, secs)
}
