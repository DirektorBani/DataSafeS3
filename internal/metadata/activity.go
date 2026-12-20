package metadata

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/DirektorBani/datasafe/internal/audit"
	"github.com/DirektorBani/datasafe/internal/events"
	bolt "go.etcd.io/bbolt"
)

const (
	ActionLogin                 = "login"
	ActionLogout                = "logout"
	ActionBucketCreated         = "bucket_created"
	ActionBucketDeleted         = "bucket_deleted"
	ActionBucketUpdated         = "bucket_updated"
	ActionObjectUploaded        = "object_uploaded"
	ActionObjectDownloaded      = "object_downloaded"
	ActionObjectDeleted         = "object_deleted"
	ActionObjectScheduledDelete = "object_scheduled_delete"
	ActionAccessKeyCreated      = "access_key_created"
	ActionAccessKeyDeleted      = "access_key_deleted"
	ActionUserCreated           = "user_created"
	ActionUserDeleted           = "user_deleted"
	ActionSettingsChanged       = "settings_changed"
	ActionPolicyChanged         = "policy_changed"
	ActionTrashRestored         = "trash_restored"
	ActionTrashPurged           = "trash_purged"
	ActionGatewayReplicated     = "gateway_replicated"
	ActionGatewayReplFailed     = "gateway_replication_failed"
	ActionShareCreated          = "share.created"
	ActionShareDownloaded       = "share.downloaded"
	ActionShareLimitReached     = "share.limit_reached"
	ActionShareExpired          = "share.expired"
	ActionShareRevoked          = "share.revoked"
	ActionShareBlocked          = "share.blocked"
	ActionPresignIssued         = "presign_issued"
	ActionSharingPolicyChanged  = "sharing_policy_changed"
	ActionOperatorWriteAll      = "operator_write_all_enabled"
	ActionMFAPolicyChanged      = "mfa_policy_changed"
	ActionMFARequiredDenied     = "mfa_required_denied"
	ActionMFAStepUpRequired     = "mfa_step_up_required"
	ActionMFAStepUpVerified     = "mfa_step_up_verified"
	ActionMFAReset              = "mfa_reset"
	ActionMFAStepUpLocked       = "mfa_step_up_locked"
	// Governance Evidence Pack (v1.4)
	ActionObjectLockChanged   = "object_lock_changed"
	ActionObjectRetentionSet  = "object_retention_set"
	ActionVersioningChanged   = "versioning_changed"
	ActionObjectDeleteBlocked = "object_delete_blocked"
	ActionActivityExported    = "activity_exported"
	ActionInventoryExported   = "inventory_exported"
	// Outbox pending cap evicted older rows so object writes could continue.
	ActionEventsOutboxDropped = "events_outbox_dropped"
	// Kafka broker list changed between process starts. The resource name is
	// the new broker list, never a SASL secret.
	ActionKafkaBrokersChanged = "kafka_brokers_changed"
	// First real delivery failure for one destination, and the later recovery.
	// Retries of the same failure do not write another row.
	ActionEventsSinkDegraded  = "events_sink_degraded"
	ActionEventsSinkRecovered = "events_sink_recovered"
	ActionKMSKeyRotated       = "kms_key_rotated"
	ActionKMSKeyDestroyed     = "kms_key_destroyed"
	// Encrypt-existing job. The resource names the bucket and, on finish or
	// fail, done/total/errors. One row per transition, not per object.
	ActionKMSJobStarted       = "kms_job_started"
	ActionKMSJobFinished      = "kms_job_finished"
	ActionKMSJobFailed        = "kms_job_failed"
	ActionAuditCheckpoint     = "audit_checkpoint"
	ActionEvidencePackCreated = "evidence_pack_created"
	ActionSIEMConfigChanged   = "siem_config_changed"
)

type ActivityRecord struct {
	ID            string    `json:"id"`
	Seq           int64     `json:"seq,omitempty"`
	Timestamp     time.Time `json:"timestamp"`
	User          string    `json:"user"`
	Action        string    `json:"action"`
	ResourceType  string    `json:"resource_type"`
	ResourceName  string    `json:"resource_name"`
	IPAddress     string    `json:"ip_address"`
	ClientCertCN  string    `json:"client_cert_cn,omitempty"`
	ClientCertSAN string    `json:"client_cert_san,omitempty"`
	PrevHash      string    `json:"prev_hash,omitempty"`
	Hash          string    `json:"hash,omitempty"`
}

// AuditCheckpoint is a signed snapshot of the activity hash-chain head.
type AuditCheckpoint struct {
	ID                 string    `json:"id"`
	Seq                int64     `json:"seq"`
	LastHash           string    `json:"last_hash"`
	RecordCount        int64     `json:"record_count"`
	CreatedAt          time.Time `json:"created_at"`
	PrevCheckpointHash string    `json:"prev_checkpoint_hash,omitempty"`
	Hash               string    `json:"hash"`
	PublicKey          string    `json:"public_key"`
	Signature          string    `json:"signature"`
}

