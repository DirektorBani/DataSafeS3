package erasure

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
)

const (
	shardMagic     = "DSER"
	shardVersion   = 1
	shardHeaderLen = 4 + 1 + 8 + 32 // magic + ver + generation + sha256
)

var (
	ErrShardCorrupt = errors.New("erasure: shard checksum mismatch")
	ErrQuorum       = errors.New("erasure: quorum not reached")
)

// WrapShard prefixes payload with magic, generation, and SHA-256 so bit-rot
// is detected before Reed-Solomon reconstruction.
func WrapShard(generation uint64, payload []byte) []byte {
	sum := sha256.Sum256(payload)
	out := make([]byte, shardHeaderLen+len(payload))
	copy(out[0:4], shardMagic)
	out[4] = shardVersion
	binary.BigEndian.PutUint64(out[5:13], generation)
	copy(out[13:45], sum[:])
	copy(out[45:], payload)
	return out
}

// UnwrapShard verifies a wrapped shard. Legacy raw shards (no magic) are
// accepted with generation 0 so lab volumes keep reading.
func UnwrapShard(blob []byte) (generation uint64, payload []byte, sumHex string, err error) {
	if len(blob) >= shardHeaderLen && string(blob[0:4]) == shardMagic {
		if blob[4] != shardVersion {
			return 0, nil, "", fmt.Errorf("erasure: unsupported shard version %d", blob[4])
		}
		generation = binary.BigEndian.Uint64(blob[5:13])
		payload = blob[shardHeaderLen:]
		got := sha256.Sum256(payload)
		if !equal32(got[:], blob[13:45]) {
			return generation, nil, hex.EncodeToString(blob[13:45]), ErrShardCorrupt
		}
		return generation, payload, hex.EncodeToString(got[:]), nil
	}
	sum := sha256.Sum256(blob)
	return 0, blob, hex.EncodeToString(sum[:]), nil
}

func equal32(a, b []byte) bool {
	if len(a) != 32 || len(b) != 32 {
		return false
	}
	var v byte
	for i := 0; i < 32; i++ {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

func checksumHex(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
