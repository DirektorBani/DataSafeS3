package inventory

import (
	"fmt"
	"strings"
	"time"
)

// ObjectMeta is the listing subset needed for inventory (avoids importing metadata in callers' tests).
type ObjectMeta struct {
	Key            string
	Size           int64
	LastModified   time.Time
	ETag           string
	StorageClass   string
	VersionID      string
	IsLatest       bool
	IsDeleteMarker bool
	LegalHold      bool
	RetentionUntil *time.Time
}

// BucketLockMeta carries bucket-level Object Lock settings into each row.
type BucketLockMeta struct {
	ObjectLock    bool
	RetentionDays int
	RetentionMode string
}

// BuildRows maps object listing + bucket lock flags into inventory rows.
func BuildRows(bucket string, lock BucketLockMeta, objs []ObjectMeta) []Row {
	out := make([]Row, 0, len(objs))
	for _, o := range objs {
		row := Row{
			Bucket:              bucket,
			Key:                 o.Key,
			Size:                o.Size,
			LastModified:        o.LastModified,
			StorageClass:        o.StorageClass,
			VersionID:           o.VersionID,
			ETag:                o.ETag,
			ObjectLockEnabled:   lock.ObjectLock,
			BucketRetentionDays: lock.RetentionDays,
			RetentionMode:       lock.RetentionMode,
			LegalHold:           o.LegalHold,
		}
		if o.RetentionUntil != nil {
			row.RetentionUntil = o.RetentionUntil.UTC().Format(time.RFC3339)
		}
		out = append(out, row)
	}
	return out
}

// ValidateExportRequest checks required fields for a manual CSV job.
func ValidateExportRequest(bucket, format string) error {
	if bucket == "" {
		return fmt.Errorf("bucket is required")
	}
	if format == "" {
		format = "csv"
	}
	switch strings.ToLower(format) {
	case "csv", "parquet":
	default:
		return fmt.Errorf("unsupported format %q (csv or parquet)", format)
	}
	return nil
}
