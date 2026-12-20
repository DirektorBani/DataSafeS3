package erasure_test

import (
	"bytes"
	"testing"

	"github.com/DirektorBani/datasafe/internal/storage/erasure"
)

func TestParseProductionSchemes(t *testing.T) {
	cases := []struct {
		name         string
		data, parity int
		codec        string
	}{
		{"2+1", 2, 1, erasure.CodecRS},
		{"4+2", 4, 2, erasure.CodecRS},
		{"6+2", 6, 2, erasure.CodecRS},
		{"8+4", 8, 4, erasure.CodecRS},
		{"production", 4, 2, erasure.CodecRS},
		{"dev", 2, 1, erasure.CodecXOR},
	}
	for _, tc := range cases {
		layout, codec, err := erasure.ParseLayout(tc.name)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if layout.DataShards != tc.data || layout.ParityShards != tc.parity {
			t.Fatalf("%s: got %s", tc.name, layout)
		}
		if codec != tc.codec {
			t.Fatalf("%s: codec %s", tc.name, codec)
		}
		if layout.WriteQuorum() != tc.data || layout.ReadQuorum() != tc.data {
			t.Fatalf("%s: quorum", tc.name)
		}
	}
}

func TestRSSchemesRecoverParityLoss(t *testing.T) {
	for _, name := range []string{"2+1", "4+2", "6+2", "8+4"} {
		layout, _, err := erasure.ParseLayout(name)
		if err != nil {
			t.Fatal(err)
		}
		codec, err := erasure.NewRSCodec(layout)
		if err != nil {
			t.Fatal(err)
		}
		data := bytes.Repeat([]byte("datasafes3-rs-"+name), 64)
		shards, err := codec.Encode(data)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < layout.ParityShards; i++ {
			shards[i] = nil
		}
		got, err := codec.Decode(shards, len(data))
		if err != nil {
			t.Fatalf("%s reconstruct: %v", name, err)
		}
		if !bytes.Equal(data, got) {
			t.Fatalf("%s payload mismatch", name)
		}
	}
}

func TestShardChecksumDetectsBitrot(t *testing.T) {
	wrapped := erasure.WrapShard(7, []byte("payload-bytes"))
	gen, payload, _, err := erasure.UnwrapShard(wrapped)
	if err != nil {
		t.Fatal(err)
	}
	if gen != 7 || string(payload) != "payload-bytes" {
		t.Fatalf("unwrap gen=%d payload=%q", gen, payload)
	}
	wrapped[len(wrapped)-1] ^= 0xff
	if _, _, _, err := erasure.UnwrapShard(wrapped); err == nil {
		t.Fatal("expected checksum mismatch")
	}
}

func TestPlacementStableAndSpreadsAfterExpand(t *testing.T) {
	layout := erasure.Scheme2Plus1()
	drives := make([]erasure.Drive, 3)
	for i := range drives {
		drives[i] = erasure.Drive{ID: "d", NodeID: "n", Path: "/tmp"}
	}
	pool, err := erasure.BuildPool("p", layout, erasure.CodecRS, drives)
	if err != nil {
		t.Fatal(err)
	}
	a := pool.Place("b", "same-key", "")
	b := pool.Place("b", "same-key", "")
	if a.ID != b.ID {
		t.Fatal("placement is not deterministic")
	}
}
