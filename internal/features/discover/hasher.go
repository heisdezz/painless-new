package discover

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"os"
)

const (
	// SparseHashThreshold is the file size above which ComputeSparseHash samples
	// head, middle, and tail slices instead of reading the entire file.
	SparseHashThreshold = 50 * 1024 * 1024
	sparseSampleSize    = 64 * 1024
	hashBufSize         = 64 * 1024
)

// ComputeFullSHA256 hashes the complete contents of path using a 64 KB buffer.
func ComputeFullSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	buf := make([]byte, hashBufSize)
	if _, err := io.CopyBuffer(h, f, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ComputeSparseHash computes a fast fingerprint for large files (>50 MB) by
// hashing file size plus 64 KB samples from the start, middle, and end.
// Smaller files fall back to ComputeFullSHA256.
func ComputeSparseHash(path string, fileSize int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	return hashFile(f, fileSize)
}

func hashFile(f *os.File, fileSize int64) (string, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	h := sha256.New()
	if fileSize <= SparseHashThreshold {
		buf := make([]byte, hashBufSize)
		if _, err := io.CopyBuffer(h, f, buf); err != nil {
			return "", err
		}
		return hex.EncodeToString(h.Sum(nil)), nil
	}

	var sizeBuf [8]byte
	binary.BigEndian.PutUint64(sizeBuf[:], uint64(fileSize))
	_, _ = h.Write(sizeBuf[:])

	sample := make([]byte, sparseSampleSize)
	offsets := [3]int64{0, fileSize / 2, fileSize - sparseSampleSize}
	for _, off := range offsets {
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			return "", err
		}
		n, err := io.ReadFull(f, sample)
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return "", err
		}
		_, _ = h.Write(sample[:n])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
