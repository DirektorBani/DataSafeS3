package erasure_test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/DirektorBani/datasafe/internal/integrity"
	"github.com/DirektorBani/datasafe/internal/storage/erasure"
)

func TestHealCorruptShard(t *testing.T) {
	dir := t.TempDir()
	paths := []string{
		filepath.Join(dir, "d0"),
		filepath.Join(dir, "d1"),
		filepath.Join(dir, "p0"),
	}
	b, err := erasure.OpenBackend(erasure.Config{Paths: paths, Layout: "dev", Staging: filepath.Join(dir, "staging")})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("erasure-bitrot-payload-0123456789")
	etag, err := b.PutObject(nil, "buck", "obj", bytes.NewReader(payload), int64(len(payload)), "application/octet-stream")
	if err != nil {
		t.Fatal(err)
	}
	sums := integrity.HashBytes(payload)

	shard := filepath.Join(paths[0], "buck", "obj", "shard-0.bin")
	raw, err := os.ReadFile(shard)
	if err != nil {
		t.Fatal(err)
	}
	raw[0] ^= 0xff
	if err := os.WriteFile(shard, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	rc, _, err := b.GetObject(nil, "buck", "obj")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if integrity.Match(integrity.HashBytes(got), sums.SHA256, sums.CRC64NVME, etag) {
		t.Fatal("corrupt shard should change reconstructed bytes")
	}

	if err := b.HealCorruptObject("buck", "obj", "", sums.SHA256, sums.CRC64NVME, etag); err != nil {
		t.Fatal(err)
	}
	rc, _, err = b.GetObject(nil, "buck", "obj")
	if err != nil {
		t.Fatal(err)
	}
	got, _ = io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, payload) {
		t.Fatalf("healed %q", got)
	}
}
