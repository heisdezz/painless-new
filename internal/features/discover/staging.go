package discover

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
)

// JournalFileName is persisted atomically under <drive-root>/.painless/.
const JournalFileName = "staging-journal.json"

// StagingMediaStore is the DB interface required by StagingEngine.
type StagingMediaStore interface {
	GetByID(ctx context.Context, id int64) (domain.MediaItem, error)
	UpdatePath(ctx context.Context, id int64, newRelPath string) error
	MoveToAlbum(ctx context.Context, id int64, albumID *int64) error
	DeleteBatch(ctx context.Context, ids []int64) error
}

// StagingAlbumStore resolves or creates albums during consolidation.
type StagingAlbumStore interface {
	GetByID(ctx context.Context, id int64) (domain.Album, error)
	EnsureByName(ctx context.Context, name, relPath string) (domain.Album, error)
}

// StagingEngine holds pending file organization operations in deterministic order
// and executes them with atomic moves and a persistent rollback journal.
type StagingEngine struct {
	mu      sync.Mutex
	ops     map[string]domain.StagedOperation
	order   []string
	journal []domain.JournalEntry
}

// NewStagingEngine creates an empty StagingEngine.
func NewStagingEngine() *StagingEngine {
	return &StagingEngine{ops: make(map[string]domain.StagedOperation)}
}

// Stage queues or replaces a staged operation keyed by ID.
func (e *StagingEngine) Stage(op domain.StagedOperation) {
	if op.ID == "" {
		op.ID = fmt.Sprintf("%d:%s", op.MediaID, op.SourceRelPath)
	}
	if op.Status == "" {
		op.Status = domain.StagedStatusPending
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.ops[op.ID]; !exists {
		e.order = append(e.order, op.ID)
	}
	e.ops[op.ID] = op
}

// Unstage removes an operation by ID.
func (e *StagingEngine) Unstage(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.ops, id)
	for i, k := range e.order {
		if k == id {
			e.order = append(e.order[:i], e.order[i+1:]...)
			break
		}
	}
}

// SetAlbum updates the target album name for a staged Move operation.
func (e *StagingEngine) SetAlbum(id, albumName string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	op, ok := e.ops[id]
	if !ok {
		return
	}
	op.TargetAlbumName = strings.TrimSpace(albumName)
	op.TargetAlbumID = nil
	if op.Action == domain.StagedActionIgnore {
		op.Action = domain.StagedActionMove
	}
	e.ops[id] = op
}

// SetAction changes the staged action (move / delete / ignore) for id.
func (e *StagingEngine) SetAction(id string, action domain.StagedAction) {
	e.mu.Lock()
	defer e.mu.Unlock()
	op, ok := e.ops[id]
	if !ok {
		return
	}
	op.Action = action
	op.Status = domain.StagedStatusPending
	op.Error = ""
	e.ops[id] = op
}

// List returns operations in deterministic staged order.
func (e *StagingEngine) List() []domain.StagedOperation {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]domain.StagedOperation, 0, len(e.order))
	for _, id := range e.order {
		if op, ok := e.ops[id]; ok {
			out = append(out, op)
		}
	}
	return out
}

// Clear removes all staged operations.
func (e *StagingEngine) Clear() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ops = make(map[string]domain.StagedOperation)
	e.order = nil
}

// Journal returns a copy of persisted rollback entries from the last execution.
func (e *StagingEngine) Journal() []domain.JournalEntry {
	e.mu.Lock()
	defer e.mu.Unlock()
	cp := make([]domain.JournalEntry, len(e.journal))
	copy(cp, e.journal)
	return cp
}

// LoadJournal restores any persisted journal from <drive-root>/.painless/staging-journal.json.
func (e *StagingEngine) LoadJournal(driveRoot string) error {
	p := filepath.Join(driveRoot, driveconfig.DirName, JournalFileName)
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var entries []domain.JournalEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return err
	}
	e.mu.Lock()
	e.journal = entries
	e.mu.Unlock()
	return nil
}

