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

	matches, err := filepath.Glob(filepath.Join(paths[0], "buck", "obj", "shard-0*.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) == 0 {
		t.Fatal("expected a shard-0 file")
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0xff
	if err := os.WriteFile(matches[0], raw, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := b.HealCorruptObject("buck", "obj", "", sums.SHA256, sums.CRC64NVME, etag); err != nil {
		t.Fatal(err)
	}
	rc, _, err := b.GetObject(nil, "buck", "obj")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, payload) {
		t.Fatalf("healed %q", got)
	}
}
