// Package catalog provides thumbnail generation, caching, and throttling for
// the portable media catalog.
package catalog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"painless-new/internal/domain"
)

var (
	// ErrNoHash reports a media item with an empty FileHash.
	ErrNoHash = errors.New("media item has no file hash")
	// ErrUnsupportedType reports a media kind that cannot be thumbnailed.
	ErrUnsupportedType = errors.New("unsupported media type for thumbnail")
	// ErrNoFFmpeg reports that video thumbnail extraction requires ffmpeg.
	ErrNoFFmpeg = errors.New("ffmpeg is not available")
	// ErrOversizedImage reports an image exceeding the pure-Go decode pixel limit.
	ErrOversizedImage = errors.New("image exceeds the decode pixel limit")
)

const (
	defaultMaxDimension   = 320
	defaultQuality        = 80
	defaultSeek           = time.Second
	defaultMemoryCapacity = 256
	defaultConcurrency    = 2
	inflightTimeout       = 30 * time.Second
	ffmpegTimeout         = 20 * time.Second
)

var maxDecodePixels = int64(16 * 1024 * 1024) // 16 MP

type inflightCall struct {
	done    chan struct{}
	encoded []byte
	err     error
	waiters int
	cancel  context.CancelFunc
}

// ThumbService resolves thumbnails from an in-memory LRU, then the on-drive
// cache (<drive>/.media_thumbnails/<prefix>/<key>.webp), then by generating
// bytes via ffmpeg (preferred WebP) or a pure-Go image fallback.
//
// Format contract: cached files always use the `.webp` filename for on-drive
// compatibility. When ffmpeg is unavailable or fails for an image, pure-Go
// JPEG fallback bytes are stored under that same `.webp` filename; callers
// must content-sniff bytes on decode (for example via ui.DecodeImage) instead
// of relying on the file extension.
type ThumbService struct {
	driveRoot    string
	ffmpeg       string
	ffmpegFound  bool
	maxDimension int
	quality      int
	seek         time.Duration
	disk         *diskCache
	mem          *memoryCache
	throttle     *Throttler
	sem          chan struct{}
	inflightMu   sync.Mutex
	inflight     map[string]*inflightCall
	ctx          context.Context
	cancel       context.CancelFunc
}

// NewThumbService constructs a ThumbService rooted at driveRoot.
func NewThumbService(driveRoot string) *ThumbService {
	ffmpegPath, err := exec.LookPath("ffmpeg")
	ffmpegFound := err == nil && ffmpegPath != ""
	ctx, cancel := context.WithCancel(context.Background())
	return &ThumbService{
		driveRoot:    driveRoot,
		ffmpeg:       ffmpegPath,
		ffmpegFound:  ffmpegFound,
		maxDimension: defaultMaxDimension,
		quality:      defaultQuality,
		seek:         defaultSeek,
		disk:         newDiskCache(driveRoot),
		mem:          newMemoryCache(defaultMemoryCapacity),
		throttle:     NewThrottler(),
		sem:          make(chan struct{}, defaultConcurrency),
		inflight:     make(map[string]*inflightCall),
		ctx:          ctx,
		cancel:       cancel,
	}
}

// Throttler returns the subprocess pause gate for coordinating background work.
func (s *ThumbService) Throttler() *Throttler {
	return s.throttle
}

// SetThrottled pauses or resumes thumbnail generation.
func (s *ThumbService) SetThrottled(throttled bool) {
	s.throttle.SetThrottled(throttled)
}

// Close resumes any paused subprocesses and cancels inflight work.
func (s *ThumbService) Close() {
	s.throttle.Resume()
	s.cancel()
}

// Invalidate removes a thumbnail from memory and best-effort from the disk cache.
func (s *ThumbService) Invalidate(fileHash string) {
	s.mem.remove(fileHash)
	_ = s.disk.remove(fileHash)
}

// Get returns encoded thumbnail bytes for item, checking memory, disk cache,
// inflight work, and finally generating the thumbnail.
func (s *ThumbService) Get(ctx context.Context, item domain.MediaItem) ([]byte, error) {
	if item.FileHash == "" {
		return nil, ErrNoHash
	}
	if encoded, ok := s.cached(item.FileHash); ok {
		return encoded, nil
	}

	s.inflightMu.Lock()
	call, ok := s.inflight[item.FileHash]
	if ok {
		call.waiters++
	} else {
		callCtx, cancel := context.WithTimeout(s.ctx, inflightTimeout)
		call = &inflightCall{
			done:    make(chan struct{}),
			waiters: 1,
			cancel:  cancel,
		}
		s.inflight[item.FileHash] = call
		go s.runInflight(callCtx, call, item)
	}
	s.inflightMu.Unlock()

	select {
	case <-call.done:
		return call.encoded, call.err
	case <-ctx.Done():
		s.inflightMu.Lock()
		select {
		case <-call.done:
			s.inflightMu.Unlock()
			return call.encoded, call.err
		default:
			call.waiters--
			if call.waiters == 0 {
				if s.inflight[item.FileHash] == call {
					delete(s.inflight, item.FileHash)
				}
				call.cancel()
			}
			s.inflightMu.Unlock()
			return nil, ctx.Err()
		}
	}
}

func (s *ThumbService) runInflight(ctx context.Context, call *inflightCall, item domain.MediaItem) {
	defer func() {
		call.cancel()
		s.inflightMu.Lock()
		if s.inflight[item.FileHash] == call {
			delete(s.inflight, item.FileHash)
		}
		close(call.done)
		s.inflightMu.Unlock()
	}()

	encoded, err := s.generateAndCache(ctx, item)
	call.encoded, call.err = encoded, err
}

