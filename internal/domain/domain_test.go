package domain

import "testing"

func TestIsSystemBootPath(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"", false},
		{"/", false},
		{"/boot", true},
		{"/boot/efi", true},
		{"/EFI", true},
		{"/sys/fs/cgroup", true},
		{"/proc", true},
		{"/run/media/user/USB", false},
		{"/Volumes/Photos", false},
		{"/Volumes/EFI", true},
		{"/System/Volumes/Preboot", true},
		{"/media/sdcard", false},
		{"/bootable-usb", false},
	}

	for _, tc := range cases {
		if got := IsSystemBootPath(tc.path); got != tc.want {
			t.Errorf("IsSystemBootPath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestDriveInfoUsedBytes(t *testing.T) {
	d := DriveInfo{TotalBytes: 1000, FreeBytes: 250}
	if got := d.UsedBytes(); got != 750 {
		t.Fatalf("UsedBytes() = %d, want 750", got)
	}
	over := DriveInfo{TotalBytes: 100, FreeBytes: 200}
	if got := over.UsedBytes(); got != 0 {
		t.Fatalf("UsedBytes() with Free > Total = %d, want 0", got)
	}
}

func TestScreenValidAndLabel(t *testing.T) {
	for _, s := range append(SidebarScreens(), ScreenSettings, ScreenViewer) {
		if !s.Valid() {
			t.Errorf("expected %q to be valid", s)
		}
		if s.Label() == "" {
			t.Errorf("expected %q to have non-empty label", s)
		}
	}
	if Screen("unknown").Valid() {
		t.Error("expected unknown screen to be invalid")
	}
}
