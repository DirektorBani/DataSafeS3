package metadata

import (
	"strings"
	"time"
)

const (
	ReplicationStatusPending   = "PENDING"
	ReplicationStatusCompleted = "COMPLETED"
	ReplicationStatusFailed    = "FAILED"
	ReplicationStatusReplica   = "REPLICA"

	ReplicationDestLocal   = "local"
	ReplicationDestPeer    = "peer"
	ReplicationDestCluster = "cluster"
	ReplicationDestGateway = "gateway"

	DefaultReplicationRPOSeconds = 900
)

// BucketReplicationConfig is the S3 ReplicationConfiguration stored per bucket.
type BucketReplicationConfig struct {
	Bucket    string                  `json:"bucket"`
	Role      string                  `json:"role"`
	Rules     []BucketReplicationRule `json:"rules"`
	UpdatedAt time.Time               `json:"updated_at"`
}

// BucketReplicationRule is one S3 replication rule after XML parsing.
type BucketReplicationRule struct {
	ID                        string            `json:"id"`
	Priority                  int               `json:"priority,omitempty"`
	Prefix                    string            `json:"prefix,omitempty"`
	Tags                      map[string]string `json:"tags,omitempty"`
	Status                    string            `json:"status"`
	DestBucket                string            `json:"dest_bucket"`
	DestAccount               string            `json:"dest_account,omitempty"`
	StorageClass              string            `json:"storage_class,omitempty"`
	DeleteMarkerReplication   bool              `json:"delete_marker_replication"`
	ExistingObjectReplication bool              `json:"existing_object_replication"`
	DestKind                  string            `json:"dest_kind,omitempty"`
	DestTargetID              string            `json:"dest_target_id,omitempty"`
	EngineRuleID              string            `json:"engine_rule_id,omitempty"`
}

func (r BucketReplicationRule) Enabled() bool {
	return strings.EqualFold(r.Status, "Enabled")
}

// ReplicationFilter is the prefix/tag selector used by enqueue.
type ReplicationFilter struct {
	Prefix string
	Tags   map[string]string
}

func (f ReplicationFilter) Matches(key string, tags map[string]string) bool {
	if f.Prefix != "" && !strings.HasPrefix(key, f.Prefix) {
		return false
	}
	for k, v := range f.Tags {
		if tags[k] != v {
			return false
		}
	}
	return true
}

func (r SiteReplicationRule) Filter() ReplicationFilter {
	return ReplicationFilter{Prefix: r.Prefix, Tags: r.Tags}
}

func (r ReplicationRule) Filter() ReplicationFilter {
	return ReplicationFilter{Prefix: r.Prefix, Tags: r.Tags}
}

func (r ReplicationRule) ReplicateDeletes() bool {
	if !r.S3Managed {
		return true
	}
	return r.DeleteMarkerReplication
}

// ParseDestinationBucket extracts a bucket name from an S3 ARN or a bare name.
func ParseDestinationBucket(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "arn:") {
		// arn:aws:s3:::bucket or arn:aws:s3:::bucket/prefix
		parts := strings.Split(raw, ":")
		if len(parts) >= 6 {
			name := parts[5]
			if i := strings.IndexByte(name, '/'); i >= 0 {
				name = name[:i]
			}
			return name
		}
	}
	return raw
}

// ReplicationRPOBucket is one bucket/site row in the real-time RPO view.
type ReplicationRPOBucket struct {
	Bucket         string  `json:"bucket"`
	Site           string  `json:"site"`
	Engine         string  `json:"engine"`
	LagSeconds     float64 `json:"lag_seconds"`
	PendingObjects int     `json:"pending_objects"`
	PendingBytes   int64   `json:"pending_bytes"`
	FailedObjects  int     `json:"failed_objects"`
	RPOSeconds     float64 `json:"rpo_seconds"`
	Breached       bool    `json:"breached"`
}

// ReplicationRPOStatus is the admin/console RPO snapshot.
type ReplicationRPOStatus struct {
	LagSeconds      float64                `json:"lag_seconds"`
	PendingCount    int                    `json:"pending_count"`
	PendingBytes    int64                  `json:"pending_bytes"`
	FailedCount     int                    `json:"failed_count"`
	RPOSeconds      float64                `json:"rpo_seconds"`
	Breached        bool                   `json:"breached"`
	LastError       string                 `json:"last_error,omitempty"`
	LastProcessedAt time.Time              `json:"last_processed_at,omitempty"`
	Buckets         []ReplicationRPOBucket `json:"buckets"`
}

// ReplicationDiffEntry is one mismatched object between source and target.
type ReplicationDiffEntry struct {
	Key          string `json:"key"`
	VersionID    string `json:"version_id,omitempty"`
	Kind         string `json:"kind"` // missing_on_target, extra_on_target, etag_mismatch, version_mismatch, delete_marker_mismatch
	SourceETag   string `json:"source_etag,omitempty"`
	TargetETag   string `json:"target_etag,omitempty"`
	SourceDelete bool   `json:"source_delete_marker,omitempty"`
	TargetDelete bool   `json:"target_delete_marker,omitempty"`
}

// ReplicationDiffReport is the result of comparing two buckets.
type ReplicationDiffReport struct {
	SourceBucket string                 `json:"source_bucket"`
	TargetBucket string                 `json:"target_bucket"`
	TargetKind   string                 `json:"target_kind"`
	Compared     int                    `json:"compared"`
	Missing      int                    `json:"missing"`
	Extra        int                    `json:"extra"`
	Mismatched   int                    `json:"mismatched"`
	Entries      []ReplicationDiffEntry `json:"entries"`
}

// ReplicationRepairResult reports objects copied or deleted during repair.
type ReplicationRepairResult struct {
	DryRun       bool     `json:"dry_run"`
	Copied       int      `json:"copied"`
	Deleted      int      `json:"deleted"`
	Skipped      int      `json:"skipped"`
	Errors       []string `json:"errors,omitempty"`
	SourceBucket string   `json:"source_bucket"`
	TargetBucket string   `json:"target_bucket"`
}
