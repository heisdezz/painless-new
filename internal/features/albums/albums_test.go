package albums

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"painless-new/internal/domain"
	"painless-new/internal/lib/driveconfig"
	"painless-new/internal/lib/format"
	"painless-new/internal/storage"
	"painless-new/internal/ui/components/mediacard"
	"painless-new/internal/ui/theme"
)

type toastRecord struct {
	text      string
	toastType string
}

type toastRecorder struct {
	mu    sync.Mutex
	items []toastRecord
}

func (r *toastRecorder) record(text, toastType string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items = append(r.items, toastRecord{text: text, toastType: toastType})
}

func (r *toastRecorder) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items = nil
}

func (r *toastRecorder) snapshot() []toastRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]toastRecord, len(r.items))
	copy(out, r.items)
	return out
}

func (r *toastRecorder) last() (toastRecord, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.items) == 0 {
		return toastRecord{}, false
	}
	return r.items[len(r.items)-1], true
}

type fakeAlbumStore struct {
	AlbumStore
	createFn func(ctx context.Context, a domain.Album) (domain.Album, error)
	updateFn func(ctx context.Context, id int64, name, relPath, description string) error
}

func (f *fakeAlbumStore) Create(ctx context.Context, a domain.Album) (domain.Album, error) {
	if f.createFn != nil {
		return f.createFn(ctx, a)
	}
	return f.AlbumStore.Create(ctx, a)
}

func (f *fakeAlbumStore) Update(ctx context.Context, id int64, name, relPath, description string) error {
	if f.updateFn != nil {
		return f.updateFn(ctx, id, name, relPath, description)
	}
	return f.AlbumStore.Update(ctx, id, name, relPath, description)
}

type testEnv struct {
	root       string
	db         *storage.DB
	albumRepo  *storage.AlbumRepo
	mediaRepo  *storage.MediaRepo
	tagRepo    *storage.TagRepo
	drive      domain.DriveInfo
	cfg        driveconfig.Settings
	ctrl       *Controller
	toasts     *toastRecorder
	mediaDirty chan struct{}
}

func newTestEnv(t *testing.T, readOnly bool) *testEnv {
	t.Helper()
	root := t.TempDir()
	db, err := storage.Open(root, storage.Options{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})

	env := &testEnv{
		root:       root,
		db:         db,
		albumRepo:  storage.NewAlbumRepo(db),
		mediaRepo:  storage.NewMediaRepo(db),
		tagRepo:    storage.NewTagRepo(db),
		drive:      domain.DriveInfo{ID: root, Name: "TestDrive", Path: root, Type: domain.DriveTypeExternal, ReadOnly: readOnly},
		cfg:        driveconfig.Defaults(),
		ctrl:       NewController(),
		toasts:     &toastRecorder{},
		mediaDirty: make(chan struct{}, 16),
	}
	env.ctrl.OnNotify = env.toasts.record
	env.ctrl.OnMediaChanged = func() {
		select {
		case env.mediaDirty <- struct{}{}:
		default:
		}
	}
	t.Cleanup(env.ctrl.CancelAndWait)
	return env
}

func (e *testEnv) attach(t *testing.T) {
	t.Helper()
	e.ctrl.Attach(&e.drive, e.albumRepo, e.mediaRepo, e.tagRepo, e.cfg)
	waitFor(t, "initial attach load", func() bool {
		return !e.ctrl.Snapshot().Loading
	})
}

func (e *testEnv) seedAlbumAndFile(t *testing.T, name, relPath, desc string) domain.Album {
	t.Helper()
	album, err := e.albumRepo.Create(context.Background(), domain.Album{
		Name:         name,
		RelativePath: relPath,
		Description:  desc,
	})
	if err != nil {
		t.Fatalf("create album %q: %v", name, err)
	}
	absDir := filepath.Join(e.root, filepath.FromSlash(relPath))
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		t.Fatalf("mkdir %q: %v", absDir, err)
	}
	return album
}

func (e *testEnv) seedMedia(t *testing.T, hash, relPath, mime string, size int64, albumID *int64) domain.MediaItem {
	t.Helper()
	absFile := filepath.Join(e.root, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(absFile), 0o755); err != nil {
		t.Fatalf("mkdir for media %q: %v", absFile, err)
	}
	if err := os.WriteFile(absFile, []byte("media-payload-"+hash), 0o644); err != nil {
		t.Fatalf("write media %q: %v", absFile, err)
	}
	inserted, err := e.mediaRepo.InsertBatch(context.Background(), []domain.MediaItem{
		{
			FileHash:             hash,
			OriginalRelativePath: relPath,
			CurrentRelativePath:  relPath,
			FileSize:             size,
			MIMEType:             mime,
			AlbumID:              albumID,
		},
	})
	if err != nil {
		t.Fatalf("insert media %q: %v", relPath, err)
	}
	if len(inserted) != 1 {
		t.Fatalf("expected 1 inserted media item for %q, got %d", relPath, len(inserted))
	}
	return inserted[0]
}

func waitFor(t *testing.T, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func assertPathExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected path %q to exist: %v", path, err)
	}
}

func assertPathMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected path %q to not exist, got err=%v", path, err)
	}
}

