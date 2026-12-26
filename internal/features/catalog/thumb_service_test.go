package catalog

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"painless-new/internal/domain"
)

func writeTestJPEG(t *testing.T, path string, width, height int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 16), G: uint8(y * 32), B: 128, A: 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer file.Close()
	if err := jpeg.Encode(file, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg %s: %v", path, err)
	}
}

func newTestThumbServiceNoFFmpeg(t *testing.T, driveRoot string) *ThumbService {
	t.Helper()
	svc := NewThumbService(driveRoot)
	svc.ffmpeg = "/nonexistent-ffmpeg-test"
	svc.ffmpegFound = false
	t.Cleanup(svc.Close)
	return svc
}

func TestThumbServiceImageFallbackAndCacheHit(t *testing.T) {
	driveRoot := t.TempDir()
	relPath := filepath.Join("photos", "sample.jpg")
	srcPath := filepath.Join(driveRoot, relPath)
	writeTestJPEG(t, srcPath, 16, 8)

	svc := newTestThumbServiceNoFFmpeg(t, driveRoot)
	item := domain.MediaItem{
		FileHash:            "abc123def456",
		CurrentRelativePath: relPath,
		MIMEType:            "image/jpeg",
	}

	first, err := svc.Get(context.Background(), item)
	if err != nil {
		t.Fatalf("first Get failed: %v", err)
	}
	if _, err := ui.DecodeImage(first); err != nil {
		t.Fatalf("ui.DecodeImage failed on thumbnail bytes: %v", err)
	}

	diskPath := filepath.Join(driveRoot, ".media_thumbnails", "ab", "abc123def456.webp")
	if _, err := os.Stat(diskPath); err != nil {
		t.Fatalf("expected disk cache file at %s: %v", diskPath, err)
	}

	if err := os.Remove(srcPath); err != nil {
		t.Fatalf("remove source file: %v", err)
	}

	second, err := svc.Get(context.Background(), item)
	if err != nil {
		t.Fatalf("second Get failed after source removal: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("cached bytes mismatch: len first=%d, len second=%d", len(first), len(second))
	}
}

func TestThumbServiceUnsafeHashKeyContained(t *testing.T) {
	driveRoot := t.TempDir()
	relPath := filepath.Join("photos", "unsafe.jpg")
	writeTestJPEG(t, filepath.Join(driveRoot, relPath), 16, 8)

	svc := newTestThumbServiceNoFFmpeg(t, driveRoot)
	unsafeHash := "../bad:key"
	item := domain.MediaItem{
		FileHash:            unsafeHash,
		CurrentRelativePath: relPath,
		MIMEType:            "image/jpeg",
	}

	encoded, err := svc.Get(context.Background(), item)
	if err != nil {
		t.Fatalf("Get with unsafe hash failed: %v", err)
	}
	if _, err := ui.DecodeImage(encoded); err != nil {
		t.Fatalf("ui.DecodeImage failed: %v", err)
	}

	cacheRoot := filepath.Join(driveRoot, ".media_thumbnails")
	cachePath := svc.disk.path(unsafeHash)
	rel, err := filepath.Rel(cacheRoot, cachePath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("cache path %q escaped %q", cachePath, cacheRoot)
	}
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("expected safe cache file at %s: %v", cachePath, err)
	}
}

