package mobilesync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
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

type fakeSyncStore struct {
	fakeStore
	page    MediaPage
	lastQ   MediaPageQuery
	pageErr error
}

func (f *fakeSyncStore) ListMediaPage(_ context.Context, q MediaPageQuery) (MediaPage, error) {
	f.lastQ = q
	if f.pageErr != nil {
		return MediaPage{}, f.pageErr
	}
	return f.page, nil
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

type fakeThumbStore struct {
	fakeStore
	gotHash string
	data    []byte
	err     error
}

func (f *fakeThumbStore) GenerateThumbnail(_ context.Context, fileHash string) ([]byte, error) {
	f.gotHash = fileHash
	return f.data, f.err
}

func TestMobileServerThumbnailOnDemandGeneration(t *testing.T) {
	s := newTestServer(t)
	base := s.URL()

	// Missing file without ThumbProvider still returns 404.
	code, _, _ := do(t, "GET", base+"/thumbnail/zz/missinghash.webp", "secret", "", nil)
	if code != http.StatusNotFound {
		t.Fatalf("missing without provider: got %d, want 404", code)
	}

	// With ThumbProvider, cache miss generates and returns 200 with bytes.
	ts := &fakeThumbStore{data: []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}}
	s.SetStore(ts)
	code, hdr, body := do(t, "GET", base+"/thumbnail/de/deadbeef1234.webp", "secret", "", nil)
	if code != http.StatusOK {
		t.Fatalf("on-demand thumbnail: got %d %q", code, body)
	}
	if ts.gotHash != "deadbeef1234" {
		t.Fatalf("gotHash = %q, want deadbeef1234", ts.gotHash)
	}
	if ct := hdr.Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("Content-Type = %q, want image/jpeg", ct)
	}
	if len(body) != len(ts.data) {
		t.Fatalf("body len = %d, want %d", len(body), len(ts.data))
	}

	// Generator error returns 404 cleanly so mobile shows a placeholder.
	ts.err = errors.New("unsupported")
	code, _, _ = do(t, "GET", base+"/thumbnail/de/failhash.webp", "secret", "", nil)
	if code != http.StatusNotFound {
		t.Fatalf("generator error: got %d, want 404", code)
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

func TestMobileServerMediaPaginationAndDelta(t *testing.T) {
	s := newTestServer(t)
	fs := &fakeSyncStore{
		page: MediaPage{
			Items:      []domain.MediaItem{{ID: 1, CurrentRelativePath: "a.jpg"}},
			NextCursor: "2026-12-28T05:00:00.000Z,1",
			HasMore:    true,
			Total:      5,
			Limit:      1,
			DeletedIDs: []int64{9},
			ServerTime: "2026-12-28T05:01:00.000Z",
		},
	}
	s.SetStore(fs)
	base := s.URL()

	// Invalid query params return 400.
	for _, query := range []string{"limit=0", "limit=abc", "since=not-a-time", "album_id=-2"} {
		code, _, _ := do(t, "GET", base+"/api/media?"+query, "secret", "", nil)
		if code != http.StatusBadRequest {
			t.Fatalf("%s: got %d, want 400", query, code)
		}
	}

	// Valid paginated/delta query returns JSON envelope and passes parsed query.
	since := "2026-12-28T04:00:00Z"
	target := base + "/api/media?limit=1&album_id=7&cursor=" + url.QueryEscape("2026-12-28T04:30:00.000Z,2") + "&since=" + url.QueryEscape(since)
	code, _, body := do(t, "GET", target, "secret", "", nil)
	if code != http.StatusOK {
		t.Fatalf("media page: got %d %s", code, body)
	}
	var got MediaPage
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("unmarshal MediaPage: %v (%s)", err, body)
	}
	if !got.HasMore || got.NextCursor != fs.page.NextCursor || got.Total != 5 || len(got.DeletedIDs) != 1 || got.DeletedIDs[0] != 9 {
		t.Fatalf("unexpected MediaPage: %+v", got)
	}
	if fs.lastQ.Limit != 1 || fs.lastQ.AlbumID == nil || *fs.lastQ.AlbumID != 7 || fs.lastQ.Since == nil {
		t.Fatalf("unexpected parsed query: %+v", fs.lastQ)
	}

	// Store invalid cursor error maps to 400.
	fs.pageErr = errors.New("invalid cursor format")
	code, _, _ = do(t, "GET", base+"/api/media?cursor=bad", "secret", "", nil)
	if code != http.StatusBadRequest {
		t.Fatalf("invalid cursor: got %d, want 400", code)
	}
}
