package integrity

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"hash"
	"hash/crc64"
	"io"
	"strings"
)

// crc64NVMEPoly is the reflected AWS CRC64NVME polynomial.
const crc64NVMEPoly = 0x9A6C9329AC4BC9B5

var crc64NVMETable = crc64.MakeTable(crc64NVMEPoly)

// Sums holds checksums of stored object bytes (ciphertext when the object is sealed).
type Sums struct {
	SHA256    string
	CRC64NVME string
	MD5       string
	Size      int64
}

// HashReader streams r and returns SHA-256 (hex), CRC64NVME (base64), and MD5 (hex).
func HashReader(r io.Reader) (Sums, error) {
	sha := sha256.New()
	crc := crc64.New(crc64NVMETable)
	md := md5.New()
	n, err := io.Copy(io.MultiWriter(sha, crc, md), r)
	if err != nil {
		return Sums{}, err
	}
	return sumsFrom(sha, crc, md, n), nil
}

func sumsFrom(sha hash.Hash, crc hash.Hash64, md hash.Hash, n int64) Sums {
	crcBytes := crc.Sum(nil)
	return Sums{
		SHA256:    hex.EncodeToString(sha.Sum(nil)),
		CRC64NVME: base64.StdEncoding.EncodeToString(crcBytes),
		MD5:       hex.EncodeToString(md.Sum(nil)),
		Size:      n,
	}
}

// HashBytes hashes an in-memory payload.
func HashBytes(b []byte) Sums {
	s, _ := HashReader(strings.NewReader(string(b)))
	return s
}

func normalizeETag(etag string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(etag), `"`))
}

// Match reports whether stored bytes agree with recorded checksums.
// SHA-256 is authoritative when present. CRC64NVME is checked when present.
// Legacy objects without SHA-256 fall back to the metadata ETag (MD5 of stored bytes).
func Match(got Sums, sha256hex, crc64nvme, etag string) bool {
	if sha256hex != "" {
		if !strings.EqualFold(got.SHA256, sha256hex) {
			return false
		}
		if crc64nvme != "" && got.CRC64NVME != crc64nvme {
			return false
		}
		return true
	}
	if crc64nvme != "" && got.CRC64NVME != crc64nvme {
		return false
	}
	want := normalizeETag(etag)
	if want == "" {
		return false
	}
	return got.MD5 == want
}

// UsedLegacyETag reports that verification fell back to MD5 because SHA-256 was not stored.
func UsedLegacyETag(sha256hex string) bool {
	return strings.TrimSpace(sha256hex) == ""
}
