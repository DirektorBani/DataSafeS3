package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/jackc/pgx/v5"
)

func (s *Store) PutBucketReplication(rec metadata.BucketReplicationConfig) error {
	if rec.UpdatedAt.IsZero() {
		rec.UpdatedAt = time.Now().UTC()
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(context.Background(), `
		INSERT INTO bucket_replication (bucket, role, config, updated_at)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (bucket) DO UPDATE SET role=$2, config=$3, updated_at=$4`,
		rec.Bucket, rec.Role, raw, rec.UpdatedAt)
	return err
}

func (s *Store) GetBucketReplication(bucket string) (metadata.BucketReplicationConfig, error) {
	var rec metadata.BucketReplicationConfig
	var raw []byte
	err := s.pool.QueryRow(context.Background(), `
		SELECT config FROM bucket_replication WHERE bucket=$1`, bucket).Scan(&raw)
	if err == pgx.ErrNoRows {
		return rec, metadata.ErrNotFound
	}
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		return rec, err
	}
	return rec, nil
}

func (s *Store) DeleteBucketReplication(bucket string) error {
	tag, err := s.pool.Exec(context.Background(), `DELETE FROM bucket_replication WHERE bucket=$1`, bucket)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return metadata.ErrNotFound
	}
	return nil
}

func (s *Store) ListBucketReplication() ([]metadata.BucketReplicationConfig, error) {
	rows, err := s.pool.Query(context.Background(), `SELECT config FROM bucket_replication`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []metadata.BucketReplicationConfig
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var rec metadata.BucketReplicationConfig
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}
