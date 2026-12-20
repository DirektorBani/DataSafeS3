package s3

import (
	"context"
	"log/slog"
	"sort"
	"time"

	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/DirektorBani/datasafe/internal/observability"
)

func (s *Service) RunLifecycle(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	observability.SetLifecycleDryRun(s.LifecycleDryRun)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s.LifecycleLeader != nil && !s.LifecycleLeader(ctx) {
				observability.IncLifecycleSweep("skipped_follower")
				continue
			}
			s.pruneExpired(ctx)
		}
	}
}

func (s *Service) pruneExpired(ctx context.Context) {
	buckets, err := s.Meta.ListBuckets()
	if err != nil {
		observability.IncLifecycleSweep("error")
		observability.IncLifecycleError()
		slog.Warn("lifecycle list buckets failed", "err", err)
		return
	}
	now := time.Now().UTC()
	for _, b := range buckets {
		for _, raw := range b.LifecycleRules {
			rule := metadata.NormalizeLifecycleRule(raw)
			if !rule.Enabled {
				continue
			}
			s.applyLifecycleRule(ctx, b, rule, now)
		}
	}
	observability.IncLifecycleSweep("ok")
}

func (s *Service) applyLifecycleRule(ctx context.Context, b metadata.BucketRecord, rule metadata.LifecycleRule, now time.Time) {
	bucket := b.EffectiveStorageKey()
	if bucket == "" {
		bucket = b.Name
	}
	if rule.AbortIncompleteMultipartUpload != nil {
		s.lifecycleAbortMultipart(ctx, bucket, rule, now)
	}
	needObjects := rule.Expiration != nil || rule.Transition != nil || rule.NoncurrentVersionExpiration != nil || rule.NoncurrentVersionTransition != nil
	if !needObjects {
		return
	}
	versions, err := s.Meta.ListObjectVersions(bucket, rule.FilterPrefix(), 0)
	if err != nil {
		observability.IncLifecycleError()
		slog.Warn("lifecycle list versions failed", "bucket", b.Name, "rule", rule.ID, "err", err)
		return
	}
	byKey := map[string][]metadata.ObjectRecord{}
	for _, v := range versions {
		byKey[v.Key] = append(byKey[v.Key], v)
	}
	for key, vers := range byKey {
		s.applyLifecycleKey(ctx, bucket, b, rule, key, vers, now)
	}
}

func (s *Service) lifecycleAbortMultipart(ctx context.Context, bucket string, rule metadata.LifecycleRule, now time.Time) {
	days := rule.AbortIncompleteMultipartUpload.DaysAfterInitiation
	if days < 1 {
		return
	}
	mps, err := s.Meta.ListMultipart(bucket)
	if err != nil {
		observability.IncLifecycleError()
		slog.Warn("lifecycle list multipart failed", "bucket", bucket, "rule", rule.ID, "err", err)
		return
	}
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)
	for _, mp := range mps {
		if !rule.MatchesMultipart(mp.Key) {
			continue
		}
		if !mp.Initiated.Before(cutoff) {
			continue
		}
		s.lifecycleAct(ctx, "abort_multipart", bucket, mp.Key, mp.UploadID, func() error {
			return s.AbortMultipartUpload(ctx, mp.Bucket, mp.Key, mp.UploadID)
		})
	}
}

func (s *Service) applyLifecycleKey(ctx context.Context, bucket string, b metadata.BucketRecord, rule metadata.LifecycleRule, key string, vers []metadata.ObjectRecord, now time.Time) {
	sort.SliceStable(vers, func(i, j int) bool {
		return vers[i].LastModified.After(vers[j].LastModified)
	})
	var current *metadata.ObjectRecord
	var noncurrent []metadata.ObjectRecord
	for i := range vers {
		v := vers[i]
		latest, err := s.Meta.GetObject(bucket, key)
		isLatest := err == nil && latest.VersionID == v.VersionID
		if v.VersionID == "" {
			isLatest = true
		}
		if isLatest && current == nil {
			cp := v
			current = &cp
			continue
		}
		noncurrent = append(noncurrent, v)
	}
	if current != nil && !current.IsDeleteMarker && rule.MatchesObject(*current) {
		if rule.Transition != nil && metadata.LifecycleDateReached(now, current.LastModified, rule.Transition.Days, rule.Transition.Date) {
			s.lifecycleTransition(ctx, bucket, *current, rule.Transition.StorageClass, b.StorageClass)
		}
		if rule.Expiration != nil && !rule.Expiration.ExpiredObjectDeleteMarker && metadata.LifecycleDateReached(now, current.LastModified, rule.Expiration.Days, rule.Expiration.Date) {
			s.lifecycleExpireCurrent(ctx, bucket, *current)
		}
	}
	if rule.NoncurrentVersionTransition != nil {
		s.lifecycleNoncurrent(ctx, bucket, b, rule, noncurrent, now, true)
	}
	if rule.NoncurrentVersionExpiration != nil {
		s.lifecycleNoncurrent(ctx, bucket, b, rule, noncurrent, now, false)
	}
	if rule.Expiration != nil && rule.Expiration.ExpiredObjectDeleteMarker {
		s.lifecycleExpiredDeleteMarker(ctx, bucket, key, current, noncurrent)
	}
}

