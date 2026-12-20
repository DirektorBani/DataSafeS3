package metadata

import "time"

const (
	SiteReplEventPut    = "put"
	SiteReplEventDelete = "delete"
	SiteReplTaskPending = "pending"
	SiteReplTaskDone    = "completed"
	SiteReplTaskFailed  = "failed"
)

type SiteReplicationPeer struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Endpoint  string    `json:"endpoint"`
	AccessKey string    `json:"access_key"`
	SecretKey string    `json:"secret_key,omitempty"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
}

type SiteReplicationRule struct {
	ID                        string            `json:"id"`
	PeerID                    string            `json:"peer_id,omitempty"`
	TrustedClusterID          string            `json:"trusted_cluster_id,omitempty"`
	SourceBucket              string            `json:"source_bucket"`
	DestBucket                string            `json:"dest_bucket"`
	Direction                 string            `json:"direction"`
	Enabled                   bool              `json:"enabled"`
	CreatedAt                 time.Time         `json:"created_at"`
	Prefix                    string            `json:"prefix,omitempty"`
	Tags                      map[string]string `json:"tags,omitempty"`
	Priority                  int               `json:"priority,omitempty"`
	DeleteMarkerReplication   bool              `json:"delete_marker_replication,omitempty"`
	StorageClass              string            `json:"storage_class,omitempty"`
	S3RuleID                  string            `json:"s3_rule_id,omitempty"`
	S3Managed                 bool              `json:"s3_managed,omitempty"`
	Local                     bool              `json:"local,omitempty"`
	ExistingObjectReplication bool              `json:"existing_object_replication,omitempty"`
}

// ReplicateDeletes reports whether delete events should be copied.
// Admin-created rules keep the historical behaviour of always replicating deletes.
func (r SiteReplicationRule) ReplicateDeletes() bool {
	if !r.S3Managed {
		return true
	}
	return r.DeleteMarkerReplication
}

type SiteReplicationTask struct {
	ID           string     `json:"id"`
	RuleID       string     `json:"rule_id"`
	Event        string     `json:"event"`
	SourceBucket string     `json:"source_bucket"`
	Key          string     `json:"key"`
	Status       string     `json:"status"`
	Attempts     int        `json:"attempts"`
	Bytes        int64      `json:"bytes"`
	Error        string     `json:"error,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	NextAttempt  time.Time  `json:"next_attempt,omitempty"`
	ProcessedAt  *time.Time `json:"processed_at,omitempty"`
}

type SiteReplicationStatus struct {
	PendingCount    int       `json:"pending_count"`
	LastProcessedAt time.Time `json:"last_processed_at,omitempty"`
	LastError       string    `json:"last_error,omitempty"`
	LagSeconds      float64   `json:"lag_seconds"`
}