func TestThumbServiceVideoWithoutFFmpeg(t *testing.T) {
	driveRoot := t.TempDir()
	relPath := filepath.Join("videos", "clip.mp4")
	videoPath := filepath.Join(driveRoot, relPath)
	if err := os.MkdirAll(filepath.Dir(videoPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(videoPath, []byte("not a real video"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := newTestThumbServiceNoFFmpeg(t, driveRoot)
	item := domain.MediaItem{
		FileHash:            "vidhash001",
		CurrentRelativePath: relPath,
		MIMEType:            "video/mp4",
	}

	_, err := svc.Get(context.Background(), item)
	if !errors.Is(err, ErrNoFFmpeg) {
		t.Fatalf("Get err = %v, want ErrNoFFmpeg", err)
	}
}

func TestThumbServiceAudioUnsupported(t *testing.T) {
	driveRoot := t.TempDir()
	relPath := filepath.Join("audio", "track.mp3")
	audioPath := filepath.Join(driveRoot, relPath)
	if err := os.MkdirAll(filepath.Dir(audioPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(audioPath, []byte("audio bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := newTestThumbServiceNoFFmpeg(t, driveRoot)
	item := domain.MediaItem{
		FileHash:            "audhash001",
		CurrentRelativePath: relPath,
		MIMEType:            "audio/mpeg",
	}

	_, err := svc.Get(context.Background(), item)
	if !errors.Is(err, ErrUnsupportedType) {
		t.Fatalf("Get err = %v, want ErrUnsupportedType", err)
	}
}

func TestThumbServicePathEscapeRejected(t *testing.T) {
	driveRoot := t.TempDir()
	svc := newTestThumbServiceNoFFmpeg(t, driveRoot)
	item := domain.MediaItem{
		FileHash:            "escapehash",
		CurrentRelativePath: "../outside.jpg",
		MIMEType:            "image/jpeg",
	}

	if _, err := svc.Get(context.Background(), item); err == nil {
		t.Fatal("expected error for escaping relative path, got nil")
	}
}

func TestThumbServiceEmptyHash(t *testing.T) {
	svc := newTestThumbServiceNoFFmpeg(t, t.TempDir())
	item := domain.MediaItem{
		FileHash:            "",
		CurrentRelativePath: "photos/a.jpg",
		MIMEType:            "image/jpeg",
	}

	_, err := svc.Get(context.Background(), item)
	if !errors.Is(err, ErrNoHash) {
		t.Fatalf("Get err = %v, want ErrNoHash", err)
	}
}

func TestThumbServiceReadOnlyDiskBestEffort(t *testing.T) {
	driveRoot := t.TempDir()
	blockerPath := filepath.Join(driveRoot, ".media_thumbnails")
	if err := os.WriteFile(blockerPath, []byte("not a dir"), 0o644); err != nil {
		t.Fatalf("create blocker file: %v", err)
	}

	relPath := filepath.Join("photos", "ro.jpg")
	writeTestJPEG(t, filepath.Join(driveRoot, relPath), 16, 8)

	svc := newTestThumbServiceNoFFmpeg(t, driveRoot)
	item := domain.MediaItem{
		FileHash:            "rohash12345",
		CurrentRelativePath: relPath,
		MIMEType:            "image/jpeg",
	}

	encoded, err := svc.Get(context.Background(), item)
	if err != nil {
		t.Fatalf("Get failed on read-only disk simulation: %v", err)
	}
	if _, err := ui.DecodeImage(encoded); err != nil {
		t.Fatalf("ui.DecodeImage failed on in-memory fallback bytes: %v", err)
	}
}

func TestThumbServiceInvalidate(t *testing.T) {
	driveRoot := t.TempDir()
	relPath := filepath.Join("photos", "inv.jpg")
	srcPath := filepath.Join(driveRoot, relPath)
	writeTestJPEG(t, srcPath, 16, 8)

	svc := newTestThumbServiceNoFFmpeg(t, driveRoot)
	item := domain.MediaItem{
		FileHash:            "inv123456",
		CurrentRelativePath: relPath,
		MIMEType:            "image/jpeg",
	}

	if _, err := svc.Get(context.Background(), item); err != nil {
		t.Fatalf("initial Get failed: %v", err)
	}
	diskPath := svc.disk.path(item.FileHash)
	if _, err := os.Stat(diskPath); err != nil {
		t.Fatalf("expected disk cache entry before Invalidate: %v", err)
	}

	svc.Invalidate(item.FileHash)

	if _, ok := svc.mem.get(item.FileHash); ok {
		t.Fatal("expected memory cache entry removed after Invalidate")
	}
	if _, err := os.Stat(diskPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected disk cache entry removed after Invalidate, stat err = %v", err)
	}
}

func TestThrottlerPauseResumeAndCancel(t *testing.T) {
	throttler := NewThrottler()
	throttler.SetThrottled(true)
	if !throttler.IsThrottled() {
		t.Fatal("expected IsThrottled() true after SetThrottled(true)")
	}

	cancelCtx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if err := throttler.Wait(cancelCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait with canceled ctx err = %v, want context.DeadlineExceeded", err)
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- throttler.Wait(context.Background())
	}()

	time.Sleep(30 * time.Millisecond)
	select {
	case err := <-waitDone:
		t.Fatalf("Wait returned early while throttled: %v", err)
	default:
	}

	throttler.SetThrottled(false)
	select {
	case err := <-waitDone:
		if err != nil {
			t.Fatalf("Wait after Resume err = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Wait did not unblock after SetThrottled(false)")
	}
}

func TestThumbServiceConcurrentSameHash(t *testing.T) {
	driveRoot := t.TempDir()
	relPath := filepath.Join("photos", "concurrent.jpg")
	writeTestJPEG(t, filepath.Join(driveRoot, relPath), 16, 8)

	svc := newTestThumbServiceNoFFmpeg(t, driveRoot)
	item := domain.MediaItem{
		FileHash:            "concurrent1234",
		CurrentRelativePath: relPath,
		MIMEType:            "image/jpeg",
	}

	const workers = 8
	results := make([][]byte, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			results[idx], errs[idx] = svc.Get(context.Background(), item)
		}(i)
	}
	close(start)
	wg.Wait()

	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d err = %v", i, errs[i])
		}
		if _, err := ui.DecodeImage(results[i]); err != nil {
			t.Fatalf("worker %d ui.DecodeImage err = %v", i, err)
		}
		if !bytes.Equal(results[0], results[i]) {
			t.Fatalf("worker %d bytes differ from worker 0", i)
		}
	}
}

func TestThumbServiceCloseUnblocksAndCancels(t *testing.T) {
	svc := NewThumbService(t.TempDir())
	svc.SetThrottled(true)
	if !svc.Throttler().IsThrottled() {
		t.Fatal("expected throttler paused before Close")
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- svc.Throttler().Wait(context.Background())
	}()

	svc.Close()

	if svc.Throttler().IsThrottled() {
		t.Fatal("expected throttler unpaused after Close")
	}
	if !errors.Is(svc.ctx.Err(), context.Canceled) {
		t.Fatalf("expected service ctx canceled after Close, got %v", svc.ctx.Err())
	}
	select {
	case err := <-waitDone:
		if err != nil {
			t.Fatalf("Wait after Close err = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Wait did not unblock after Close")
	}
}
