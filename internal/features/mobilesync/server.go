package mobilesync

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"painless-new/internal/domain"
)

const (
	// DefaultPort is the documented default LAN server port.
	DefaultPort = 51790
	// thumbRootName is the on-drive thumbnail cache directory name.
	thumbRootName = ".media_thumbnails"
	// uploadFormField is the multipart form field name for uploaded files.
	uploadFormField = "file"
)

// Config holds the server configuration. Token is auto-generated when empty.
type Config struct {
	Port      int
	Token     string
	DriveRoot string
	StageDir  string
}

// Server is a token-authenticated HTTP server exposing the active drive's
// library, thumbnails, media files (with HTTP 206 range support via
// http.ServeContent), and file uploads into the drive staging directory.
type Server struct {
	mu        sync.Mutex
	ln        net.Listener
	srv       *http.Server
	token     string
	handler   http.Handler
	store     Store
	driveRoot string
	stageDir  string
	port      int
}

// NewServer builds a Server with the given config. A missing token is
// auto-generated (32 random hex bytes).
func NewServer(cfg Config) *Server {
	if cfg.Token == "" {
		cfg.Token = EnsureToken("")
	}
	s := &Server{
		token:     cfg.Token,
		store:     nil,
		driveRoot: cfg.DriveRoot,
		stageDir:  cfg.StageDir,
		port:      cfg.Port,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/albums", s.handleAlbums)
	mux.HandleFunc("GET /api/media", s.handleMedia)
	mux.HandleFunc("GET /thumbnail/{key...}", s.handleThumbnail)
	mux.HandleFunc("GET /file/{path...}", s.handleFile)
	mux.HandleFunc("POST /upload", s.handleUpload)
	s.handler = s.auth(mux)
	return s
}

// SetStore installs the data access store (library listing endpoints).
func (s *Server) SetStore(store Store) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.store = store
}

// SetDriveRoot sets the drive root used to resolve thumbnails and media files.
func (s *Server) SetDriveRoot(root string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.driveRoot = root
}

// SetStageDir sets the directory uploads are stored in.
func (s *Server) SetStageDir(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stageDir = dir
}

// Start listens on all interfaces at Port (port 0 picks a free port) and
// serves until Stop. Binding the wildcard (not loopback) is what makes
// the server reachable from a phone on the same LAN; URL reports the
// primary LAN address for pairing.
func (s *Server) Start() error {
	if s == nil {
		return errors.New("mobile sync server not initialized")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln != nil {
		return nil
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", s.port))
	if err != nil {
		return fmt.Errorf("listen mobile sync server: %w", err)
	}
	s.ln = ln
	srv := &http.Server{Handler: s.handler}
	s.srv = srv
	go func() { _ = srv.Serve(ln) }()
	return nil
}

// Stop shuts the server down and waits for in-flight requests to finish.
// It is safe to call multiple times and before/after Start.
func (s *Server) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	ln := s.ln
	s.ln = nil
	s.mu.Unlock()
	if ln != nil {
		_ = ln.Close()
	}
	if s.srv != nil {
		_ = s.srv.Shutdown(context.Background())
		s.mu.Lock()
		s.srv = nil
		s.mu.Unlock()
	}
}

// URL returns the reachable base URL using the host's primary private
// LAN address (http://<lan-ip>:PORT), falling back to loopback when no
// LAN address exists. Empty while the server is stopped.
func (s *Server) URL() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return ""
	}
	port := s.port
	if addr, ok := s.ln.Addr().(*net.TCPAddr); ok && addr.Port != 0 {
		port = addr.Port
	}
	if hostport, err := LANAddress(port); err == nil {
		return "http://" + hostport
	}
	return "http://127.0.0.1:" + strconv.Itoa(port)
}

