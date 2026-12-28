package domain

import "time"

// StagedAction identifies what a staged file operation will do when executed.
type StagedAction string

const (
	StagedActionMove   StagedAction = "move"
	StagedActionDelete StagedAction = "delete"
	StagedActionIgnore StagedAction = "ignore"
)

// StagedStatus tracks execution state for a staged operation.
type StagedStatus string

const (
	StagedStatusPending StagedStatus = "pending"
	StagedStatusDone    StagedStatus = "done"
	StagedStatusFailed  StagedStatus = "failed"
)

// StagedOperation represents a pending or executed file organization action.
type StagedOperation struct {
	ID              string       `json:"id"`
	MediaID         int64        `json:"media_id"`
	FileHash        string       `json:"file_hash"`
	SourceRelPath   string       `json:"source_rel_path"`
	TargetAlbumID   *int64       `json:"target_album_id,omitempty"`
	TargetAlbumName string       `json:"target_album_name,omitempty"`
	Action          StagedAction `json:"action"`
	Status          StagedStatus `json:"status"`
	Error           string       `json:"error,omitempty"`
	// IsDuplicate flags items whose content hash matches an existing cataloged
	// or destination file so the user can inspect them side-by-side before acting.
	IsDuplicate      bool   `json:"is_duplicate,omitempty"`
	DuplicateRelPath string `json:"duplicate_rel_path,omitempty"`
	FileSize         int64  `json:"file_size,omitempty"`
	MIMEType         string `json:"mime_type,omitempty"`
}

// JournalEntry persists enough state to roll back an executed Move operation.
type JournalEntry struct {
	MediaID         int64        `json:"media_id"`
	Action          StagedAction `json:"action"`
	OldSourcePath   string       `json:"old_source_path"`
	NewDestPath     string       `json:"new_dest_path"`
	OldRelativePath string       `json:"old_relative_path"`
	NewRelativePath string       `json:"new_relative_path"`
	OldAlbumID      *int64       `json:"old_album_id,omitempty"`
	TargetAlbumID   *int64       `json:"target_album_id,omitempty"`
	ExecutedAt      time.Time    `json:"executed_at"`
}

// ExecutionReport summarizes a staging batch run.
type ExecutionReport struct {
	Total     int      `json:"total"`
	Succeeded int      `json:"succeeded"`
	Failed    int      `json:"failed"`
	Skipped   int      `json:"skipped"`
	Errors    []string `json:"errors,omitempty"`
}

// MediaMetadata holds structured EXIF, image dimension, and video metadata
// serialized into media_items.metadata_json.
type MediaMetadata struct {
	Width           int        `json:"width,omitempty"`
	Height          int        `json:"height,omitempty"`
	CameraMake      string     `json:"camera_make,omitempty"`
	CameraModel     string     `json:"camera_model,omitempty"`
	LensModel       string     `json:"lens_model,omitempty"`
	FocalLength     float64    `json:"focal_length,omitempty"`
	Aperture        float64    `json:"aperture,omitempty"`
	ExposureTime    string     `json:"exposure_time,omitempty"`
	ISO             int        `json:"iso,omitempty"`
	DateTaken       *time.Time `json:"date_taken,omitempty"`
	GPSLatitude     *float64   `json:"gps_latitude,omitempty"`
	GPSLongitude    *float64   `json:"gps_longitude,omitempty"`
	DurationSeconds *float64   `json:"duration_seconds,omitempty"`
}
