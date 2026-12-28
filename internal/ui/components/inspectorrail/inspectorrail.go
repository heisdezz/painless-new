// Package inspectorrail provides a reusable EXIF/metadata rail rendered in
// the shell's right sidebar slot: format badge, file attributes, camera
// details, GPS, tags, and copy actions.
package inspectorrail

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"painless-new/internal/domain"
	"painless-new/internal/lib/format"
	"painless-new/internal/ui/theme"
)

// Options configures an InspectorRail. It is presentational: no I/O, no
// feature imports. Tags, when non-nil, is edited in place by TagInput and
// OnTagsChanged fires with a clone on any change; when ReadOnly is set the
// tags render as badges instead. OnCopyHash/OnCopyGPS perform the actual
// clipboard writes in the caller.
type Options struct {
	Item          domain.MediaItem
	Meta          domain.MediaMetadata
	Tags          *[]string
	ReadOnly      bool
	OnTagsChanged func(tags []string)
	OnCopyHash    func()
	OnCopyGPS     func()
}

// FormatLabel returns the short format badge text for an item (JPEG, MP4…).
func FormatLabel(item domain.MediaItem) string {
	switch item.Kind() {
	case domain.MediaKindVideo:
		switch strings.ToLower(filepath.Ext(item.CurrentRelativePath)) {
		case ".mov":
			return "MOV"
		case ".webm":
			return "WEBM"
		case ".mp4", ".m4v":
			return "MP4"
		}
		return "VIDEO"
	case domain.MediaKindImage:
		switch strings.ToLower(filepath.Ext(item.CurrentRelativePath)) {
		case ".jpg", ".jpeg":
			return "JPEG"
		case ".png":
			return "PNG"
		case ".webp":
			return "WEBP"
		case ".gif":
			return "GIF"
		case ".tif", ".tiff":
			return "TIFF"
		case ".heic", ".heif":
			return "HEIC"
		}
		return "IMAGE"
	case domain.MediaKindAudio:
		return "AUDIO"
	default:
		return "FILE"
	}
}

// GPSString formats metadata GPS coordinates as "lat, lon" (6dp), or "".
func GPSString(meta domain.MediaMetadata) string {
	if meta.GPSLatitude == nil || meta.GPSLongitude == nil {
		return ""
	}
	return fmt.Sprintf("%.6f, %.6f", *meta.GPSLatitude, *meta.GPSLongitude)
}

// InspectorRail renders the metadata sections for one media item inside a
// scrollable column. The caller owns Tags storage and persistence; returned
// elements expire after the build pass.
func InspectorRail(c *ui.Context, opts Options) ui.Element {
	t := c.Theme()
	item, meta := opts.Item, opts.Meta
	return components.ScrollView(c, components.ScrollViewOptions{}).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(16, 16, 20, 16).Gap(18).Children(func() {
			// Header: format badge + file size.
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				b := components.Badge(c, FormatLabel(item), components.BadgeOptions{Tone: components.BadgeNeutral})
				b.TextColor(theme.SignalBlue(t))
				components.Text(c, format.Bytes(uint64(max(item.FileSize, 0)))).FontSize(12).TextColor(t.TextMuted)
				ui.Spacer(c)
				kindLabel := string(item.Kind())
				components.Badge(c, kindLabel, components.BadgeOptions{Tone: components.BadgeNeutral})
			})

			section(c, "File Attributes", func() {
				row(c, "Name", item.Name())
				row(c, "Path", item.CurrentRelativePath)
				row(c, "Size", format.Bytes(uint64(max(item.FileSize, 0))))
				row(c, "Type", mimeLabel(item))
				if item.FileHash != "" {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
							components.Text(c, "SHA-256").FontSize(11).TextColor(t.TextMuted)
							components.Text(c, truncateMiddle(item.FileHash, 24)).FontSize(11).TextColor(t.Text).SingleLine().Ellipsis("…")
						})
						if opts.OnCopyHash != nil {
							btn := components.IconButton(c, lucide.Copy(), "Copy SHA-256 hash", components.IconButtonPlain)
							btn.OnClick(opts.OnCopyHash)
						}
					})
				}
			})

			section(c, "Dimensions & Format", func() {
				if meta.Width > 0 && meta.Height > 0 {
					row(c, "Dimensions", fmt.Sprintf("%d × %d", meta.Width, meta.Height))
				}
				row(c, "Format", FormatLabel(item))
				if item.DurationSeconds != nil && *item.DurationSeconds > 0 {
					row(c, "Duration", format.DurationLabel(*item.DurationSeconds))
				} else if meta.DurationSeconds != nil && *meta.DurationSeconds > 0 {
					row(c, "Duration", format.DurationLabel(int(*meta.DurationSeconds)))
				}
			})

			if hasCamera(meta) {
				section(c, "EXIF Camera Details", func() {
					if cam := cameraName(meta); cam != "" {
						row(c, "Camera", cam)
					}
					if meta.LensModel != "" {
						row(c, "Lens", meta.LensModel)
					}
					if meta.FocalLength > 0 {
						row(c, "Focal length", fmt.Sprintf("%.0fmm", meta.FocalLength))
					}
					if meta.Aperture > 0 {
						row(c, "Aperture", fmt.Sprintf("ƒ/%.1f", meta.Aperture))
					}
					if meta.ExposureTime != "" {
						row(c, "Exposure", meta.ExposureTime)
					}
					if meta.ISO > 0 {
						row(c, "ISO", fmt.Sprintf("%d", meta.ISO))
					}
					if meta.DateTaken != nil {
						row(c, "Date taken", meta.DateTaken.Format("2006-01-02 15:04"))
					}
				})
			}

			if gps := GPSString(meta); gps != "" {
				section(c, "GPS Location", func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
						components.Icon(c, lucide.MapPin()).Size(14, 14).TextColor(t.Accent)
						components.Text(c, gps).FontSize(12).TextColor(t.Text)
						ui.Spacer(c)
						if opts.OnCopyGPS != nil {
							btn := components.IconButton(c, lucide.Copy(), "Copy GPS coordinates", components.IconButtonPlain)
							btn.OnClick(opts.OnCopyGPS)
						}
					})
					if meta.GPSLatitude != nil && meta.GPSLongitude != nil {
						row(c, "Latitude", fmt.Sprintf("%.6f", *meta.GPSLatitude))
						row(c, "Longitude", fmt.Sprintf("%.6f", *meta.GPSLongitude))
					}
				})
			}

			section(c, "Tags", func() {
				tagsView(c, opts)
			})

			if item.CreatedAt != (time.Time{}) {
				section(c, "Library", func() {
					row(c, "Added", item.CreatedAt.Format("2006-01-02 15:04"))
					if item.IsFavorite {
						row(c, "Favorite", "Yes")
					}
				})
			}
		})
	})
}

