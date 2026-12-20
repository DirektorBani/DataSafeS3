package audit

import (
	"crypto/ed25519"
	"fmt"
	"sort"
)

// Finding is one continuity or signature problem.
type Finding struct {
	Kind    string `json:"kind"`
	Seq     int64  `json:"seq,omitempty"`
	ID      string `json:"id,omitempty"`
	Message string `json:"message"`
}

// VerifyResult is the outcome of chain and checkpoint verification.
type VerifyResult struct {
	OK          bool      `json:"ok"`
	Records     int       `json:"records"`
	Checkpoints int       `json:"checkpoints"`
	HeadSeq     int64     `json:"head_seq"`
	HeadHash    string    `json:"head_hash,omitempty"`
	Findings    []Finding `json:"findings,omitempty"`
}

// VerifyChain checks hash-chain continuity and signed checkpoints.
// pub may be nil: checkpoint signatures are then skipped, but hashes still run.
// When the first remaining record has seq > 1, a checkpoint covering seq-1 is required.
func VerifyChain(records []Record, checkpoints []Checkpoint, pub ed25519.PublicKey) VerifyResult {
	res := VerifyResult{Records: len(records), Checkpoints: len(checkpoints), OK: true}
	recs := append([]Record(nil), records...)
	sort.Slice(recs, func(i, j int) bool {
		if recs[i].Seq == recs[j].Seq {
			return recs[i].ID < recs[j].ID
		}
		return recs[i].Seq < recs[j].Seq
	})
	cps := append([]Checkpoint(nil), checkpoints...)
	sort.Slice(cps, func(i, j int) bool { return cps[i].Seq < cps[j].Seq })

	add := func(kind string, seq int64, id, msg string) {
		res.OK = false
		res.Findings = append(res.Findings, Finding{Kind: kind, Seq: seq, ID: id, Message: msg})
	}

	seenSeq := map[int64]string{}
	seenID := map[string]int64{}
	for _, rec := range recs {
		if rec.Seq <= 0 {
			add("unsealed", rec.Seq, rec.ID, "record has no chain sequence")
			continue
		}
		if prevID, ok := seenSeq[rec.Seq]; ok {
			add("insertion", rec.Seq, rec.ID, fmt.Sprintf("duplicate seq %d (also %s)", rec.Seq, prevID))
		}
		seenSeq[rec.Seq] = rec.ID
		if prevSeq, ok := seenID[rec.ID]; ok {
			add("insertion", rec.Seq, rec.ID, fmt.Sprintf("duplicate id %s (also seq %d)", rec.ID, prevSeq))
		}
		seenID[rec.ID] = rec.Seq
		want := HashRecord(rec)
		if rec.Hash == "" || rec.Hash != want {
			add("modification", rec.Seq, rec.ID, "record hash does not match contents")
		}
	}

	if len(recs) > 0 {
		first := recs[0]
		if first.Seq == 1 {
			if first.PrevHash != GenesisHash {
				add("modification", first.Seq, first.ID, "genesis prev_hash is not the zero hash")
			}
		} else {
			cp, ok := checkpointCovering(cps, first.Seq-1)
			if !ok {
				add("deletion", first.Seq, first.ID, fmt.Sprintf("missing checkpoint covering seq %d after earlier records were removed", first.Seq-1))
			} else if first.PrevHash != cp.LastHash {
				add("modification", first.Seq, first.ID, "first remaining record prev_hash does not match checkpoint")
			}
		}
		for i := 1; i < len(recs); i++ {
			prev, cur := recs[i-1], recs[i]
			if cur.Seq != prev.Seq+1 {
				add("deletion", cur.Seq, cur.ID, fmt.Sprintf("seq gap: expected %d, got %d", prev.Seq+1, cur.Seq))
			}
			if cur.PrevHash != prev.Hash {
				add("modification", cur.Seq, cur.ID, "prev_hash does not match previous record hash")
			}
		}
		last := recs[len(recs)-1]
		res.HeadSeq = last.Seq
		res.HeadHash = last.Hash
	}

	var prevCPHash string
	for i, cp := range cps {
		if cp.Seq <= 0 || cp.LastHash == "" {
			add("checkpoint", cp.Seq, cp.ID, "checkpoint is missing seq or last_hash")
			continue
		}
		wantHash := HashBytes(CanonicalCheckpoint(cp))
		if cp.Hash != "" && cp.Hash != wantHash {
			add("checkpoint", cp.Seq, cp.ID, "checkpoint hash does not match contents")
		}
		if i > 0 && cp.PrevCheckpointHash != "" && prevCPHash != "" && cp.PrevCheckpointHash != prevCPHash {
			add("checkpoint", cp.Seq, cp.ID, "checkpoint prev hash does not match previous checkpoint")
		}
		prevCPHash = cp.Hash
		if pub != nil {
			if err := VerifySignature(pub, CanonicalCheckpoint(cp), cp.Signature); err != nil {
				add("checkpoint_signature", cp.Seq, cp.ID, err.Error())
			}
		} else if cp.PublicKey != "" && cp.Signature != "" {
			parsed, err := ParsePublicKeyHex(cp.PublicKey)
			if err != nil {
				add("checkpoint_signature", cp.Seq, cp.ID, err.Error())
			} else if err := VerifySignature(parsed, CanonicalCheckpoint(cp), cp.Signature); err != nil {
				add("checkpoint_signature", cp.Seq, cp.ID, err.Error())
			}
		}
		if rec, ok := recordAtSeq(recs, cp.Seq); ok {
			if rec.Hash != cp.LastHash {
				add("checkpoint", cp.Seq, cp.ID, "checkpoint last_hash does not match record at that seq")
			}
		}
	}
	return res
}

func checkpointCovering(cps []Checkpoint, seq int64) (Checkpoint, bool) {
	for i := len(cps) - 1; i >= 0; i-- {
		if cps[i].Seq == seq {
			return cps[i], true
		}
	}
	return Checkpoint{}, false
}

func recordAtSeq(recs []Record, seq int64) (Record, bool) {
	for _, rec := range recs {
		if rec.Seq == seq {
			return rec, true
		}
	}
	return Record{}, false
}
