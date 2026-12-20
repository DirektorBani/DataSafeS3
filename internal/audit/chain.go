// Package audit implements the tamper-evident activity hash chain,
// signed checkpoints, verification, and signed evidence packs.
package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// GenesisHash is the prev_hash of the first record in a chain.
const GenesisHash = "0000000000000000000000000000000000000000000000000000000000000000"

// Record is one activity row as sealed into the hash chain.
type Record struct {
	ID            string    `json:"id"`
	Seq           int64     `json:"seq"`
	Timestamp     time.Time `json:"timestamp"`
	User          string    `json:"user"`
	Action        string    `json:"action"`
	ResourceType  string    `json:"resource_type"`
	ResourceName  string    `json:"resource_name"`
	IPAddress     string    `json:"ip_address"`
	ClientCertCN  string    `json:"client_cert_cn,omitempty"`
	ClientCertSAN string    `json:"client_cert_san,omitempty"`
	PrevHash      string    `json:"prev_hash"`
	Hash          string    `json:"hash"`
}

// Checkpoint is a signed snapshot of the chain head.
type Checkpoint struct {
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

// ChainHead is the last sealed record of the activity chain.
type ChainHead struct {
	Seq   int64  `json:"seq"`
	Hash  string `json:"hash"`
	Count int64  `json:"count"`
}

// CanonicalTimestamp truncates to PostgreSQL TIMESTAMPTZ precision so BoltDB
// and Postgres hash the same instant after a round trip.
func CanonicalTimestamp(ts time.Time) time.Time {
	return ts.UTC().Truncate(time.Microsecond)
}

// CanonicalRecord is the stable byte sequence hashed for one activity row.
// Field order is fixed so JSON map iteration cannot change the digest.
func CanonicalRecord(rec Record) []byte {
	ts := CanonicalTimestamp(rec.Timestamp).Format(time.RFC3339Nano)
	var b strings.Builder
	b.Grow(256)
	fmt.Fprintf(&b, "v1\nseq=%d\nid=%s\nts=%s\nuser=%s\naction=%s\nresource_type=%s\nresource_name=%s\nip=%s\nclient_cert_cn=%s\nclient_cert_san=%s\nprev=%s\n",
		rec.Seq,
		rec.ID,
		ts,
		rec.User,
		rec.Action,
		rec.ResourceType,
		rec.ResourceName,
		rec.IPAddress,
		rec.ClientCertCN,
		rec.ClientCertSAN,
		rec.PrevHash,
	)
	return []byte(b.String())
}

// HashRecord returns the lowercase hex SHA-256 of CanonicalRecord.
func HashRecord(rec Record) string {
	return HashBytes(CanonicalRecord(rec))
}

// HashBytes returns lowercase hex SHA-256 of b.
func HashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Seal fills PrevHash and Hash for rec given the previous chain hash.
// Seq and ID must already be set.
func Seal(rec *Record, prevHash string) {
	if rec == nil {
		return
	}
	if prevHash == "" {
		prevHash = GenesisHash
	}
	rec.Timestamp = CanonicalTimestamp(rec.Timestamp)
	rec.PrevHash = prevHash
	rec.Hash = HashRecord(*rec)
}
