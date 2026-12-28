package discover

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"painless-new/internal/domain"
)

// ScanState describes the scanner lifecycle.
type ScanState string

const (
	ScanIdle      ScanState = "IDLE"
	ScanRunning   ScanState = "SCANNING"
	ScanPaused    ScanState = "PAUSED"
	ScanCompleted ScanState = "COMPLETED"
	ScanCanceled  ScanState = "CANCELED"
	ScanFailed    ScanState = "FAILED"
)

// ScanProgress is an immutable status snapshot pushed to UI listeners.
type ScanProgress struct {
	State          ScanState
	CurrentPath    string
	CheckedFiles   int64
	Discovered     int64
	Inserted       int64
	Duplicates     int64
	Errors         int64
	Elapsed        time.Duration
	LastError      string
	NewItems       []domain.MediaItem
	DuplicateItems []DuplicateMatch
}

// DuplicateMatch pairs a newly discovered file whose hash already exists in
// the catalog so the user can review both side-by-side.
type DuplicateMatch struct {
	SourceRelPath   string
	ExistingRelPath string
	FileHash        string
	FileSize        int64
	MIMEType        string
}

// MediaCatalog is the storage contract Scanner uses to persist discoveries.
type MediaCatalog interface {
	InsertBatch(ctx context.Context, items []domain.MediaItem) ([]domain.MediaItem, error)
	GetByHash(ctx context.Context, hash string) (domain.MediaItem, error)
}

// MediaIndexProvider is optionally implemented by MediaCatalog to preload
// existing hashes and (path -> file_size) entries in a single query before walking.
type MediaIndexProvider interface {
	ScanIndex(ctx context.Context) (hashes map[string]string, pathSizes map[string]int64, err error)
}

// AlbumCatalog is the optional storage contract for mapping parent folders to albums.
type AlbumCatalog interface {
	EnsureByName(ctx context.Context, name, relPath string) (domain.Album, error)
}

// ScanConfig configures a single Scanner run.
type ScanConfig struct {
	DriveRoot      string
	ScanRoot       string // empty defaults to DriveRoot
	AlbumsRelDir   string // excluded when scanning outside album folder
	IncludeAlbums  bool   // true for "Rescan Album Folder"
	IgnorePatterns []string
	WorkerCount    int
	BatchSize      int
	Media          MediaCatalog
	Albums         AlbumCatalog
	OnProgress     func(ScanProgress)
}

type scanJob struct {
	absPath string
	relPath string
	size    int64
}

type scanResult struct {
	item domain.MediaItem
	dup  *DuplicateMatch
	err  error
}

// ValidateScanRoot confirms target lies inside driveRoot (preventing traversal escapes).
func ValidateScanRoot(driveRoot, target string) (string, error) {
	rootAbs, err := filepath.Abs(driveRoot)
	if err != nil {
		return "", fmt.Errorf("resolve drive root: %w", err)
	}
	if strings.TrimSpace(target) == "" {
		return rootAbs, nil
	}
	cand := target
	if !filepath.IsAbs(cand) {
		cand = filepath.Join(rootAbs, cand)
	}
	candAbs, err := filepath.Abs(cand)
	if err != nil {
		return "", fmt.Errorf("resolve scan path: %w", err)
	}
	rel, err := filepath.Rel(rootAbs, candAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("scan path %q is outside active drive %q", target, rootAbs)
	}
	return candAbs, nil
}

// Scanner walks a drive concurrently, extracts metadata, hashes files,
// detects duplicates, and persists new rows in SQLite batches.
type Scanner struct {
	mu        sync.Mutex
	pauseCond *sync.Cond
	paused    bool
	state     ScanState
	status    ScanProgress
	cancel    context.CancelFunc
	startedAt time.Time
}

// NewScanner constructs an idle Scanner.
func NewScanner() *Scanner {
	s := &Scanner{state: ScanIdle, status: ScanProgress{State: ScanIdle}}
	s.pauseCond = sync.NewCond(&s.mu)
	return s
}

// Status returns a snapshot of the scanner's current progress.
func (s *Scanner) Status() ScanProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := s.status
	cp.State = s.state
	if !s.startedAt.IsZero() && (s.state == ScanRunning || s.state == ScanPaused) {
		cp.Elapsed = time.Since(s.startedAt)
	}
	return cp
}

// Pause pauses new file processing until Resume or Stop.
func (s *Scanner) Pause() {
	s.mu.Lock()
	if s.state == ScanRunning {
		s.paused = true
		s.state = ScanPaused
		s.status.State = ScanPaused
	}
	s.mu.Unlock()
}

// Resume resumes a paused scan.
func (s *Scanner) Resume() {
	s.mu.Lock()
	if s.state == ScanPaused {
		s.paused = false
		s.state = ScanRunning
		s.status.State = ScanRunning
		s.pauseCond.Broadcast()
	}
	s.mu.Unlock()
}

// Stop cancels the running scan and wakes any paused workers immediately.
func (s *Scanner) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.paused = false
	s.pauseCond.Broadcast()
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Scanner) waitIfPaused(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.paused {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.pauseCond.Wait()
	}
	return ctx.Err()
}

