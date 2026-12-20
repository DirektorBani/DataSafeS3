package audit

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"
)

func testSigner(t *testing.T) *Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := SignerFromPrivate(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func sealN(n int) []Record {
	var prev string
	out := make([]Record, 0, n)
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for i := 1; i <= n; i++ {
		rec := Record{
			ID:           "id-" + itoa(i),
			Seq:          int64(i),
			Timestamp:    base.Add(time.Duration(i) * time.Second),
			User:         "alice",
			Action:       "login",
			ResourceType: "session",
			ResourceName: "alice",
			IPAddress:    "127.0.0.1",
		}
		Seal(&rec, prev)
		prev = rec.Hash
		out = append(out, rec)
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestHashChainContinuity(t *testing.T) {
	recs := sealN(5)
	res := VerifyChain(recs, nil, nil)
	if !res.OK {
		t.Fatalf("expected ok, findings=%+v", res.Findings)
	}
	if recs[0].PrevHash != GenesisHash {
		t.Fatalf("genesis prev %s", recs[0].PrevHash)
	}
	if recs[1].PrevHash != recs[0].Hash {
		t.Fatal("link broken")
	}
}

func TestCanonicalRecordSurvivesPostgresMicrosecondTruncation(t *testing.T) {
	base := time.Date(2026, 12, 20, 15, 4, 5, 123456789, time.UTC)
	var prev string
	recs := make([]Record, 0, 3)
	for i := 1; i <= 3; i++ {
		rec := Record{
			ID:           "pg-" + itoa(i),
			Seq:          int64(i),
			Timestamp:    base.Add(time.Duration(i) * time.Nanosecond),
			User:         "alice",
			Action:       "login",
			ResourceType: "session",
			ResourceName: "alice",
			IPAddress:    "127.0.0.1",
		}
		Seal(&rec, prev)
		prev = rec.Hash
		recs = append(recs, rec)
	}
	// PostgreSQL TIMESTAMPTZ keeps microseconds and drops the remaining nanoseconds.
	for i := range recs {
		recs[i].Timestamp = recs[i].Timestamp.UTC().Truncate(time.Microsecond)
	}
	res := VerifyChain(recs, nil, nil)
	if !res.OK {
		t.Fatalf("expected ok after microsecond reload, findings=%+v", res.Findings)
	}
	if len(res.Findings) != 0 {
		t.Fatalf("findings=%+v", res.Findings)
	}
}

func TestDetectModification(t *testing.T) {
	recs := sealN(4)
	recs[2].Action = "logout"
	res := VerifyChain(recs, nil, nil)
	if res.OK {
		t.Fatal("expected modification to fail")
	}
	found := false
	for _, f := range res.Findings {
		if f.Kind == "modification" {
			found = true
		}
	}
	if !found {
		t.Fatalf("findings %+v", res.Findings)
	}
}

func TestDetectDeletion(t *testing.T) {
	recs := sealN(5)
	recs = append(recs[:2], recs[3:]...)
	res := VerifyChain(recs, nil, nil)
	if res.OK {
		t.Fatal("expected deletion to fail")
	}
	found := false
	for _, f := range res.Findings {
		if f.Kind == "deletion" {
			found = true
		}
	}
	if !found {
		t.Fatalf("findings %+v", res.Findings)
	}
}

func TestDetectInsertion(t *testing.T) {
	recs := sealN(3)
	extra := recs[1]
	extra.ID = "forged"
	recs = append(recs, extra)
	res := VerifyChain(recs, nil, nil)
	if res.OK {
		t.Fatal("expected insertion to fail")
	}
}

func TestCheckpointSurvivesPostgresMicrosecondTruncation(t *testing.T) {
	signer := testSigner(t)
	recs := sealN(3)
	cp := Checkpoint{
		ID:          "cp-pg",
		Seq:         recs[2].Seq,
		LastHash:    recs[2].Hash,
		RecordCount: 3,
		CreatedAt:   time.Date(2026, 12, 20, 15, 4, 5, 123456789, time.UTC),
	}
	if err := SealCheckpoint(&cp, signer); err != nil {
		t.Fatal(err)
	}
	// PostgreSQL TIMESTAMPTZ keeps microseconds and drops the remaining nanoseconds.
	cp.CreatedAt = cp.CreatedAt.UTC().Truncate(time.Microsecond)
	res := VerifyChain(recs, []Checkpoint{cp}, signer.PublicKey())
	if !res.OK {
		t.Fatalf("expected ok after microsecond reload, findings=%+v", res.Findings)
	}
	if len(res.Findings) != 0 {
		t.Fatalf("findings=%+v", res.Findings)
	}
	if err := VerifySignature(signer.PublicKey(), CanonicalCheckpoint(cp), cp.Signature); err != nil {
		t.Fatalf("signature mismatch after truncation: %v", err)
	}
}

func TestCheckpointSignatureAndPurgeAnchor(t *testing.T) {
	signer := testSigner(t)
	recs := sealN(6)
	cp := Checkpoint{
		ID:          "cp-1",
		Seq:         recs[2].Seq,
		LastHash:    recs[2].Hash,
		RecordCount: 3,
		CreatedAt:   time.Now().UTC(),
	}
	if err := SealCheckpoint(&cp, signer); err != nil {
		t.Fatal(err)
	}
	res := VerifyChain(recs, []Checkpoint{cp}, signer.PublicKey())
	if !res.OK {
		t.Fatalf("full chain %+v", res.Findings)
	}

	remain := recs[3:]
	res = VerifyChain(remain, []Checkpoint{cp}, signer.PublicKey())
	if !res.OK {
		t.Fatalf("purged prefix should verify with checkpoint: %+v", res.Findings)
	}

	res = VerifyChain(remain, nil, signer.PublicKey())
	if res.OK {
		t.Fatal("purged prefix without checkpoint must fail")
	}

	cp.Signature = signer.Sign([]byte("tampered"))
	res = VerifyChain(recs, []Checkpoint{cp}, signer.PublicKey())
	if res.OK {
		t.Fatal("bad checkpoint signature must fail")
	}
}

func TestEvidencePackSignature(t *testing.T) {
	signer := testSigner(t)
	zipBytes, manifest, err := BuildEvidencePack(PackFiles{
		ActivityJSON:      []byte(`{"events":[]}`),
		CheckpointsJSON:   []byte(`{"checkpoints":[]}`),
		InventoryCSV:      []byte("bucket,key\n"),
		RetentionJSON:     []byte(`{"buckets":[]}`),
		SBOMReferenceJSON: []byte(`{"sbom":"gitverse"}`),
		Readme:            []byte("evidence pack\n"),
	}, signer)
	if err != nil {
		t.Fatal(err)
	}
	got, err := VerifyEvidencePack(zipBytes, signer.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	if got.Signature != manifest.Signature {
		t.Fatal("signature mismatch")
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) < 8 {
		t.Fatalf("files %d", len(zr.File))
	}

	tampered := append([]byte(nil), zipBytes...)
	// Flip a byte in the zip payload; verification must fail.
	tampered[len(tampered)/2] ^= 0xff
	if _, err := VerifyEvidencePack(tampered, signer.PublicKey()); err == nil {
		// Some flips may land in unused zip structure; mutate activity via rebuild.
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, f := range zr.File {
			w, _ := zw.Create(f.Name)
			rc, _ := f.Open()
			body := make([]byte, f.UncompressedSize64)
			_, _ = rc.Read(body)
			_ = rc.Close()
			if f.Name == "audit/activity.json" {
				body = []byte(`{"events":[{"id":"forged"}]}`)
			}
			_, _ = w.Write(body)
		}
		_ = zw.Close()
		if _, err := VerifyEvidencePack(buf.Bytes(), signer.PublicKey()); err == nil {
			t.Fatal("tampered pack must fail verification")
		}
	}

	raw, _ := json.Marshal(manifest)
	if !bytes.Contains(raw, []byte("public_key")) {
		t.Fatal("manifest missing public key")
	}
}

func TestLoadOrCreateSigner(t *testing.T) {
	dir := t.TempDir()
	a, err := LoadOrCreateSigner(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadOrCreateSigner(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a.PublicKeyHex() != b.PublicKeyHex() {
		t.Fatal("signer was not persisted")
	}
}
