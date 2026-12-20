package erasure

import (
	"context"
	"fmt"

	"github.com/DirektorBani/datasafe/internal/integrity"
)

// HealCorruptObject reconstructs an object whose shards are present but whose
// decoded bytes fail the recorded checksum. It drops shards within parity
// until a reconstruction matches, then rewrites every shard.
func (b *Backend) HealCorruptObject(bucket, key, versionID, sha256hex, crc64nvme, etag string) error {
	if b.readOnly {
		return fmt.Errorf("read-only")
	}
	shards, meta, err := b.readShards(bucket, key, versionID)
	if err != nil {
		return err
	}
	try := func(candidate [][]byte) ([]byte, bool) {
		data, err := b.codec.Decode(candidate, meta.OrigLen)
		if err != nil {
			return nil, false
		}
		sums := integrity.HashBytes(data)
		if integrity.Match(sums, sha256hex, crc64nvme, etag) {
			return data, true
		}
		return nil, false
	}
	if data, ok := try(shards); ok {
		return b.rewriteShards(bucket, key, versionID, data)
	}
	total := b.layout.total()
	for drop := 0; drop < total; drop++ {
		candidate := make([][]byte, total)
		copy(candidate, shards)
		candidate[drop] = nil
		if data, ok := try(candidate); ok {
			return b.rewriteShards(bucket, key, versionID, data)
		}
	}
	if b.layout.ParityShards >= 2 {
		for i := 0; i < total; i++ {
			for j := i + 1; j < total; j++ {
				candidate := make([][]byte, total)
				copy(candidate, shards)
				candidate[i] = nil
				candidate[j] = nil
				if data, ok := try(candidate); ok {
					return b.rewriteShards(bucket, key, versionID, data)
				}
			}
		}
	}
	return fmt.Errorf("erasure: could not reconstruct a checksum-matching object")
}

func (b *Backend) rewriteShards(bucket, key, versionID string, data []byte) error {
	shards, err := b.codec.Encode(data)
	if err != nil {
		return err
	}
	for i, shard := range shards {
		path := b.shardPath(i, bucket, key, versionID, i)
		if err := writeShard(path, shard); err != nil {
			return err
		}
	}
	b.refreshHealth(context.Background())
	return nil
}
