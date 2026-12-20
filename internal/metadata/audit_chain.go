package metadata

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/DirektorBani/datasafe/internal/audit"
	bolt "go.etcd.io/bbolt"
)

const (
	boltActivityBucket     = "activity"
	boltChainBucket        = "audit_chain"
	boltCheckpointBucket   = "audit_checkpoints"
	boltChainHeadKey       = "head"
	boltChainCheckpointKey = "latest_seq"
)

func readChainHeadTx(tx *bolt.Tx) (audit.ChainHead, error) {
	var head audit.ChainHead
	b := tx.Bucket([]byte(boltChainBucket))
	if b == nil {
		return head, nil
	}
	raw := b.Get([]byte(boltChainHeadKey))
	if raw == nil {
		return head, nil
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return head, err
	}
	return head, nil
}

func writeChainHeadTx(tx *bolt.Tx, head audit.ChainHead) error {
	b, err := tx.CreateBucketIfNotExists([]byte(boltChainBucket))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(head)
	if err != nil {
		return err
	}
	return b.Put([]byte(boltChainHeadKey), raw)
}

func latestCheckpointSeqTx(tx *bolt.Tx) int64 {
	b := tx.Bucket([]byte(boltCheckpointBucket))
	if b == nil {
		return 0
	}
	var latest int64
	_ = b.ForEach(func(_, v []byte) error {
		var cp AuditCheckpoint
		if err := json.Unmarshal(v, &cp); err != nil {
			return nil
		}
		if cp.Seq > latest {
			latest = cp.Seq
		}
		return nil
	})
	return latest
}

func (s *Store) ListActivityChain() ([]ActivityRecord, error) {
	var all []ActivityRecord
	err := s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(boltActivityBucket))
		if b == nil {
			return nil
		}
		return b.ForEach(func(_, v []byte) error {
			var rec ActivityRecord
			if err := json.Unmarshal(v, &rec); err != nil {
				return err
			}
			all = append(all, rec)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Seq == all[j].Seq {
			if all[i].Timestamp.Equal(all[j].Timestamp) {
				return all[i].ID < all[j].ID
			}
			return all[i].Timestamp.Before(all[j].Timestamp)
		}
		return all[i].Seq < all[j].Seq
	})
	return all, nil
}

func (s *Store) AuditChainHead() (int64, string, int64, error) {
	var head audit.ChainHead
	err := s.db.View(func(tx *bolt.Tx) error {
		h, err := readChainHeadTx(tx)
		head = h
		return err
	})
	return head.Seq, head.Hash, head.Count, err
}

func (s *Store) PutAuditCheckpoint(cp AuditCheckpoint) error {
	if cp.ID == "" {
		return fmt.Errorf("checkpoint id required")
	}
	cp.CreatedAt = audit.CanonicalTimestamp(cp.CreatedAt)
	return s.db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists([]byte(boltCheckpointBucket))
		if err != nil {
			return err
		}
		raw, err := json.Marshal(cp)
		if err != nil {
			return err
		}
		return b.Put([]byte(cp.ID), raw)
	})
}

func (s *Store) ListAuditCheckpoints() ([]AuditCheckpoint, error) {
	var out []AuditCheckpoint
	err := s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(boltCheckpointBucket))
		if b == nil {
			return nil
		}
		return b.ForEach(func(_, v []byte) error {
			var cp AuditCheckpoint
			if err := json.Unmarshal(v, &cp); err != nil {
				return err
			}
			cp.CreatedAt = audit.CanonicalTimestamp(cp.CreatedAt)
			out = append(out, cp)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out, nil
}

func (s *Store) LatestAuditCheckpoint() (AuditCheckpoint, error) {
	list, err := s.ListAuditCheckpoints()
	if err != nil {
		return AuditCheckpoint{}, err
	}
	if len(list) == 0 {
		return AuditCheckpoint{}, ErrNotFound
	}
	return list[len(list)-1], nil
}

// BackfillActivityChain seals any activity rows that predate the hash chain.
// Existing sealed rows are left unchanged when the stored head already matches.
func (s *Store) BackfillActivityChain() error {
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(boltActivityBucket))
		if b == nil {
			return nil
		}
		var recs []ActivityRecord
		keys := map[string][]byte{}
		if err := b.ForEach(func(k, v []byte) error {
			var rec ActivityRecord
			if err := json.Unmarshal(v, &rec); err != nil {
				return err
			}
			recs = append(recs, rec)
			keys[rec.ID+"\x00"+rec.Timestamp.UTC().Format("2006-01-02T15:04:05.999999999Z07:00")] = append([]byte(nil), k...)
			return nil
		}); err != nil {
			return err
		}
		if len(recs) == 0 {
			return nil
		}
		need := false
		for _, rec := range recs {
			if rec.Seq == 0 || rec.Hash == "" {
				need = true
				break
			}
		}
		head, err := readChainHeadTx(tx)
		if err != nil {
			return err
		}
		if !need && head.Seq > 0 {
			return nil
		}
		sort.Slice(recs, func(i, j int) bool {
			if recs[i].Timestamp.Equal(recs[j].Timestamp) {
				return recs[i].ID < recs[j].ID
			}
			return recs[i].Timestamp.Before(recs[j].Timestamp)
		})
		// Drop old keys and rewrite sealed rows. Bolt keys include timestamp+id.
		c := b.Cursor()
		for k, _ := c.First(); k != nil; k, _ = c.Next() {
			if err := b.Delete(k); err != nil {
				return err
			}
		}
		var prev string
		var last audit.ChainHead
		for i := range recs {
			chain := audit.Record{
				ID:            recs[i].ID,
				Seq:           int64(i + 1),
				Timestamp:     audit.CanonicalTimestamp(recs[i].Timestamp),
				User:          recs[i].User,
				Action:        recs[i].Action,
				ResourceType:  recs[i].ResourceType,
				ResourceName:  recs[i].ResourceName,
				IPAddress:     recs[i].IPAddress,
				ClientCertCN:  recs[i].ClientCertCN,
				ClientCertSAN: recs[i].ClientCertSAN,
			}
			audit.Seal(&chain, prev)
			recs[i].Seq = chain.Seq
			recs[i].PrevHash = chain.PrevHash
			recs[i].Hash = chain.Hash
			recs[i].Timestamp = chain.Timestamp
			raw, err := json.Marshal(recs[i])
			if err != nil {
				return err
			}
			if err := b.Put(activityKey(recs[i].Timestamp, recs[i].ID), raw); err != nil {
				return err
			}
			prev = chain.Hash
			last = audit.ChainHead{Seq: chain.Seq, Hash: chain.Hash, Count: int64(i + 1)}
		}
		return writeChainHeadTx(tx, last)
	})
}
