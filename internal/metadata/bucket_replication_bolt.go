package metadata

import (
	"encoding/json"

	bolt "go.etcd.io/bbolt"
)

const boltBucketReplication = "bucket_replication"

func (s *Store) initBucketReplication(tx *bolt.Tx) error {
	_, err := tx.CreateBucketIfNotExists([]byte(boltBucketReplication))
	return err
}

func (s *Store) PutBucketReplication(rec BucketReplicationConfig) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		if err := s.initBucketReplication(tx); err != nil {
			return err
		}
		data, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		return tx.Bucket([]byte(boltBucketReplication)).Put([]byte(rec.Bucket), data)
	})
}

func (s *Store) GetBucketReplication(bucket string) (BucketReplicationConfig, error) {
	var rec BucketReplicationConfig
	err := s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(boltBucketReplication))
		if b == nil {
			return ErrNotFound
		}
		data := b.Get([]byte(bucket))
		if data == nil {
			return ErrNotFound
		}
		return json.Unmarshal(data, &rec)
	})
	return rec, err
}

func (s *Store) DeleteBucketReplication(bucket string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		if err := s.initBucketReplication(tx); err != nil {
			return err
		}
		b := tx.Bucket([]byte(boltBucketReplication))
		if b.Get([]byte(bucket)) == nil {
			return ErrNotFound
		}
		return b.Delete([]byte(bucket))
	})
}

func (s *Store) ListBucketReplication() ([]BucketReplicationConfig, error) {
	var out []BucketReplicationConfig
	err := s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(boltBucketReplication))
		if b == nil {
			return nil
		}
		return b.ForEach(func(_, v []byte) error {
			var rec BucketReplicationConfig
			if err := json.Unmarshal(v, &rec); err != nil {
				return err
			}
			out = append(out, rec)
			return nil
		})
	})
	return out, err
}

func (s *Store) SetObjectReplicationStatus(bucket, key, versionID, status string) error {
	rec, err := s.GetObjectVersion(bucket, key, versionID)
	if err != nil {
		if versionID == "" {
			// Latest may be a delete marker, which GetObject hides.
			rec, err = s.latestIncludingMarker(bucket, key)
		}
		if err != nil {
			return err
		}
	}
	rec.ReplicationStatus = status
	if rec.VersionID != "" {
		return s.PutObjectVersioned(rec)
	}
	return s.PutObject(rec)
}

func (s *Store) latestIncludingMarker(bucket, key string) (ObjectRecord, error) {
	vers, err := s.ListObjectVersions(bucket, key, 0)
	if err != nil {
		return ObjectRecord{}, err
	}
	var latest ObjectRecord
	found := false
	for _, v := range vers {
		if v.Key != key {
			continue
		}
		if !found || v.LastModified.After(latest.LastModified) {
			latest = v
			found = true
		}
	}
	if !found {
		return ObjectRecord{}, ErrNotFound
	}
	return latest, nil
}

func (s *Store) ListSiteReplicationTasks() ([]SiteReplicationTask, error) {
	return s.listSiteReplicationTasks()
}
