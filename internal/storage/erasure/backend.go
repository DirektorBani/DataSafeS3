package erasure

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/DirektorBani/datasafe/internal/observability"
	"github.com/DirektorBani/datasafe/internal/storage"
)

// Config configures an erasure object backend.
type Config struct {
	Paths     []string
	Layout    string
	ReadOnly  bool
	Staging   string // FS staging dir for buckets/multipart
	HealEvery time.Duration
	NodeID    string
	Peers     map[string]string // nodeID -> base URL
	PeerToken string
	PoolID    string
	PoolFile  string
	TLS       *tls.Config
}

type objectMeta struct {
	OrigLen     int      `json:"orig_len"`
	ContentType string   `json:"content_type,omitempty"`
	Generation  uint64   `json:"generation,omitempty"`
	ETag        string   `json:"etag,omitempty"`
	Layout      string   `json:"layout,omitempty"`
	Codec       string   `json:"codec,omitempty"`
	SetID       string   `json:"set_id,omitempty"`
	Checksums   []string `json:"checksums,omitempty"`
}

// Backend stores object bytes as erasure-coded shards across drives and nodes.
type Backend struct {
	paths     []string
	codec     ShardCodec
	layout    Layout
	codecKind string
	staging   *storage.FSBackend
	readOnly  bool
	nodeID    string
	peerToken string
	peers     map[string]string
	poolFile  string
	pool      *Pool
	transport *hybridTransport
	mu        sync.RWMutex
	health    storage.BackendHealth
	objMu     sync.Map // object key -> *sync.Mutex

	healRunning      atomic.Bool
	rebalanceRunning atomic.Bool
	rebalancePct     atomic.Uint64 // 0-10000 => 0.00-100.00
	degradedCount    atomic.Int64
}

// OpenBackend creates an erasure backend with optional heal worker registration.
func OpenBackend(cfg Config) (*Backend, error) {
	if len(cfg.Paths) < 1 {
		return nil, fmt.Errorf("erasure: STORAGE_ERASURE_DATA_PATHS required")
	}
	codec, err := NewCodec(cfg.Layout)
	if err != nil {
		return nil, err
	}
	layout := codec.Layout()
	_, kind, err := ParseLayout(cfg.Layout)
	if err != nil {
		return nil, err
	}
	nodeID := strings.TrimSpace(cfg.NodeID)
	if nodeID == "" {
		nodeID = "local"
	}
	if cfg.PoolID == "" {
		cfg.PoolID = "default"
	}
	if cfg.PoolFile == "" && cfg.Staging != "" {
		cfg.PoolFile = filepath.Join(filepath.Dir(cfg.Staging), "erasure-pool.json")
	}

	drives := drivesFromPaths(cfg.Paths, nodeID, cfg.Peers)
	var pool *Pool
	if cfg.PoolFile != "" {
		if loaded, err := loadPoolFile(cfg.PoolFile); err == nil {
			pool = loaded
			attachEndpoints(pool, cfg.Peers)
		}
	}
	if pool == nil {
		pool, err = BuildPool(cfg.PoolID, layout, kind, drives)
		if err != nil {
			return nil, err
		}
	}

	tr := newHybridTransport(nodeID, cfg.PeerToken, cfg.TLS)
	for _, d := range pool.AllDrives() {
		if tr.isLocal(d) {
			if cfg.ReadOnly {
				if _, err := os.Stat(d.Path); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
			} else if err := os.MkdirAll(d.Path, 0o755); err != nil {
				return nil, err
			}
		}
	}

	var staging *storage.FSBackend
	if cfg.ReadOnly {
		staging, err = storage.OpenFSBackend(cfg.Staging)
	} else {
		staging, err = storage.NewFSBackend(cfg.Staging)
	}
	if err != nil {
		return nil, err
	}

	localPaths := make([]string, 0, len(cfg.Paths))
	for _, d := range pool.AllDrives() {
		if tr.isLocal(d) {
			localPaths = append(localPaths, d.Path)
		}
	}
	if len(localPaths) == 0 {
		localPaths = cfg.Paths
	}

	b := &Backend{
		paths:     localPaths,
		codec:     codec,
		layout:    layout,
		codecKind: kind,
		staging:   staging,
		readOnly:  cfg.ReadOnly,
		nodeID:    nodeID,
		peerToken: cfg.PeerToken,
		peers:     cfg.Peers,
		poolFile:  cfg.PoolFile,
		pool:      pool,
		transport: tr,
	}
	if !cfg.ReadOnly {
		_ = savePoolFile(cfg.PoolFile, pool)
	}
	b.refreshHealth(context.Background())
	return b, nil
}

