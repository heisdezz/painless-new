package discover

import (
	"encoding/binary"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"strings"

	"github.com/rwcarlsen/goexif/exif"
	_ "golang.org/x/image/webp"
	"painless-new/internal/domain"
)

// ExtractMetadata parses image dimensions, EXIF details (JPEG/TIFF), or MP4/MOV
// container duration in pure Go. All decode errors are ignored gracefully so
// corrupt or partial metadata never blocks indexing.
func ExtractMetadata(path, mimeType string) (domain.MediaMetadata, *int, string) {
	f, err := os.Open(path)
	if err != nil {
		return domain.MediaMetadata{}, nil, "{}"
	}
	defer func() { _ = f.Close() }()

	var fileSize int64
	if info, statErr := f.Stat(); statErr == nil {
		fileSize = info.Size()
	}
	return extractMetadataFromFile(f, fileSize, mimeType)
}

func extractMetadataFromFile(f *os.File, fileSize int64, mimeType string) (domain.MediaMetadata, *int, string) {
	var meta domain.MediaMetadata
	var durSec *int

	switch {
	case strings.HasPrefix(mimeType, "image/"):
		if _, err := f.Seek(0, io.SeekStart); err == nil {
			if cfg, _, err := image.DecodeConfig(f); err == nil {
				meta.Width = cfg.Width
				meta.Height = cfg.Height
			}
		}
		if strings.Contains(mimeType, "jpeg") || strings.Contains(mimeType, "tiff") {
			if _, err := f.Seek(0, io.SeekStart); err == nil {
				decodeEXIFFromReader(f, &meta)
			}
		}
	case strings.HasPrefix(mimeType, "video/"):
		if fileSize > 0 {
			if secs, ok := extractMP4DurationFromFile(f, fileSize); ok && secs > 0 {
				meta.DurationSeconds = &secs
				v := int(secs)
				durSec = &v
			}
		}
	}

	raw, err := json.Marshal(meta)
	if err != nil || string(raw) == "{}" {
		return meta, durSec, "{}"
	}
	return meta, durSec, string(raw)
}

func decodeEXIFFromReader(r io.Reader, meta *domain.MediaMetadata) {
	x, err := exif.Decode(r)
	if err != nil {
		return
	}
	if tm, err := x.DateTime(); err == nil {
		utc := tm.UTC()
		meta.DateTaken = &utc
	}
	if tag, err := x.Get(exif.Make); err == nil {
		meta.CameraMake = strings.Trim(strings.TrimSpace(tag.String()), `"`)
	}
	if tag, err := x.Get(exif.Model); err == nil {
		meta.CameraModel = strings.Trim(strings.TrimSpace(tag.String()), `"`)
	}
	if tag, err := x.Get(exif.LensModel); err == nil {
		meta.LensModel = strings.Trim(strings.TrimSpace(tag.String()), `"`)
	}
	if tag, err := x.Get(exif.FocalLength); err == nil {
		if r, err := tag.Rat(0); err == nil {
			if v, _ := r.Float64(); v > 0 {
				meta.FocalLength = v
			}
		}
	}
	if tag, err := x.Get(exif.FNumber); err == nil {
		if r, err := tag.Rat(0); err == nil {
			if v, _ := r.Float64(); v > 0 {
				meta.Aperture = v
			}
		}
	}
	if tag, err := x.Get(exif.ISOSpeedRatings); err == nil {
		if v, err := tag.Int(0); err == nil {
			meta.ISO = v
		}
	}
	if tag, err := x.Get(exif.ExposureTime); err == nil {
		meta.ExposureTime = strings.Trim(strings.TrimSpace(tag.String()), `"`)
	}
	if lat, lon, err := x.LatLong(); err == nil {
		meta.GPSLatitude = &lat
		meta.GPSLongitude = &lon
	}
}

// extractMP4Duration walks top-level ISO BMFF atoms to locate moov/mvhd
// (supporting both 32-bit and 64-bit extended atom sizes).
func extractMP4Duration(path string) (float64, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return 0, false
	}
	return extractMP4DurationFromFile(f, info.Size())
}

func extractMP4DurationFromFile(f *os.File, fileSize int64) (float64, bool) {
	var hdr [16]byte
	for pos := int64(0); pos+8 <= fileSize; {
		if _, err := f.Seek(pos, io.SeekStart); err != nil {
			return 0, false
		}
		if _, err := io.ReadFull(f, hdr[:8]); err != nil {
			return 0, false
		}
		atomSize := int64(binary.BigEndian.Uint32(hdr[:4]))
		atomType := string(hdr[4:8])
		hdrLen := int64(8)

		switch atomSize {
		case 1:
			if _, err := io.ReadFull(f, hdr[8:16]); err != nil {
				return 0, false
			}
			atomSize = int64(binary.BigEndian.Uint64(hdr[8:16]))
			hdrLen = 16
		case 0:
			atomSize = fileSize - pos
		}
		if atomSize < hdrLen || pos+atomSize > fileSize {
			return 0, false
		}
		if atomType == "moov" {
			return parseMoovDuration(f, pos+hdrLen, pos+atomSize)
		}
		pos += atomSize
	}
	return 0, false
}

func parseMoovDuration(f *os.File, start, end int64) (float64, bool) {
	var hdr [16]byte
	for pos := start; pos+8 <= end; {
		if _, err := f.Seek(pos, io.SeekStart); err != nil {
			return 0, false
		}
		if _, err := io.ReadFull(f, hdr[:8]); err != nil {
			return 0, false
		}
		atomSize := int64(binary.BigEndian.Uint32(hdr[:4]))
		atomType := string(hdr[4:8])
		hdrLen := int64(8)
		if atomSize == 1 {
			if _, err := io.ReadFull(f, hdr[8:16]); err != nil {
				return 0, false
			}
			atomSize = int64(binary.BigEndian.Uint64(hdr[8:16]))
			hdrLen = 16
		} else if atomSize == 0 {
			atomSize = end - pos
		}
		if atomSize < hdrLen || pos+atomSize > end {
			return 0, false
		}
		if atomType == "mvhd" {
			payloadSize := atomSize - hdrLen
			if payloadSize < 20 {
				return 0, false
			}
			buf := make([]byte, min(int64(36), payloadSize))
			if _, err := io.ReadFull(f, buf); err != nil {
				return 0, false
			}
			version := buf[0]
			var timescale uint32
			var duration uint64
			if version == 0 && len(buf) >= 20 {
				timescale = binary.BigEndian.Uint32(buf[12:16])
				duration = uint64(binary.BigEndian.Uint32(buf[16:20]))
			} else if version == 1 && len(buf) >= 32 {
				timescale = binary.BigEndian.Uint32(buf[20:24])
				duration = binary.BigEndian.Uint64(buf[24:32])
			}
			if timescale > 0 {
				return float64(duration) / float64(timescale), true
			}
			return 0, false
		}
		pos += atomSize
	}
	return 0, false
}
