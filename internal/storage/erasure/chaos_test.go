package erasure_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DirektorBani/datasafe/internal/storage/erasure"
)

func TestChaosDriveLossUpToParity(t *testing.T) {
	for _, scheme := range []string{"2+1", "4+2", "6+2"} {
		t.Run(scheme, func(t *testing.T) {
			layout, _, err := erasure.ParseLayout(scheme)
			if err != nil {
				t.Fatal(err)
			}
			b, paths := openLocalRS(t, scheme, layout.Total())
			payloads := putMany(t, b, 12)
			// Lose exactly parity drives.
			for i := 0; i < layout.ParityShards; i++ {
				wipeDrive(t, paths[i])
				b.SetDriveOffline(driveID(i), true)
			}
			assertAll(t, b, payloads)
			// Writes still succeed in degraded mode.
			extra := []byte("degraded-write-" + scheme)
			if _, err := b.PutObject(t.Context(), "chaos", "degraded.txt", bytes.NewReader(extra), int64(len(extra)), "text/plain"); err != nil {
				t.Fatalf("degraded write: %v", err)
			}
			assertObject(t, b, "degraded.txt", extra)
		})
	}
}

func TestChaosDriveLossBeyondParityFailsRead(t *testing.T) {
	layout := erasure.Scheme4Plus2()
	b, paths := openLocalRS(t, "4+2", layout.Total())
	body := []byte("must-not-silently-corrupt")
	if _, err := b.PutObject(t.Context(), "chaos", "x", bytes.NewReader(body), int64(len(body)), "text/plain"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < layout.ParityShards+1; i++ {
		wipeDrive(t, paths[i])
		b.SetDriveOffline(driveID(i), true)
	}
	if _, _, err := b.GetObject(t.Context(), "chaos", "x"); err == nil {
		t.Fatal("expected read failure beyond parity")
	}
}

func TestChaosConcurrentRWDuringFailure(t *testing.T) {
	layout := erasure.Scheme4Plus2()
	b, paths := openLocalRS(t, "4+2", layout.Total())
	payloads := putMany(t, b, 8)

	wipeDrive(t, paths[0])
	b.SetDriveOffline(driveID(0), true)

	var wg sync.WaitGroup
	var fails atomic.Int64
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			key := fmt.Sprintf("obj-%d", i)
			if err := assertObjectErr(b, key, payloads[key]); err != nil {
				fails.Add(1)
			}
		}(i)
		go func(i int) {
			defer wg.Done()
			body := []byte(fmt.Sprintf("concurrent-%d", i))
			key := fmt.Sprintf("live-%d", i)
			if _, err := b.PutObject(context.Background(), "chaos", key, bytes.NewReader(body), int64(len(body)), "text/plain"); err != nil {
				fails.Add(1)
				return
			}
			if err := assertObjectErr(b, key, body); err != nil {
				fails.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if fails.Load() != 0 {
		t.Fatalf("concurrent failures: %d", fails.Load())
	}
}

func TestChaosHealAfterDriveReturn(t *testing.T) {
	layout := erasure.Scheme4Plus2()
	b, paths := openLocalRS(t, "4+2", layout.Total())
	payloads := putMany(t, b, 6)
	wipeDrive(t, paths[1])
	b.SetDriveOffline(driveID(1), true)
	assertAll(t, b, payloads)

	if err := os.MkdirAll(paths[1], 0o755); err != nil {
		t.Fatal(err)
	}
	b.SetDriveOffline(driveID(1), false)
	if _, err := b.HealOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	// After heal, losing a different drive plus the restored one is still within 4+2?
	// Restored drive should hold shards again: take drive 1 offline in software only
	// after verifying files exist.
	found := false
	_ = filepath.Walk(paths[1], func(path string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() && filepath.Ext(path) == ".bin" {
			found = true
		}
		return nil
	})
	if !found {
		t.Fatal("heal did not restore shards on returned drive")
	}
	assertAll(t, b, payloads)
}

func TestChaosBitrotDetectedAndHealed(t *testing.T) {
	layout := erasure.Scheme2Plus1()
	b, paths := openLocalRS(t, "2+1", layout.Total())
	body := []byte("bitrot-payload-0123456789")
	if _, err := b.PutObject(t.Context(), "chaos", "rot", bytes.NewReader(body), int64(len(body)), "text/plain"); err != nil {
		t.Fatal(err)
	}
	// Flip a byte in the first shard file.
	var shardFile string
	_ = filepath.Walk(paths[0], func(path string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() && filepath.Base(path) == "shard-0.bin" {
			shardFile = path
		}
		return nil
	})
	if shardFile == "" {
		t.Fatal("shard-0.bin missing")
	}
	raw, err := os.ReadFile(shardFile)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0x5a
	if err := os.WriteFile(shardFile, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	assertObject(t, b, "rot", body)
	if _, err := b.HealOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertObject(t, b, "rot", body)
}

func TestChaosMultiNodeKillRecoverExpandRebalance(t *testing.T) {
	const scheme = "4+2"
	layout := erasure.Scheme4Plus2()
	cluster := startCluster(t, scheme, layout.Total())
	defer cluster.close()

	coord := cluster.nodes[0].backend
	payloads := putMany(t, coord, 10)

	// Kill parity-count nodes.
	cluster.kill(0, layout.ParityShards)
	assertAll(t, cluster.nodes[layout.ParityShards].backend, payloads)

	// Concurrent reads/writes while nodes are down.
	var wg sync.WaitGroup
	var payMu sync.Mutex
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body := []byte(fmt.Sprintf("during-failure-%d", i))
			key := fmt.Sprintf("live-%d", i)
			b := cluster.nodes[layout.ParityShards].backend
			if _, err := b.PutObject(context.Background(), "chaos", key, bytes.NewReader(body), int64(len(body)), "text/plain"); err != nil {
				t.Errorf("write during failure: %v", err)
				return
			}
			if err := assertObjectErr(b, key, body); err != nil {
				t.Errorf("read during failure: %v", err)
			}
			payMu.Lock()
			payloads[key] = body
			payMu.Unlock()
		}(i)
	}
	wg.Wait()

	cluster.revive(t, 0, layout.ParityShards)
	if _, err := cluster.nodes[layout.ParityShards].backend.HealOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertAll(t, cluster.nodes[0].backend, payloads)

	// Online expansion: add a second 4+2 set on new nodes.
	extra := startCluster(t, scheme, layout.Total())
	defer extra.close()
	var specs []string
	peerUpdate := map[string]string{}
	for _, n := range extra.nodes {
		specs = append(specs, fmt.Sprintf("%s:%s", n.id, n.path))
		peerUpdate[n.id] = n.srv.URL
	}
	for _, n := range cluster.nodes {
		n.backend.SetPeers(peerUpdate)
	}
	if err := cluster.nodes[0].backend.Expand(t.Context(), "set-1", specs); err != nil {
		t.Fatal(err)
	}
	// New writes may land on the new set; old objects stay readable.
	fresh := []byte("after-expand")
	if _, err := cluster.nodes[0].backend.PutObject(t.Context(), "chaos", "fresh", bytes.NewReader(fresh), int64(len(fresh)), "text/plain"); err != nil {
		t.Fatal(err)
	}
	assertAll(t, cluster.nodes[0].backend, payloads)
	assertObject(t, cluster.nodes[0].backend, "fresh", fresh)

	moved, err := cluster.nodes[0].backend.Rebalance(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if moved == 0 {
		t.Log("rebalance moved 0 objects; placement may have kept them on set-0")
	}
	assertAll(t, cluster.nodes[0].backend, payloads)
	assertObject(t, cluster.nodes[0].backend, "fresh", fresh)
}

func TestChaosBlackholePeersDegradedIOIsFast(t *testing.T) {
	const scheme = "4+2"
	layout := erasure.Scheme4Plus2()
	cluster := startCluster(t, scheme, layout.Total())
	defer cluster.close()

	coord := cluster.nodes[0].backend
	body := []byte("degraded-before-blackhole")
	if _, err := coord.PutObject(t.Context(), "chaos", "keep.txt", bytes.NewReader(body), int64(len(body)), "text/plain"); err != nil {
		t.Fatal(err)
	}

	cluster.blackhole(layout.Total()-layout.ParityShards, layout.ParityShards)

	start := time.Now()
	if err := assertObjectErr(coord, "keep.txt", body); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("degraded GET took %s, want under 3s", elapsed)
	}

	extra := []byte("degraded-write-blackhole")
	start = time.Now()
	if _, err := coord.PutObject(t.Context(), "chaos", "live.txt", bytes.NewReader(extra), int64(len(extra)), "text/plain"); err != nil {
		t.Fatalf("degraded PUT: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("degraded PUT took %s, want under 3s", elapsed)
	}
	if err := assertObjectErr(coord, "live.txt", extra); err != nil {
		t.Fatal(err)
	}
}

func TestChaosUnreachablePeersDegradedIOIsFast(t *testing.T) {
	const scheme = "4+2"
	layout := erasure.Scheme4Plus2()
	cluster := startCluster(t, scheme, layout.Total())
	defer cluster.close()

	coord := cluster.nodes[0].backend
	body := []byte("degraded-before-unreachable")
	if _, err := coord.PutObject(t.Context(), "chaos", "keep.txt", bytes.NewReader(body), int64(len(body)), "text/plain"); err != nil {
		t.Fatal(err)
	}

	dead := map[string]string{}
	for i := layout.Total() - layout.ParityShards; i < layout.Total(); i++ {
		cluster.nodes[i].srv.Close()
		cluster.nodes[i].srv = nil
		dead[cluster.nodes[i].id] = "http://127.0.0.1:1"
	}
	for _, n := range cluster.nodes {
		n.backend.SetPeers(dead)
	}

	start := time.Now()
	if err := assertObjectErr(coord, "keep.txt", body); err != nil {
		t.Fatal(err)
	}
	extra := []byte("degraded-write-unreachable")
	if _, err := coord.PutObject(t.Context(), "chaos", "live.txt", bytes.NewReader(extra), int64(len(extra)), "text/plain"); err != nil {
		t.Fatalf("degraded PUT: %v", err)
	}
	if err := assertObjectErr(coord, "live.txt", extra); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("degraded GET+PUT took %s, want under 3s", elapsed)
	}
}

func TestChaosHealClearsDegradedStatus(t *testing.T) {
	const scheme = "4+2"
	layout := erasure.Scheme4Plus2()
	cluster := startCluster(t, scheme, layout.Total())
	defer cluster.close()

	coord := cluster.nodes[0].backend
	payloads := putMany(t, coord, 4)

	cluster.kill(0, layout.ParityShards)
	live := cluster.nodes[layout.ParityShards].backend
	assertAll(t, live, payloads)
	extra := []byte("written-while-degraded")
	if _, err := live.PutObject(t.Context(), "chaos", "during.txt", bytes.NewReader(extra), int64(len(extra)), "text/plain"); err != nil {
		t.Fatalf("degraded write: %v", err)
	}
	if err := assertObjectErr(live, "during.txt", extra); err != nil {
		t.Fatal(err)
	}
	payloads["during.txt"] = extra

	cluster.revive(t, 0, layout.ParityShards)
	if _, err := live.HealOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertAll(t, cluster.nodes[0].backend, payloads)
	assertObject(t, cluster.nodes[0].backend, "during.txt", extra)

	st := cluster.nodes[0].backend.Status(t.Context())
	if st.DegradedObjects != 0 {
		t.Fatalf("degraded_objects=%d after heal, want 0", st.DegradedObjects)
	}
	if !st.Healthy {
		t.Fatalf("healthy=false after heal: %+v", st)
	}
	if st.Degraded {
		t.Fatalf("degraded=true after heal: %+v", st)
	}
}

func TestBackendQuorumWriteFailsWhenTooManyDrivesDown(t *testing.T) {
	layout := erasure.Scheme4Plus2()
	b, _ := openLocalRS(t, "4+2", layout.Total())
	for i := 0; i < layout.ParityShards+1; i++ {
		b.SetDriveOffline(driveID(i), true)
	}
	body := []byte("no-quorum")
	if _, err := b.PutObject(t.Context(), "chaos", "q", bytes.NewReader(body), int64(len(body)), "text/plain"); err == nil {
		t.Fatal("expected write quorum failure")
	}
}

type clusterNode struct {
	id      string
	path    string
	backend *erasure.Backend
	srv     *httptest.Server
}

type testCluster struct {
	nodes  []*clusterNode
	scheme string
}

var clusterSeq atomic.Int64

func startCluster(t *testing.T, scheme string, n int) *testCluster {
	t.Helper()
	c := &testCluster{scheme: scheme}
	peers := map[string]string{}
	paths := make([]string, n)
	ids := make([]string, n)
	specs := make([]string, n)
	cid := clusterSeq.Add(1)
	for i := 0; i < n; i++ {
		ids[i] = fmt.Sprintf("c%d-n%d", cid, i)
		paths[i] = t.TempDir()
		specs[i] = ids[i] + ":" + paths[i]
	}
	holders := make([]*atomic.Pointer[erasure.Backend], n)
	for i := 0; i < n; i++ {
		holders[i] = &atomic.Pointer[erasure.Backend]{}
		h := holders[i]
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-DataSafe-Erasure-Token") != "chaos-token" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			b := h.Load()
			if b == nil {
				http.Error(w, "starting", http.StatusServiceUnavailable)
				return
			}
			b.PeerHandler().ServeHTTP(w, r)
		}))
		peers[ids[i]] = srv.URL
		c.nodes = append(c.nodes, &clusterNode{id: ids[i], path: paths[i], srv: srv})
	}
	for i := 0; i < n; i++ {
		staging := t.TempDir()
		b, err := erasure.OpenBackend(erasure.Config{
			Paths:     specs,
			Layout:    scheme,
			Staging:   staging,
			NodeID:    ids[i],
			Peers:     clonePeers(peers),
			PeerToken: "chaos-token",
			PoolID:    "chaos",
			PoolFile:  filepath.Join(t.TempDir(), fmt.Sprintf("pool-%d.json", i)),
		})
		if err != nil {
			t.Fatal(err)
		}
		holders[i].Store(b)
		c.nodes[i].backend = b
	}
	for _, n := range c.nodes {
		n.backend.SetPeers(clonePeers(peers))
	}
	return c
}

