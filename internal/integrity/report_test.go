package integrity

import (
	"testing"
	"time"
)

func TestSignAndVerifyReport(t *testing.T) {
	m := Manifest{
		Bucket:      "audit",
		GeneratedAt: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC),
		Objects: []ObjectResult{{
			Key: "a.txt", Status: StatusOK, ChecksumSHA256: "abc",
		}},
		Summary: Summary{Objects: 1, OK: 1},
	}
	signed, err := SignReport("test-secret", m)
	if err != nil {
		t.Fatal(err)
	}
	if signed.Signature == "" {
		t.Fatal("missing signature")
	}
	if err := VerifyReport("test-secret", signed); err != nil {
		t.Fatal(err)
	}
	signed.Manifest.Summary.OK = 0
	if err := VerifyReport("test-secret", signed); err == nil {
		t.Fatal("tampered manifest must fail")
	}
}

func TestVerifyReportWrongKey(t *testing.T) {
	signed, err := SignReport("key-a", Manifest{Bucket: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyReport("key-b", signed); err == nil {
		t.Fatal("wrong key must fail")
	}
}
