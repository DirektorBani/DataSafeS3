package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go/middleware"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

func (s *Server) wireBucketReplication() {
	s.svc.OnReplicationConfigChanged = s.applyBucketReplicationConfig
}

func (s *Server) applyBucketReplicationConfig(storageBucket string, cfg metadata.BucketReplicationConfig, deleted bool) error {
	logical := cfg.Bucket
	if rec, err := s.meta.GetBucketByKey(storageBucket); err == nil && rec.Name != "" {
		logical = rec.Name
	} else if rec, err := s.meta.GetBucket(storageBucket); err == nil && rec.Name != "" {
		logical = rec.Name
	}
	if err := s.deleteS3ManagedRules(logical); err != nil {
		return err
	}
	if deleted {
		_ = s.meta.DeleteBucketReplication(logical)
		return nil
	}
	now := time.Now().UTC()
	for i := range cfg.Rules {
		rule := &cfg.Rules[i]
		kind, targetID, err := s.resolveReplicationDestination(cfg.Role, rule.DestAccount, rule.DestBucket)
		if err != nil {
			return fmt.Errorf("%w: %s", metadata.ErrInvalidArgument, err.Error())
		}
		rule.DestKind = kind
		rule.DestTargetID = targetID
		engineID := "s3repl-" + randomID()
		rule.EngineRuleID = engineID
		enabled := rule.Enabled()
		switch kind {
		case metadata.ReplicationDestGateway:
			gw := metadata.ReplicationRule{
				ID:                        engineID,
				Name:                      "s3:" + rule.ID,
				SourceBucket:              logical,
				DestConnection:            targetID,
				DestBucket:                rule.DestBucket,
				Enabled:                   enabled,
				CreatedAt:                 now,
				Prefix:                    rule.Prefix,
				Tags:                      rule.Tags,
				Priority:                  rule.Priority,
				DeleteMarkerReplication:   rule.DeleteMarkerReplication,
				StorageClass:              rule.StorageClass,
				S3RuleID:                  rule.ID,
				S3Managed:                 true,
				ExistingObjectReplication: rule.ExistingObjectReplication,
			}
			if err := s.meta.PutReplicationRule(gw); err != nil {
				return err
			}
			if enabled && rule.ExistingObjectReplication {
				s.enqueueFullBucketScan(gw)
			}
		default:
			site := metadata.SiteReplicationRule{
				ID:                        engineID,
				SourceBucket:              logical,
				DestBucket:                rule.DestBucket,
				Direction:                 "one-way",
				Enabled:                   enabled,
				CreatedAt:                 now,
				Prefix:                    rule.Prefix,
				Tags:                      rule.Tags,
				Priority:                  rule.Priority,
				DeleteMarkerReplication:   rule.DeleteMarkerReplication,
				StorageClass:              rule.StorageClass,
				S3RuleID:                  rule.ID,
				S3Managed:                 true,
				ExistingObjectReplication: rule.ExistingObjectReplication,
			}
			switch kind {
			case metadata.ReplicationDestLocal:
				site.Local = true
			case metadata.ReplicationDestPeer:
				site.PeerID = targetID
			case metadata.ReplicationDestCluster:
				site.TrustedClusterID = targetID
			}
			if err := s.meta.PutSiteReplicationRule(site); err != nil {
				return err
			}
			if enabled && rule.ExistingObjectReplication {
				s.enqueueSiteFullScan(site)
			}
		}
	}
	cfg.Bucket = logical
	cfg.UpdatedAt = now
	return s.meta.PutBucketReplication(cfg)
}

func (s *Server) deleteS3ManagedRules(bucket string) error {
	site, err := s.meta.ListSiteReplicationRules()
	if err != nil {
		return err
	}
	for _, rule := range site {
		if rule.S3Managed && rule.SourceBucket == bucket {
			_ = s.meta.DeleteSiteReplicationRule(rule.ID)
		}
	}
	gw, err := s.meta.ListReplicationRules()
	if err != nil {
		return err
	}
	for _, rule := range gw {
		if rule.S3Managed && rule.SourceBucket == bucket {
			_ = s.meta.DeleteReplicationRule(rule.ID)
		}
	}
	return nil
}

func (s *Server) resolveReplicationDestination(role, account, destBucket string) (string, string, error) {
	if kind, id, ok := s.matchReplicationTarget(role); ok {
		return kind, id, nil
	}
	if kind, id, ok := s.matchReplicationTarget(account); ok {
		return kind, id, nil
	}
	if destBucket != "" {
		if _, err := s.meta.GetBucket(destBucket); err == nil {
			return metadata.ReplicationDestLocal, "", nil
		}
	}
	peers, _ := s.meta.ListSiteReplicationPeers()
	var enabledPeers []metadata.SiteReplicationPeer
	for _, p := range peers {
		if p.Enabled {
			enabledPeers = append(enabledPeers, p)
		}
	}
	if len(enabledPeers) == 1 {
		return metadata.ReplicationDestPeer, enabledPeers[0].ID, nil
	}
	clusters, _ := s.meta.ListTrustedClusters(true)
	if len(clusters) == 1 {
		return metadata.ReplicationDestCluster, clusters[0].ID, nil
	}
	conns, _ := s.meta.ListGatewayConnections()
	if len(conns) == 1 {
		return metadata.ReplicationDestGateway, conns[0].ID, nil
	}
	return "", "", fmt.Errorf("cannot resolve replication destination %q; create the destination bucket locally, or set Role to a site peer, trusted cluster, or gateway connection id", destBucket)
}

