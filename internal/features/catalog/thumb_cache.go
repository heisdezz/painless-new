package catalog

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	thumbnailDirName  = ".media_thumbnails"
	maxSafeCacheKey   = 200
	reservedPathChars = `<>:"/\|?*`
)

// diskCache stores thumbnails under <driveRoot>/.media_thumbnails/<prefix>/<key>.webp
// so previews travel with the external drive.
type diskCache struct {
	root string
}

func newDiskCache(driveRoot string) *diskCache {
	return &diskCache{root: filepath.Join(driveRoot, thumbnailDirName)}
}

// path returns <prefix>/<key>.webp for safe ASCII keys to stay compatible
// with existing on-drive caches. Unsafe keys (empty, traversal, oversized,
// non-UTF-8, trailing space/dot, control chars, Windows-reserved characters, or
// non-ASCII prefixes) map deterministically to a SHA-256 hex path.
func (c *diskCache) path(hash string) string {
	if isSafeCacheKey(hash) {
		prefix := hash
		if len(prefix) > 2 {
			prefix = prefix[:2]
		}
		return filepath.Join(c.root, prefix, hash+".webp")
	}
	sum := sha256.Sum256([]byte(hash))
	hexHash := hex.EncodeToString(sum[:])
	return filepath.Join(c.root, hexHash[:2], hexHash+".webp")
}

func isSafeCacheKey(hash string) bool {
	if hash == "" || hash == "." || hash == ".." || len(hash) > maxSafeCacheKey || !utf8.ValidString(hash) {
		return false
	}
	if last := hash[len(hash)-1]; last == ' ' || last == '.' {
		return false
	}
	prefixLen := min(len(hash), 2)
	for i := 0; i < prefixLen; i++ {
		b := hash[i]
		if b >= utf8.RuneSelf || b <= 0x20 || b == '.' || strings.ContainsRune(reservedPathChars, rune(b)) {
			return false
		}
	}
	for i := 0; i < len(hash); i++ {
		b := hash[i]
		if b < 0x20 || b == 0x7f || strings.ContainsRune(reservedPathChars, rune(b)) {
			return false
		}
	}
	return true
}

func (c *diskCache) get(hash string) ([]byte, bool) {
	encoded, err := os.ReadFile(c.path(hash))
	if err != nil {
		return nil, false
	}
	return encoded, true
}

// put writes encoded thumbnail bytes atomically using a temporary file in the
// target directory followed by os.Rename.
func (c *diskCache) put(hash string, encoded []byte) error {
	targetPath := c.path(hash)
	targetDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return err
	}
	tempFile, err := os.CreateTemp(targetDir, ".thumb-*.webp")
	if err != nil {
		return err
	}
	tempName := tempFile.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tempName)
		}
	}()
	if _, err := tempFile.Write(encoded); err != nil {
		_ = tempFile.Close()
		return err
	}
	if err := tempFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempName, targetPath); err != nil {
		return err
	}
	committed = true
	return nil
}

func (c *diskCache) remove(hash string) error {
	err := os.Remove(c.path(hash))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// memoryCache is a mutex-guarded bounded LRU cache of encoded thumbnail bytes.
// Returned slices are shared and must be treated as read-only by callers.
type memoryCache struct {
	mu       sync.Mutex
	capacity int
	entries  map[string]*list.Element
	order    *list.List
}

type cacheEntry struct {
	key     string
	encoded []byte
}

func newMemoryCache(capacity int) *memoryCache {
	if capacity < 1 {
		capacity = 1
	}
	return &memoryCache{
		capacity: capacity,
		entries:  make(map[string]*list.Element, capacity),
		order:    list.New(),
	}
}

func (c *memoryCache) get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	elem, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(elem)
	return elem.Value.(*cacheEntry).encoded, true
}

func (c *memoryCache) put(key string, encoded []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.entries[key]; ok {
		elem.Value.(*cacheEntry).encoded = encoded
		c.order.MoveToFront(elem)
		return
	}
	c.entries[key] = c.order.PushFront(&cacheEntry{key: key, encoded: encoded})
	for c.order.Len() > c.capacity {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		delete(c.entries, oldest.Value.(*cacheEntry).key)
	}
}

func (c *memoryCache) remove(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.entries[key]; ok {
		c.order.Remove(elem)
		delete(c.entries, key)
	}
}

func (c *memoryCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}
