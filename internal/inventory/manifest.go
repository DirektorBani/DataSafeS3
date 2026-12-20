package inventory

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// Manifest is the S3 Inventory manifest.json document.
type Manifest struct {
	SourceBucket      string         `json:"sourceBucket"`
	DestinationBucket string         `json:"destinationBucket"`
	Version           string         `json:"version"`
	CreationTimestamp string         `json:"creationTimestamp"`
	FileFormat        string         `json:"fileFormat"`
	FileSchema        string         `json:"fileSchema"`
	Files             []ManifestFile `json:"files"`
}

// ManifestFile is one data file listed in the manifest.
type ManifestFile struct {
	Key         string `json:"key"`
	Size        int64  `json:"size"`
	MD5Checksum string `json:"MD5checksum"`
}

const inventorySchema = "Bucket, Key, VersionId, IsLatest, IsDeleteMarker, Size, LastModifiedDate, ETag, StorageClass"

// BuildManifest returns manifest.json bytes and the MD5 checksum hex.
func BuildManifest(src, dest, format, dataKey string, data []byte, now time.Time) ([]byte, string, error) {
	sum := md5.Sum(data)
	m := Manifest{
		SourceBucket:      src,
		DestinationBucket: dest,
		Version:           "2016-11-30",
		CreationTimestamp: fmt.Sprintf("%d", now.UTC().UnixMilli()),
		FileFormat:        NormalizeFormat(format),
		FileSchema:        inventorySchema,
		Files: []ManifestFile{{
			Key:         dataKey,
			Size:        int64(len(data)),
			MD5Checksum: hex.EncodeToString(sum[:]),
		}},
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, "", err
	}
	ms := md5.Sum(raw)
	return raw, hex.EncodeToString(ms[:]), nil
}