func (c *testCluster) kill(start, count int) {
	for i := start; i < start+count && i < len(c.nodes); i++ {
		c.nodes[i].srv.Close()
		for _, n := range c.nodes {
			n.backend.SetDriveOffline(c.nodes[i].id, true)
		}
	}
}

func (c *testCluster) blackhole(start, count int) {
	for i := start; i < start+count && i < len(c.nodes); i++ {
		n := c.nodes[i]
		if n.srv != nil {
			n.srv.Close()
		}
		n.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		update := map[string]string{n.id: n.srv.URL}
		for _, other := range c.nodes {
			other.backend.SetPeers(update)
		}
	}
}

func (c *testCluster) revive(t *testing.T, start, count int) {
	t.Helper()
	for i := start; i < start+count && i < len(c.nodes); i++ {
		n := c.nodes[i]
		bb := n.backend
		n.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-DataSafe-Erasure-Token") != "chaos-token" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			bb.PeerHandler().ServeHTTP(w, r)
		}))
		update := map[string]string{n.id: n.srv.URL}
		for _, other := range c.nodes {
			other.backend.SetDriveOffline(n.id, false)
			other.backend.SetPeers(update)
		}
	}
}

func (c *testCluster) close() {
	for _, n := range c.nodes {
		if n.srv != nil {
			n.srv.Close()
		}
	}
}

