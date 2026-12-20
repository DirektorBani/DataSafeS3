package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/DirektorBani/datasafe/internal/api/s3"
	"github.com/DirektorBani/datasafe/internal/auth"
	"github.com/DirektorBani/datasafe/internal/metadata"
)

func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	filter := s.bucketListFilter(info)

	s.ensureDailySnapshot()

	buckets, err := s.meta.ListBucketsFiltered(filter)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	bucketCount := len(buckets)

	objCount := 0
	totalSize := int64(0)
	bucketStats, err := s.meta.BucketUsageStats(filter)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	for _, bs := range bucketStats {
		objCount += bs.ObjectCount
		totalSize += bs.TotalSize
	}

	counters, _ := s.meta.GetUsageCounters()
	uploadBytes := counters.UploadBytes
	downloadBytes := counters.DownloadBytes
	if !s.usageIncludesTransferStats(info, buckets) {
		uploadBytes = 0
		downloadBytes = 0
	}
	snapshots, _ := s.meta.ListUsageSnapshots(30)
	sort.Slice(snapshots, func(i, j int) bool {
		return snapshots[i].Date < snapshots[j].Date
	})

	quota := map[string]any{}
	if !auth.CanSeeSystemUsage(info.Role) {
		user, err := s.meta.GetUserByUsername(info.Username)
		if err == nil && (user.MaxSizeBytes > 0 || user.MaxObjects > 0) {
			usedObjects, usedBytes, _ := s.meta.OwnerUsage(info.Username)
			q := map[string]any{
				"max_size_bytes": user.MaxSizeBytes,
				"max_objects":    user.MaxObjects,
				"used_size":      usedBytes,
				"used_objects":   usedObjects,
			}
			if user.MaxSizeBytes > 0 {
				q["remaining_size"] = user.MaxSizeBytes - usedBytes
			}
			if user.MaxObjects > 0 {
				q["remaining_objects"] = user.MaxObjects - int64(usedObjects)
			}
			quota = q
		}
	}

	// Filter snapshots for user role (approximate from global if no per-user tracking)
	storageSeries := make([]map[string]any, 0, len(snapshots))
	objectSeries := make([]map[string]any, 0, len(snapshots))
	for _, snap := range snapshots {
		storageSeries = append(storageSeries, map[string]any{
			"date":  snap.Date,
			"bytes": snap.StorageBytes,
		})
		objectSeries = append(objectSeries, map[string]any{
			"date":    snap.Date,
			"objects": snap.ObjectCount,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"scope": map[string]any{
			"system_wide": auth.CanSeeSystemUsage(info.Role),
		},
		"summary": map[string]any{
			"bucket_count":   bucketCount,
			"object_count":   objCount,
			"total_size":     totalSize,
			"upload_bytes":   uploadBytes,
			"download_bytes": downloadBytes,
		},
		"quota":          quota,
		"buckets":        bucketStats,
		"storage_growth": storageSeries,
		"objects_growth": objectSeries,
	})
}