func TestSanitizeAlbumFolder(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr error
	}{
		{name: "simple", input: "Summer Trip", want: "Summer Trip"},
		{name: "trims whitespace", input: "  Road Trip \t\n ", want: "Road Trip"},
		{name: "replaces illegal chars", input: `a<b>c:d"e/f\g|h?i*j`, want: "a_b_c_d_e_f_g_h_i_j"},
		{name: "strips control chars", input: "Vac\x00ation\x1f2026\x7f", want: "Vacation2026"},
		{name: "trims leading and trailing dots and spaces", input: " . Summer . ", want: "Summer"},
		{name: "leading double dot prefix stripped", input: "..photos", want: "photos"},
		{name: "rejects blank", input: "   \t\r\n", wantErr: ErrEmptyName},
		{name: "rejects single dot", input: ".", wantErr: ErrEmptyName},
		{name: "rejects double dot", input: "..", wantErr: ErrEmptyName},
		{name: "rejects all dots", input: "....", wantErr: ErrEmptyName},
		{name: "rejects dots and spaces", input: " . . ", wantErr: ErrEmptyName},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SanitizeAlbumFolder(tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("SanitizeAlbumFolder(%q) err = %v, want %v", tc.input, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("SanitizeAlbumFolder(%q) unexpected err: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("SanitizeAlbumFolder(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestAlbumRelPath(t *testing.T) {
	tests := []struct {
		name          string
		albumLocation string
		folderName    string
		want          string
		wantErr       error
	}{
		{name: "defaults empty location", albumLocation: "", folderName: "Trip", want: driveconfig.DefaultAlbumLocation + "/Trip"},
		{name: "defaults whitespace location", albumLocation: "   ", folderName: "Trip", want: driveconfig.DefaultAlbumLocation + "/Trip"},
		{name: "normalizes backslashes", albumLocation: `my\nested\albums`, folderName: "2026:Trip", want: "my/nested/albums/2026_Trip"},
		{name: "dot location places at root", albumLocation: ".", folderName: "RootAlbum", want: "RootAlbum"},
		{name: "rejects unix absolute", albumLocation: "/etc/albums", folderName: "Trip", wantErr: ErrPathTraversal},
		{name: "rejects leading backslash", albumLocation: `\albums`, folderName: "Trip", wantErr: ErrPathTraversal},
		{name: "rejects windows drive path", albumLocation: `C:\foo`, folderName: "Trip", wantErr: ErrPathTraversal},
		{name: "rejects traversal", albumLocation: "../escape", folderName: "Trip", wantErr: ErrPathTraversal},
		{name: "rejects nested traversal", albumLocation: "albums/../escape", folderName: "Trip", wantErr: ErrPathTraversal},
		{name: "propagates empty name", albumLocation: "albums", folderName: "..", wantErr: ErrEmptyName},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := AlbumRelPath(tc.albumLocation, tc.folderName)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("AlbumRelPath(%q, %q) err = %v, want %v", tc.albumLocation, tc.folderName, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("AlbumRelPath(%q, %q) unexpected err: %v", tc.albumLocation, tc.folderName, err)
			}
			if got != tc.want {
				t.Fatalf("AlbumRelPath(%q, %q) = %q, want %q", tc.albumLocation, tc.folderName, got, tc.want)
			}
		})
	}
}

func TestEnsureAlbumFolder(t *testing.T) {
	driveRoot := t.TempDir()

	if err := EnsureAlbumFolder(driveRoot, "albums/Summer"); err != nil {
		t.Fatalf("EnsureAlbumFolder valid path failed: %v", err)
	}
	assertPathExists(t, filepath.Join(driveRoot, "albums", "Summer"))

	// EnsureAlbumFolder operates on already-validated relative paths; "..photos" stays inside driveRoot.
	if err := EnsureAlbumFolder(driveRoot, "..photos"); err != nil {
		t.Fatalf("EnsureAlbumFolder(..photos) failed: %v", err)
	}
	assertPathExists(t, filepath.Join(driveRoot, "..photos"))

	for _, bad := range []string{"../escape", "albums/../../escape", ".", "", "/tmp/abs", `C:\escape`} {
		if err := EnsureAlbumFolder(driveRoot, bad); !errors.Is(err, ErrPathTraversal) {
			t.Fatalf("EnsureAlbumFolder(%q) err = %v, want ErrPathTraversal", bad, err)
		}
	}
	if err := EnsureAlbumFolder("", "albums/a"); !errors.Is(err, ErrPathTraversal) {
		t.Fatalf("EnsureAlbumFolder empty driveRoot err = %v, want ErrPathTraversal", err)
	}
}

func TestRenameAlbumFolder(t *testing.T) {
	driveRoot := t.TempDir()
	oldDir := filepath.Join(driveRoot, "albums", "Old")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "keep.jpg"), []byte("img"), 0o644); err != nil {
		t.Fatal(err)
	}

	// No-op when oldRel == newRel.
	if err := RenameAlbumFolder(driveRoot, "albums/Old", "albums/Old"); err != nil {
		t.Fatalf("same-path rename failed: %v", err)
	}
	assertPathExists(t, filepath.Join(oldDir, "keep.jpg"))

	// Renames cleanly and creates missing parent directory.
	if err := RenameAlbumFolder(driveRoot, "albums/Old", "nested/parent/New"); err != nil {
		t.Fatalf("rename failed: %v", err)
	}
	assertPathMissing(t, oldDir)
	assertPathExists(t, filepath.Join(driveRoot, "nested", "parent", "New", "keep.jpg"))

	// Refuses overwriting an existing destination.
	existingDest := filepath.Join(driveRoot, "albums", "Taken")
	if err := os.MkdirAll(existingDest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existingDest, "orig.jpg"), []byte("orig"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RenameAlbumFolder(driveRoot, "nested/parent/New", "albums/Taken"); !errors.Is(err, ErrDestinationExists) {
		t.Fatalf("expected ErrDestinationExists, got %v", err)
	}
	assertPathExists(t, filepath.Join(driveRoot, "nested", "parent", "New", "keep.jpg"))
	assertPathExists(t, filepath.Join(existingDest, "orig.jpg"))

	// Rejects traversal on either path.
	if err := RenameAlbumFolder(driveRoot, "../outside", "albums/Safe"); !errors.Is(err, ErrPathTraversal) {
		t.Fatalf("expected ErrPathTraversal for oldRel, got %v", err)
	}
	if err := RenameAlbumFolder(driveRoot, "nested/parent/New", "../outside"); !errors.Is(err, ErrPathTraversal) {
		t.Fatalf("expected ErrPathTraversal for newRel, got %v", err)
	}
}

func TestControllerCreateAlbumAndRollback(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, false)
	env.cfg.AlbumLocation = "custom_albums"
	env.attach(t)

	if err := env.ctrl.CreateAlbum(ctx, "Beach:Day", "Sunny shots"); err != nil {
		t.Fatalf("CreateAlbum failed: %v", err)
	}

	albumDir := filepath.Join(env.root, "custom_albums", "Beach_Day")
	assertPathExists(t, albumDir)

	summaries := env.ctrl.Snapshot().Summaries
	if len(summaries) != 1 || summaries[0].Album.Name != "Beach:Day" || summaries[0].Album.RelativePath != "custom_albums/Beach_Day" {
		t.Fatalf("unexpected summaries after create: %+v", summaries)
	}

	select {
	case <-env.mediaDirty:
	case <-time.After(time.Second):
		t.Fatal("expected OnMediaChanged emission after CreateAlbum")
	}

	// Failing DB Create removes newly created empty directory.
	dbFail := errors.New("simulated insert failure")
	fakeStore := &fakeAlbumStore{
		AlbumStore: env.albumRepo,
		createFn: func(context.Context, domain.Album) (domain.Album, error) {
			return domain.Album{}, dbFail
		},
	}
	env.ctrl.Attach(&env.drive, fakeStore, env.mediaRepo, env.tagRepo, env.cfg)
	waitFor(t, "fake store attach", func() bool { return !env.ctrl.Snapshot().Loading })

	if err := env.ctrl.CreateAlbum(ctx, "TempFail", "should clean up"); !errors.Is(err, dbFail) {
		t.Fatalf("expected %v, got %v", dbFail, err)
	}
	assertPathMissing(t, filepath.Join(env.root, "custom_albums", "TempFail"))

	// Failing DB Create does NOT remove a pre-existing directory.
	preExisting := filepath.Join(env.root, "custom_albums", "AlreadyThere")
	if err := os.MkdirAll(preExisting, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := env.ctrl.CreateAlbum(ctx, "AlreadyThere", "keep dir"); !errors.Is(err, dbFail) {
		t.Fatalf("expected %v, got %v", dbFail, err)
	}
	assertPathExists(t, preExisting)
}

func TestControllerUpdateAlbumSyncCollisionAndRollback(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, false)
	album := env.seedAlbumAndFile(t, "OldName", "albums/OldName", "old desc")
	media := env.seedMedia(t, "hash-sync-1", "albums/OldName/photo.jpg", "image/jpeg", 2048, &album.ID)
	env.attach(t)

	// Happy path: renames folder on disk, updates DB row, syncs media current_relative_path.
	if err := env.ctrl.UpdateAlbum(ctx, album.ID, "NewName", "new desc"); err != nil {
		t.Fatalf("UpdateAlbum failed: %v", err)
	}
	assertPathMissing(t, filepath.Join(env.root, "albums", "OldName"))
	assertPathExists(t, filepath.Join(env.root, "albums", "NewName", "photo.jpg"))

	updatedAlbum, err := env.albumRepo.GetByID(ctx, album.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedAlbum.Name != "NewName" || updatedAlbum.RelativePath != "albums/NewName" || updatedAlbum.Description != "new desc" {
		t.Fatalf("unexpected updated album: %+v", updatedAlbum)
	}
	updatedMedia, err := env.mediaRepo.GetByID(ctx, media.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedMedia.CurrentRelativePath != "albums/NewName/photo.jpg" {
		t.Fatalf("media CurrentRelativePath = %q, want albums/NewName/photo.jpg", updatedMedia.CurrentRelativePath)
	}

	// Collision abort: destination directory already exists -> aborts before updating DB.
	collidingDir := filepath.Join(env.root, "albums", "Existing")
	if err := os.MkdirAll(collidingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := env.ctrl.UpdateAlbum(ctx, album.ID, "Existing", "collision"); !errors.Is(err, ErrDestinationExists) {
		t.Fatalf("expected ErrDestinationExists, got %v", err)
	}
	afterCollision, err := env.albumRepo.GetByID(ctx, album.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterCollision.Name != "NewName" || afterCollision.RelativePath != "albums/NewName" {
		t.Fatalf("DB mutated on collision: %+v", afterCollision)
	}

	// Rollback compensation: Update fails after disk rename -> folder renamed back to oldRel.
	updateErr := errors.New("simulated update failure")
	rollbackStore := &fakeAlbumStore{
		AlbumStore: env.albumRepo,
		updateFn: func(context.Context, int64, string, string, string) error {
			assertPathExists(t, filepath.Join(env.root, "albums", "RolledBack"))
			assertPathMissing(t, filepath.Join(env.root, "albums", "NewName"))
			return updateErr
		},
	}
	env.ctrl.Attach(&env.drive, rollbackStore, env.mediaRepo, env.tagRepo, env.cfg)
	waitFor(t, "rollback store attach", func() bool { return !env.ctrl.Snapshot().Loading })

	if err := env.ctrl.UpdateAlbum(ctx, album.ID, "RolledBack", "should revert"); !errors.Is(err, updateErr) {
		t.Fatalf("expected updateErr, got %v", err)
	}
	assertPathExists(t, filepath.Join(env.root, "albums", "NewName", "photo.jpg"))
	assertPathMissing(t, filepath.Join(env.root, "albums", "RolledBack"))

	// Double-failure error join: creating a directory at oldRel before Update fails causes rollback to fail too.
	env.toasts.reset()
	doubleFailErr := errors.New("simulated primary update failure")
	doubleFailStore := &fakeAlbumStore{
		AlbumStore: env.albumRepo,
		updateFn: func(context.Context, int64, string, string, string) error {
			if err := os.MkdirAll(filepath.Join(env.root, "albums", "NewName"), 0o755); err != nil {
				t.Fatalf("create blocker dir: %v", err)
			}
			return doubleFailErr
		},
	}
	env.ctrl.Attach(&env.drive, doubleFailStore, env.mediaRepo, env.tagRepo, env.cfg)
	waitFor(t, "double-fail store attach", func() bool { return !env.ctrl.Snapshot().Loading })

	err = env.ctrl.UpdateAlbum(ctx, album.ID, "DoubleFail", "both fail")
	if !errors.Is(err, doubleFailErr) || !errors.Is(err, ErrDestinationExists) {
		t.Fatalf("expected joined error with primary and rollback errors, got %v", err)
	}
	lastToast, ok := env.toasts.last()
	if !ok || lastToast.toastType != components.ToastError || !strings.Contains(lastToast.text, "rollback failed") {
		t.Fatalf("expected rollback failure error toast, got %+v (ok=%t)", lastToast, ok)
	}
}

func TestControllerMergeAndDeletePreserveDiskFiles(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, false)
	srcAlbum := env.seedAlbumAndFile(t, "Source", "albums/Source", "source desc")
	dstAlbum := env.seedAlbumAndFile(t, "Target", "albums/Target", "target desc")
	media := env.seedMedia(t, "hash-merge-1", "albums/Source/keep.jpg", "image/jpeg", 4096, &srcAlbum.ID)
	diskFile := filepath.Join(env.root, "albums", "Source", "keep.jpg")
	env.attach(t)

	env.ctrl.OpenAlbum(srcAlbum.ID)
	waitFor(t, "open source album", func() bool {
		sel := env.ctrl.Snapshot().SelectedAlbum
		return sel != nil && sel.ID == srcAlbum.ID
	})

	// Merge reassigns items, deletes source, leaves disk file intact, switches selection to target.
	if err := env.ctrl.MergeAlbums(ctx, srcAlbum.ID, dstAlbum.ID); err != nil {
		t.Fatalf("MergeAlbums failed: %v", err)
	}
	assertPathExists(t, diskFile)
	if _, err := env.albumRepo.GetByID(ctx, srcAlbum.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("expected source album deleted, got err=%v", err)
	}
	gotMedia, err := env.mediaRepo.GetByID(ctx, media.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotMedia.AlbumID == nil || *gotMedia.AlbumID != dstAlbum.ID {
		t.Fatalf("media AlbumID = %v, want %d", gotMedia.AlbumID, dstAlbum.ID)
	}
	if sel := env.ctrl.Snapshot().SelectedAlbum; sel == nil || sel.ID != dstAlbum.ID {
		t.Fatalf("expected selectedAlbum switched to target %d, got %+v", dstAlbum.ID, sel)
	}

	// Delete removes only album row, preserves media row (AlbumID == nil) and disk file, resets selection.
	if err := env.ctrl.DeleteAlbum(ctx, dstAlbum.ID); err != nil {
		t.Fatalf("DeleteAlbum failed: %v", err)
	}
	assertPathExists(t, diskFile)
	if _, err := env.albumRepo.GetByID(ctx, dstAlbum.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("expected target album deleted, got err=%v", err)
	}
	afterDeleteMedia, err := env.mediaRepo.GetByID(ctx, media.ID)
	if err != nil {
		t.Fatalf("expected media row preserved after DeleteAlbum: %v", err)
	}
	if afterDeleteMedia.AlbumID != nil {
		t.Fatalf("expected media AlbumID nil after DeleteAlbum, got %v", *afterDeleteMedia.AlbumID)
	}
	if sel := env.ctrl.Snapshot().SelectedAlbum; sel != nil {
		t.Fatalf("expected selectedAlbum cleared after DeleteAlbum, got %+v", sel)
	}
}

func TestControllerMoveRemoveAndTagsCanonicalCasing(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, false)
	albumA := env.seedAlbumAndFile(t, "Album A", "albums/Album A", "")
	albumB := env.seedAlbumAndFile(t, "Album B", "albums/Album B", "")
	media := env.seedMedia(t, "hash-member-1", "albums/Album A/img.jpg", "image/jpeg", 1024, &albumA.ID)

	if _, err := env.tagRepo.EnsureTag(ctx, "Beach", "#0ea5e9", "place"); err != nil {
		t.Fatal(err)
	}

	env.attach(t)
	env.ctrl.OpenAlbum(albumA.ID)
	waitFor(t, "open album A", func() bool {
		return len(env.ctrl.Snapshot().Media) == 1
	})

	// SaveMediaTags preserves canonical DB casing ("Beach" when saving "beach").
	if err := env.ctrl.SaveMediaTags(ctx, media.ID, []string{"beach", "Sunset"}); err != nil {
		t.Fatalf("SaveMediaTags failed: %v", err)
	}
	snap := env.ctrl.Snapshot()
	savedTags := snap.Tags[media.ID]
	if len(savedTags) != 2 || savedTags[0].Name != "Beach" || savedTags[1].Name != "Sunset" {
		t.Fatalf("unexpected snapshot tags: %+v", savedTags)
	}
	env.ctrl.mu.RLock()
	cachedNames := append([]string(nil), env.ctrl.memberTags[media.ID]...)
	env.ctrl.mu.RUnlock()
	if len(cachedNames) != 2 || cachedNames[0] != "Beach" || cachedNames[1] != "Sunset" {
		t.Fatalf("unexpected memberTags cache: %+v", cachedNames)
	}

	// MoveMediaToAlbum rejects targetAlbumID <= 0.
	env.toasts.reset()
	if err := env.ctrl.MoveMediaToAlbum(ctx, media.ID, 0); err == nil {
		t.Fatal("expected error for targetAlbumID == 0")
	}
	if err := env.ctrl.MoveMediaToAlbum(ctx, media.ID, -5); err == nil {
		t.Fatal("expected error for targetAlbumID < 0")
	}
	if toast, ok := env.toasts.last(); !ok || toast.toastType != components.ToastWarning {
		t.Fatalf("expected warning toast for invalid move target, got %+v", toast)
	}

	// MoveMediaToAlbum updates DB and refreshes detail view.
	if err := env.ctrl.MoveMediaToAlbum(ctx, media.ID, albumB.ID); err != nil {
		t.Fatalf("MoveMediaToAlbum failed: %v", err)
	}
	moved, err := env.mediaRepo.GetByID(ctx, media.ID)
	if err != nil {
		t.Fatal(err)
	}
	if moved.AlbumID == nil || *moved.AlbumID != albumB.ID {
		t.Fatalf("moved AlbumID = %v, want %d", moved.AlbumID, albumB.ID)
	}
	if len(env.ctrl.Snapshot().Media) != 0 {
		t.Fatalf("expected album A detail refreshed empty after move, got %d items", len(env.ctrl.Snapshot().Media))
	}

	// RemoveMemberFromAlbum clears album_id and refreshes detail view.
	env.ctrl.OpenAlbum(albumB.ID)
	waitFor(t, "open album B", func() bool {
		return len(env.ctrl.Snapshot().Media) == 1
	})
	if err := env.ctrl.RemoveMemberFromAlbum(ctx, media.ID); err != nil {
		t.Fatalf("RemoveMemberFromAlbum failed: %v", err)
	}
	removed, err := env.mediaRepo.GetByID(ctx, media.ID)
	if err != nil {
		t.Fatal(err)
	}
	if removed.AlbumID != nil {
		t.Fatalf("expected nil AlbumID after remove, got %v", *removed.AlbumID)
	}
	if len(env.ctrl.Snapshot().Media) != 0 {
		t.Fatalf("expected album B detail refreshed empty after remove, got %d items", len(env.ctrl.Snapshot().Media))
	}
}

func TestControllerReadOnlyGuardsAllWrites(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name  string
		setup func(t *testing.T, env *testEnv, albumA, albumB domain.Album)
	}{
		{
			name: "detached drive nil",
			setup: func(t *testing.T, env *testEnv, _, _ domain.Album) {
				env.ctrl.Attach(nil, env.albumRepo, env.mediaRepo, env.tagRepo, env.cfg)
				waitFor(t, "detached attach", func() bool { return !env.ctrl.Snapshot().Loading })
			},
		},
		{
			name: "read-only drive",
			setup: func(t *testing.T, env *testEnv, _, _ domain.Album) {
				roDrive := env.drive
				roDrive.ReadOnly = true
				env.ctrl.Attach(&roDrive, env.albumRepo, env.mediaRepo, env.tagRepo, env.cfg)
				waitFor(t, "read-only attach", func() bool { return !env.ctrl.Snapshot().Loading })
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t, false)
			albumA := env.seedAlbumAndFile(t, "Alpha", "albums/Alpha", "")
			albumB := env.seedAlbumAndFile(t, "Beta", "albums/Beta", "")
			media := env.seedMedia(t, "hash-ro-1", "albums/Alpha/ro.jpg", "image/jpeg", 512, &albumA.ID)
			tc.setup(t, env, albumA, albumB)

			if !env.ctrl.ReadOnly() {
				t.Fatal("expected controller.ReadOnly() == true")
			}

			writes := []struct {
				name string
				run  func() error
			}{
				{name: "CreateAlbum", run: func() error { return env.ctrl.CreateAlbum(ctx, "Forbidden", "") }},
				{name: "UpdateAlbum", run: func() error { return env.ctrl.UpdateAlbum(ctx, albumA.ID, "Renamed", "") }},
				{name: "MergeAlbums", run: func() error { return env.ctrl.MergeAlbums(ctx, albumA.ID, albumB.ID) }},
				{name: "DeleteAlbum", run: func() error { return env.ctrl.DeleteAlbum(ctx, albumA.ID) }},
				{name: "RemoveMemberFromAlbum", run: func() error { return env.ctrl.RemoveMemberFromAlbum(ctx, media.ID) }},
				{name: "MoveMediaToAlbum", run: func() error { return env.ctrl.MoveMediaToAlbum(ctx, media.ID, albumB.ID) }},
				{name: "SaveMediaTags", run: func() error { return env.ctrl.SaveMediaTags(ctx, media.ID, []string{"blocked"}) }},
			}

			for _, w := range writes {
				env.toasts.reset()
				if err := w.run(); err == nil {
					t.Fatalf("%s: expected error in %s mode", w.name, tc.name)
				}
				toast, ok := env.toasts.last()
				if !ok || toast.toastType != components.ToastWarning {
					t.Fatalf("%s: expected ToastWarning in %s mode, got %+v (ok=%t)", w.name, tc.name, toast, ok)
				}
			}

			// Verify neither disk nor DB mutated.
			assertPathMissing(t, filepath.Join(env.root, "albums", "Forbidden"))
			assertPathMissing(t, filepath.Join(env.root, "albums", "Renamed"))
			assertPathExists(t, filepath.Join(env.root, "albums", "Alpha", "ro.jpg"))
			gotA, err := env.albumRepo.GetByID(ctx, albumA.ID)
			if err != nil || gotA.Name != "Alpha" {
				t.Fatalf("albumA mutated: %+v err=%v", gotA, err)
			}
			gotMedia, err := env.mediaRepo.GetByID(ctx, media.ID)
			if err != nil || gotMedia.AlbumID == nil || *gotMedia.AlbumID != albumA.ID {
				t.Fatalf("media mutated: %+v err=%v", gotMedia, err)
			}
			gotTags, err := env.tagRepo.TagsForMedia(ctx, media.ID)
			if err != nil || len(gotTags) != 0 {
				t.Fatalf("tags mutated: %+v err=%v", gotTags, err)
			}
		})
	}
}

func TestControllerAttachCancelLifecycle(t *testing.T) {
	env1 := newTestEnv(t, false)
	album := env1.seedAlbumAndFile(t, "Trip", "albums/Trip", "desc")
	env1.attach(t)

	env1.ctrl.OpenAlbum(album.ID)
	waitFor(t, "open album", func() bool {
		return env1.ctrl.Snapshot().SelectedAlbum != nil
	})
	env1.ctrl.OpenRenameDialog()
	env1.ctrl.mu.Lock()
	env1.ctrl.search = "Trip"
	env1.ctrl.mu.Unlock()

	// Switch to a second drive.
	root2 := t.TempDir()
	db2, err := storage.Open(root2, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db2.Close() }()
	drv2 := domain.DriveInfo{ID: root2, Name: "SecondDrive", Path: root2, Type: domain.DriveTypeExternal}
	env1.ctrl.Attach(&drv2, storage.NewAlbumRepo(db2), storage.NewMediaRepo(db2), storage.NewTagRepo(db2), driveconfig.Defaults())
	waitFor(t, "second drive attach", func() bool { return !env1.ctrl.Snapshot().Loading })

	snap := env1.ctrl.Snapshot()
	if snap.SelectedAlbum != nil || snap.Search != "" || len(snap.Summaries) != 0 {
		t.Fatalf("expected state reset after drive switch, got %+v", snap)
	}
	env1.ctrl.mu.RLock()
	anyDialogOpen := env1.ctrl.createOpen || env1.ctrl.renameOpen || env1.ctrl.mergeOpen || env1.ctrl.deleteOpen
	env1.ctrl.mu.RUnlock()
	if anyDialogOpen {
		t.Fatal("expected all dialogs closed after drive switch")
	}

	// Detach and ensure CancelAndWait returns cleanly.
	env1.ctrl.Attach(nil, nil, nil, nil, driveconfig.Defaults())
	env1.ctrl.CancelAndWait()
	if env1.ctrl.Snapshot().Drive != nil {
		t.Fatal("expected nil drive after detach")
	}
}

func TestUIAlbumStatesAndSearch(t *testing.T) {
	env := newTestEnv(t, false)
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		env.ctrl.View(c, 0)
	}, 1024, 760)

	// Detached state.
	if !tt.HasText("No drive selected") {
		t.Fatalf("expected detached empty state, texts: %q", tt.Texts())
	}

	// Empty library state.
	env.attach(t)
	tt.Frame()
	if !tt.HasText("No albums yet") {
		t.Fatalf("expected empty library state, texts: %q", tt.Texts())
	}

	// Seed two albums with media sizes and descriptions.
	summer := env.seedAlbumAndFile(t, "Summer Trip", "albums/Summer Trip", "Coastal memories")
	winter := env.seedAlbumAndFile(t, "Winter Ski", "albums/Winter Ski", "Alpine trip")
	env.seedMedia(t, "hash-ui-1", "albums/Summer Trip/beach.jpg", "image/jpeg", 2048, &summer.ID)
	env.seedMedia(t, "hash-ui-2", "albums/Summer Trip/sunset.jpg", "image/jpeg", 1024, &summer.ID)
	env.seedMedia(t, "hash-ui-3", "albums/Winter Ski/slope.mp4", "video/mp4", 4096, &winter.ID)

	if err := env.ctrl.RefreshSync(context.Background()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	for _, want := range []string{
		"Summer Trip",
		"2 items",
		format.Bytes(3072),
		"albums/Summer Trip",
		"Coastal memories",
		"Winter Ski",
		"1 item",
		format.Bytes(4096),
		"albums/Winter Ski",
		"Alpine trip",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing gallery text %q, texts: %q", want, tt.Texts())
		}
	}

	// Search filters cards.
	if err := tt.Click("Search albums"); err != nil {
		t.Fatalf("click search box: %v", err)
	}
	tt.Type("Alpine")
	tt.Frame()
	if !tt.HasText("Winter Ski") || tt.HasText("Summer Trip") {
		t.Fatalf("expected only Winter Ski matching 'Alpine', texts: %q", tt.Texts())
	}

	// No-match state with Clear Search.
	env.ctrl.mu.Lock()
	env.ctrl.search = "no-such-album-xyz"
	env.ctrl.mu.Unlock()
	tt.Frame()
	if !tt.HasText("No matching albums") || !tt.HasText("Clear Search") {
		t.Fatalf("expected no-match state, texts: %q", tt.Texts())
	}
	if err := tt.Click("Clear Search"); err != nil {
		t.Fatalf("click Clear Search: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Summer Trip") || !tt.HasText("Winter Ski") {
		t.Fatalf("expected both albums restored after Clear Search, texts: %q", tt.Texts())
	}
}

func TestUIDialogsCreateMergeAndDelete(t *testing.T) {
	env := newTestEnv(t, false)
	alpha := env.seedAlbumAndFile(t, "Alpha", "albums/Alpha", "first")
	beta := env.seedAlbumAndFile(t, "Beta", "albums/Beta", "second")
	env.seedMedia(t, "hash-dlg-1", "albums/Alpha/pic.jpg", "image/jpeg", 1024, &alpha.ID)
	env.attach(t)

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		env.ctrl.View(c, 0)
	}, 1024, 760)

	// Open Create Album dialog and verify fields.
	env.ctrl.OpenCreateDialog()
	tt.Frame()
	for _, want := range []string{"Create Album", "Name", "Description", "Create", "Cancel"} {
		if !tt.HasText(want) {
			t.Fatalf("missing create dialog text %q, texts: %q", want, tt.Texts())
		}
	}
	for _, wantLabel := range []string{"Album name", "Album description"} {
		if _, ok := tt.Access(wantLabel); !ok {
			t.Fatalf("missing create dialog input label %q", wantLabel)
		}
	}
	env.ctrl.CloseDialogs()
	tt.Frame()

	// Select Alpha and open Merge dialog; destination options exclude Alpha.
	env.ctrl.OpenAlbum(alpha.ID)
	waitFor(t, "open alpha detail", func() bool {
		sel := env.ctrl.Snapshot().SelectedAlbum
		return sel != nil && sel.ID == alpha.ID
	})
	env.ctrl.OpenMergeDialog()
	tt.Frame()
	if !tt.HasText("Merge Album") {
		t.Fatalf("expected Merge Album dialog, texts: %q", tt.Texts())
	}
	destinations := otherAlbums(env.ctrl.Snapshot().Summaries, alpha.ID)
	if len(destinations) != 1 || destinations[0].Album.ID != beta.ID {
		t.Fatalf("expected only Beta (%d) in merge destinations, got %+v", beta.ID, destinations)
	}
	if err := tt.Click("Beta (0 items)"); err != nil {
		t.Fatalf("select merge destination Beta: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Beta (0 items)") {
		t.Fatalf("expected Beta option in merge list, texts: %q", tt.Texts())
	}
	if tt.HasText("Alpha (1 item)") {
		t.Fatalf("source album Alpha must be excluded from merge target options, texts: %q", tt.Texts())
	}

	// Open Delete dialog; verify safety text and HoldToConfirm button.
	env.ctrl.OpenDeleteDialog()
	tt.Frame()
	if !tt.HasText("Media files on disk remain safe") {
		t.Fatalf("missing delete safety copy, texts: %q", tt.Texts())
	}
	if !tt.HasText("Hold to Delete Album") {
		t.Fatalf("missing HoldToConfirm button, texts: %q", tt.Texts())
	}
}

