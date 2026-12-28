package mobilesync

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
)

// EnsureToken returns the persisted token, or generates a fresh random
// 32-byte hex token when empty (auto-generated on first enable).
func EnsureToken(current string) string {
	if current != "" {
		return current
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand does not fail on supported platforms; this is a
		// defensive fallback so the UI thread never panics.
		sum := sha256.Sum256(nil)
		return hex.EncodeToString(sum[:])
	}
	return hex.EncodeToString(b)
}
