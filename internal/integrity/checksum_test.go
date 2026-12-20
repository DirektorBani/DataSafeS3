package integrity

import (
	"bytes"
	"testing"
)

func TestHashAndMatchSHA256(t *testing.T) {
	payload := []byte("datasafe-bitrot")
	sums := HashBytes(payload)
	if sums.SHA256 == "" || sums.CRC64NVME == "" || sums.MD5 == "" {
		t.Fatalf("empty sums: %+v", sums)
	}
	if !Match(sums, sums.SHA256, sums.CRC64NVME, `"`+sums.MD5+`"`) {
		t.Fatal("expected match")
	}
	bad := HashBytes([]byte("datasafe-bitroT"))
	if Match(bad, sums.SHA256, sums.CRC64NVME, `"`+sums.MD5+`"`) {
		t.Fatal("corrupt payload must not match")
	}
}

func TestMatchLegacyETag(t *testing.T) {
	sums := HashBytes([]byte("legacy"))
	if !Match(sums, "", "", sums.MD5) {
		t.Fatal("legacy etag should match")
	}
	if Match(sums, "", "", "deadbeef") {
		t.Fatal("wrong etag")
	}
	if !UsedLegacyETag("") {
		t.Fatal("expected legacy")
	}
}

func TestHashReaderEmpty(t *testing.T) {
	sums, err := HashReader(bytes.NewReader(nil))
	if err != nil {
		t.Fatal(err)
	}
	if sums.Size != 0 || sums.SHA256 == "" {
		t.Fatalf("%+v", sums)
	}
}