// LANAddress returns the first private non-loopback IPv4 address of this
// host joined with port, for QR pairing and on-screen instructions. It
// falls back to any non-loopback IPv4, and errors when none exists (the
// caller then uses loopback).
func LANAddress(port int) (string, error) {
	if port <= 0 {
		port = DefaultPort
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", fmt.Errorf("enumerate interfaces: %w", err)
	}
	fallback := ""
	for _, addr := range addrs {
		ipnet, ok := addr.(*net.IPNet)
		if !ok || ipnet.IP.To4() == nil || ipnet.IP.IsLoopback() {
			continue
		}
		candidate := net.JoinHostPort(ipnet.IP.String(), strconv.Itoa(port))
		if ipnet.IP.IsPrivate() {
			return candidate, nil
		}
		if fallback == "" {
			fallback = candidate
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	return "", errors.New("no non-loopback IPv4 address found")
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleAlbums(w http.ResponseWriter, r *http.Request) {
	store := s.currentStore()
	if store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	albums, err := store.ListAlbums(r.Context())
	if err != nil {
		http.Error(w, "list albums: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, albums)
}

func (s *Server) handleMedia(w http.ResponseWriter, r *http.Request) {
	store := s.currentStore()
	if store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}

	q := r.URL.Query()
	rawLimit := strings.TrimSpace(q.Get("limit"))
	rawCursor := strings.TrimSpace(q.Get("cursor"))
	rawSince := strings.TrimSpace(q.Get("since"))
	rawAlbumID := strings.TrimSpace(q.Get("album_id"))

	// Keep GET /api/media backwards-compatible when no pagination/delta params are sent.
	if rawLimit == "" && rawCursor == "" && rawSince == "" && rawAlbumID == "" {
		items, err := store.ListMedia(r.Context())
		if err != nil {
			http.Error(w, "list media: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if items == nil {
			items = []domain.MediaItem{}
		}
		writeJSON(w, items)
		return
	}

	syncStore, ok := store.(SyncStore)
	if !ok {
		http.Error(w, "paginated sync unavailable", http.StatusNotImplemented)
		return
	}

	var pq MediaPageQuery
	if rawLimit != "" {
		n, err := strconv.Atoi(rawLimit)
		if err != nil || n <= 0 {
			http.Error(w, "invalid limit", http.StatusBadRequest)
			return
		}
		pq.Limit = n
	}
	if rawCursor != "" {
		pq.Cursor = rawCursor
	}
	if rawSince != "" {
		ts, err := time.Parse(time.RFC3339Nano, rawSince)
		if err != nil {
			http.Error(w, "invalid since timestamp (expected RFC3339)", http.StatusBadRequest)
			return
		}
		utc := ts.UTC()
		pq.Since = &utc
	}
	if rawAlbumID != "" {
		id, err := strconv.ParseInt(rawAlbumID, 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "invalid album_id", http.StatusBadRequest)
			return
		}
		pq.AlbumID = &id
	}

	page, err := syncStore.ListMediaPage(r.Context(), pq)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "invalid cursor") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, "list media page: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, page)
}

func (s *Server) handleThumbnail(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !safeRelPath(key) {
		http.Error(w, "invalid thumbnail key", http.StatusBadRequest)
		return
	}
	root := s.currentDriveRoot()
	if root == "" {
		http.NotFound(w, r)
		return
	}
	target := filepath.Join(root, thumbRootName, filepath.FromSlash(key))
	if !withinPath(root, target) {
		http.Error(w, "invalid thumbnail path", http.StatusBadRequest)
		return
	}
	f, err := os.Open(target)
	if err == nil {
		defer f.Close()
		info, statErr := f.Stat()
		if statErr == nil && !info.IsDir() {
			http.ServeContent(w, r, filepath.Base(target), info.ModTime(), f)
			return
		}
	}

	// Cache miss: generate on demand via the optional ThumbProvider (backed by
	// desktop catalog.ThumbService) so ungenerated items render on mobile too.
	store := s.currentStore()
	tp, ok := store.(ThumbProvider)
	hash := thumbHashFromKey(key)
	if !ok || hash == "" {
		http.NotFound(w, r)
		return
	}
	data, genErr := tp.GenerateThumbnail(r.Context(), hash)
	if genErr != nil || len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func thumbHashFromKey(key string) string {
	base := path.Base(strings.TrimSpace(key))
	if base == "" || base == "." || base == "/" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(base), ".webp") {
		base = base[:len(base)-len(".webp")]
	}
	return strings.TrimSpace(base)
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	rel := strings.Trim(r.PathValue("path"), "/")
	root := s.currentDriveRoot()
	if root == "" || !safeRelPath(rel) {
		http.Error(w, "invalid file path", http.StatusBadRequest)
		return
	}
	target := filepath.Join(root, filepath.FromSlash(rel))
	if !withinPath(root, target) {
		http.Error(w, "invalid file path", http.StatusBadRequest)
		return
	}
	f, err := os.Open(target)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, filepath.Base(target), info.ModTime(), f)
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	stageDir := s.currentStageDir()
	if stageDir == "" {
		http.Error(w, "stage directory not configured", http.StatusInternalServerError)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<20)
	_ = r.ParseMultipartForm(32 << 20)
	f, header, err := r.FormFile(uploadFormField)
	if err != nil {
		http.Error(w, "missing file field: "+uploadFormField+": "+err.Error(), http.StatusBadRequest)
		return
	}
	defer f.Close()
	name := path.Base(header.Filename)
	if name == "" || name == "." || name == "/" {
		http.Error(w, "invalid file name", http.StatusBadRequest)
		return
	}
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		http.Error(w, "create stage dir: "+err.Error(), http.StatusInternalServerError)
		return
	}
	dest := filepath.Join(stageDir, name)
	tmp, err := os.CreateTemp(stageDir, ".upload-*")
	if err != nil {
		http.Error(w, "create temp file: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer os.Remove(tmp.Name())
	written, err := io.Copy(tmp, f)
	if err != nil {
		tmp.Close()
		http.Error(w, "save upload: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if err := tmp.Close(); err != nil {
		http.Error(w, "close upload: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if err := os.Rename(tmp.Name(), dest); err != nil {
		http.Error(w, "store upload: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"path": dest, "name": name, "size": written})
}

// auth requires a valid Bearer token (or X-Painless-Token) on every request.
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Authorization")
		var tok string
		if strings.HasPrefix(got, "Bearer ") {
			tok = strings.TrimSpace(got[len("Bearer "):])
		} else {
			tok = r.Header.Get("X-Painless-Token")
		}
		if !tokensEqual(tok, s.currentToken()) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="painless"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func tokensEqual(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// currentToken returns the active bearer token.
func (s *Server) currentToken() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token
}

// currentStore returns the active store.
func (s *Server) currentStore() Store {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store
}

// currentDriveRoot returns the active drive root.
func (s *Server) currentDriveRoot() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.driveRoot
}

// currentStageDir returns the active upload stage directory.
func (s *Server) currentStageDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stageDir
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// safeRelPath reports whether rel is a relative, traversal-free path.
func safeRelPath(rel string) bool {
	if rel == "" || rel == "." || rel == ".." {
		return false
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || strings.HasPrefix(clean, string(filepath.Separator)) {
		return false
	}
	return true
}

func withinPath(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// StageDir returns the configured upload stage directory.
func (s *Server) StageDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stageDir
}

// SetToken replaces the bearer token (used when the persisted drive config
// supplies one).
func (s *Server) SetToken(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token != "" {
		s.token = token
	}
}

// SetPort updates the configured listen port (0 keeps the current value).
func (s *Server) SetPort(port int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if port > 0 && port <= 65535 {
		s.port = port
	}
}

// Port returns the actual bound TCP port while running, or the configured
// listen port while stopped.
func (s *Server) Port() int {
	if s == nil {
		return DefaultPort
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln != nil {
		if addr, ok := s.ln.Addr().(*net.TCPAddr); ok && addr.Port != 0 {
			return addr.Port
		}
	}
	if s.port > 0 {
		return s.port
	}
	return DefaultPort
}

// IsRunning reports whether the server listener is currently active.
func (s *Server) IsRunning() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ln != nil
}

// Token returns the active bearer token.
func (s *Server) Token() string {
	return s.currentToken()
}
