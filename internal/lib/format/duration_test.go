package format

import "testing"

func TestDurationLabel(t *testing.T) {
	cases := []struct {
		seconds int
		want    string
	}{
		{0, "0:00"},
		{-1, "0:00"},
		{-3661, "0:00"},
		{5, "0:05"},
		{65, "1:05"},
		{599, "9:59"},
		{3599, "59:59"},
		{3600, "1:00:00"},
		{3661, "1:01:01"},
	}
	for _, tc := range cases {
		if got := DurationLabel(tc.seconds); got != tc.want {
			t.Errorf("DurationLabel(%d) = %q, want %q", tc.seconds, got, tc.want)
		}
	}
}