func saveJournal(driveRoot string, entries []domain.JournalEntry) error {
	dir := filepath.Join(driveRoot, driveconfig.DirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	target := filepath.Join(dir, JournalFileName)
	if len(entries) == 0 {
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, JournalFileName+".tmp*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// Execute runs all pending staged operations deterministically against driveRoot.
// Failed items remain marked Failed with their error message; duplicates found
// during collision resolution are NEVER silently deleted unless Action==Delete.
func (e *StagingEngine) Execute(
	ctx context.Context,
	driveRoot, albumsRelDir string,
	media StagingMediaStore,
	albums StagingAlbumStore,
	onProgress func(done, total int),
) (domain.ExecutionReport, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	var report domain.ExecutionReport
	pendingIDs := make([]string, 0, len(e.order))
	for _, id := range e.order {
		if op, ok := e.ops[id]; ok && op.Status == domain.StagedStatusPending {
			pendingIDs = append(pendingIDs, id)
		}
	}
	sort.Strings(pendingIDs)
	report.Total = len(pendingIDs)

	albumsAbs := filepath.Join(driveRoot, filepath.FromSlash(strings.Trim(albumsRelDir, "/")))
	if albumsRelDir == "" {
		albumsAbs = filepath.Join(driveRoot, driveconfig.DefaultAlbumLocation)
	}
	if err := os.MkdirAll(albumsAbs, 0o755); err != nil {
		return report, fmt.Errorf("create albums dir: %w", err)
	}

	e.journal = nil
	for idx, id := range pendingIDs {
		if err := ctx.Err(); err != nil {
			_ = saveJournal(driveRoot, e.journal)
			return report, err
		}
		op := e.ops[id]
		var opErr error
		switch op.Action {
		case domain.StagedActionIgnore:
			op.Status = domain.StagedStatusDone
			report.Skipped++
		case domain.StagedActionDelete:
			opErr = e.execDelete(ctx, driveRoot, &op, media)
		case domain.StagedActionMove:
			var entry *domain.JournalEntry
			entry, opErr = e.execMove(ctx, driveRoot, albumsRelDir, &op, media, albums)
			if entry != nil {
				e.journal = append(e.journal, *entry)
				_ = saveJournal(driveRoot, e.journal)
			}
		default:
			opErr = fmt.Errorf("unsupported action %q", op.Action)
		}

		if opErr != nil {
			op.Status = domain.StagedStatusFailed
			op.Error = opErr.Error()
			report.Failed++
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %s", op.SourceRelPath, opErr.Error()))
		} else if op.Action != domain.StagedActionIgnore {
			op.Status = domain.StagedStatusDone
			op.Error = ""
			report.Succeeded++
		}
		e.ops[id] = op
		if onProgress != nil {
			onProgress(idx+1, report.Total)
		}
	}

	_ = saveJournal(driveRoot, e.journal)
	return report, nil
}

func (e *StagingEngine) execDelete(ctx context.Context, driveRoot string, op *domain.StagedOperation, media StagingMediaStore) error {
	srcAbs := filepath.Join(driveRoot, filepath.FromSlash(op.SourceRelPath))
	if err := os.Remove(srcAbs); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("delete file: %w", err)
	}
	if media != nil && op.MediaID > 0 {
		if err := media.DeleteBatch(ctx, []int64{op.MediaID}); err != nil {
			return fmt.Errorf("delete catalog row: %w", err)
		}
	}
	return nil
}

func (e *StagingEngine) execMove(
	ctx context.Context,
	driveRoot, albumsRelDir string,
	op *domain.StagedOperation,
	media StagingMediaStore,
	albums StagingAlbumStore,
) (*domain.JournalEntry, error) {
	srcAbs := filepath.Join(driveRoot, filepath.FromSlash(op.SourceRelPath))
	albumsClean := strings.Trim(filepath.ToSlash(albumsRelDir), "/")
	if albumsClean == "" {
		albumsClean = driveconfig.DefaultAlbumLocation
	}

	albumName := strings.TrimSpace(op.TargetAlbumName)
	var targetAlbumID *int64
	if op.TargetAlbumID != nil && albums != nil && albumName == "" {
		if a, err := albums.GetByID(ctx, *op.TargetAlbumID); err == nil {
			albumName = a.Name
			id := a.ID
			targetAlbumID = &id
		}
	}
	if albumName == "" {
		albumName = "unsorted"
	}
	safeAlbum := SanitizePathSegment(albumName)
	albumRel := path.Join(albumsClean, safeAlbum)
	if targetAlbumID == nil && albums != nil {
		if a, err := albums.EnsureByName(ctx, safeAlbum, albumRel); err == nil {
			id := a.ID
			targetAlbumID = &id
		}
	}

	safeFile := SanitizeFilename(op.SourceRelPath)
	destAbs := filepath.Join(driveRoot, filepath.FromSlash(albumRel), safeFile)
	if filepath.Clean(srcAbs) == filepath.Clean(destAbs) {
		return nil, nil
	}

	resolvedAbs, isDup, err := ResolveCollision(destAbs, op.FileHash, op.FileSize)
	if err != nil {
		return nil, err
	}
	if isDup {
		relDup, _ := filepath.Rel(driveRoot, resolvedAbs)
		op.IsDuplicate = true
		op.DuplicateRelPath = filepath.ToSlash(relDup)
		return nil, fmt.Errorf("duplicate of %s (review side-by-side or switch action to Delete)", op.DuplicateRelPath)
	}

	var oldAlbumID *int64
	if media != nil && op.MediaID > 0 {
		if existing, err := media.GetByID(ctx, op.MediaID); err == nil {
			oldAlbumID = existing.AlbumID
		}
	}

	if err := MoveFileNoReplace(srcAbs, resolvedAbs); err != nil {
		return nil, err
	}
	newRel, _ := filepath.Rel(driveRoot, resolvedAbs)
	newRelSlash := filepath.ToSlash(newRel)
	entry := &domain.JournalEntry{
		MediaID:         op.MediaID,
		Action:          domain.StagedActionMove,
		OldSourcePath:   srcAbs,
		NewDestPath:     resolvedAbs,
		OldRelativePath: op.SourceRelPath,
		NewRelativePath: newRelSlash,
		OldAlbumID:      oldAlbumID,
		TargetAlbumID:   targetAlbumID,
		ExecutedAt:      time.Now().UTC(),
	}

	if media != nil && op.MediaID > 0 {
		if err := media.UpdatePath(ctx, op.MediaID, newRelSlash); err != nil {
			return entry, fmt.Errorf("update catalog path: %w", err)
		}
		if err := media.MoveToAlbum(ctx, op.MediaID, targetAlbumID); err != nil {
			return entry, fmt.Errorf("update catalog album: %w", err)
		}
	}
	return entry, nil
}

// Rollback reverts recorded Move operations in reverse order. Failed reverts
// stay in the persisted journal so the user can retry cleanly.
func (e *StagingEngine) Rollback(ctx context.Context, driveRoot string, media StagingMediaStore) (int, []string) {
	e.mu.Lock()
	defer e.mu.Unlock()

	var reverted int
	var errs []string
	var remaining []domain.JournalEntry

	for i := len(e.journal) - 1; i >= 0; i-- {
		entry := e.journal[i]
		if entry.Action != domain.StagedActionMove {
			continue
		}
		if err := MoveFile(entry.NewDestPath, entry.OldSourcePath); err != nil {
			errs = append(errs, fmt.Sprintf("revert %s: %s", entry.NewRelativePath, err.Error()))
			remaining = append(remaining, entry)
			continue
		}
		if media != nil && entry.MediaID > 0 {
			if err := media.UpdatePath(ctx, entry.MediaID, entry.OldRelativePath); err != nil {
				errs = append(errs, fmt.Sprintf("restore path %s: %s", entry.OldRelativePath, err.Error()))
				remaining = append(remaining, entry)
				continue
			}
			if err := media.MoveToAlbum(ctx, entry.MediaID, entry.OldAlbumID); err != nil {
				errs = append(errs, fmt.Sprintf("restore album %s: %s", entry.OldRelativePath, err.Error()))
				remaining = append(remaining, entry)
				continue
			}
		}
		reverted++
	}

	e.journal = remaining
	_ = saveJournal(driveRoot, e.journal)
	return reverted, errs
}
