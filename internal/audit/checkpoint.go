package audit

import (
	"fmt"
	"strings"
	"time"
)

// CanonicalCheckpoint is the byte sequence signed for one checkpoint.
func CanonicalCheckpoint(cp Checkpoint) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "v1\nid=%s\nseq=%d\nlast_hash=%s\nrecord_count=%d\ncreated_at=%s\nprev_checkpoint_hash=%s\n",
		cp.ID,
		cp.Seq,
		cp.LastHash,
		cp.RecordCount,
		CanonicalTimestamp(cp.CreatedAt).Format(time.RFC3339Nano),
		cp.PrevCheckpointHash,
	)
	return []byte(b.String())
}

// SealCheckpoint fills Hash, PublicKey, and Signature.
func SealCheckpoint(cp *Checkpoint, signer *Signer) error {
	if cp == nil {
		return fmt.Errorf("checkpoint is nil")
	}
	if signer == nil {
		return fmt.Errorf("signer is nil")
	}
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = time.Now().UTC()
	}
	cp.CreatedAt = CanonicalTimestamp(cp.CreatedAt)
	cp.Hash = HashBytes(CanonicalCheckpoint(*cp))
	cp.PublicKey = signer.PublicKeyHex()
	cp.Signature = signer.Sign(CanonicalCheckpoint(*cp))
	return nil
}
