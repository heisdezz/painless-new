package mobilesync

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"painless-new/internal/domain"
)

type fakeStore struct {
	albums []domain.Album
	media  []domain.MediaItem
}

func (f *fakeStore) ListAlbums(ctx context.Context) ([]domain.Album, error) { return f.albums, nil }
func (f *fakeStore) ListMedia(ctx context.Context) ([]domain.MediaItem, error) {
	return f.media, nil
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	drive := filepath.Join(dir, "drive")
	stage := filepath.Join(dir, "stage")
	if err := os.MkdirAll(filepath.Join(drive, "media"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(drive, ".media_thumbnails", "ab"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "0123456789abcdef"
	if err := os.WriteFile(filepath.Join(drive, "media", "sample.txt"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(drive, ".media_thumbnails", "ab", "abc.webp"), []byte("fake-webp"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewServer(Config{Port: 0, Token: "secret", DriveRoot: drive, StageDir: stage})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	return s
}

func do(t *testing.T, method, target, token, body string, headers map[string]string) (int, http.Header, string) {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, target, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(data)
}

func TestMobileServerAuth(t *testing.T) {
	s := newTestServer(t)
	base := s.URL()
	code, _, _ := do(t, "GET", base+"/api/health", "", "", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("no token: got %d, want 401", code)
	}
	code, _, _ = do(t, "GET", base+"/api/health", "wrong", "", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("wrong token: got %d, want 401", code)
	}
	code, _, body := do(t, "GET", base+"/api/health", "secret", "", nil)
	if code != http.StatusOK || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("health: got %d %s", code, body)
	}
}

func TestMobileServerListEndpoints(t *testing.T) {
	s := newTestServer(t)
	s.SetStore(&fakeStore{albums: []domain.Album{{ID: 1, Name: "Music"}}})
	base := s.URL()
	code, _, body := do(t, "GET", base+"/api/albums", "secret", "", nil)
	if code != http.StatusOK || !strings.Contains(body, "Music") {
		t.Fatalf("albums: got %d %s", code, body)
	}
	code, _, _ = do(t, "GET", base+"/api/media", "secret", "", nil)
	if code != http.StatusOK {
		t.Fatalf("media: got %d, want 200", code)
	}
}

func TestMobileServerFileRange(t *testing.T) {
	s := newTestServer(t)
	base := s.URL()
	req, _ := http.NewRequest("GET", base+"/file/media/sample.txt", nil)
	req.Header.Set("Range", "bytes=0-3")
	req.Header.Set("Authorization", "Bearer secret")
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("range status: got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Range"); !strings.HasPrefix(got, "bytes 0-3/16") {
		t.Fatalf("content-range: %q", got)
	}
	data, _ := io.ReadAll(resp.Body)
	if string(data) != "0123" {
		t.Fatalf("range body: %q", data)
	}
}

func TestMobileServerThumbnail(t *testing.T) {
	s := newTestServer(t)
	base := s.URL()
	code, _, body := do(t, "GET", base+"/thumbnail/ab/abc.webp", "secret", "", nil)
	if code != http.StatusOK || !strings.Contains(body, "fake-webp") {
		t.Fatalf("thumbnail: got %d %s", code, body)
	}
}

func TestMobileServerUpload(t *testing.T) {
	s := newTestServer(t)
	base := s.URL()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", "hello.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("hi")); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("POST", base+"/upload", bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload status: %d %s", resp.StatusCode, data)
	}
	entries, err := os.ReadDir(s.StageDir())
	if err != nil || len(entries) != 1 || entries[0].Name() != "hello.txt" {
		t.Fatalf("stage dir: %v %v", entries, err)
	}
	stored, err := os.ReadFile(filepath.Join(s.StageDir(), "hello.txt"))
	if err != nil || string(stored) != "hi" {
		t.Fatalf("upload content: %q %v", stored, err)
	}
}

func TestMobileServerPortInUse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	s2 := NewServer(Config{Port: ln.Addr().(*net.TCPAddr).Port, Token: "t"})
	if err := s2.Start(); err == nil {
		t.Fatal("expected port conflict error")
	}
}

func TestNilServerAccessorsDoNotPanic(t *testing.T) {
	var s *Server
	if got := s.Token(); got != "" {
		t.Fatalf("nil Token = %q, want empty", got)
	}
	if got := s.URL(); got != "" {
		t.Fatalf("nil URL = %q, want empty", got)
	}
	s.Stop() // must not panic
	if err := s.Start(); err == nil {
		t.Fatal("nil Start must return an error")
	}
}
