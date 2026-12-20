package audit

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"time"
)

const (
	ManifestName  = "manifest.json"
	SignatureName = "manifest.sig"
)

// FileDigest is one archive member listed in the signed manifest.
type FileDigest struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Manifest is the signed inventory of every file in an evidence pack.
type Manifest struct {
	Product   string       `json:"product"`
	CreatedAt time.Time    `json:"created_at"`
	PublicKey string       `json:"public_key"`
	Files     []FileDigest `json:"files"`
	Signature string       `json:"signature,omitempty"`
}

// PackFiles is the content assembled into a signed evidence zip.
type PackFiles struct {
	ActivityJSON      []byte
	CheckpointsJSON   []byte
	InventoryCSV      []byte
	RetentionJSON     []byte
	SBOMReferenceJSON []byte
	Readme            []byte
}

// CanonicalManifest is the byte sequence signed for a pack manifest.
// Signature is excluded.
func CanonicalManifest(m Manifest) []byte {
	files := append([]FileDigest(nil), m.Files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	var b strings.Builder
	fmt.Fprintf(&b, "v1\nproduct=%s\ncreated_at=%s\npublic_key=%s\n",
		m.Product, m.CreatedAt.UTC().Format(time.RFC3339Nano), m.PublicKey)
	for _, f := range files {
		fmt.Fprintf(&b, "file=%s sha256=%s size=%d\n", f.Path, f.SHA256, f.Size)
	}
	return []byte(b.String())
}

// BuildEvidencePack writes a zip with the required members and a signed manifest.
func BuildEvidencePack(files PackFiles, signer *Signer) ([]byte, Manifest, error) {
	if signer == nil {
		return nil, Manifest{}, fmt.Errorf("signer is nil")
	}
	members := []struct {
		name string
		body []byte
	}{
		{"audit/activity.json", files.ActivityJSON},
		{"audit/checkpoints.json", files.CheckpointsJSON},
		{"inventory/snapshot.csv", files.InventoryCSV},
		{"lock/retention.json", files.RetentionJSON},
		{"sbom/reference.json", files.SBOMReferenceJSON},
		{"README.txt", files.Readme},
	}
	for i := range members {
		if members[i].body == nil {
			members[i].body = []byte{}
		}
	}

	manifest := Manifest{
		Product:   "DataSafeS3",
		CreatedAt: time.Now().UTC(),
		PublicKey: signer.PublicKeyHex(),
	}
	for _, m := range members {
		manifest.Files = append(manifest.Files, FileDigest{
			Path:   m.name,
			SHA256: HashBytes(m.body),
			Size:   int64(len(m.body)),
		})
	}
	manifest.Signature = signer.Sign(CanonicalManifest(manifest))
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, Manifest{}, err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name string, body []byte) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(body)
		return err
	}
	for _, m := range members {
		if err := write(m.name, m.body); err != nil {
			_ = zw.Close()
			return nil, Manifest{}, err
		}
	}
	if err := write(ManifestName, manifestJSON); err != nil {
		_ = zw.Close()
		return nil, Manifest{}, err
	}
	if err := write(SignatureName, []byte(manifest.Signature+"\n")); err != nil {
		_ = zw.Close()
		return nil, Manifest{}, err
	}
	if err := zw.Close(); err != nil {
		return nil, Manifest{}, err
	}
	return buf.Bytes(), manifest, nil
}

// VerifyEvidencePack checks the zip signature and every listed file digest.
func VerifyEvidencePack(zipBytes []byte, pub ed25519.PublicKey) (Manifest, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return Manifest{}, err
	}
	byName := map[string]*zip.File{}
	for _, f := range zr.File {
		byName[path.Clean(f.Name)] = f
	}
	mf, ok := byName[ManifestName]
	if !ok {
		return Manifest{}, fmt.Errorf("missing %s", ManifestName)
	}
	raw, err := readZipFile(mf)
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Manifest{}, err
	}
	if pub == nil && manifest.PublicKey != "" {
		parsed, err := ParsePublicKeyHex(manifest.PublicKey)
		if err != nil {
			return Manifest{}, err
		}
		pub = parsed
	}
	if err := VerifySignature(pub, CanonicalManifest(manifest), manifest.Signature); err != nil {
		return Manifest{}, fmt.Errorf("manifest signature: %w", err)
	}
	if sigFile, ok := byName[SignatureName]; ok {
		sigBody, err := readZipFile(sigFile)
		if err != nil {
			return Manifest{}, err
		}
		if strings.TrimSpace(string(sigBody)) != manifest.Signature {
			return Manifest{}, fmt.Errorf("manifest.sig does not match manifest signature")
		}
	}
	for _, dig := range manifest.Files {
		f, ok := byName[dig.Path]
		if !ok {
			return Manifest{}, fmt.Errorf("missing packed file %s", dig.Path)
		}
		body, err := readZipFile(f)
		if err != nil {
			return Manifest{}, err
		}
		if int64(len(body)) != dig.Size {
			return Manifest{}, fmt.Errorf("%s size %d, manifest %d", dig.Path, len(body), dig.Size)
		}
		if HashBytes(body) != dig.SHA256 {
			return Manifest{}, fmt.Errorf("%s hash mismatch", dig.Path)
		}
	}
	return manifest, nil
}

func readZipFile(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}
