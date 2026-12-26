package driveconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultsOnMissingAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.AlbumLocation != "albums" || !s.LoadThumbs || !s.Autoplay || s.MobileSync.Port != 51790 {
		t.Fatalf("unexpected defaults: %+v", s)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".painless"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(dir), []byte("{nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err = Load(dir)
	if err == nil {
		t.Fatal("expected parse error for corrupt settings")
	}
	if s.AlbumLocation != "albums" {
		t.Fatalf("corrupt should fall back to defaults, got %+v", s)
	}
}

func TestSaveLoadRoundTripPreservesExplicitFalse(t *testing.T) {
	dir := t.TempDir()
	want := Defaults()
	want.LoadThumbs = false
	want.Autoplay = false
	want.AlbumLocation = "media/albums"
	want.MobileSync.Token = "tok123"
	if err := Save(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.LoadThumbs || got.Autoplay || got.AlbumLocation != "media/albums" || got.MobileSync.Token != "tok123" {
		t.Fatalf("round trip mismatch: %+v", got)
	}
	if Exists(dir) != true {
		t.Fatal("expected settings to exist")
	}
}

func TestAlbumDirValidation(t *testing.T) {
	dir := t.TempDir()
	s := Defaults()
	if got := s.AlbumDir(dir); got != filepath.Join(dir, "albums") {
		t.Fatalf("default album dir = %q", got)
	}
	s.AlbumLocation = "../escape"
	if got := s.AlbumDir(dir); got != filepath.Join(dir, "albums") {
		t.Fatalf("escaping album dir should fall back, got %q", got)
	}
	s.AlbumLocation = "/etc/passwd"
	if got := s.AlbumDir(dir); got != filepath.Join(dir, "albums") {
		t.Fatalf("absolute outside album dir should fall back, got %q", got)
	}
	s.AlbumLocation = filepath.Join(dir, "custom")
	if got := s.AlbumDir(dir); got != filepath.Join(dir, "custom") {
		t.Fatalf("in-drive absolute album dir = %q", got)
	}
}
