package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/DirektorBani/datasafe/internal/audit"
	"github.com/DirektorBani/datasafe/internal/events"
	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/jackc/pgx/v5"
)

func (s *Store) AppendActivity(rec metadata.ActivityRecord) error {
	if rec.Timestamp.IsZero() {
		rec.Timestamp = time.Now().UTC()
	}
	rec.Timestamp = audit.CanonicalTimestamp(rec.Timestamp)
	if rec.ID == "" {
		rec.ID = events.NewULID(rec.Timestamp)
	}
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var headSeq, headCount int64
	var headHash string
	err = tx.QueryRow(ctx, `SELECT seq, hash, count FROM audit_chain_state WHERE id=1 FOR UPDATE`).
		Scan(&headSeq, &headHash, &headCount)
	if err != nil {
		if err == pgx.ErrNoRows {
			if _, err := tx.Exec(ctx, `INSERT INTO audit_chain_state (id, seq, hash, count) VALUES (1,0,'',0)`); err != nil {
				return err
			}
		} else {
			return err
		}
	}
	chain := audit.Record{
		ID:            rec.ID,
		Seq:           headSeq + 1,
		Timestamp:     rec.Timestamp,
		User:          rec.User,
		Action:        rec.Action,
		ResourceType:  rec.ResourceType,
		ResourceName:  rec.ResourceName,
		IPAddress:     rec.IPAddress,
		ClientCertCN:  rec.ClientCertCN,
		ClientCertSAN: rec.ClientCertSAN,
	}
	audit.Seal(&chain, headHash)
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_logs (id, ts, username, action, resource_type, resource_name, ip_address, client_cert_cn, client_cert_san, seq, prev_hash, hash)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (id) DO NOTHING`,
		rec.ID, rec.Timestamp, rec.User, rec.Action, rec.ResourceType, rec.ResourceName, rec.IPAddress,
		rec.ClientCertCN, rec.ClientCertSAN, chain.Seq, chain.PrevHash, chain.Hash)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE audit_chain_state SET seq=$1, hash=$2, count=$3 WHERE id=1`,
		chain.Seq, chain.Hash, headCount+1)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) ListActivity(f metadata.ActivityFilter) (metadata.ActivityListResult, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	var since time.Time
	switch f.Period {
	case "24h":
		since = time.Now().UTC().Add(-24 * time.Hour)
	case "7d":
		since = time.Now().UTC().Add(-7 * 24 * time.Hour)
	case "30d":
		since = time.Now().UTC().Add(-30 * 24 * time.Hour)
	}
	q := `SELECT id, COALESCE(seq,0), ts, COALESCE(username,''), action, COALESCE(resource_type,''), COALESCE(resource_name,''), COALESCE(ip_address,''), COALESCE(client_cert_cn,''), COALESCE(client_cert_san,''), COALESCE(prev_hash,''), COALESCE(hash,'')
		FROM audit_logs WHERE 1=1`
	var args []any
	n := 1
	if !since.IsZero() {
		q += fmt.Sprintf(` AND ts >= $%d`, n)
		args = append(args, since)
		n++
	}
	if f.LimitUser != "" {
		q += fmt.Sprintf(` AND username = $%d`, n)
		args = append(args, f.LimitUser)
		n++
	}
	if f.User != "" {
		q += fmt.Sprintf(` AND username = $%d`, n)
		args = append(args, f.User)
		n++
	}
	if f.Action != "" {
		q += fmt.Sprintf(` AND action = $%d`, n)
		args = append(args, f.Action)
		n++
	}
	if f.IP != "" {
		q += fmt.Sprintf(` AND ip_address = $%d`, n)
		args = append(args, f.IP)
		n++
	}
	fetchLimit := f.Limit + f.Offset
	if fetchLimit < 5000 {
		fetchLimit = 5000
	}
	if fetchLimit > 100_000 {
		fetchLimit = 100_000
	}
	q += fmt.Sprintf(` ORDER BY ts DESC LIMIT %d`, fetchLimit)
	rows, err := s.pool.Query(context.Background(), q, args...)
	if err != nil {
		return metadata.ActivityListResult{}, err
	}
	defer rows.Close()
	var all []metadata.ActivityRecord
	for rows.Next() {
		var rec metadata.ActivityRecord
		if err := rows.Scan(&rec.ID, &rec.Seq, &rec.Timestamp, &rec.User, &rec.Action, &rec.ResourceType, &rec.ResourceName, &rec.IPAddress, &rec.ClientCertCN, &rec.ClientCertSAN, &rec.PrevHash, &rec.Hash); err != nil {
			return metadata.ActivityListResult{}, err
		}
		if f.Bucket != "" && rec.ResourceType == "bucket" && rec.ResourceName != f.Bucket {
			continue
		}
		if f.Bucket != "" && rec.ResourceType == "object" && !strings.HasPrefix(rec.ResourceName, f.Bucket+"/") {
			continue
		}
		if f.Search != "" {
			hay := strings.ToLower(rec.User + " " + rec.Action + " " + rec.ResourceName + " " + rec.ResourceType + " " + rec.ClientCertCN + " " + rec.ClientCertSAN)
			if !strings.Contains(hay, strings.ToLower(f.Search)) {
				continue
			}
		}
		all = append(all, rec)
	}
	total := len(all)
	if f.Offset >= total {
		return metadata.ActivityListResult{Events: []metadata.ActivityRecord{}, Total: total}, nil
	}
	end := f.Offset + f.Limit
	if end > total {
		end = total
	}
	return metadata.ActivityListResult{Events: all[f.Offset:end], Total: total}, nil
}