func (s *Service) lifecycleNoncurrent(ctx context.Context, bucket string, b metadata.BucketRecord, rule metadata.LifecycleRule, noncurrent []metadata.ObjectRecord, now time.Time, transition bool) {
	keep := 0
	days := 0
	class := ""
	if transition {
		keep = rule.NoncurrentVersionTransition.NewerNoncurrentVersions
		days = rule.NoncurrentVersionTransition.NoncurrentDays
		class = rule.NoncurrentVersionTransition.StorageClass
	} else {
		keep = rule.NoncurrentVersionExpiration.NewerNoncurrentVersions
		days = rule.NoncurrentVersionExpiration.NoncurrentDays
	}
	if keep < 0 {
		keep = 0
	}
	eligible := noncurrent
	if keep > 0 && len(eligible) > keep {
		eligible = eligible[keep:]
	} else if keep > 0 {
		return
	}
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)
	for _, v := range eligible {
		if v.IsDeleteMarker {
			continue
		}
		if !rule.MatchesObject(v) {
			continue
		}
		if days > 0 && !v.LastModified.Before(cutoff) {
			continue
		}
		if transition {
			s.lifecycleTransition(ctx, bucket, v, class, b.StorageClass)
			continue
		}
		s.lifecycleExpireVersion(ctx, bucket, v)
	}
}

func (s *Service) lifecycleExpireCurrent(ctx context.Context, bucket string, obj metadata.ObjectRecord) {
	if err := s.checkDeleteAllowed(bucket, obj.Key, obj.VersionID, false); err != nil {
		observability.IncLifecycleSkippedLocked()
		slog.Info("lifecycle skip locked object", "bucket", bucket, "key", obj.Key, "version", obj.VersionID)
		return
	}
	s.lifecycleAct(ctx, "expire", bucket, obj.Key, obj.VersionID, func() error {
		return s.DeleteObject(ctx, bucket, obj.Key, "")
	})
}

func (s *Service) lifecycleExpireVersion(ctx context.Context, bucket string, obj metadata.ObjectRecord) {
	if err := s.checkDeleteAllowed(bucket, obj.Key, obj.VersionID, false); err != nil {
		observability.IncLifecycleSkippedLocked()
		slog.Info("lifecycle skip locked version", "bucket", bucket, "key", obj.Key, "version", obj.VersionID)
		return
	}
	s.lifecycleAct(ctx, "expire_noncurrent", bucket, obj.Key, obj.VersionID, func() error {
		return s.DeleteObject(ctx, bucket, obj.Key, obj.VersionID)
	})
}

func (s *Service) lifecycleExpiredDeleteMarker(ctx context.Context, bucket, key string, current *metadata.ObjectRecord, noncurrent []metadata.ObjectRecord) {
	if current == nil || !current.IsDeleteMarker {
		return
	}
	for _, v := range noncurrent {
		if !v.IsDeleteMarker {
			return
		}
	}
	s.lifecycleAct(ctx, "expired_delete_marker", bucket, key, current.VersionID, func() error {
		return s.DeleteObject(ctx, bucket, key, current.VersionID)
	})
}

func (s *Service) lifecycleTransition(ctx context.Context, bucket string, obj metadata.ObjectRecord, target, bucketClass string) {
	from := obj.StorageClass
	if from == "" {
		from = bucketClass
	}
	if !metadata.LifecycleTransitionAllowed(from, target) {
		return
	}
	canon := metadata.CanonicalStorageClass(target)
	s.lifecycleAct(ctx, "transition", bucket, obj.Key, obj.VersionID, func() error {
		obj.StorageClass = canon
		if obj.VersionID != "" {
			return s.Meta.PutObjectVersioned(obj)
		}
		return s.Meta.PutObject(obj)
	})
}

func (s *Service) lifecycleAct(ctx context.Context, action, bucket, key, version string, apply func() error) {
	if s.LifecycleDryRun {
		observability.IncLifecycleAction(action + "_dry_run")
		slog.Info("lifecycle dry-run", "action", action, "bucket", bucket, "key", key, "version", version)
		return
	}
	if err := apply(); err != nil {
		observability.IncLifecycleError()
		slog.Warn("lifecycle action failed", "action", action, "bucket", bucket, "key", key, "version", version, "err", err)
		return
	}
	observability.IncLifecycleAction(action)
	slog.Info("lifecycle action", "action", action, "bucket", bucket, "key", key, "version", version)
}