func (s *Server) matchReplicationTarget(raw string) (string, string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", false
	}
	token := raw
	if i := strings.LastIndex(raw, "/"); i >= 0 {
		token = raw[i+1:]
	}
	token = strings.TrimPrefix(token, "datasafe:")
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "site-peer"):
		if id := s.findPeerID(token); id != "" {
			return metadata.ReplicationDestPeer, id, true
		}
	case strings.Contains(lower, "trusted-cluster"):
		if id := s.findClusterID(token); id != "" {
			return metadata.ReplicationDestCluster, id, true
		}
	case strings.Contains(lower, "gateway"):
		if id := s.findGatewayID(token); id != "" {
			return metadata.ReplicationDestGateway, id, true
		}
	}
	if id := s.findPeerID(token); id != "" {
		return metadata.ReplicationDestPeer, id, true
	}
	if id := s.findClusterID(token); id != "" {
		return metadata.ReplicationDestCluster, id, true
	}
	if id := s.findGatewayID(token); id != "" {
		return metadata.ReplicationDestGateway, id, true
	}
	return "", "", false
}

func (s *Server) findPeerID(token string) string {
	peers, _ := s.meta.ListSiteReplicationPeers()
	for _, p := range peers {
		if p.ID == token || strings.EqualFold(p.Name, token) {
			return p.ID
		}
	}
	return ""
}

func (s *Server) findClusterID(token string) string {
	clusters, _ := s.meta.ListTrustedClusters(false)
	for _, c := range clusters {
		if c.ID == token || strings.EqualFold(c.Name, token) {
			return c.ID
		}
	}
	return ""
}

func (s *Server) findGatewayID(token string) string {
	conns, _ := s.meta.ListGatewayConnections()
	for _, c := range conns {
		if c.ID == token || strings.EqualFold(c.Name, token) {
			return c.ID
		}
	}
	return ""
}

func (s *Server) enqueueSiteFullScan(rule metadata.SiteReplicationRule) {
	objs, err := s.meta.ListObjects(s.storageKeyForLogicalBucket(rule.SourceBucket), rule.Prefix, 0)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for _, obj := range objs {
		if obj.IsDeleteMarker {
			continue
		}
		if !rule.Filter().Matches(obj.Key, obj.Tags) {
			continue
		}
		_ = s.meta.PutSiteReplicationTask(metadata.SiteReplicationTask{
			ID: randomID(), RuleID: rule.ID, Event: metadata.SiteReplEventPut,
			SourceBucket: rule.SourceBucket, Key: obj.Key, Status: metadata.SiteReplTaskPending,
			CreatedAt: now, NextAttempt: now, Bytes: obj.Size,
		})
		_ = s.meta.SetObjectReplicationStatus(s.storageKeyForLogicalBucket(rule.SourceBucket), obj.Key, obj.VersionID, metadata.ReplicationStatusPending)
	}
}

func replicaPutAPIOption(stack *middleware.Stack) error {
	return stack.Build.Add(middleware.BuildMiddlewareFunc("datasafeReplicaHeader", func(ctx context.Context, in middleware.BuildInput, next middleware.BuildHandler) (middleware.BuildOutput, middleware.Metadata, error) {
		if req, ok := in.Request.(*smithyhttp.Request); ok {
			req.Header.Set("X-Datasafe-Replica", "true")
		}
		return next.HandleBuild(ctx, in)
	}), middleware.After)
}

func replicaPutObject(ctx context.Context, client *awss3.Client, in *awss3.PutObjectInput) error {
	_, err := client.PutObject(ctx, in, func(o *awss3.Options) {
		o.APIOptions = append(o.APIOptions, replicaPutAPIOption)
	})
	return err
}

func replicaDeleteObject(ctx context.Context, client *awss3.Client, bucket, key string) error {
	_, err := client.DeleteObject(ctx, &awss3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)}, func(o *awss3.Options) {
		o.APIOptions = append(o.APIOptions, replicaPutAPIOption)
	})
	return err
}

func (s *Server) markObjectReplicationStatus(bucket, key, status string) {
	sk := bucket
	if rec, err := s.meta.GetBucket(bucket); err == nil {
		sk = rec.EffectiveStorageKey()
	} else if rec, err := s.meta.GetBucketByKey(bucket); err == nil {
		sk = rec.EffectiveStorageKey()
	}
	_ = s.meta.SetObjectReplicationStatus(sk, key, "", status)
}

func (s *Server) objectReplicationStatus(bucket, key string) string {
	sk := s.storageKeyForLogicalBucket(bucket)
	rec, err := s.meta.GetObject(sk, key)
	if err != nil {
		rec, err = s.meta.GetObjectVersion(sk, key, "")
		if err != nil {
			return ""
		}
	}
	return rec.ReplicationStatus
}

func (s *Server) objectTags(bucket, key string) map[string]string {
	sk := s.storageKeyForLogicalBucket(bucket)
	rec, err := s.meta.GetObject(sk, key)
	if err != nil {
		return nil
	}
	return rec.Tags
}