func (s *ThumbService) generateAndCache(ctx context.Context, item domain.MediaItem) ([]byte, error) {
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := s.throttle.Wait(ctx); err != nil {
		return nil, err
	}
	if encoded, ok := s.cached(item.FileHash); ok {
		return encoded, nil
	}

	encoded, err := s.generate(ctx, item)
	if err != nil {
		return nil, err
	}
	s.mem.put(item.FileHash, encoded)
	// Disk persistence is best-effort so read-only drives still serve in-memory thumbnails.
	_ = s.disk.put(item.FileHash, encoded)
	return encoded, nil
}

func (s *ThumbService) cached(hash string) ([]byte, bool) {
	if encoded, ok := s.mem.get(hash); ok {
		return encoded, true
	}
	if encoded, ok := s.disk.get(hash); ok {
		s.mem.put(hash, encoded)
		return encoded, true
	}
	return nil, false
}

func (s *ThumbService) generate(ctx context.Context, item domain.MediaItem) ([]byte, error) {
	source, err := s.sourcePath(item)
	if err != nil {
		return nil, err
	}
	switch item.Kind() {
	case domain.MediaKindImage:
		if s.ffmpegFound {
			encoded, err := s.extractImageFFmpeg(ctx, source)
			if err == nil {
				return encoded, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		// Fallback JPEG bytes are cached under the `.webp` filename for
		// on-drive compatibility; readers content-sniff via ui.DecodeImage.
		return s.pureGoImageThumb(source)
	case domain.MediaKindVideo:
		if !s.ffmpegFound {
			return nil, fmt.Errorf("%w: video thumbnail requires ffmpeg", ErrNoFFmpeg)
		}
		return s.extractVideoFFmpeg(ctx, source)
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedType, item.MIMEType)
	}
}

func (s *ThumbService) sourcePath(item domain.MediaItem) (string, error) {
	relative := item.CurrentRelativePath
	if relative == "" {
		relative = item.OriginalRelativePath
	}
	if relative == "" {
		return "", errors.New("media item has no file path")
	}
	if filepath.IsAbs(relative) {
		return "", fmt.Errorf("media path must be relative: %q", relative)
	}
	root := filepath.Clean(s.driveRoot)
	resolved := filepath.Clean(filepath.Join(root, relative))
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("media path escapes drive root: %q", relative)
	}
	return resolved, nil
}

func (s *ThumbService) scaleFilter() string {
	return fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease", s.maxDimension, s.maxDimension)
}

func (s *ThumbService) extractImageFFmpeg(ctx context.Context, source string) ([]byte, error) {
	return s.runFFmpeg(
		ctx,
		"-y", "-i", source, "-frames:v", "1", "-vf", s.scaleFilter(),
		"-c:v", "libwebp", "-quality", strconv.Itoa(s.quality),
		"-f", "webp", "pipe:1",
	)
}

func (s *ThumbService) extractVideoFFmpeg(ctx context.Context, source string) ([]byte, error) {
	filter := s.scaleFilter()
	seekArgs := func(at time.Duration) []string {
		return []string{
			"-y",
			"-ss", strconv.FormatFloat(at.Seconds(), 'f', -1, 64),
			"-i", source, "-frames:v", "1", "-vf", filter,
			"-c:v", "libwebp", "-quality", strconv.Itoa(s.quality),
			"-f", "webp", "pipe:1",
		}
	}
	encoded, err := s.runFFmpeg(ctx, seekArgs(s.seek)...)
	if err == nil || s.seek <= 0 || ctx.Err() != nil {
		return encoded, err
	}
	return s.runFFmpeg(ctx, seekArgs(0)...)
}

func (s *ThumbService) runFFmpeg(ctx context.Context, args ...string) ([]byte, error) {
	tctx, cancel := context.WithTimeout(ctx, ffmpegTimeout)
	defer cancel()

	cmd := exec.CommandContext(tctx, s.ffmpeg, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", s.ffmpeg, err)
	}
	unregister := s.throttle.register(cmd)
	defer unregister()

	if err := cmd.Wait(); err != nil {
		if tctx.Err() != nil {
			return nil, tctx.Err()
		}
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if stdout.Len() == 0 {
		return nil, errors.New("ffmpeg produced no image")
	}
	return stdout.Bytes(), nil
}

// pureGoImageThumb decodes JPEG/PNG/GIF/WebP within maxDecodePixels, fits to
// maxDimension without upscaling, and encodes JPEG fallback bytes. Those bytes
// are stored under the `.webp` cache filename for on-drive compatibility;
// readers content-sniff via ui.DecodeImage.
func (s *ThumbService) pureGoImageThumb(source string) ([]byte, error) {
	file, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	cfg, _, err := image.DecodeConfig(file)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", source, err)
	}
	if pixels := int64(cfg.Width) * int64(cfg.Height); pixels > maxDecodePixels {
		return nil, fmt.Errorf("decode %s: %w (%dx%d > %d px)", source, ErrOversizedImage, cfg.Width, cfg.Height, maxDecodePixels)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("decode %s: %w", source, err)
	}
	decoded, _, err := image.Decode(file)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", source, err)
	}

	resized := resizeImage(decoded, s.maxDimension)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, resized, &jpeg.Options{Quality: s.quality}); err != nil {
		return nil, fmt.Errorf("encode fallback jpeg for %s: %w", source, err)
	}
	return buf.Bytes(), nil
}

func resizeImage(src image.Image, maxDimension int) image.Image {
	if maxDimension < 1 {
		return src
	}
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return src
	}
	scale := math.Min(1, float64(maxDimension)/float64(max(width, height)))
	targetWidth := max(1, int(math.Round(float64(width)*scale)))
	targetHeight := max(1, int(math.Round(float64(height)*scale)))
	if targetWidth == width && targetHeight == height {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, targetWidth, targetHeight))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)
	return dst
}