func (s *Server) handleListBucketSettings(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	buckets, err := s.meta.ListBucketsFiltered(s.bucketListFilter(info))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	type settingsRow struct {
		Name                string                   `json:"name"`
		Owner               string                   `json:"owner"`
		Description         string                   `json:"description"`
		Versioning          bool                     `json:"versioning_enabled"`
		VersioningSuspended bool                     `json:"versioning_suspended"`
		ObjectLock          bool                     `json:"object_lock_enabled"`
		RetentionDays       int                      `json:"retention_days"`
		RetentionMode       string                   `json:"retention_mode"`
		StorageClass        string                   `json:"storage_class"`
		TenantID            string                   `json:"tenant_id"`
		Visibility          string                   `json:"visibility"`
		MaxSizeBytes        int64                    `json:"max_size_bytes"`
		MaxObjects          int64                    `json:"max_objects"`
		LifecycleRules      []metadata.LifecycleRule `json:"lifecycle_rules"`
		ReadVerify          bool                     `json:"read_verify"`
	}
	var out []settingsRow
	for _, b := range buckets {
		vis := b.Visibility
		if vis == "" {
			vis = "private"
		}
		mode := b.RetentionMode
		if mode == "" && b.ObjectLock {
			mode = "GOVERNANCE"
		}
		out = append(out, settingsRow{
			Name: b.Name, Owner: b.Owner, Description: b.Description,
			Versioning: versioningEnabledReported(b), VersioningSuspended: versioningSuspendedReported(b),
			ObjectLock: b.ObjectLock, RetentionDays: b.RetentionDays, RetentionMode: mode,
			StorageClass: b.StorageClass, TenantID: b.TenantID, Visibility: vis,
			MaxSizeBytes: b.MaxSizeBytes, MaxObjects: b.MaxObjects,
			LifecycleRules: b.LifecycleRules, ReadVerify: b.ReadVerify,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"buckets": out})
}

func (s *Server) handleUpdateBucketSettings(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	info, _ := authFrom(r)
	if !s.canWriteBucket(info, name) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	rec, err := s.resolveBucketForUser(info, name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	var req struct {
		Description         string                   `json:"description"`
		Versioning          *bool                    `json:"versioning_enabled"`
		VersioningSuspended *bool                    `json:"versioning_suspended"`
		ObjectLock          *bool                    `json:"object_lock_enabled"`
		RetentionDays       *int                     `json:"retention_days"`
		RetentionMode       *string                  `json:"retention_mode"`
		StorageClass        string                   `json:"storage_class"`
		Visibility          string                   `json:"visibility"`
		MaxSizeBytes        *int64                   `json:"max_size_bytes"`
		MaxObjects          *int64                   `json:"max_objects"`
		LifecycleRules      []metadata.LifecycleRule `json:"lifecycle_rules"`
		ReadVerify          *bool                    `json:"read_verify"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	compliance := req.RetentionMode != nil && strings.EqualFold(*req.RetentionMode, "COMPLIANCE")
	if compliance || (req.RetentionDays != nil && strings.EqualFold(rec.RetentionMode, "COMPLIANCE")) {
		if !s.allowDangerous(w, r, auth.ActionComplianceRetention, name) {
			return
		}
	} else if req.ObjectLock != nil {
		if !s.allowDangerous(w, r, auth.ActionObjectLockConfig, name) {
			return
		}
	}
	rec.Description = req.Description
	lockChanged := false
	versioningChanged := false
	if req.Versioning != nil {
		if rec.Versioning != *req.Versioning {
			versioningChanged = true
		}
		rec.Versioning = *req.Versioning
		if !*req.Versioning {
			rec.VersioningSuspended = false
		}
	}
	if req.VersioningSuspended != nil {
		if rec.VersioningSuspended != *req.VersioningSuspended {
			versioningChanged = true
		}
		rec.VersioningSuspended = *req.VersioningSuspended
		if rec.VersioningSuspended {
			rec.Versioning = true
		}
	}
	if req.ObjectLock != nil {
		if rec.ObjectLock != *req.ObjectLock {
			lockChanged = true
		}
		rec.ObjectLock = *req.ObjectLock
	}
	if req.RetentionDays != nil {
		if rec.RetentionDays != *req.RetentionDays {
			lockChanged = true
		}
		rec.RetentionDays = *req.RetentionDays
	}
	if req.RetentionMode != nil {
		mode := strings.ToUpper(strings.TrimSpace(*req.RetentionMode))
		switch mode {
		case "", "GOVERNANCE", "COMPLIANCE":
			if rec.RetentionMode != mode {
				lockChanged = true
			}
			rec.RetentionMode = mode
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "retention_mode must be GOVERNANCE or COMPLIANCE"})
			return
		}
	}
	if req.StorageClass != "" {
		rec.StorageClass = req.StorageClass
	}
	if req.RetentionMode != nil && strings.EqualFold(*req.RetentionMode, "COMPLIANCE") && !s.isBucketAdmin(info, rec) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	if req.Visibility != "" {
		if err := s.applyBucketVisibilityPolicy(info, name, req.Visibility); err != nil {
			if errors.Is(err, errPublicKMS) {
				writeJSON(w, http.StatusConflict, map[string]any{"error": "public_kms_conflict", "message": s3.MsgPublicKMS})
				return
			}
			status := http.StatusInternalServerError
			if errors.Is(err, errSharingForbidden) || errors.Is(err, errPublicBlocked) {
				status = http.StatusForbidden
			}
			writeJSON(w, status, map[string]any{"error": err.Error()})
			return
		}
		rec, _ = s.meta.GetBucket(name)
	}
	if req.MaxSizeBytes != nil {
		rec.MaxSizeBytes = *req.MaxSizeBytes
	}
	if req.MaxObjects != nil {
		rec.MaxObjects = *req.MaxObjects
	}
	if req.LifecycleRules != nil {
		normalized := make([]metadata.LifecycleRule, 0, len(req.LifecycleRules))
		for _, rule := range req.LifecycleRules {
			normalized = append(normalized, metadata.NormalizeLifecycleRule(rule))
		}
		if err := metadata.ValidateLifecycleRules(normalized); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		rec.LifecycleRules = normalized
	}
	if req.ReadVerify != nil {
		rec.ReadVerify = *req.ReadVerify
	}
	if rec.ObjectLock {
		if (req.Versioning != nil && !*req.Versioning) || (req.VersioningSuspended != nil && *req.VersioningSuspended) {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "object lock requires versioning to stay enabled"})
			return
		}
		rec.Versioning = true
		rec.VersioningSuspended = false
	}
	if err := s.meta.UpdateBucket(rec); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.logActivity(r, metadata.ActionSettingsChanged, "bucket", name)
	if lockChanged {
		s.logActivity(r, metadata.ActionObjectLockChanged, "bucket", name)
	}
	if versioningChanged {
		s.logActivity(r, metadata.ActionVersioningChanged, "bucket", name)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bucket": rec.Name})
}

// Object Lock keeps versioning Enabled. The stored Suspended flag is not what clients see.
func versioningEnabledReported(rec metadata.BucketRecord) bool {
	if rec.ObjectLock {
		return true
	}
	return rec.Versioning
}

func versioningSuspendedReported(rec metadata.BucketRecord) bool {
	if rec.ObjectLock {
		return false
	}
	return rec.VersioningSuspended
}
