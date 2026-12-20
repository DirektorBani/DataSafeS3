package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/DirektorBani/datasafe/internal/api/s3"
	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
)

type replicationDiffRequest struct {
	SourceBucket string `json:"source_bucket"`
	TargetBucket string `json:"target_bucket"`
	RuleID       string `json:"rule_id,omitempty"`
	Prefix       string `json:"prefix,omitempty"`
}

type replicationRepairRequest struct {
	replicationDiffRequest
	DryRun       bool `json:"dry_run"`
	DeleteExtra  bool `json:"delete_extra"`
	ApplyDeletes bool `json:"apply_deletes"`
}

type replicationFailbackRequest struct {
	SourceBucket string `json:"source_bucket"`
	TargetBucket string `json:"target_bucket"`
	RuleID       string `json:"rule_id,omitempty"`
	DryRun       bool   `json:"dry_run"`
	ReverseRules bool   `json:"reverse_rules"`
}

type listedObject struct {
	Key          string
	VersionID    string
	ETag         string
	Size         int64
	DeleteMarker bool
}

func (s *Server) handleReplicationDiff(w http.ResponseWriter, r *http.Request) {
	var req replicationDiffRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	report, err := s.diffReplicationBuckets(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleReplicationRepair(w http.ResponseWriter, r *http.Request) {
	var req replicationRepairRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	result, err := s.repairReplicationBuckets(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleReplicationFailback(w http.ResponseWriter, r *http.Request) {
	var req replicationFailbackRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if req.SourceBucket == "" || req.TargetBucket == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "source_bucket and target_bucket required"})
		return
	}
	// Fail-back copies objects that exist on the failover (target) site back to
	// the original source, then optionally reverses S3-managed rules.
	repair, err := s.repairReplicationBuckets(r.Context(), replicationRepairRequest{
		replicationDiffRequest: replicationDiffRequest{
			SourceBucket: req.TargetBucket,
			TargetBucket: req.SourceBucket,
			RuleID:       req.RuleID,
		},
		DryRun:       req.DryRun,
		ApplyDeletes: true,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	reversed := 0
	if req.ReverseRules && !req.DryRun {
		reversed = s.reverseReplicationRules(req.SourceBucket, req.TargetBucket)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repair":         repair,
		"reversed_rules": reversed,
		"dry_run":        req.DryRun,
	})
}

func (s *Server) reverseReplicationRules(source, target string) int {
	n := 0
	rules, _ := s.meta.ListSiteReplicationRules()
	for _, rule := range rules {
		if rule.SourceBucket == source && rule.DestBucket == target {
			rule.SourceBucket, rule.DestBucket = rule.DestBucket, rule.SourceBucket
			if err := s.meta.PutSiteReplicationRule(rule); err == nil {
				n++
			}
		}
	}
	return n
}

func (s *Server) diffReplicationBuckets(ctx context.Context, req replicationDiffRequest) (metadata.ReplicationDiffReport, error) {
	if req.SourceBucket == "" || req.TargetBucket == "" {
		return metadata.ReplicationDiffReport{}, fmt.Errorf("source_bucket and target_bucket required")
	}
	src, _, err := s.listAnyBucketForDiff(ctx, req, req.SourceBucket)
	if err != nil {
		return metadata.ReplicationDiffReport{}, err
	}
	dst, kind, err := s.listAnyBucketForDiff(ctx, req, req.TargetBucket)
	if err != nil {
		return metadata.ReplicationDiffReport{}, err
	}
	report := metadata.ReplicationDiffReport{
		SourceBucket: req.SourceBucket,
		TargetBucket: req.TargetBucket,
		TargetKind:   kind,
	}
	seen := map[string]struct{}{}
	for key, sObj := range src {
		seen[key] = struct{}{}
		report.Compared++
		tObj, ok := dst[key]
		if sObj.DeleteMarker && (!ok || tObj.DeleteMarker) {
			continue
		}
		if !ok || tObj.DeleteMarker {
			kind := "missing_on_target"
			if sObj.DeleteMarker {
				kind = "delete_marker_mismatch"
			}
			report.Missing++
			report.Entries = append(report.Entries, metadata.ReplicationDiffEntry{
				Key: key, VersionID: sObj.VersionID, Kind: kind,
				SourceETag: sObj.ETag, SourceDelete: sObj.DeleteMarker,
			})
			continue
		}
		if sObj.DeleteMarker != tObj.DeleteMarker {
			report.Mismatched++
			report.Entries = append(report.Entries, metadata.ReplicationDiffEntry{
				Key: key, VersionID: sObj.VersionID, Kind: "delete_marker_mismatch",
				SourceETag: sObj.ETag, TargetETag: tObj.ETag,
				SourceDelete: sObj.DeleteMarker, TargetDelete: tObj.DeleteMarker,
			})
			continue
		}
		if sObj.DeleteMarker {
			continue
		}
		if normalizeETag(sObj.ETag) != normalizeETag(tObj.ETag) {
			report.Mismatched++
			report.Entries = append(report.Entries, metadata.ReplicationDiffEntry{
				Key: key, VersionID: sObj.VersionID, Kind: "etag_mismatch",
				SourceETag: sObj.ETag, TargetETag: tObj.ETag,
			})
			continue
		}
		if sObj.VersionID != "" && tObj.VersionID != "" && sObj.VersionID != tObj.VersionID && normalizeETag(sObj.ETag) != normalizeETag(tObj.ETag) {
			report.Mismatched++
			report.Entries = append(report.Entries, metadata.ReplicationDiffEntry{
				Key: key, VersionID: sObj.VersionID, Kind: "version_mismatch",
				SourceETag: sObj.ETag, TargetETag: tObj.ETag,
			})
		}
	}
	for key, tObj := range dst {
		if _, ok := seen[key]; ok {
			continue
		}
		if tObj.DeleteMarker {
			continue
		}
		report.Compared++
		report.Extra++
		report.Entries = append(report.Entries, metadata.ReplicationDiffEntry{
			Key: key, VersionID: tObj.VersionID, Kind: "extra_on_target",
			TargetETag: tObj.ETag, TargetDelete: tObj.DeleteMarker,
		})
	}
	return report, nil
}

func (s *Server) repairReplicationBuckets(ctx context.Context, req replicationRepairRequest) (metadata.ReplicationRepairResult, error) {
	report, err := s.diffReplicationBuckets(ctx, req.replicationDiffRequest)
	if err != nil {
		return metadata.ReplicationRepairResult{}, err
	}
	out := metadata.ReplicationRepairResult{
		DryRun: req.DryRun, SourceBucket: req.SourceBucket, TargetBucket: req.TargetBucket,
	}
	for _, entry := range report.Entries {
		switch entry.Kind {
		case "missing_on_target", "etag_mismatch", "version_mismatch":
			if entry.SourceDelete {
				if !req.ApplyDeletes {
					out.Skipped++
					continue
				}
				if req.DryRun {
					out.Deleted++
					continue
				}
				if err := s.deleteOnRepairTarget(ctx, req, entry.Key); err != nil {
					out.Errors = append(out.Errors, entry.Key+": "+err.Error())
					continue
				}
				out.Deleted++
				continue
			}
			if req.DryRun {
				out.Copied++
				continue
			}
			if err := s.copyOnRepairTarget(ctx, req, entry.Key); err != nil {
				out.Errors = append(out.Errors, entry.Key+": "+err.Error())
				continue
			}
			out.Copied++
		case "delete_marker_mismatch":
			if !req.ApplyDeletes {
				out.Skipped++
				continue
			}
			if req.DryRun {
				out.Deleted++
				continue
			}
			if entry.SourceDelete {
				if err := s.deleteOnRepairTarget(ctx, req, entry.Key); err != nil {
					out.Errors = append(out.Errors, entry.Key+": "+err.Error())
					continue
				}
				out.Deleted++
			} else {
				if err := s.copyOnRepairTarget(ctx, req, entry.Key); err != nil {
					out.Errors = append(out.Errors, entry.Key+": "+err.Error())
					continue
				}
				out.Copied++
			}
		case "extra_on_target":
			if !req.DeleteExtra {
				out.Skipped++
				continue
			}
			if req.DryRun {
				out.Deleted++
				continue
			}
			if err := s.deleteOnRepairTarget(ctx, req, entry.Key); err != nil {
				out.Errors = append(out.Errors, entry.Key+": "+err.Error())
				continue
			}
			out.Deleted++
		default:
			out.Skipped++
		}
	}
	return out, nil
}

func (s *Server) listAnyBucketForDiff(ctx context.Context, req replicationDiffRequest, bucket string) (map[string]listedObject, string, error) {
	if _, err := s.meta.GetBucket(bucket); err == nil {
		objs, err := s.listLocalVersions(bucket, req.Prefix)
		return objs, metadata.ReplicationDestLocal, err
	}
	client, kind, err := s.clientForDiffTarget(ctx, req)
	if err != nil {
		return nil, "", err
	}
	objs, err := listRemoteVersions(ctx, client, bucket, req.Prefix)
	return objs, kind, err
}

func (s *Server) listLocalVersions(bucket, prefix string) (map[string]listedObject, error) {
	sk := s.storageKeyForLogicalBucket(bucket)
	vers, err := s.meta.ListObjectVersions(sk, prefix, 0)
	if err != nil {
		return nil, err
	}
	times := map[string]metadata.ObjectRecord{}
	for _, obj := range vers {
		prev, ok := times[obj.Key]
		if !ok || obj.LastModified.After(prev.LastModified) {
			times[obj.Key] = obj
		}
	}
	latest := map[string]listedObject{}
	for key, obj := range times {
		latest[key] = listedObject{Key: key, VersionID: obj.VersionID, ETag: obj.ETag, Size: obj.Size, DeleteMarker: obj.IsDeleteMarker}
	}
	return latest, nil
}

func (s *Server) clientForDiffTarget(ctx context.Context, req replicationDiffRequest) (*awss3.Client, string, error) {
	if req.RuleID != "" {
		if rules, err := s.meta.ListSiteReplicationRules(); err == nil {
			for _, rule := range rules {
				if rule.ID == req.RuleID {
					if rule.Local {
						return nil, metadata.ReplicationDestLocal, fmt.Errorf("local target should be listed locally")
					}
					client, _, err := s.siteReplS3ClientForRule(ctx, rule)
					return client, "site", err
				}
			}
		}
		if rule, err := s.meta.GetReplicationRule(req.RuleID); err == nil {
			conn, err := s.meta.GetGatewayConnection(rule.DestConnection)
			if err != nil {
				return nil, "", err
			}
			client, err := s.gatewayS3Client(conn)
			return client, metadata.ReplicationDestGateway, err
		}
	}
	rules, _ := s.meta.ListSiteReplicationRules()
	for _, rule := range rules {
		if rule.SourceBucket == req.SourceBucket && rule.DestBucket == req.TargetBucket && !rule.Local {
			client, _, err := s.siteReplS3ClientForRule(ctx, rule)
			return client, "site", err
		}
	}
	gw, _ := s.meta.ListReplicationRules()
	for _, rule := range gw {
		if rule.SourceBucket == req.SourceBucket && rule.DestBucket == req.TargetBucket {
			conn, err := s.meta.GetGatewayConnection(rule.DestConnection)
			if err != nil {
				return nil, "", err
			}
			client, err := s.gatewayS3Client(conn)
			return client, metadata.ReplicationDestGateway, err
		}
	}
	return nil, "", fmt.Errorf("target bucket %q is not local and no replication rule maps %s -> %s", req.TargetBucket, req.SourceBucket, req.TargetBucket)
}

func listRemoteVersions(ctx context.Context, client *awss3.Client, bucket, prefix string) (map[string]listedObject, error) {
	out := map[string]listedObject{}
	var keyMarker, versionMarker *string
	for {
		resp, err := client.ListObjectVersions(ctx, &awss3.ListObjectVersionsInput{
			Bucket: aws.String(bucket), Prefix: aws.String(prefix),
			KeyMarker: keyMarker, VersionIdMarker: versionMarker,
		})
		if err != nil {
			// Fall back to ListObjectsV2 when the target has no versioning API.
			return listRemoteObjects(ctx, client, bucket, prefix)
		}
		for _, v := range resp.Versions {
			key := aws.ToString(v.Key)
			cur, ok := out[key]
			if !ok || (v.IsLatest != nil && *v.IsLatest) {
				out[key] = listedObject{Key: key, VersionID: aws.ToString(v.VersionId), ETag: aws.ToString(v.ETag), Size: aws.ToInt64(v.Size)}
			}
			_ = cur
		}
		for _, m := range resp.DeleteMarkers {
			key := aws.ToString(m.Key)
			if m.IsLatest != nil && *m.IsLatest {
				out[key] = listedObject{Key: key, VersionID: aws.ToString(m.VersionId), DeleteMarker: true}
			}
		}
		if resp.IsTruncated == nil || !*resp.IsTruncated {
			break
		}
		keyMarker = resp.NextKeyMarker
		versionMarker = resp.NextVersionIdMarker
	}
	return out, nil
}

func listRemoteObjects(ctx context.Context, client *awss3.Client, bucket, prefix string) (map[string]listedObject, error) {
	out := map[string]listedObject{}
	var token *string
	for {
		resp, err := client.ListObjectsV2(ctx, &awss3.ListObjectsV2Input{
			Bucket: aws.String(bucket), Prefix: aws.String(prefix), ContinuationToken: token,
		})
		if err != nil {
			return nil, err
		}
		for _, obj := range resp.Contents {
			key := aws.ToString(obj.Key)
			out[key] = listedObject{Key: key, ETag: aws.ToString(obj.ETag), Size: aws.ToInt64(obj.Size)}
		}
		if resp.IsTruncated == nil || !*resp.IsTruncated {
			break
		}
		token = resp.NextContinuationToken
	}
	return out, nil
}

func (s *Server) copyOnRepairTarget(ctx context.Context, req replicationRepairRequest, key string) error {
	body, rec, err := s.readRepairSource(ctx, req, key)
	if err != nil {
		return err
	}
	if _, err := s.meta.GetBucket(req.TargetBucket); err == nil {
		dst := s.storageKeyForLogicalBucket(req.TargetBucket)
		_, err = s.svc.PutObject(s3.WithReplicaPut(ctx), dst, key, bytes.NewReader(body), int64(len(body)), rec.ContentType, rec.Metadata)
		return err
	}
	client, _, err := s.clientForDiffTarget(ctx, req.replicationDiffRequest)
	if err != nil {
		return err
	}
	ct := rec.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	return replicaPutObject(ctx, client, &awss3.PutObjectInput{
		Bucket: aws.String(req.TargetBucket), Key: aws.String(key),
		Body: bytes.NewReader(body), ContentLength: aws.Int64(int64(len(body))), ContentType: aws.String(ct),
	})
}

func (s *Server) readRepairSource(ctx context.Context, req replicationRepairRequest, key string) ([]byte, metadata.ObjectRecord, error) {
	if _, err := s.meta.GetBucket(req.SourceBucket); err == nil {
		srcKey := s.storageKeyForLogicalBucket(req.SourceBucket)
		rc, rec, err := s.svc.GetObject(ctx, srcKey, key, "")
		if err != nil {
			return nil, rec, err
		}
		defer rc.Close()
		body, err := io.ReadAll(rc)
		return body, rec, err
	}
	client, _, err := s.clientForDiffTarget(ctx, req.replicationDiffRequest)
	if err != nil {
		return nil, metadata.ObjectRecord{}, err
	}
	out, err := client.GetObject(ctx, &awss3.GetObjectInput{Bucket: aws.String(req.SourceBucket), Key: aws.String(key)})
	if err != nil {
		return nil, metadata.ObjectRecord{}, err
	}
	defer out.Body.Close()
	body, err := io.ReadAll(out.Body)
	rec := metadata.ObjectRecord{Key: key, ContentType: aws.ToString(out.ContentType), Size: int64(len(body))}
	return body, rec, err
}

func (s *Server) deleteOnRepairTarget(ctx context.Context, req replicationRepairRequest, key string) error {
	if _, err := s.meta.GetBucket(req.TargetBucket); err == nil {
		return s.svc.DeleteObject(s3.WithReplicaPut(ctx), s.storageKeyForLogicalBucket(req.TargetBucket), key, "")
	}
	client, _, err := s.clientForDiffTarget(ctx, req.replicationDiffRequest)
	if err != nil {
		return err
	}
	return replicaDeleteObject(ctx, client, req.TargetBucket, key)
}

func normalizeETag(etag string) string {
	return strings.Trim(etag, `"`)
}
