package api

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/DirektorBani/datasafe/internal/inventory"
	"github.com/DirektorBani/datasafe/internal/metadata"
)

func (s *Server) runInventoryScheduler(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	s.RunInventoryOnce(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.RunInventoryOnce(ctx)
		}
	}
}

// RunInventoryOnce writes due Daily/Weekly inventory reports. HA followers skip.
func (s *Server) RunInventoryOnce(ctx context.Context) {
	if s.haLeader != nil && s.haLeader.Enabled() && !s.haLeader.IsLeader(ctx) {
		return
	}
	buckets, err := s.meta.ListBuckets()
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for _, b := range buckets {
		changed := false
		cfgs := append([]metadata.InventoryConfig(nil), b.InventoryConfigs...)
		for i, cfg := range cfgs {
			if !inventory.Due(cfg, now) {
				continue
			}
			if err := s.writeScheduledInventory(ctx, b, cfg, now); err != nil {
				slog.Warn("inventory schedule", "bucket", b.Name, "id", cfg.ID, "err", err)
				continue
			}
			t := now
			cfgs[i].LastRunAt = &t
			changed = true
		}
		if changed {
			_ = s.meta.SetBucketInventory(b.EffectiveStorageKey(), cfgs)
		}
	}
}

func (s *Server) writeScheduledInventory(ctx context.Context, src metadata.BucketRecord, cfg metadata.InventoryConfig, now time.Time) error {
	dest, err := s.meta.GetBucket(cfg.DestBucket)
	if err != nil {
		// Destination may be a logical name owned by another principal; try listing.
		all, lerr := s.meta.ListBuckets()
		if lerr != nil {
			return err
		}
		found := false
		for _, b := range all {
			if b.Name == cfg.DestBucket {
				dest = b
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("destination bucket %q not found", cfg.DestBucket)
		}
	}

	lock := inventory.BucketLockMeta{
		ObjectLock:    src.ObjectLock,
		RetentionDays: src.RetentionDays,
		RetentionMode: src.RetentionMode,
	}
	var objs []inventory.ObjectMeta
	startAfter := ""
	for {
		var page []metadata.ObjectRecord
		var hasMore bool
		var next string
		if strings.EqualFold(cfg.IncludedObjectVersions, "All") {
			page, err = s.meta.ListObjectVersions(src.EffectiveStorageKey(), cfg.FilterPrefix, 0)
			hasMore = false
		} else {
			page, hasMore, next, err = s.meta.ListObjectsPage(src.EffectiveStorageKey(), cfg.FilterPrefix, startAfter, 1000)
		}
		if err != nil {
			return err
		}
		for _, o := range page {
			if o.IsDeleteMarker && !strings.EqualFold(cfg.IncludedObjectVersions, "All") {
				continue
			}
			objs = append(objs, inventory.ObjectMeta{
				Key:            o.Key,
				Size:           o.Size,
				LastModified:   o.LastModified,
				ETag:           o.ETag,
				StorageClass:   o.StorageClass,
				VersionID:      o.VersionID,
				IsDeleteMarker: o.IsDeleteMarker,
				LegalHold:      o.LegalHold,
				RetentionUntil: o.RetentionUntil,
			})
		}
		if !hasMore {
			break
		}
		startAfter = next
		if startAfter == "" {
			break
		}
	}
	rows := inventory.BuildRows(src.Name, lock, objs)
	stamp := now.Format("2006-01-02T15-04Z")
	prefix := strings.Trim(cfg.DestPrefix, "/")
	base := src.Name + "/" + cfg.ID + "/" + stamp
	if prefix != "" {
		base = prefix + "/" + base
	}

	format := inventory.NormalizeFormat(cfg.DestFormat)
	var data []byte
	var dataKey, contentType string
	if format == "Parquet" {
		data, err = inventory.WriteParquetBytes(rows)
		dataKey = base + "/inventory.parquet"
		contentType = "application/vnd.apache.parquet"
	} else {
		var buf bytes.Buffer
		err = inventory.WriteCSV(&buf, rows)
		data = buf.Bytes()
		dataKey = base + "/inventory.csv"
		contentType = "text/csv"
	}
	if err != nil {
		return err
	}
	if _, err := s.svc.PutObject(ctx, dest.EffectiveStorageKey(), dataKey, bytes.NewReader(data), int64(len(data)), contentType, nil); err != nil {
		return err
	}
	manifest, checksum, err := inventory.BuildManifest(src.Name, dest.Name, format, dataKey, data, now)
	if err != nil {
		return err
	}
	manifestKey := base + "/manifest.json"
	if _, err := s.svc.PutObject(ctx, dest.EffectiveStorageKey(), manifestKey, bytes.NewReader(manifest), int64(len(manifest)), "application/json", nil); err != nil {
		return err
	}
	checksumKey := base + "/manifest.checksum"
	_, err = s.svc.PutObject(ctx, dest.EffectiveStorageKey(), checksumKey, bytes.NewReader([]byte(checksum)), int64(len(checksum)), "text/plain", nil)
	return err
}
