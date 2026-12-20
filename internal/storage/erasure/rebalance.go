package erasure

import (
	"context"
	"fmt"

	"github.com/DirektorBani/datasafe/internal/observability"
)

// Rebalance moves objects whose placement ring target changed after expansion.
// Reads keep using meta.SetID until the copy commits, so the pool stays online.
func (b *Backend) Rebalance(ctx context.Context) (int, error) {
	if b.readOnly {
		return 0, nil
	}
	if !b.rebalanceRunning.CompareAndSwap(false, true) {
		return 0, fmt.Errorf("erasure: rebalance already running")
	}
	defer b.rebalanceRunning.Store(false)
	b.rebalancePct.Store(0)

	seen := map[string]struct{}{}
	var keys []string
	for _, d := range b.pool.AllDrives() {
		rels, err := b.transport.ListMeta(ctx, d)
		if err != nil {
			continue
		}
		for _, rel := range rels {
			if _, ok := seen[rel]; ok {
				continue
			}
			seen[rel] = struct{}{}
			keys = append(keys, rel)
		}
	}
	moved := 0
	total := len(keys)
	for i, rel := range keys {
		select {
		case <-ctx.Done():
			return moved, ctx.Err()
		default:
		}
		bucket, key, versionID := parseObjectRel(rel)
		ok, err := b.rebalanceObject(ctx, bucket, key, versionID)
		if err != nil {
			return moved, err
		}
		if ok {
			moved++
		}
		if total > 0 {
			b.rebalancePct.Store(uint64((i + 1) * 10000 / total))
		}
		observability.SetErasureRebalanceProgress(float64(b.rebalancePct.Load()) / 100.0)
	}
	b.rebalancePct.Store(10000)
	observability.SetErasureRebalanceProgress(100)
	observability.AddErasureRebalanceObjects(int64(moved))
	b.refreshHealth(ctx)
	return moved, nil
}

func (b *Backend) rebalanceObject(ctx context.Context, bucket, key, versionID string) (bool, error) {
	unlock := b.lockObject(bucket, key, versionID)
	defer unlock()

	meta, cur, err := b.readMeta(ctx, bucket, key, versionID)
	if err != nil {
		return false, nil
	}
	want := b.pool.Place(bucket, key, versionID)
	if want == nil || cur == nil || want.ID == cur.ID {
		return false, nil
	}
	shards, _, err := b.readShards(ctx, cur, bucket, key, versionID, meta)
	if err != nil {
		return false, err
	}
	data, err := b.codec.Decode(shards, meta.OrigLen)
	if err != nil {
		return false, err
	}
	newShards, err := b.codec.Encode(data)
	if err != nil {
		return false, err
	}
	gen := meta.Generation + 1
	if gen == 0 {
		gen = 1
	}
	ok := 0
	for i, shard := range newShards {
		wrapped := WrapShard(gen, shard)
		if err := b.transport.Put(ctx, want.Drives[i], shardGenRel(bucket, key, versionID, i, gen), wrapped); err != nil {
			continue
		}
		ok++
	}
	if ok < b.layout.WriteQuorum() {
		b.cleanupGen(ctx, want, bucket, key, versionID, gen)
		return false, fmt.Errorf("%w: rebalance write %d/%d", ErrQuorum, ok, len(newShards))
	}
	meta.Generation = gen
	meta.SetID = want.ID
	meta.Checksums = make([]string, len(newShards))
	for i, shard := range newShards {
		meta.Checksums[i] = checksumHex(shard)
	}
	if err := b.writeMetaQuorum(ctx, want, bucket, key, versionID, meta); err != nil {
		b.cleanupGen(ctx, want, bucket, key, versionID, gen)
		return false, err
	}
	b.promoteGen(ctx, want, bucket, key, versionID, gen)
	// Drop the old set after the new generation is committed.
	for i, d := range cur.Drives {
		_ = b.transport.Delete(ctx, d, shardRel(bucket, key, versionID, i))
		_ = b.transport.Delete(ctx, d, metaRel(bucket, key, versionID))
	}
	return true, nil
}