func clonePeers(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func openLocalRS(t *testing.T, scheme string, n int) (*erasure.Backend, []string) {
	t.Helper()
	paths := make([]string, n)
	for i := range paths {
		paths[i] = t.TempDir()
	}
	b, err := erasure.OpenBackend(erasure.Config{
		Paths:    paths,
		Layout:   scheme,
		Staging:  t.TempDir(),
		PoolFile: filepath.Join(t.TempDir(), "pool.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return b, paths
}

func driveID(i int) string {
	return fmt.Sprintf("local-%d", i)
}

func wipeDrive(t *testing.T, path string) {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		_ = os.RemoveAll(filepath.Join(path, e.Name()))
	}
}

func putMany(t *testing.T, b *erasure.Backend, n int) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for i := 0; i < n; i++ {
		key := fmt.Sprintf("obj-%d", i)
		body := []byte(fmt.Sprintf("payload-%d-%s", i, bytes.Repeat([]byte("x"), 32+i)))
		if _, err := b.PutObject(t.Context(), "chaos", key, bytes.NewReader(body), int64(len(body)), "text/plain"); err != nil {
			t.Fatal(err)
		}
		out[key] = body
	}
	return out
}

func assertAll(t *testing.T, b *erasure.Backend, payloads map[string][]byte) {
	t.Helper()
	for key, body := range payloads {
		assertObject(t, b, key, body)
	}
}

func assertObject(t *testing.T, b *erasure.Backend, key string, want []byte) {
	t.Helper()
	if err := assertObjectErr(b, key, want); err != nil {
		t.Fatal(err)
	}
}

func assertObjectErr(b *erasure.Backend, key string, want []byte) error {
	rc, _, err := b.GetObject(context.Background(), "chaos", key)
	if err != nil {
		return fmt.Errorf("get %s: %w", key, err)
	}
	defer rc.Close()
	got, err := io.ReadAll(rc)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("get %s: payload mismatch", key)
	}
	return nil
}
