package erasure

import (
	"bytes"
	"context"
	"fmt"
	"sync"

	"github.com/DirektorBani/datasafe/internal/integrity"
)

// HealCorruptObject reconstructs an object whose shards are present but whose
// decoded bytes fail the recorded checksum. It drops shards within parity
// until a reconstruction matches, then rewrites every shard.
func (b *Backend) HealCorruptObject(bucket, key, versionID, sha256hex, crc64nvme, etag string) error {
	if b.readOnly {
		return fmt.Errorf("read-only")
	}
	ctx := context.Background()
	meta, set, err := b.readMeta(ctx, bucket, key, versionID)
	if err != nil {
		return err
	}
	if set == nil {
		set = b.setForMeta(meta, bucket, key, versionID)
	}
	if set == nil {
		return fmt.Errorf("erasure: empty pool")
	}

	shards := b.readShardsAllowCorrupt(ctx, set, bucket, key, versionID, meta)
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
		_, err := b.PutObjectVersion(ctx, bucket, key, versionID, bytes.NewReader(data), int64(len(data)), meta.ContentType)
		return err
	}
	total := b.layout.Total()
	maxDrop := b.layout.ParityShards
	if maxDrop < 1 {
		maxDrop = 1
	}
	var found []byte
	var walk func(start, left int, candidate [][]byte) bool
	walk = func(start, left int, candidate [][]byte) bool {
		if left == 0 {
			data, ok := try(candidate)
			if ok {
				found = data
				return true
			}
			return false
		}
		for i := start; i <= total-left; i++ {
			next := make([][]byte, total)
			copy(next, candidate)
			next[i] = nil
			if walk(i+1, left-1, next) {
				return true
			}
		}
		return false
	}
	for drop := 1; drop <= maxDrop; drop++ {
		if walk(0, drop, shards) {
			_, err := b.PutObjectVersion(ctx, bucket, key, versionID, bytes.NewReader(found), int64(len(found)), meta.ContentType)
			return err
		}
	}
	return fmt.Errorf("erasure: could not reconstruct a checksum-matching object")
}

// readShardsAllowCorrupt returns every readable shard, including payloads whose
// recorded checksum does not match. Callers that need a checksum-matching
// reconstruction drop shards until Decode succeeds.
func (b *Backend) readShardsAllowCorrupt(ctx context.Context, set *Set, bucket, key, versionID string, meta objectMeta) [][]byte {
	total := b.layout.Total()
	n := total
	if n > len(set.Drives) {
		n = len(set.Drives)
	}
	shards := make([][]byte, total)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			payload, ok := b.readOneShard(ctx, set.Drives[i], bucket, key, versionID, i, meta.Generation)
			if !ok {
				return
			}
			shards[i] = payload
		}(i)
	}
	wg.Wait()
	return shards
}
