package integrity

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

const ReportVersion = 1

// ObjectResult is one object (or version) in a verification manifest.
type ObjectResult struct {
	Key               string `json:"key"`
	VersionID         string `json:"version_id,omitempty"`
	Size              int64  `json:"size"`
	ETag              string `json:"etag,omitempty"`
	ChecksumSHA256    string `json:"checksum_sha256,omitempty"`
	ChecksumCRC64NVME string `json:"checksum_crc64nvme,omitempty"`
	ComputedSHA256    string `json:"computed_sha256,omitempty"`
	Status            string `json:"status"`
	LegacyETag        bool   `json:"legacy_etag,omitempty"`
	Detail            string `json:"detail,omitempty"`
}

// Summary counts verification outcomes.
type Summary struct {
	Objects     int   `json:"objects"`
	OK          int   `json:"ok"`
	Repaired    int   `json:"repaired"`
	Corrupt     int   `json:"corrupt"`
	Quarantined int   `json:"quarantined"`
	Missing     int   `json:"missing"`
	Bytes       int64 `json:"bytes"`
}

// Manifest is the signed body of a bucket verification report.
type Manifest struct {
	Version     int            `json:"version"`
	Bucket      string         `json:"bucket"`
	StorageKey  string         `json:"storage_key,omitempty"`
	GeneratedAt time.Time      `json:"generated_at"`
	NodeID      string         `json:"node_id,omitempty"`
	Algorithm   string         `json:"algorithm"`
	Objects     []ObjectResult `json:"objects"`
	Summary     Summary        `json:"summary"`
}

// SignedReport is the auditor-facing JSON document.
type SignedReport struct {
	Manifest  Manifest `json:"manifest"`
	Signature string   `json:"signature"`
	KeyID     string   `json:"key_id"`
}

func canonicalManifest(m Manifest) ([]byte, error) {
	return json.Marshal(m)
}

// SignReport HMAC-SHA256 signs the canonical manifest JSON.
func SignReport(secret string, m Manifest) (SignedReport, error) {
	if secret == "" {
		return SignedReport{}, fmt.Errorf("integrity: signing secret is empty")
	}
	if m.Version == 0 {
		m.Version = ReportVersion
	}
	if m.Algorithm == "" {
		m.Algorithm = "HMAC-SHA256"
	}
	if m.GeneratedAt.IsZero() {
		m.GeneratedAt = time.Now().UTC()
	}
	raw, err := canonicalManifest(m)
	if err != nil {
		return SignedReport{}, err
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(raw)
	return SignedReport{
		Manifest:  m,
		Signature: hex.EncodeToString(mac.Sum(nil)),
		KeyID:     "storage-jwt",
	}, nil
}

// VerifyReport checks the HMAC of a signed report.
func VerifyReport(secret string, r SignedReport) error {
	if secret == "" {
		return fmt.Errorf("integrity: signing secret is empty")
	}
	raw, err := canonicalManifest(r.Manifest)
	if err != nil {
		return err
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(raw)
	want := mac.Sum(nil)
	got, err := hex.DecodeString(r.Signature)
	if err != nil {
		return fmt.Errorf("integrity: invalid signature encoding")
	}
	if !hmac.Equal(want, got) {
		return fmt.Errorf("integrity: signature mismatch")
	}
	return nil
}
