package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/DirektorBani/datasafe/internal/inventory"
	"github.com/DirektorBani/datasafe/internal/metadata"
)

const inventoryMaxObjects = inventory.DefaultMaxObjects

func (s *Server) handleCreateInventoryJob(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Bucket     string `json:"bucket"`
		Prefix     string `json:"prefix"`
		Format     string `json:"format"`
		Schedule   string `json:"schedule"`
		DestBucket string `json:"dest_bucket"`
		DestKey    string `json:"dest_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	req.Bucket = strings.TrimSpace(req.Bucket)
	req.Prefix = strings.TrimSpace(req.Prefix)
	req.Format = strings.TrimSpace(req.Format)
	req.Schedule = strings.ToLower(strings.TrimSpace(req.Schedule))
	if req.Format == "" {
		req.Format = "csv"
	}
	if req.Schedule == "" {
		req.Schedule = "manual"
	}
	switch req.Schedule {
	case "manual", "daily", "weekly":
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "schedule must be manual, daily, or weekly"})
		return
	}
	if err := inventory.ValidateExportRequest(req.Bucket, req.Format); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	info, _ := authFrom(r)
	if !s.canAccessBucket(info, req.Bucket) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	// Same resolution as other admin/console bucket routes (tenant- and owner-scoped names).
	src, err := s.resolveBucketForUser(info, req.Bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "bucket not found"})
		return
	}
	var dest *metadata.BucketRecord
	if req.DestBucket != "" {
		if !s.canWriteBucket(info, req.DestBucket) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden dest_bucket"})
			return
		}
		d, err := s.resolveBucketForUser(info, req.DestBucket)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "dest bucket not found"})
			return
		}
		dest = &d
		if req.DestKey == "" {
			req.DestKey = fmt.Sprintf("inventory/%s/%s.csv", req.Bucket, time.Now().UTC().Format("20060102T150405Z"))
		}
	}

	if req.Schedule == "daily" || req.Schedule == "weekly" {
		if dest == nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "scheduled inventory requires dest_bucket"})
			return
		}
		cfg := metadata.InventoryConfig{
			ID:                     "console-" + req.Schedule,
			Enabled:                true,
			DestBucket:             dest.Name,
			DestPrefix:             "inventory",
			DestFormat:             inventory.NormalizeFormat(req.Format),
			Schedule:               inventory.NormalizeSchedule(req.Schedule),
			IncludedObjectVersions: "Current",
			FilterPrefix:           req.Prefix,
		}
		replaced := false
		for i, existing := range src.InventoryConfigs {
			if existing.ID == cfg.ID {
				cfg.LastRunAt = existing.LastRunAt
				src.InventoryConfigs[i] = cfg
				replaced = true
				break
			}
		}
		if !replaced {
			src.InventoryConfigs = append(src.InventoryConfigs, cfg)
		}
		if err := s.meta.SetBucketInventory(src.EffectiveStorageKey(), src.InventoryConfigs); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.RunInventoryOnce(r.Context())
	}

	job := s.invJobs.Create(req.Bucket, req.Prefix, req.Format, req.DestBucket, req.DestKey)
	s.logActivity(r, metadata.ActionInventoryExported, "bucket", req.Bucket)

	// Manual jobs run synchronously so Bolt/Postgres operators get an immediate downloadable result.
	s.runInventoryJob(r, job.ID, src, dest)

	rec, ok := s.invJobs.Get(job.ID)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "job lost"})
		return
	}
	writeJSON(w, http.StatusCreated, rec.Job)
}

func (s *Server) handleListInventoryJobs(w http.ResponseWriter, r *http.Request) {
	limit, err := parseInventoryListLimit(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	jobs := s.invJobs.List(limit)
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs, "limit": limit})
}

func parseInventoryListLimit(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("limit"))
	if raw == "" {
		return inventory.DefaultListLimit, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("limit must be a positive integer")
	}
	if n > inventory.MaxListLimit {
		n = inventory.MaxListLimit
	}
	return n, nil
}

func (s *Server) handleGetInventoryJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, ok := s.invJobs.Get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	writeJSON(w, http.StatusOK, rec.Job)
}

func (s *Server) handleDownloadInventoryJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, ok := s.invJobs.Get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	if rec.Job.Status != inventory.StatusCompleted {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "job not completed", "status": rec.Job.Status})
		return
	}
	if len(rec.CSV) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "no csv payload (dest-only or expired)"})
		return
	}
	filename := fmt.Sprintf("inventory-%s.csv", rec.Job.Bucket)
	ctype := "text/csv; charset=utf-8"
	if strings.EqualFold(rec.Job.Format, "parquet") {
		filename = fmt.Sprintf("inventory-%s.parquet", rec.Job.Bucket)
		ctype = "application/vnd.apache.parquet"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(rec.CSV)
}

func (s *Server) runInventoryJob(r *http.Request, id string, src metadata.BucketRecord, dest *metadata.BucketRecord) {
	s.invJobs.Update(id, func(rec *inventory.JobRecord) {
		rec.Job.Status = inventory.StatusRunning
	})

	rec, ok := s.invJobs.Get(id)
	if !ok {
		return
	}
	job := rec.Job

	storageKey := src.EffectiveStorageKey()
	lock := inventory.BucketLockMeta{
		ObjectLock:    src.ObjectLock,
		RetentionDays: src.RetentionDays,
		RetentionMode: src.RetentionMode,
	}

	var objs []inventory.ObjectMeta
	startAfter := ""
	truncated := false
	for {
		page, hasMore, next, err := s.meta.ListObjectsPage(storageKey, job.Prefix, startAfter, 1000)
		if err != nil {
			s.failInventoryJob(id, err.Error())
			return
		}
		for _, o := range page {
			if o.IsDeleteMarker {
				continue
			}
			objs = append(objs, inventory.ObjectMeta{
				Key:            o.Key,
				Size:           o.Size,
				LastModified:   o.LastModified,
				ETag:           o.ETag,
				StorageClass:   o.StorageClass,
				VersionID:      o.VersionID,
				LegalHold:      o.LegalHold,
				RetentionUntil: o.RetentionUntil,
			})
			if len(objs) >= inventoryMaxObjects {
				truncated = true
				break
			}
		}
		if truncated || !hasMore {
			break
		}
		startAfter = next
		if startAfter == "" {
			break
		}
	}

	rows := inventory.BuildRows(job.Bucket, lock, objs)
	var payload []byte
	contentType := "text/csv"
	if strings.EqualFold(job.Format, "parquet") {
		raw, err := inventory.WriteParquetBytes(rows)
		if err != nil {
			s.failInventoryJob(id, err.Error())
			return
		}
		payload = raw
		contentType = "application/vnd.apache.parquet"
	} else {
		var buf bytes.Buffer
		if err := inventory.WriteCSV(&buf, rows); err != nil {
			s.failInventoryJob(id, err.Error())
			return
		}
		payload = buf.Bytes()
	}

	if dest != nil && job.DestKey != "" {
		_, err := s.svc.PutObject(r.Context(), dest.EffectiveStorageKey(), job.DestKey, bytes.NewReader(payload), int64(len(payload)), contentType, nil)
		if err != nil {
			s.failInventoryJob(id, "dest write: "+err.Error())
			return
		}
	}

	now := time.Now().UTC()
	s.invJobs.Update(id, func(rec *inventory.JobRecord) {
		rec.CSV = payload
		rec.Job.Status = inventory.StatusCompleted
		rec.Job.ObjectCount = len(rows)
		rec.Job.Truncated = truncated
		rec.Job.FinishedAt = &now
		rec.Job.Error = ""
	})
}

func (s *Server) failInventoryJob(id, msg string) {
	now := time.Now().UTC()
	s.invJobs.Update(id, func(rec *inventory.JobRecord) {
		rec.Job.Status = inventory.StatusFailed
		rec.Job.Error = msg
		rec.Job.FinishedAt = &now
	})
}