func tagsView(c *ui.Context, opts Options) {
	t := c.Theme()
	if opts.ReadOnly || opts.Tags == nil {
		if opts.Tags == nil || len(*opts.Tags) == 0 {
			components.Text(c, "No tags").FontSize(12).TextColor(t.TextMuted)
			return
		}
		ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
			for _, name := range *opts.Tags {
				components.Badge(c, name, components.BadgeOptions{Tone: components.BadgeNeutral, Icon: lucide.Tag()})
			}
		})
		return
	}
	c.Key("inspector-tags")
	ui.Box(c).FillWidth().MinWidth(0).Children(func() {
		ctrl := components.TagInput(c, opts.Tags)
		ctrl.Label("Inspector tags").Placeholder("Add tag…")
		ctrl.FillWidth()
		if ctrl.Changed() && opts.OnTagsChanged != nil {
			opts.OnTagsChanged(slices.Clone(*opts.Tags))
		}
	})
}

func section(c *ui.Context, title string, body func()) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		components.Text(c, title).FontSize(12).FontWeight(600).TextColor(t.Text)
		ui.Box(c).FillWidth().Height(1).Background(t.Border)
		ui.Column(c).FillWidth().Gap(6).Children(body)
	})
}

func row(c *ui.Context, label, value string) {
	t := c.Theme()
	if strings.TrimSpace(value) == "" {
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		components.Text(c, label).FontSize(11).TextColor(t.TextMuted).Shrink(0)
		ui.Spacer(c)
		components.Text(c, value).FontSize(12).TextColor(t.Text).SingleLine().Ellipsis("…").MaxWidth(180)
	})
}

func mimeLabel(item domain.MediaItem) string {
	if item.MIMEType != "" {
		return item.MIMEType
	}
	if ext := filepath.Ext(item.CurrentRelativePath); ext != "" {
		return strings.TrimPrefix(strings.ToLower(ext), ".")
	}
	return string(item.Kind())
}

func cameraName(meta domain.MediaMetadata) string {
	makeM := strings.TrimSpace(meta.CameraMake)
	model := strings.TrimSpace(meta.CameraModel)
	switch {
	case makeM != "" && model != "" && !strings.Contains(strings.ToLower(model), strings.ToLower(makeM)):
		return makeM + " " + model
	case model != "":
		return model
	default:
		return makeM
	}
}

func hasCamera(m domain.MediaMetadata) bool {
	return m.CameraMake != "" || m.CameraModel != "" || m.LensModel != "" ||
		m.FocalLength > 0 || m.Aperture > 0 || m.ExposureTime != "" || m.ISO > 0 || m.DateTaken != nil
}

func truncateMiddle(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	half := maxLen / 2
	return s[:half] + "…" + s[len(s)-half:]
}
