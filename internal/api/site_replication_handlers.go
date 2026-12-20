package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/DirektorBani/datasafe/internal/api/s3"
	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/DirektorBani/datasafe/internal/observability"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
)

func siteReplEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("STORAGE_SITE_REPLICATION_ENABLED")))
	return v == "true" || v == "1"
}

func (s *Server) enqueueSiteReplication(event, bucket, key string) {
	if bucket == metadata.TrashBucketName || key == "" {
		return
	}
	logicalBucket := bucket
	if rec, err := s.meta.GetBucketByKey(bucket); err == nil {
		logicalBucket = rec.Name
	} else if rec, err := s.meta.GetBucket(bucket); err == nil {
		logicalBucket = rec.Name
	}
	rules, err := s.meta.ListSiteReplicationRulesForBucket(logicalBucket)
	if err != nil || len(rules) == 0 {
		return
	}
	if s.objectReplicationStatus(logicalBucket, key) == metadata.ReplicationStatusReplica {
		return
	}
	tags := s.objectTags(logicalBucket, key)
	now := time.Now().UTC()
	queued := false
	for _, rule := range rules {
		if rule.Local {
			// Local S3-managed rules run without STORAGE_SITE_REPLICATION_ENABLED.
		} else if rule.TrustedClusterID != "" {
			if !trustedClusterReplEnabled() {
				continue
			}
			if !s.trustedClusterHealthy(rule.TrustedClusterID) {
				continue
			}
		} else if !siteReplEnabled() {
			continue
		}
		if event == metadata.SiteReplEventDelete && !rule.ReplicateDeletes() {
			continue
		}
		if event != metadata.SiteReplEventDelete && !rule.Filter().Matches(key, tags) {
			continue
		}
		if event == metadata.SiteReplEventDelete && rule.Prefix != "" && !strings.HasPrefix(key, rule.Prefix) {
			continue
		}
		task := metadata.SiteReplicationTask{
			ID:           randomID(),
			RuleID:       rule.ID,
			Event:        event,
			SourceBucket: logicalBucket,
			Key:          key,
			Status:       metadata.SiteReplTaskPending,
			CreatedAt:    now,
			NextAttempt:  now,
		}
		_ = s.meta.PutSiteReplicationTask(task)
		queued = true
	}
	if queued {
		s.markObjectReplicationStatus(logicalBucket, key, metadata.ReplicationStatusPending)
	}
}

func (s *Server) runSiteReplicationWorker(ctx context.Context) {
	interval := 2 * time.Second
	if v := os.Getenv("STORAGE_SITE_REPL_WORKER_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			interval = d
		}
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.withBackgroundDB(func() { s.processSiteReplicationOnce(ctx) })
		}
	}
}

func (s *Server) processSiteReplicationOnce(ctx context.Context) {
	tasks, err := s.meta.ListDueSiteReplicationTasks(20, time.Now().UTC())
	if err != nil {
		return
	}
	for _, task := range tasks {
		if err := s.processSiteReplicationTask(ctx, task); err != nil {
			task.Attempts++
			task.Error = err.Error()
			task.Status = metadata.SiteReplTaskFailed
			if task.Attempts < 5 {
				task.Status = metadata.SiteReplTaskPending
				task.NextAttempt = time.Now().UTC().Add(time.Duration(task.Attempts*task.Attempts) * time.Second)
			} else {
				s.markObjectReplicationStatus(task.SourceBucket, task.Key, metadata.ReplicationStatusFailed)
			}
			_ = s.meta.PutSiteReplicationTask(task)
			continue
		}
		now := time.Now().UTC()
		task.Status = metadata.SiteReplTaskDone
		task.ProcessedAt = &now
		_ = s.meta.PutSiteReplicationTask(task)
		s.markObjectReplicationStatus(task.SourceBucket, task.Key, metadata.ReplicationStatusCompleted)
	}
	st, _ := s.meta.SiteReplicationStatus()
	observability.SetSiteReplicationMetrics(st.PendingCount, st.LagSeconds)
	s.refreshReplicationRPOMetrics()
}

func (s *Server) processSiteReplicationTask(ctx context.Context, task metadata.SiteReplicationTask) error {
	rules, err := s.meta.ListSiteReplicationRules()
	if err != nil {
		return err
	}
	var rule metadata.SiteReplicationRule
	for _, r := range rules {
		if r.ID == task.RuleID {
			rule = r
			break
		}
	}
	if rule.ID == "" || !rule.Enabled {
		return metadata.ErrNotFound
	}
	sk := s.storageKeyForLogicalBucket(task.SourceBucket)
	if rule.Local {
		return s.processLocalReplicationTask(ctx, rule, task, sk)
	}
	client, _, err := s.siteReplS3ClientForRule(ctx, rule)
	if err != nil {
		return err
	}
	switch task.Event {
	case metadata.SiteReplEventDelete:
		return replicaDeleteObject(ctx, client, rule.DestBucket, task.Key)
	default:
		rc, rec, err := s.svc.GetObject(ctx, sk, task.Key, "")
		if err != nil {
			return err
		}
		defer rc.Close()
		body, err := io.ReadAll(rc)
		if err != nil {
			return err
		}
		task.Bytes = int64(len(body))
		ct := rec.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		put := &awss3.PutObjectInput{
			Bucket:        aws.String(rule.DestBucket),
			Key:           aws.String(task.Key),
			Body:          bytes.NewReader(body),
			ContentLength: aws.Int64(int64(len(body))),
			ContentType:   aws.String(ct),
		}
		return replicaPutObject(ctx, client, put)
	}
}