func TestUIDetailViewWritableAndReadOnly(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, false)
	alpha := env.seedAlbumAndFile(t, "Alpha", "albums/Alpha", "alpha desc")
	beta := env.seedAlbumAndFile(t, "Beta", "albums/Beta", "beta desc")
	media := env.seedMedia(t, "hash-det-1", "albums/Alpha/photo.jpg", "image/jpeg", 2048, &alpha.ID)
	if _, err := env.tagRepo.SetMediaTags(ctx, media.ID, []string{"Beach"}); err != nil {
		t.Fatal(err)
	}

	var openedItem domain.MediaItem
	env.ctrl.OnOpenItem = func(item domain.MediaItem, _ []domain.MediaItem) {
		openedItem = item
	}
	env.attach(t)
	env.ctrl.OpenAlbum(alpha.ID)
	waitFor(t, "open alpha detail", func() bool {
		return env.ctrl.Snapshot().SelectedAlbum != nil && len(env.ctrl.Snapshot().Media) == 1
	})

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		env.ctrl.View(c, 0)
	}, 1024, 760)

	// Writable detail view: card shows only thumb + basic details; actions
	// (Open / Move to… / Set tags / Delete) live in the right-click menu.
	for _, want := range []string{
		"Alpha",
		"photo.jpg",
		format.Bytes(2048),
		"image",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing writable detail text %q, texts: %q", want, tt.Texts())
		}
	}
	for _, absent := range []string{"Beach", "Move to…", "Remove", "Open", "Tags for photo.jpg"} {
		if _, ok := tt.Access(absent); ok {
			t.Fatalf("expected %q absent from bare card (menu/modal only)", absent)
		}
	}

	// Right-click menu: flat Open / Move to… / Set tags / Delete (no album list).
	if err := tt.RightClick("photo.jpg"); err != nil {
		t.Fatalf("right-click member card: %v (texts %q)", err, tt.Texts())
	}
	for _, want := range []string{"Open", "Move to…", "Set tags", "Delete"} {
		if !tt.HasText(want) {
			t.Fatalf("context menu missing %q, texts: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Open"); err != nil {
		t.Fatalf("choose Open from menu: %v (texts %q)", err, tt.Texts())
	}
	if openedItem.ID != media.ID {
		t.Fatalf("menu Open got ID %d, want %d", openedItem.ID, media.ID)
	}

	// Set tags via modal: add Sunset to the draft, save, verify persistence.
	if err := tt.RightClick("photo.jpg"); err != nil {
		t.Fatalf("reopen menu for tags: %v", err)
	}
	if err := tt.Click("Set tags"); err != nil {
		t.Fatalf("choose Set tags: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()
	if _, ok := tt.Access("Tags for photo.jpg"); !ok {
		t.Fatalf("expected TagInput in tags modal, texts: %q", tt.Texts())
	}
	if !tt.HasText("Beach") {
		t.Fatalf("expected existing Beach tag in modal draft, texts: %q", tt.Texts())
	}
	if err := tt.Click("Tags for photo.jpg"); err != nil {
		t.Fatalf("focus TagInput: %v", err)
	}
	tt.Type("Sunset")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if err := tt.Click("Save tags"); err != nil {
		t.Fatalf("click Save tags: %v (texts %q)", err, tt.Texts())
	}
	waitFor(t, "modal tag save", func() bool {
		tags := env.ctrl.Snapshot().Tags[media.ID]
		for _, tg := range tags {
			if tg.Name == "Sunset" {
				return true
			}
		}
		return false
	})
	dbTags, err := env.tagRepo.TagsForMedia(ctx, media.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(dbTags) != 2 || dbTags[0].Name != "Beach" || dbTags[1].Name != "Sunset" {
		t.Fatalf("expected persisted tags [Beach Sunset], got %+v", dbTags)
	}

	// Move via context menu -> modal searchable list -> select Beta -> Move.
	if err := tt.RightClick("photo.jpg"); err != nil {
		t.Fatalf("menu for move: %v", err)
	}
	if err := tt.Click("Move to…"); err != nil {
		t.Fatalf("choose Move to: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("Move to album") {
		t.Fatalf("expected move modal, texts: %q", tt.Texts())
	}
	// Destination list is inline + scrollable (no popup select to open).
	if err := tt.Click("Beta (0 items)"); err != nil {
		// try again after a frame
		tt.Frame()
		if err := tt.Click("Beta (0 items)"); err != nil {
			t.Fatalf("select Beta in move modal list: %v (texts %q)", err, tt.Texts())
		}
	}
	// Debounced search: typing does not filter until the pause elapses.
	if err := tt.Click("Search albums"); err != nil {
		t.Fatalf("focus move search: %v (texts %q)", err, tt.Texts())
	}
	tt.Type("zzz")
	tt.Frame()
	if !tt.HasText("Beta (0 items)") {
		t.Fatalf("filter applied before debounce elapsed, texts: %q", tt.Texts())
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		tt.Frame()
		if tt.HasText("No matching albums") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("debounced filter never applied, texts: %q", tt.Texts())
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Cancel and reopen: search resets, Beta selectable, then Move.
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("cancel move modal: %v (texts %q)", err, tt.Texts())
	}
	if err := tt.RightClick("photo.jpg"); err != nil {
		t.Fatalf("reopen menu for move: %v", err)
	}
	if err := tt.Click("Move to…"); err != nil {
		t.Fatalf("reopen Move to: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Beta (0 items)") {
		t.Fatalf("expected Beta back after search reset, texts: %q", tt.Texts())
	}
	if err := tt.Click("Beta (0 items)"); err != nil {
		t.Fatalf("select Beta after reset: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("Move"); err != nil {
		t.Fatalf("click Move in modal: %v (texts %q)", err, tt.Texts())
	}
	waitFor(t, "member moved to Beta", func() bool {
		got, err := env.mediaRepo.GetByID(ctx, media.ID)
		return err == nil && got.AlbumID != nil && *got.AlbumID == beta.ID
	})
	// Restore membership for the read-only half of this test.
	if err := env.ctrl.MoveMediaToAlbum(ctx, media.ID, alpha.ID); err != nil {
		t.Fatal(err)
	}

	// Switch to read-only drive and verify gallery New Album disabled and detail menu items disabled.
	roDrive := env.drive
	roDrive.ReadOnly = true
	env.ctrl.Attach(&roDrive, env.albumRepo, env.mediaRepo, env.tagRepo, env.cfg)
	waitFor(t, "read-only gallery load", func() bool {
		return !env.ctrl.Snapshot().Loading && len(env.ctrl.Snapshot().Summaries) == 2
	})
	tt.Frame()

	if info, ok := tt.Access("New Album"); !ok || !info.Disabled {
		t.Fatalf("expected New Album button disabled in read-only gallery, ok=%t info=%+v", ok, info)
	}

	env.toasts.reset()
	if err := tt.Click("New Album"); err == nil {
		env.ctrl.mu.RLock()
		opened := env.ctrl.createOpen
		env.ctrl.mu.RUnlock()
		if opened {
			t.Fatal("expected New Album button disabled in read-only mode")
		}
	}

	env.ctrl.OpenAlbum(alpha.ID)
	waitFor(t, "read-only detail load", func() bool {
		return env.ctrl.Snapshot().SelectedAlbum != nil && len(env.ctrl.Snapshot().Media) == 1
	})
	tt.Frame()

	// No editable TagInput anywhere; card context menu items are disabled.
	if _, ok := tt.Access("Tags for photo.jpg"); ok {
		t.Fatal("expected no editable TagInput in read-only detail")
	}
	if err := tt.RightClick("photo.jpg"); err != nil {
		t.Fatalf("right-click read-only card: %v (texts %q)", err, tt.Texts())
	}
	// Assert all three before clicking anything: clicking the header
	// "Delete" button would close the menu (press outside).
	for _, label := range []string{"Delete", "Set tags", "Move to…"} {
		if info, ok := tt.Access(label); !ok || !info.Disabled {
			t.Fatalf("expected menu item %q disabled in read-only detail, ok=%t info=%+v", label, ok, info)
		}
	}
	// Close the menu with Escape before header-button checks.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Verify header mutating buttons report Disabled and do not open dialogs.
	for _, label := range []string{"Rename", "Merge", "Delete"} {
		if info, ok := tt.Access(label); !ok || !info.Disabled {
			t.Fatalf("expected %q disabled in read-only detail, ok=%t info=%+v", label, ok, info)
		}
		_ = tt.Click(label)
		tt.Frame()
	}
	env.ctrl.mu.RLock()
	anyDialog := env.ctrl.renameOpen || env.ctrl.mergeOpen || env.ctrl.deleteOpen
	env.ctrl.mu.RUnlock()
	if anyDialog {
		t.Fatal("read-only detail buttons unexpectedly opened a mutating dialog")
	}
	stillThere, err := env.mediaRepo.GetByID(ctx, media.ID)
	if err != nil || stillThere.AlbumID == nil || *stillThere.AlbumID != alpha.ID {
		t.Fatalf("read-only Remove unexpectedly mutated media row: %+v err=%v", stillThere, err)
	}
}

func TestUIGridCardsRequestThumbs(t *testing.T) {
	env := newTestEnv(t, false)
	alpha := env.seedAlbumAndFile(t, "Alpha", "albums/Alpha", "alpha desc")
	media := env.seedMedia(t, "hash-grid-1", "albums/Alpha/photo.jpg", "image/jpeg", 2048, &alpha.ID)

	imgBytes := func() []byte {
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, nil); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	src, err := ui.DecodeImage(imgBytes())
	if err != nil {
		t.Fatal(err)
	}
	var requested []int64
	env.ctrl.SetThumbProvider(func(item domain.MediaItem) (ui.ImageSource, mediacard.ThumbState) {
		requested = append(requested, item.ID)
		return src, mediacard.ThumbReady
	})
	env.attach(t)
	waitFor(t, "gallery loaded", func() bool {
		return !env.ctrl.Snapshot().Loading && len(env.ctrl.Snapshot().Summaries) == 1
	})

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		env.ctrl.View(c, 0)
	}, 1024, 760)
	tt.Frame()
	if !tt.HasText("Alpha") {
		t.Fatalf("gallery grid missing album, texts: %q", tt.Texts())
	}
	foundCover := false
	for _, id := range requested {
		if id == media.ID {
			foundCover = true
		}
	}
	if !foundCover {
		t.Fatalf("gallery cover thumb never requested for media %d (requested %v)", media.ID, requested)
	}

	requested = nil
	env.ctrl.OpenAlbum(alpha.ID)
	waitFor(t, "detail loaded", func() bool {
		return env.ctrl.Snapshot().SelectedAlbum != nil && len(env.ctrl.Snapshot().Media) == 1
	})
	tt.Frame()
	if !tt.HasText("photo.jpg") {
		t.Fatalf("detail grid missing member, texts: %q", tt.Texts())
	}
	foundMember := false
	for _, id := range requested {
		if id == media.ID {
			foundMember = true
		}
	}
	if !foundMember {
		t.Fatalf("detail member thumb never requested for media %d (requested %v)", media.ID, requested)
	}
}

func TestUIDetailBatchMoveSelectedItems(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, false)
	alpha := env.seedAlbumAndFile(t, "Alpha", "albums/Alpha", "alpha desc")
	beta := env.seedAlbumAndFile(t, "Beta", "albums/Beta", "beta desc")
	one := env.seedMedia(t, "hash-batch-1", "albums/Alpha/one.jpg", "image/jpeg", 100, &alpha.ID)
	two := env.seedMedia(t, "hash-batch-2", "albums/Alpha/two.jpg", "image/jpeg", 200, &alpha.ID)
	three := env.seedMedia(t, "hash-batch-3", "albums/Alpha/three.jpg", "image/jpeg", 300, &alpha.ID)
	env.attach(t)
	env.ctrl.OpenAlbum(alpha.ID)
	waitFor(t, "detail with 3 members", func() bool {
		return env.ctrl.Snapshot().SelectedAlbum != nil && len(env.ctrl.Snapshot().Media) == 3
	})

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		env.ctrl.View(c, 0)
	}, 1024, 760)
	tt.Frame()

	// Select one + two (click, then Ctrl+click), right-click one of them.
	if err := tt.Click("one.jpg"); err != nil {
		t.Fatalf("select one: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.ClickWith(ui.Ctrl, "two.jpg"); err != nil {
		t.Fatalf("ctrl-select two: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.RightClick("one.jpg"); err != nil {
		t.Fatalf("right-click selected member: %v (texts %q)", err, tt.Texts())
	}
	if !tt.HasText("Move to… (2 items)") {
		t.Fatalf("expected batch move label in menu, texts: %q", tt.Texts())
	}
	if err := tt.Click("Move to… (2 items)"); err != nil {
		t.Fatalf("choose batch move: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("and 1 more") {
		t.Fatalf("expected batch subtitle in move modal, texts: %q", tt.Texts())
	}
	if err := tt.Click("Beta (0 items)"); err != nil {
		t.Fatalf("select Beta destination: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("Move"); err != nil {
		t.Fatalf("click Move: %v (texts %q)", err, tt.Texts())
	}

	waitFor(t, "both selected moved to Beta", func() bool {
		for _, id := range []int64{one.ID, two.ID} {
			got, err := env.mediaRepo.GetByID(ctx, id)
			if err != nil || got.AlbumID == nil || *got.AlbumID != beta.ID {
				return false
			}
		}
		return true
	})
	gotThree, err := env.mediaRepo.GetByID(ctx, three.ID)
	if err != nil || gotThree.AlbumID == nil || *gotThree.AlbumID != alpha.ID {
		t.Fatalf("unselected item must stay in Alpha, got %+v err=%v", gotThree, err)
	}
	waitFor(t, "detail refreshed to remaining member", func() bool {
		return len(env.ctrl.Snapshot().Media) == 1
	})
}

func TestUIDetailSearchDebounceAndReset(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, false)
	alpha := env.seedAlbumAndFile(t, "Alpha", "albums/Alpha", "alpha desc")
	sunset := env.seedMedia(t, "hash-ds-1", "albums/Alpha/sunset.jpg", "image/jpeg", 100, &alpha.ID)
	_ = env.seedMedia(t, "hash-ds-2", "albums/Alpha/mountain.png", "image/png", 200, &alpha.ID)
	if _, err := env.tagRepo.SetMediaTags(ctx, sunset.ID, []string{"vacation"}); err != nil {
		t.Fatal(err)
	}
	env.attach(t)
	env.ctrl.OpenAlbum(alpha.ID)
	waitFor(t, "detail loaded with 2 members", func() bool {
		return env.ctrl.Snapshot().SelectedAlbum != nil && len(env.ctrl.Snapshot().Media) == 2
	})

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		env.ctrl.View(c, 0)
	}, 1024, 760)
	tt.Frame()
	if !tt.HasText("sunset.jpg") || !tt.HasText("mountain.png") {
		t.Fatalf("expected both items visible initially, texts: %q", tt.Texts())
	}

	// Typing updates draft immediately, but grid is not filtered until debounce elapses.
	env.ctrl.mu.Lock()
	env.ctrl.detailSearch = "vacation"
	env.ctrl.mu.Unlock()
	tt.Frame()
	if !tt.HasText("sunset.jpg") || !tt.HasText("mountain.png") {
		t.Fatalf("expected items unfiltered before debounce completes, texts: %q", tt.Texts())
	}

	waitFor(t, "debounced search applied", func() bool {
		env.ctrl.mu.RLock()
		defer env.ctrl.mu.RUnlock()
		return env.ctrl.detailSearchApplied == "vacation"
	})
	tt.Frame()
	if !tt.HasText("sunset.jpg") || tt.HasText("mountain.png") || !tt.HasText("Showing 1 of 2") {
		t.Fatalf("expected tag-filtered detail view showing sunset.jpg only, texts: %q", tt.Texts())
	}

	// No-match state renders Clear Search button which resets immediately.
	env.ctrl.mu.Lock()
	env.ctrl.detailSearch = "nonexistent"
	env.ctrl.mu.Unlock()
	tt.Frame()
	waitFor(t, "no-match debounce applied", func() bool {
		env.ctrl.mu.RLock()
		defer env.ctrl.mu.RUnlock()
		return env.ctrl.detailSearchApplied == "nonexistent"
	})
	tt.Frame()
	if !tt.HasText("No matching media") {
		t.Fatalf("expected 'No matching media' empty state, texts: %q", tt.Texts())
	}
	if err := tt.Click("Clear Search"); err != nil {
		t.Fatalf("click Clear Search: %v", err)
	}
	tt.Frame()
	if !tt.HasText("sunset.jpg") || !tt.HasText("mountain.png") {
		t.Fatalf("expected both items restored after Clear Search, texts: %q", tt.Texts())
	}

	// BackToGallery clears any pending or applied detail search.
	env.ctrl.mu.Lock()
	env.ctrl.detailSearch = "sunset"
	env.ctrl.detailSearchApplied = "sunset"
	env.ctrl.mu.Unlock()
	env.ctrl.BackToGallery()
	env.ctrl.mu.RLock()
	gotDraft, gotApplied := env.ctrl.detailSearch, env.ctrl.detailSearchApplied
	env.ctrl.mu.RUnlock()
	if gotDraft != "" || gotApplied != "" {
		t.Fatalf("expected detail search cleared on BackToGallery, got draft=%q applied=%q", gotDraft, gotApplied)
	}
}

func TestUIMergeDialogSearchDebounceAndScroll(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, false)
	alpha := env.seedAlbumAndFile(t, "Alpha", "albums/Alpha", "alpha")
	_ = env.seedAlbumAndFile(t, "Beta", "albums/Beta", "beta")
	gamma := env.seedAlbumAndFile(t, "Gamma", "albums/Gamma", "gamma")
	env.attach(t)
	env.ctrl.OpenAlbum(alpha.ID)
	waitFor(t, "detail loaded", func() bool {
		return env.ctrl.Snapshot().SelectedAlbum != nil
	})

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		env.ctrl.View(c, 0)
	}, 1024, 760)
	tt.Frame()

	env.ctrl.OpenMergeDialog()
	tt.Frame()
	if !tt.HasText("Merge Album") || !tt.HasText("Beta (0 items)") || !tt.HasText("Gamma (0 items)") {
		t.Fatalf("expected searchable merge list with Beta and Gamma, texts: %q", tt.Texts())
	}

	// Filter to Gamma with debounce.
	env.ctrl.mu.Lock()
	env.ctrl.mergeSearch = "gamma"
	env.ctrl.mu.Unlock()
	tt.Frame()
	if !tt.HasText("Beta (0 items)") {
		t.Fatalf("expected Beta visible before debounce completes, texts: %q", tt.Texts())
	}
	waitFor(t, "merge search applied", func() bool {
		env.ctrl.mu.RLock()
		defer env.ctrl.mu.RUnlock()
		return env.ctrl.mergeSearchApplied == "gamma"
	})
	tt.Frame()
	if tt.HasText("Beta (0 items)") || !tt.HasText("Gamma (0 items)") {
		t.Fatalf("expected only Gamma after merge search debounce, texts: %q", tt.Texts())
	}

	// Select Gamma and confirm merge.
	if err := tt.Click("Gamma (0 items)"); err != nil {
		t.Fatalf("select Gamma: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Merge"); err != nil {
		t.Fatalf("click Merge: %v", err)
	}
	waitFor(t, "merged into Gamma", func() bool {
		sel := env.ctrl.Snapshot().SelectedAlbum
		return sel != nil && sel.ID == gamma.ID
	})
	if _, err := env.albumRepo.GetByID(ctx, alpha.ID); err == nil {
		t.Fatal("expected Alpha deleted after merge")
	}
}