func (b *Backend) lockObject(bucket, key, versionID string) func() {
	k := bucket + "\x00" + key + "\x00" + versionID
	v, _ := b.objMu.LoadOrStore(k, &sync.Mutex{})
	m := v.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

func storageKeyPath(bucket, key, versionID string) string {
	key = strings.TrimPrefix(key, "/")
	if key == "" {
		key = "_empty"
	}
	rel := path.Join(bucket, key)
	if versionID != "" {
		rel = path.Join(rel, "versions", versionID)
	}
	return rel
}

func shardRel(bucket, key, versionID string, shard int) string {
	return path.Join(storageKeyPath(bucket, key, versionID), fmt.Sprintf("shard-%d.bin", shard))
}

func shardGenRel(bucket, key, versionID string, shard int, gen uint64) string {
	return path.Join(storageKeyPath(bucket, key, versionID), fmt.Sprintf("shard-%d.g%d.bin", shard, gen))
}

func metaRel(bucket, key, versionID string) string {
	return path.Join(storageKeyPath(bucket, key, versionID), "meta.json")
}

func (b *Backend) setForMeta(meta objectMeta, bucket, key, versionID string) *Set {
	if meta.SetID != "" {
		if s := b.pool.SetByID(meta.SetID); s != nil {
			return s
		}
	}
	return b.pool.Place(bucket, key, versionID)
}

func (b *Backend) writeMetaQuorum(ctx context.Context, set *Set, bucket, key, versionID string, meta objectMeta) error {
	if b.readOnly {
		return fmt.Errorf("read-only")
	}
	data, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	rel := metaRel(bucket, key, versionID)
	ok, firstErr := b.fanoutPuts(ctx, set.Drives, rel, data)
	if ok < b.layout.WriteQuorum() {
		if firstErr != nil {
			return fmt.Errorf("%w: meta %d/%d: %v", ErrQuorum, ok, len(set.Drives), firstErr)
		}
		return fmt.Errorf("%w: meta %d/%d", ErrQuorum, ok, len(set.Drives))
	}
	return nil
}

func (b *Backend) readMeta(ctx context.Context, bucket, key, versionID string) (objectMeta, *Set, error) {
	// Probe every set: after expansion an object may still live on its original set.
	var best objectMeta
	var bestSet *Set
	found := false
	var lastErr error
	for i := range b.pool.Sets {
		set := &b.pool.Sets[i]
		meta, err := b.readMetaFromSet(ctx, set, bucket, key, versionID)
		if err != nil {
			lastErr = err
			continue
		}
		if !found || meta.Generation > best.Generation {
			best = meta
			bestSet = set
			found = true
		}
	}
	if found {
		return best, bestSet, nil
	}
	if lastErr != nil {
		return objectMeta{}, nil, lastErr
	}
	return objectMeta{}, nil, storage.ErrNotFound
}

func (b *Backend) readMetaFromSet(ctx context.Context, set *Set, bucket, key, versionID string) (objectMeta, error) {
	rel := metaRel(bucket, key, versionID)
	type metaHit struct {
		meta objectMeta
		err  error
		ok   bool
	}
	hits := make([]metaHit, len(set.Drives))
	var wg sync.WaitGroup
	for i, d := range set.Drives {
		wg.Add(1)
		go func(i int, d Drive) {
			defer wg.Done()
			data, err := b.transport.Get(ctx, d, rel)
			if err != nil {
				if os.IsNotExist(err) {
					hits[i] = metaHit{err: storage.ErrNotFound}
					return
				}
				hits[i] = metaHit{err: err}
				return
			}
			var meta objectMeta
			if err := json.Unmarshal(data, &meta); err != nil {
				hits[i] = metaHit{err: err}
				return
			}
			hits[i] = metaHit{meta: meta, ok: true}
		}(i, d)
	}
	wg.Wait()
	var best objectMeta
	found := false
	var lastErr error
	for _, hit := range hits {
		if hit.ok {
			if !found || hit.meta.Generation > best.Generation {
				best = hit.meta
				found = true
			}
			continue
		}
		if hit.err != nil {
			lastErr = hit.err
		}
	}
	if found {
		return best, nil
	}
	if lastErr != nil {
		return objectMeta{}, lastErr
	}
	return objectMeta{}, storage.ErrNotFound
}

func (b *Backend) PutObject(ctx context.Context, bucket, key string, r io.Reader, size int64, contentType string) (string, error) {
	return b.PutObjectVersion(ctx, bucket, key, "", r, size, contentType)
}

func (b *Backend) PutObjectVersion(ctx context.Context, bucket, key, versionID string, r io.Reader, size int64, contentType string) (string, error) {
	if b.readOnly {
		return "", fmt.Errorf("read-only")
	}
	unlock := b.lockObject(bucket, key, versionID)
	defer unlock()

	data, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	if size >= 0 && int64(len(data)) != size {
		return "", fmt.Errorf("size mismatch: expected %d got %d", size, len(data))
	}
	etag := `"` + hex.EncodeToString(md5Sum(data)) + `"`

	var gen uint64 = 1
	if prev, _, err := b.readMeta(ctx, bucket, key, versionID); err == nil {
		gen = prev.Generation + 1
		if gen == 0 {
			gen = 1
		}
	}

	set := b.pool.Place(bucket, key, versionID)
	if set == nil {
		return "", fmt.Errorf("erasure: empty pool")
	}

	shards, err := b.codec.Encode(data)
	if err != nil {
		return "", err
	}
	checksums := make([]string, len(shards))
	ok := 0
	var firstErr error
	var putMu sync.Mutex
	var putWG sync.WaitGroup
	for i, shard := range shards {
		checksums[i] = checksumHex(shard)
		putWG.Add(1)
		go func(i int, shard []byte) {
			defer putWG.Done()
			wrapped := WrapShard(gen, shard)
			rel := shardGenRel(bucket, key, versionID, i, gen)
			if err := b.transport.Put(ctx, set.Drives[i], rel, wrapped); err != nil {
				putMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				putMu.Unlock()
				return
			}
			putMu.Lock()
			ok++
			putMu.Unlock()
		}(i, shard)
	}
	putWG.Wait()
	if ok < b.layout.WriteQuorum() {
		b.cleanupGen(ctx, set, bucket, key, versionID, gen)
		if firstErr != nil {
			return "", fmt.Errorf("%w: wrote %d/%d shards: %v", ErrQuorum, ok, len(shards), firstErr)
		}
		return "", fmt.Errorf("%w: wrote %d/%d shards", ErrQuorum, ok, len(shards))
	}

	meta := objectMeta{
		OrigLen:     len(data),
		ContentType: contentType,
		Generation:  gen,
		ETag:        etag,
		Layout:      b.layout.String(),
		Codec:       b.codecKind,
		SetID:       set.ID,
		Checksums:   checksums,
	}
	if err := b.writeMetaQuorum(ctx, set, bucket, key, versionID, meta); err != nil {
		b.cleanupGen(ctx, set, bucket, key, versionID, gen)
		return "", err
	}
	b.promoteGen(ctx, set, bucket, key, versionID, gen)
	b.refreshHealth(ctx)
	return etag, nil
}

func (b *Backend) cleanupGen(ctx context.Context, set *Set, bucket, key, versionID string, gen uint64) {
	var wg sync.WaitGroup
	for i, d := range set.Drives {
		wg.Add(1)
		go func(i int, d Drive) {
			defer wg.Done()
			_ = b.transport.Delete(ctx, d, shardGenRel(bucket, key, versionID, i, gen))
		}(i, d)
	}
	wg.Wait()
}

func (b *Backend) promoteGen(ctx context.Context, set *Set, bucket, key, versionID string, gen uint64) {
	var wg sync.WaitGroup
	for i, d := range set.Drives {
		wg.Add(1)
		go func(i int, d Drive) {
			defer wg.Done()
			blob, err := b.transport.Get(ctx, d, shardGenRel(bucket, key, versionID, i, gen))
			if err != nil {
				return
			}
			_ = b.transport.Put(ctx, d, shardRel(bucket, key, versionID, i), blob)
			_ = b.transport.Delete(ctx, d, shardGenRel(bucket, key, versionID, i, gen))
		}(i, d)
	}
	wg.Wait()
}

func (b *Backend) fanoutPuts(ctx context.Context, drives []Drive, rel string, data []byte) (int, error) {
	ok := 0
	var firstErr error
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, d := range drives {
		wg.Add(1)
		go func(d Drive) {
			defer wg.Done()
			if err := b.transport.Put(ctx, d, rel, data); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			mu.Lock()
			ok++
			mu.Unlock()
		}(d)
	}
	wg.Wait()
	return ok, firstErr
}

func md5Sum(data []byte) []byte {
	h := md5.New()
	_, _ = h.Write(data)
	return h.Sum(nil)
}

func tempSibling(path string) (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return path + "." + hex.EncodeToString(buf[:]) + ".tmp", nil
}

func writeShard(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := tempSibling(path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func (b *Backend) readShards(ctx context.Context, set *Set, bucket, key, versionID string, meta objectMeta) ([][]byte, int, error) {
	return b.readShardsMode(ctx, set, bucket, key, versionID, meta, false)
}

// readShardsComplete waits for every drive so heal and status can see missing shards.
func (b *Backend) readShardsComplete(ctx context.Context, set *Set, bucket, key, versionID string, meta objectMeta) ([][]byte, int, error) {
	return b.readShardsMode(ctx, set, bucket, key, versionID, meta, true)
}

func (b *Backend) readShardsMode(ctx context.Context, set *Set, bucket, key, versionID string, meta objectMeta, complete bool) ([][]byte, int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	total := b.layout.Total()
	n := total
	if n > len(set.Drives) {
		n = len(set.Drives)
	}
	shards := make([][]byte, total)
	need := b.layout.ReadQuorum()
	if n == 0 {
		return nil, 0, fmt.Errorf("%w: have 0 valid shards, need %d", ErrQuorum, need)
	}

	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	type shardHit struct {
		i       int
		payload []byte
		ok      bool
	}
	ch := make(chan shardHit, n)
	for i := 0; i < n; i++ {
		go func(i int) {
			payload, ok := b.readOneShard(readCtx, set.Drives[i], bucket, key, versionID, i, meta.Generation)
			if ok && len(meta.Checksums) == total && meta.Checksums[i] != "" && checksumHex(payload) != meta.Checksums[i] {
				ok = false
				payload = nil
			}
			ch <- shardHit{i: i, payload: payload, ok: ok}
		}(i)
	}

	valid := 0
	got := 0
	for got < n {
		hit := <-ch
		got++
		if !hit.ok {
			continue
		}
		shards[hit.i] = hit.payload
		valid++
		if !complete && valid >= need {
			cancel()
			if remain := n - got; remain > 0 {
				go func(left int) {
					for j := 0; j < left; j++ {
						<-ch
					}
				}(remain)
			}
			out := make([][]byte, total)
			copy(out, shards)
			return out, valid, nil
		}
	}
	if valid < need {
		return nil, valid, fmt.Errorf("%w: have %d valid shards, need %d", ErrQuorum, valid, need)
	}
	return shards, valid, nil
}

func (b *Backend) readOneShard(ctx context.Context, d Drive, bucket, key, versionID string, idx int, gen uint64) ([]byte, bool) {
	try := []string{shardRel(bucket, key, versionID, idx)}
	if gen > 0 {
		try = append([]string{shardGenRel(bucket, key, versionID, idx, gen)}, try...)
	}
	for _, rel := range try {
		blob, err := b.transport.Get(ctx, d, rel)
		if err != nil {
			continue
		}
		g, payload, _, err := UnwrapShard(blob)
		if err != nil {
			observability.IncErasureBitrot()
			continue
		}
		if gen > 0 && g > 0 && g != gen {
			continue
		}
		return payload, true
	}
	return nil, false
}

func (b *Backend) GetObject(ctx context.Context, bucket, key string) (io.ReadCloser, storage.ObjectInfo, error) {
	return b.GetObjectVersion(ctx, bucket, key, "")
}

func (b *Backend) GetObjectVersion(ctx context.Context, bucket, key, versionID string) (io.ReadCloser, storage.ObjectInfo, error) {
	meta, set, err := b.readMeta(ctx, bucket, key, versionID)
	if err != nil {
		return nil, storage.ObjectInfo{}, err
	}
	if set == nil {
		set = b.setForMeta(meta, bucket, key, versionID)
	}
	shards, _, err := b.readShards(ctx, set, bucket, key, versionID, meta)
	if err != nil {
		return nil, storage.ObjectInfo{}, err
	}
	data, err := b.codec.Decode(shards, meta.OrigLen)
	if err != nil {
		return nil, storage.ObjectInfo{}, err
	}
	etag := meta.ETag
	if etag == "" {
		etag = `"` + hex.EncodeToString(md5Sum(data)) + `"`
	}
	info := storage.ObjectInfo{
		Bucket:       bucket,
		Key:          key,
		Size:         int64(len(data)),
		ETag:         etag,
		ContentType:  meta.ContentType,
		LastModified: time.Now().UTC(),
	}
	return io.NopCloser(strings.NewReader(string(data))), info, nil
}

func (b *Backend) StatObject(ctx context.Context, bucket, key string) (storage.ObjectInfo, error) {
	return b.StatObjectVersion(ctx, bucket, key, "")
}

func (b *Backend) StatObjectVersion(ctx context.Context, bucket, key, versionID string) (storage.ObjectInfo, error) {
	meta, _, err := b.readMeta(ctx, bucket, key, versionID)
	if err != nil {
		return storage.ObjectInfo{}, err
	}
	etag := meta.ETag
	if etag == "" {
		etagBytes, err := b.peekETag(ctx, bucket, key, versionID, meta)
		if err != nil {
			return storage.ObjectInfo{}, err
		}
		etag = `"` + hex.EncodeToString(etagBytes) + `"`
	}
	return storage.ObjectInfo{
		Bucket:       bucket,
		Key:          key,
		Size:         int64(meta.OrigLen),
		ETag:         etag,
		ContentType:  meta.ContentType,
		LastModified: time.Now().UTC(),
	}, nil
}

func (b *Backend) peekETag(ctx context.Context, bucket, key, versionID string, meta objectMeta) ([]byte, error) {
	set := b.setForMeta(meta, bucket, key, versionID)
	shards, _, err := b.readShards(ctx, set, bucket, key, versionID, meta)
	if err != nil {
		return nil, err
	}
	data, err := b.codec.Decode(shards, meta.OrigLen)
	if err != nil {
		return nil, err
	}
	return md5Sum(data), nil
}

func (b *Backend) DeleteObject(ctx context.Context, bucket, key string) error {
	return b.DeleteObjectVersion(ctx, bucket, key, "")
}

func (b *Backend) DeleteObjectVersion(ctx context.Context, bucket, key, versionID string) error {
	if b.readOnly {
		return fmt.Errorf("read-only")
	}
	unlock := b.lockObject(bucket, key, versionID)
	defer unlock()
	meta, set, err := b.readMeta(ctx, bucket, key, versionID)
	if err != nil && err != storage.ErrNotFound {
		return err
	}
	if set == nil {
		set = b.pool.Place(bucket, key, versionID)
	}
	if set != nil {
		var wg sync.WaitGroup
		for i, d := range set.Drives {
			wg.Add(1)
			go func(i int, d Drive) {
				defer wg.Done()
				_ = b.transport.Delete(ctx, d, shardRel(bucket, key, versionID, i))
				if meta.Generation > 0 {
					_ = b.transport.Delete(ctx, d, shardGenRel(bucket, key, versionID, i, meta.Generation))
				}
				_ = b.transport.Delete(ctx, d, metaRel(bucket, key, versionID))
			}(i, d)
		}
		wg.Wait()
	}
	if b.staging != nil {
		_ = b.staging.DeleteObject(ctx, bucket, key)
	}
	b.refreshHealth(ctx)
	return nil
}

func (b *Backend) DeleteAllObjectVersions(ctx context.Context, bucket, key string) error {
	return b.DeleteObject(context.Background(), bucket, key)
}

func (b *Backend) CreateMultipartUpload(ctx context.Context, bucket, key, uploadID string) error {
	return b.staging.CreateMultipartUpload(ctx, bucket, key, uploadID)
}
func (b *Backend) UploadPart(ctx context.Context, bucket, key, uploadID string, partNumber int, r io.Reader, size int64) (string, error) {
	return b.staging.UploadPart(ctx, bucket, key, uploadID, partNumber, r, size)
}
func (b *Backend) ListParts(ctx context.Context, bucket, key, uploadID string) ([]storage.PartInfo, error) {
	return b.staging.ListParts(ctx, bucket, key, uploadID)
}
func (b *Backend) CompleteMultipartUpload(ctx context.Context, bucket, key, uploadID string, parts []storage.PartInfo) (string, error) {
	_, err := b.staging.CompleteMultipartUpload(ctx, bucket, key, uploadID, parts)
	if err != nil {
		return "", err
	}
	rc, info, err := b.staging.GetObject(ctx, bucket, key)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	etag2, err := b.PutObject(ctx, bucket, key, rc, info.Size, info.ContentType)
	if err != nil {
		return "", err
	}
	return etag2, nil
}
func (b *Backend) OpenPart(ctx context.Context, bucket, key, uploadID string, partNumber int) (io.ReadCloser, error) {
	return b.staging.OpenPart(ctx, bucket, key, uploadID, partNumber)
}

func (b *Backend) AbortMultipartUpload(ctx context.Context, bucket, key, uploadID string) error {
	return b.staging.AbortMultipartUpload(ctx, bucket, key, uploadID)
}
func (b *Backend) CopyObject(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) (string, error) {
	rc, info, err := b.GetObject(ctx, srcBucket, srcKey)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	return b.PutObject(ctx, dstBucket, dstKey, rc, info.Size, info.ContentType)
}
func (b *Backend) CreateBucket(bucket string) error { return b.staging.CreateBucket(bucket) }
func (b *Backend) DeleteBucket(bucket string) error { return b.staging.DeleteBucket(bucket) }
func (b *Backend) BucketExists(bucket string) bool  { return b.staging.BucketExists(bucket) }
func (b *Backend) ListBuckets() ([]string, error)   { return b.staging.ListBuckets() }
func (b *Backend) ListObjectKeys(bucket, prefix string) ([]storage.ObjectInfo, error) {
	ctx := context.Background()
	seen := map[string]struct{}{}
	var out []storage.ObjectInfo
	b.mu.RLock()
	pool := b.pool
	b.mu.RUnlock()
	for _, d := range pool.AllDrives() {
		rels, err := b.transport.ListMeta(ctx, d)
		if err != nil {
			continue
		}
		for _, rel := range rels {
			bkt, key, versionID := parseObjectRel(rel)
			if bkt != bucket || versionID != "" {
				continue
			}
			if prefix != "" && !strings.HasPrefix(key, prefix) {
				continue
			}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			info, err := b.StatObject(ctx, bucket, key)
			if err != nil {
				continue
			}
			out = append(out, info)
		}
	}
	return out, nil
}

func (b *Backend) Health(ctx context.Context) storage.BackendHealth {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.health
}

// SetDriveOffline marks a drive or node unreachable (tests and chaos injection).
func (b *Backend) SetDriveOffline(id string, offline bool) {
	b.transport.setOffline(id, offline)
}

// SetPeers updates nodeID -> base URL after peers restart on a new address.
func (b *Backend) SetPeers(peers map[string]string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.peers == nil {
		b.peers = map[string]string{}
	}
	for id, url := range peers {
		b.peers[id] = url
	}
	if b.pool != nil {
		attachEndpoints(b.pool, b.peers)
	}
	if b.transport != nil {
		b.transport.clearFailures()
	}
}

// Pool returns a copy of the current topology.
func (b *Backend) Pool() Pool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.pool == nil {
		return Pool{}
	}
	return *b.pool
}

func (b *Backend) refreshHealth(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	st := b.collectStatus(ctx)
	h := storage.BackendHealth{Degraded: st.Degraded, DegradedSets: st.DegradedObjects}
	b.mu.Lock()
	b.health = h
	b.mu.Unlock()
	observability.SetErasureDegradedSets(st.DegradedObjects)
	observability.SetErasurePoolHealthFields(st.Healthy, st.DegradedObjects, st.DrivesOnline, st.DrivesOffline, st.NodesOnline, st.NodesOffline, st.Sets, st.HealInProgress, st.RebalanceProgress)
}

func (b *Backend) collectStatus(ctx context.Context) PoolStatus {
	b.mu.RLock()
	pool := b.pool
	layout := b.layout
	codec := b.codecKind
	b.mu.RUnlock()

	st := PoolStatus{
		Layout:            layout.String(),
		Codec:             codec,
		WriteQuorum:       layout.WriteQuorum(),
		ReadQuorum:        layout.ReadQuorum(),
		HealInProgress:    b.healRunning.Load(),
		RebalanceRunning:  b.rebalanceRunning.Load(),
		RebalanceProgress: float64(b.rebalancePct.Load()) / 100.0,
		UpdatedAt:         time.Now().UTC(),
	}
	if pool != nil {
		st.PoolID = pool.ID
		st.Sets = len(pool.Sets)
	}

	nodeMap := map[string]*NodeStatus{}
	drives := pool.AllDrives()
	driveStatus := make([]DriveStatus, len(drives))
	var pingWG sync.WaitGroup
	for i, d := range drives {
		pingWG.Add(1)
		go func(i int, d Drive) {
			defer pingWG.Done()
			ds := DriveStatus{ID: d.ID, NodeID: d.NodeID, Path: d.Path, Endpoint: d.Endpoint}
			if err := b.transport.Ping(ctx, d); err != nil {
				ds.Online = false
				ds.Error = err.Error()
			} else {
				ds.Online = true
			}
			driveStatus[i] = ds
		}(i, d)
	}
	pingWG.Wait()
	for _, ds := range driveStatus {
		if ds.Online {
			st.DrivesOnline++
		} else {
			st.DrivesOffline++
		}
		st.Drives = append(st.Drives, ds)
		ns, ok := nodeMap[ds.NodeID]
		if !ok {
			ns = &NodeStatus{ID: ds.NodeID}
			nodeMap[ds.NodeID] = ns
		}
		ns.DrivesTotal++
		if ds.Online {
			ns.DrivesOnline++
		}
	}
	for _, ns := range nodeMap {
		ns.Online = ns.DrivesOnline > 0
		if ns.Online {
			st.NodesOnline++
		} else {
			st.NodesOffline++
		}
		st.Nodes = append(st.Nodes, *ns)
	}

	degraded := b.countDegraded(ctx)
	st.DegradedObjects = degraded
	st.Degraded = degraded > 0 || st.DrivesOffline > 0
	st.Healthy = !st.Degraded && st.DrivesOnline >= layout.WriteQuorum()
	b.degradedCount.Store(int64(degraded))
	return st
}

func (b *Backend) countDegraded(ctx context.Context) int {
	drives := b.pool.AllDrives()
	listed := make([][]string, len(drives))
	var wg sync.WaitGroup
	for i, d := range drives {
		wg.Add(1)
		go func(i int, d Drive) {
			defer wg.Done()
			rels, err := b.transport.ListMeta(ctx, d)
			if err != nil {
				return
			}
			listed[i] = rels
		}(i, d)
	}
	wg.Wait()
	seen := map[string]struct{}{}
	degraded := 0
	for _, rels := range listed {
		for _, rel := range rels {
			if _, ok := seen[rel]; ok {
				continue
			}
			seen[rel] = struct{}{}
			bucket, key, versionID := parseObjectRel(rel)
			meta, set, err := b.readMeta(ctx, bucket, key, versionID)
			if err != nil || set == nil {
				continue
			}
			_, valid, err := b.readShardsComplete(ctx, set, bucket, key, versionID, meta)
			if err != nil {
				continue
			}
			if valid < b.layout.Total() {
				degraded++
			}
		}
	}
	return degraded
}

func parseObjectRel(rel string) (bucket, key, versionID string) {
	rel = strings.Trim(filepath.ToSlash(rel), "/")
	parts := strings.Split(rel, "/")
	if len(parts) == 0 {
		return "", "", ""
	}
	bucket = parts[0]
	rest := parts[1:]
	if n := len(rest); n >= 2 && rest[n-2] == "versions" {
		versionID = rest[n-1]
		rest = rest[:n-2]
	}
	key = strings.Join(rest, "/")
	if key == "_empty" {
		key = ""
	}
	return bucket, key, versionID
}

// Status returns pool health for the admin API and CLI.
func (b *Backend) Status(ctx context.Context) PoolStatus {
	return b.collectStatus(ctx)
}

// HealOnce rebuilds missing or corrupt shards (and missing meta replicas).
func (b *Backend) HealOnce(ctx context.Context) (int64, error) {
	if b.readOnly {
		return 0, nil
	}
	b.healRunning.Store(true)
	defer b.healRunning.Store(false)

	var healedBytes int64
	seen := map[string]struct{}{}
	drives := b.pool.AllDrives()
	listed := make([][]string, len(drives))
	var listWG sync.WaitGroup
	for i, d := range drives {
		listWG.Add(1)
		go func(i int, d Drive) {
			defer listWG.Done()
			rels, err := b.transport.ListMeta(ctx, d)
			if err != nil {
				return
			}
			listed[i] = rels
		}(i, d)
	}
	listWG.Wait()
	for _, rels := range listed {
		for _, rel := range rels {
			select {
			case <-ctx.Done():
				b.refreshHealth(ctx)
				observability.AddErasureHealBytes(healedBytes)
				return healedBytes, ctx.Err()
			default:
			}
			if _, ok := seen[rel]; ok {
				continue
			}
			seen[rel] = struct{}{}
			bucket, key, versionID := parseObjectRel(rel)
			meta, set, err := b.readMeta(ctx, bucket, key, versionID)
			if err != nil || set == nil {
				continue
			}
			n, err := b.healObject(ctx, set, bucket, key, versionID, meta)
			if err != nil {
				continue
			}
			healedBytes += n
		}
	}
	b.refreshHealth(ctx)
	observability.AddErasureHealBytes(healedBytes)
	observability.AddErasureHealObjects(int64(len(seen)))
	return healedBytes, nil
}

func (b *Backend) healObject(ctx context.Context, set *Set, bucket, key, versionID string, meta objectMeta) (int64, error) {
	unlock := b.lockObject(bucket, key, versionID)
	defer unlock()

	metaBytes, _ := json.Marshal(meta)
	var healed int64
	var healMu sync.Mutex
	var healWG sync.WaitGroup
	for _, d := range set.Drives {
		healWG.Add(1)
		go func(d Drive) {
			defer healWG.Done()
			if _, err := b.transport.Get(ctx, d, metaRel(bucket, key, versionID)); err == nil {
				return
			}
			if err := b.transport.Put(ctx, d, metaRel(bucket, key, versionID), metaBytes); err == nil {
				healMu.Lock()
				healed += int64(len(metaBytes))
				healMu.Unlock()
			}
		}(d)
	}
	healWG.Wait()

	shards, valid, err := b.readShardsComplete(ctx, set, bucket, key, versionID, meta)
	if err != nil {
		return healed, err
	}
	if valid == b.layout.Total() {
		return healed, nil
	}
	data, err := b.codec.Decode(shards, meta.OrigLen)
	if err != nil {
		return healed, err
	}
	newShards, err := b.codec.Encode(data)
	if err != nil {
		return healed, err
	}
	gen := meta.Generation
	if gen == 0 {
		gen = 1
	}
	var shardWG sync.WaitGroup
	for i, shard := range newShards {
		if shards[i] != nil {
			continue
		}
		shardWG.Add(1)
		go func(i int, shard []byte) {
			defer shardWG.Done()
			wrapped := WrapShard(gen, shard)
			if err := b.transport.Put(ctx, set.Drives[i], shardRel(bucket, key, versionID, i), wrapped); err != nil {
				return
			}
			healMu.Lock()
			healed += int64(len(wrapped))
			healMu.Unlock()
		}(i, shard)
	}
	shardWG.Wait()
	return healed, nil
}

// Expand adds a new erasure set without downtime. drives must match layout.Total().
func (b *Backend) Expand(ctx context.Context, setID string, driveSpecs []string) error {
	if b.readOnly {
		return fmt.Errorf("read-only")
	}
	need := b.layout.Total()
	if len(driveSpecs) != need {
		return fmt.Errorf("erasure: expand needs %d drives, got %d", need, len(driveSpecs))
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if setID == "" {
		setID = fmt.Sprintf("set-%d", len(b.pool.Sets))
	}
	if b.pool.SetByID(setID) != nil {
		return fmt.Errorf("erasure: set %s already exists", setID)
	}
	set := Set{ID: setID}
	for i, spec := range driveSpecs {
		node, p := ParseDriveSpec(spec, b.nodeID)
		d := Drive{
			ID:     fmt.Sprintf("%s-d%d", setID, i),
			NodeID: node,
			Path:   p,
			Index:  i,
		}
		if b.peers != nil {
			d.Endpoint = b.peers[node]
		}
		if b.transport.isLocal(d) {
			if err := os.MkdirAll(d.Path, 0o755); err != nil {
				return err
			}
		}
		set.Drives = append(set.Drives, d)
	}
	b.pool.Sets = append(b.pool.Sets, set)
	if err := savePoolFile(b.poolFile, b.pool); err != nil {
		return err
	}
	observability.IncErasurePoolExpands()
	return nil
}

var _ storage.ObjectBackend = (*Backend)(nil)