func (s *Server) processLocalReplicationTask(ctx context.Context, rule metadata.SiteReplicationRule, task metadata.SiteReplicationTask, srcKey string) error {
	dstKey := s.storageKeyForLogicalBucket(rule.DestBucket)
	if _, err := s.meta.GetBucket(rule.DestBucket); err != nil {
		return err
	}
	rctx := ctx
	switch task.Event {
	case metadata.SiteReplEventDelete:
		return s.svc.DeleteObject(s3.WithReplicaPut(rctx), dstKey, task.Key, "")
	default:
		rc, rec, err := s.svc.GetObject(ctx, srcKey, task.Key, "")
		if err != nil {
			return err
		}
		defer rc.Close()
		ct := rec.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		_, err = s.svc.PutObject(s3.WithReplicaPut(ctx), dstKey, task.Key, rc, rec.Size, ct, rec.Metadata)
		if err != nil {
			return err
		}
		if len(rec.Tags) > 0 {
			_ = s.svc.SetObjectTags(ctx, dstKey, task.Key, "", rec.Tags)
		}
		if rule.StorageClass != "" {
			if obj, gerr := s.meta.GetObject(dstKey, task.Key); gerr == nil {
				obj.StorageClass = rule.StorageClass
				_ = s.meta.PutObject(obj)
			}
		}
		return nil
	}
}

func siteReplS3Client(peer metadata.SiteReplicationPeer) (*awss3.Client, error) {
	endpoint := strings.TrimSuffix(peer.Endpoint, "/")
	cfg, err := awsconfig.LoadDefaultConfig(context.Background(),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(peer.AccessKey, peer.SecretKey, "")),
		awsconfig.WithRegion("us-east-1"),
	)
	if err != nil {
		return nil, err
	}
	return awss3.NewFromConfig(cfg, func(o *awss3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = true
	}), nil
}

func (s *Server) handleListSiteReplicationPeers(w http.ResponseWriter, r *http.Request) {
	peers, err := s.meta.ListSiteReplicationPeers()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	for i := range peers {
		peers[i].SecretKey = ""
	}
	writeJSON(w, http.StatusOK, map[string]any{"peers": peers})
}

func (s *Server) handleCreateSiteReplicationPeer(w http.ResponseWriter, r *http.Request) {
	var req metadata.SiteReplicationPeer
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if req.ID == "" {
		req.ID = randomID()
	}
	req.CreatedAt = time.Now().UTC()
	if err := s.meta.PutSiteReplicationPeer(req); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	req.SecretKey = ""
	writeJSON(w, http.StatusCreated, map[string]any{"peer": req})
}

func (s *Server) handleDeleteSiteReplicationPeer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.meta.DeleteSiteReplicationPeer(id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) handleListSiteReplicationRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.meta.ListSiteReplicationRules()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

func (s *Server) handleCreateSiteReplicationRule(w http.ResponseWriter, r *http.Request) {
	var req metadata.SiteReplicationRule
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if req.ID == "" {
		req.ID = randomID()
	}
	if req.Direction == "" {
		req.Direction = "one-way"
	}
	if req.PeerID == "" && req.TrustedClusterID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "peer_id or trusted_cluster_id required"})
		return
	}
	if req.PeerID != "" && req.TrustedClusterID != "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "peer_id and trusted_cluster_id are mutually exclusive"})
		return
	}
	req.CreatedAt = time.Now().UTC()
	if err := s.meta.PutSiteReplicationRule(req); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"rule": req})
}

func (s *Server) handleDeleteSiteReplicationRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.meta.DeleteSiteReplicationRule(id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) handleTriggerSiteReplicationSync(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rules, _ := s.meta.ListSiteReplicationRules()
	for _, rule := range rules {
		if rule.ID != id {
			continue
		}
		objs, err := s.meta.ListObjects(s.storageKeyForLogicalBucket(rule.SourceBucket), "", 0)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		now := time.Now().UTC()
		for _, obj := range objs {
			if obj.IsDeleteMarker {
				continue
			}
			_ = s.meta.PutSiteReplicationTask(metadata.SiteReplicationTask{
				ID: randomID(), RuleID: rule.ID, Event: metadata.SiteReplEventPut,
				SourceBucket: rule.SourceBucket, Key: obj.Key, Status: metadata.SiteReplTaskPending,
				CreatedAt: now, NextAttempt: now,
			})
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"sync": "queued", "rule_id": id})
		return
	}
	writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
}