// Scan executes the full scan pipeline synchronously until completion or cancellation.
func (s *Scanner) Scan(parentCtx context.Context, cfg ScanConfig) (ScanProgress, error) {
	scanRoot, err := ValidateScanRoot(cfg.DriveRoot, cfg.ScanRoot)
	if err != nil {
		return ScanProgress{State: ScanFailed, LastError: err.Error()}, err
	}
	driveAbs, _ := filepath.Abs(cfg.DriveRoot)

	workers := cfg.WorkerCount
	if workers <= 0 {
		// Cap default concurrency so USB/SD/HDD external drives aren't thrashed by too many parallel seeks.
		workers = min(4, max(2, runtime.NumCPU()))
	}
	batchSize := cfg.BatchSize
	if batchSize <= 0 {
		batchSize = 200
	}

	var knownHashes map[string]string
	var knownPaths map[string]int64
	if idx, ok := cfg.Media.(MediaIndexProvider); ok {
		if h, ps, idxErr := idx.ScanIndex(parentCtx); idxErr == nil {
			knownHashes = h
			knownPaths = ps
		}
	}

	ctx, cancel := context.WithCancel(parentCtx)
	defer cancel()

	// Wake paused workers immediately if ctx is canceled externally.
	stopWake := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.paused = false
			s.pauseCond.Broadcast()
			s.mu.Unlock()
		case <-stopWake:
		}
	}()
	defer close(stopWake)

	s.mu.Lock()
	s.cancel = cancel
	s.paused = false
	s.state = ScanRunning
	s.startedAt = time.Now()
	s.status = ScanProgress{State: ScanRunning}
	s.mu.Unlock()

	jobs := make(chan scanJob, workers*4)
	results := make(chan scanResult, workers*4)

	var writerErr error
	var writerDone sync.WaitGroup
	writerDone.Add(1)
	go func() {
		defer writerDone.Done()
		writerErr = s.runWriter(ctx, cfg, results, batchSize)
		if writerErr != nil {
			cancel()
		}
	}()

	var workerWG sync.WaitGroup
	for i := 0; i < workers; i++ {
		workerWG.Add(1)
		go func() {
			defer workerWG.Done()
			for job := range jobs {
				if err := s.waitIfPaused(ctx); err != nil {
					return
				}
				res := s.processFile(ctx, cfg, driveAbs, scanRoot, job, knownHashes)
				select {
				case results <- res:
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	// Producer: walk scanRoot
	albumsClean := strings.Trim(filepath.ToSlash(cfg.AlbumsRelDir), "/")
	walkErr := filepath.WalkDir(scanRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == scanRoot {
				return err
			}
			s.recordError()
			return nil
		}
		if err := s.waitIfPaused(ctx); err != nil {
			return err
		}
		relToDrive, relErr := filepath.Rel(driveAbs, p)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(relToDrive)
		if d.IsDir() {
			if p == scanRoot {
				return nil
			}
			if !cfg.IncludeAlbums && albumsClean != "" && strings.EqualFold(relSlash, albumsClean) {
				return filepath.SkipDir
			}
			if ShouldIgnoreDir(relSlash, cfg.IgnorePatterns) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if ShouldIgnoreFile(relSlash, cfg.IgnorePatterns) {
			return nil
		}
		if !HasMediaExtension(p) {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			s.recordError()
			return nil
		}
		s.recordChecked(relSlash)
		if existingSize, ok := knownPaths[relSlash]; ok && existingSize == info.Size() {
			return nil
		}
		select {
		case jobs <- scanJob{absPath: p, relPath: relSlash, size: info.Size()}:
		case <-ctx.Done():
			return ctx.Err()
		}
		return nil
	})

	close(jobs)
	workerWG.Wait()
	close(results)
	writerDone.Wait()

	finalErr := writerErr
	if finalErr == nil && walkErr != nil && !errors.Is(walkErr, context.Canceled) {
		finalErr = walkErr
	}

	s.mu.Lock()
	s.cancel = nil
	s.status.Elapsed = time.Since(s.startedAt)
	switch {
	case finalErr != nil:
		s.state = ScanFailed
		s.status.State = ScanFailed
		s.status.LastError = finalErr.Error()
	case ctx.Err() != nil:
		s.state = ScanCanceled
		s.status.State = ScanCanceled
	default:
		s.state = ScanCompleted
		s.status.State = ScanCompleted
	}
	snap := s.status
	s.mu.Unlock()

	if cfg.OnProgress != nil {
		cfg.OnProgress(snap)
	}
	return snap, finalErr
}

func (s *Scanner) processFile(ctx context.Context, cfg ScanConfig, driveAbs, scanRoot string, job scanJob, knownHashes map[string]string) scanResult {
	ext := strings.ToLower(filepath.Ext(job.absPath))
	fallback, ok := mediaExtensions[ext]
	if !ok {
		return scanResult{}
	}
	f, err := os.Open(job.absPath)
	if err != nil {
		return scanResult{err: err}
	}
	defer func() { _ = f.Close() }()

	mimeType := detectMIMEFromFile(f, fallback)
	hash, err := hashFile(f, job.size)
	if err != nil {
		return scanResult{err: err}
	}
	if knownHashes != nil {
		if existingPath, exists := knownHashes[hash]; exists {
			return scanResult{
				dup: &DuplicateMatch{
					SourceRelPath:   job.relPath,
					ExistingRelPath: existingPath,
					FileHash:        hash,
					FileSize:        job.size,
					MIMEType:        mimeType,
				},
			}
		}
	} else if cfg.Media != nil {
		if existing, err := cfg.Media.GetByHash(ctx, hash); err == nil {
			return scanResult{
				dup: &DuplicateMatch{
					SourceRelPath:   job.relPath,
					ExistingRelPath: existing.CurrentRelativePath,
					FileHash:        hash,
					FileSize:        job.size,
					MIMEType:        mimeType,
				},
			}
		}
	}
	_, durSec, metaJSON := extractMetadataFromFile(f, job.size, mimeType)

	var albumID *int64
	if cfg.Albums != nil && cfg.IncludeAlbums {
		parentRel, relErr := filepath.Rel(scanRoot, filepath.Dir(job.absPath))
		if relErr == nil && parentRel != "." && parentRel != "" {
			albumName := path.Base(filepath.ToSlash(parentRel))
			albumsBase := strings.Trim(filepath.ToSlash(cfg.AlbumsRelDir), "/")
			relAlbum := path.Join(albumsBase, albumName)
			if album, err := cfg.Albums.EnsureByName(ctx, albumName, relAlbum); err == nil {
				id := album.ID
				albumID = &id
			}
		}
	}

	_ = driveAbs
	return scanResult{
		item: domain.MediaItem{
			FileHash:             hash,
			OriginalRelativePath: job.relPath,
			CurrentRelativePath:  job.relPath,
			FileSize:             job.size,
			MIMEType:             mimeType,
			DurationSeconds:      durSec,
			MetadataJSON:         metaJSON,
			AlbumID:              albumID,
		},
	}
}

func (s *Scanner) runWriter(ctx context.Context, cfg ScanConfig, results <-chan scanResult, batchSize int) error {
	var batch []domain.MediaItem
	seenInBatch := make(map[string]string)
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		toWrite := batch
		batch = nil
		if cfg.Media != nil {
			inserted, err := cfg.Media.InsertBatch(ctx, toWrite)
			if err != nil {
				return err
			}
			// Only commit hashes after a successful DB batch insert.
			s.mu.Lock()
			s.status.Inserted += int64(len(inserted))
			s.status.NewItems = append(s.status.NewItems, inserted...)
			snap := s.status
			snap.Elapsed = time.Since(s.startedAt)
			s.mu.Unlock()
			if cfg.OnProgress != nil {
				cfg.OnProgress(snap)
			}
		} else {
			s.mu.Lock()
			s.status.NewItems = append(s.status.NewItems, toWrite...)
			snap := s.status
			snap.Elapsed = time.Since(s.startedAt)
			s.mu.Unlock()
			if cfg.OnProgress != nil {
				cfg.OnProgress(snap)
			}
		}
		return nil
	}

	for {
		select {
		case res, ok := <-results:
			if !ok {
				return flush()
			}
			if res.err != nil {
				s.recordError()
				continue
			}
			if res.dup != nil {
				s.mu.Lock()
				s.status.Duplicates++
				s.status.DuplicateItems = append(s.status.DuplicateItems, *res.dup)
				s.mu.Unlock()
				continue
			}
			if res.item.FileHash == "" {
				continue
			}
			if existingPath, dup := seenInBatch[res.item.FileHash]; dup {
				s.mu.Lock()
				s.status.Duplicates++
				s.status.DuplicateItems = append(s.status.DuplicateItems, DuplicateMatch{
					SourceRelPath:   res.item.CurrentRelativePath,
					ExistingRelPath: existingPath,
					FileHash:        res.item.FileHash,
					FileSize:        res.item.FileSize,
					MIMEType:        res.item.MIMEType,
				})
				s.mu.Unlock()
				continue
			}
			seenInBatch[res.item.FileHash] = res.item.CurrentRelativePath
			s.mu.Lock()
			s.status.Discovered++
			s.mu.Unlock()

			batch = append(batch, res.item)
			if len(batch) >= batchSize {
				if err := flush(); err != nil {
					// Drain remaining results so workers never block on send.
					for range results {
					}
					return err
				}
			}
		case <-ticker.C:
			if err := flush(); err != nil {
				for range results {
				}
				return err
			}
			s.emitProgress(cfg.OnProgress)
		}
	}
}

func (s *Scanner) recordChecked(relPath string) {
	s.mu.Lock()
	s.status.CheckedFiles++
	s.status.CurrentPath = relPath
	s.mu.Unlock()
}

func (s *Scanner) recordError() {
	s.mu.Lock()
	s.status.Errors++
	s.mu.Unlock()
}

func (s *Scanner) emitProgress(fn func(ScanProgress)) {
	if fn == nil {
		return
	}
	s.mu.Lock()
	snap := s.status
	snap.Elapsed = time.Since(s.startedAt)
	s.mu.Unlock()
	fn(snap)
}