type ActivityFilter struct {
	Period    string // 24h, 7d, 30d, all
	User      string
	Action    string
	Bucket    string
	IP        string
	Search    string
	LimitUser string // RBAC: restrict to this username
	Offset    int
	Limit     int
}

type ActivityListResult struct {
	Events []ActivityRecord `json:"events"`
	Total  int              `json:"total"`
}

func activityKey(ts time.Time, id string) []byte {
	return []byte(fmt.Sprintf("%019d\x00%s", ts.UnixNano(), id))
}

func (s *Store) AppendActivity(rec ActivityRecord) error {
	if rec.Timestamp.IsZero() {
		rec.Timestamp = time.Now().UTC()
	}
	rec.Timestamp = audit.CanonicalTimestamp(rec.Timestamp)
	if rec.ID == "" {
		rec.ID = events.NewULID(rec.Timestamp)
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		return appendActivityTx(tx, rec)
	})
}

func appendActivityTx(tx *bolt.Tx, rec ActivityRecord) error {
	head, err := readChainHeadTx(tx)
	if err != nil {
		return err
	}
	chain := audit.Record{
		ID:            rec.ID,
		Seq:           head.Seq + 1,
		Timestamp:     rec.Timestamp,
		User:          rec.User,
		Action:        rec.Action,
		ResourceType:  rec.ResourceType,
		ResourceName:  rec.ResourceName,
		IPAddress:     rec.IPAddress,
		ClientCertCN:  rec.ClientCertCN,
		ClientCertSAN: rec.ClientCertSAN,
	}
	audit.Seal(&chain, head.Hash)
	rec.Seq = chain.Seq
	rec.PrevHash = chain.PrevHash
	rec.Hash = chain.Hash
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := tx.Bucket([]byte("activity")).Put(activityKey(rec.Timestamp, rec.ID), data); err != nil {
		return err
	}
	head.Seq = rec.Seq
	head.Hash = rec.Hash
	head.Count++
	return writeChainHeadTx(tx, head)
}

func (s *Store) ListActivity(f ActivityFilter) (ActivityListResult, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	var all []ActivityRecord
	var since time.Time
	switch f.Period {
	case "24h":
		since = time.Now().UTC().Add(-24 * time.Hour)
	case "7d":
		since = time.Now().UTC().Add(-7 * 24 * time.Hour)
	case "30d":
		since = time.Now().UTC().Add(-30 * 24 * time.Hour)
	}

	err := s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("activity"))
		c := b.Cursor()
		for k, v := c.Last(); k != nil; k, v = c.Prev() {
			var rec ActivityRecord
			if err := json.Unmarshal(v, &rec); err != nil {
				return err
			}
			if !since.IsZero() && rec.Timestamp.Before(since) {
				break
			}
			if f.LimitUser != "" && rec.User != f.LimitUser {
				continue
			}
			if f.User != "" && rec.User != f.User {
				continue
			}
			if f.Action != "" && rec.Action != f.Action {
				continue
			}
			if f.Bucket != "" && rec.ResourceType == "bucket" && rec.ResourceName != f.Bucket {
				continue
			}
			if f.Bucket != "" && rec.ResourceType == "object" && !strings.HasPrefix(rec.ResourceName, f.Bucket+"/") {
				continue
			}
			if f.IP != "" && rec.IPAddress != f.IP {
				continue
			}
			if f.Search != "" {
				q := strings.ToLower(f.Search)
				hay := strings.ToLower(rec.User + " " + rec.Action + " " + rec.ResourceName + " " + rec.ResourceType + " " + rec.ClientCertCN + " " + rec.ClientCertSAN)
				if !strings.Contains(hay, q) {
					continue
				}
			}
			all = append(all, rec)
		}
		return nil
	})
	if err != nil {
		return ActivityListResult{}, err
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].Timestamp.After(all[j].Timestamp)
	})
	total := len(all)
	if f.Offset >= total {
		return ActivityListResult{Events: []ActivityRecord{}, Total: total}, nil
	}
	end := f.Offset + f.Limit
	if end > total {
		end = total
	}
	return ActivityListResult{Events: all[f.Offset:end], Total: total}, nil
}

// PurgeActivityBefore deletes activity rows with Timestamp strictly before cutoff
// whose seq is covered by the latest signed checkpoint. Uncheckpointed rows stay
// so the remaining chain can still be verified. cutoff zero is a no-op.
func (s *Store) PurgeActivityBefore(cutoff time.Time) (int, error) {
	if cutoff.IsZero() {
		return 0, nil
	}
	deleted := 0
	err := s.db.Update(func(tx *bolt.Tx) error {
		covered := latestCheckpointSeqTx(tx)
		if covered <= 0 {
			return nil
		}
		b := tx.Bucket([]byte("activity"))
		c := b.Cursor()
		for k, v := c.First(); k != nil; k, v = c.Next() {
			var rec ActivityRecord
			if err := json.Unmarshal(v, &rec); err != nil {
				continue
			}
			if rec.Timestamp.Before(cutoff) && rec.Seq > 0 && rec.Seq <= covered {
				if err := b.Delete(k); err != nil {
					return err
				}
				deleted++
			}
		}
		return nil
	})
	return deleted, err
}