func (s *Store) PurgeActivityBefore(cutoff time.Time) (int, error) {
	if cutoff.IsZero() {
		return 0, nil
	}
	var covered int64
	_ = s.pool.QueryRow(context.Background(), `SELECT COALESCE(MAX(seq),0) FROM audit_checkpoints`).Scan(&covered)
	if covered <= 0 {
		return 0, nil
	}
	tag, err := s.pool.Exec(context.Background(), `DELETE FROM audit_logs WHERE ts < $1 AND seq > 0 AND seq <= $2`, cutoff, covered)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *Store) ListActivityChain() ([]metadata.ActivityRecord, error) {
	rows, err := s.pool.Query(context.Background(), `
		SELECT id, COALESCE(seq,0), ts, COALESCE(username,''), action, COALESCE(resource_type,''), COALESCE(resource_name,''), COALESCE(ip_address,''), COALESCE(client_cert_cn,''), COALESCE(client_cert_san,''), COALESCE(prev_hash,''), COALESCE(hash,'')
		FROM audit_logs ORDER BY seq ASC, ts ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []metadata.ActivityRecord
	for rows.Next() {
		var rec metadata.ActivityRecord
		if err := rows.Scan(&rec.ID, &rec.Seq, &rec.Timestamp, &rec.User, &rec.Action, &rec.ResourceType, &rec.ResourceName, &rec.IPAddress, &rec.ClientCertCN, &rec.ClientCertSAN, &rec.PrevHash, &rec.Hash); err != nil {
			return nil, err
		}
		all = append(all, rec)
	}
	return all, rows.Err()
}

func (s *Store) AuditChainHead() (int64, string, int64, error) {
	var seq, count int64
	var hash string
	err := s.pool.QueryRow(context.Background(), `SELECT seq, hash, count FROM audit_chain_state WHERE id=1`).Scan(&seq, &hash, &count)
	if err == pgx.ErrNoRows {
		return 0, "", 0, nil
	}
	return seq, hash, count, err
}

func (s *Store) PutAuditCheckpoint(cp metadata.AuditCheckpoint) error {
	if cp.ID == "" {
		return fmt.Errorf("checkpoint id required")
	}
	cp.CreatedAt = audit.CanonicalTimestamp(cp.CreatedAt)
	_, err := s.pool.Exec(context.Background(), `
		INSERT INTO audit_checkpoints (id, seq, last_hash, record_count, created_at, prev_checkpoint_hash, hash, public_key, signature)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (id) DO UPDATE SET seq=$2, last_hash=$3, record_count=$4, created_at=$5, prev_checkpoint_hash=$6, hash=$7, public_key=$8, signature=$9`,
		cp.ID, cp.Seq, cp.LastHash, cp.RecordCount, cp.CreatedAt, cp.PrevCheckpointHash, cp.Hash, cp.PublicKey, cp.Signature)
	return err
}

func (s *Store) ListAuditCheckpoints() ([]metadata.AuditCheckpoint, error) {
	rows, err := s.pool.Query(context.Background(), `
		SELECT id, seq, last_hash, record_count, created_at, COALESCE(prev_checkpoint_hash,''), hash, public_key, signature
		FROM audit_checkpoints ORDER BY seq ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []metadata.AuditCheckpoint
	for rows.Next() {
		var cp metadata.AuditCheckpoint
		if err := rows.Scan(&cp.ID, &cp.Seq, &cp.LastHash, &cp.RecordCount, &cp.CreatedAt, &cp.PrevCheckpointHash, &cp.Hash, &cp.PublicKey, &cp.Signature); err != nil {
			return nil, err
		}
		cp.CreatedAt = audit.CanonicalTimestamp(cp.CreatedAt)
		out = append(out, cp)
	}
	return out, rows.Err()
}

func (s *Store) LatestAuditCheckpoint() (metadata.AuditCheckpoint, error) {
	list, err := s.ListAuditCheckpoints()
	if err != nil {
		return metadata.AuditCheckpoint{}, err
	}
	if len(list) == 0 {
		return metadata.AuditCheckpoint{}, metadata.ErrNotFound
	}
	return list[len(list)-1], nil
}

// BackfillActivityChain seals rows that predate the hash chain.
func (s *Store) BackfillActivityChain() error {
	ctx := context.Background()
	var missing int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM audit_logs WHERE seq=0 OR hash=''`).Scan(&missing); err != nil {
		return err
	}
	if missing == 0 {
		return nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, ts, COALESCE(username,''), action, COALESCE(resource_type,''), COALESCE(resource_name,''), COALESCE(ip_address,''), COALESCE(client_cert_cn,''), COALESCE(client_cert_san,'')
		FROM audit_logs ORDER BY ts ASC, id ASC`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var recs []metadata.ActivityRecord
	for rows.Next() {
		var rec metadata.ActivityRecord
		if err := rows.Scan(&rec.ID, &rec.Timestamp, &rec.User, &rec.Action, &rec.ResourceType, &rec.ResourceName, &rec.IPAddress, &rec.ClientCertCN, &rec.ClientCertSAN); err != nil {
			return err
		}
		recs = append(recs, rec)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE audit_logs SET seq=0`); err != nil {
		return err
	}
	var prev string
	var lastSeq, lastCount int64
	var lastHash string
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
		if _, err := tx.Exec(ctx, `UPDATE audit_logs SET seq=$1, prev_hash=$2, hash=$3 WHERE id=$4`,
			chain.Seq, chain.PrevHash, chain.Hash, recs[i].ID); err != nil {
			return err
		}
		prev = chain.Hash
		lastSeq = chain.Seq
		lastHash = chain.Hash
		lastCount = int64(i + 1)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_chain_state (id, seq, hash, count) VALUES (1,$1,$2,$3)
		ON CONFLICT (id) DO UPDATE SET seq=$1, hash=$2, count=$3`, lastSeq, lastHash, lastCount); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
