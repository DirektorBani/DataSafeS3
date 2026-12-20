package audit

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

const signingKeyFile = "audit-signing.ed25519"

// Signer holds the Ed25519 key used for checkpoints and evidence-pack manifests.
type Signer struct {
	priv ed25519.PrivateKey
	pub  ed25519.PublicKey
}

// LoadOrCreateSigner reads dataDir/audit-signing.ed25519 or creates it (0600).
func LoadOrCreateSigner(dataDir string) (*Signer, error) {
	if dataDir == "" {
		dataDir = "./data"
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, signingKeyFile)
	raw, err := os.ReadFile(path)
	if err == nil {
		return signerFromBytes(raw)
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, priv, 0o600); err != nil {
		return nil, err
	}
	return signerFromBytes(priv)
}

// SignerFromPrivate builds a signer from a raw Ed25519 private key.
func SignerFromPrivate(priv ed25519.PrivateKey) (*Signer, error) {
	return signerFromBytes(priv)
}

func signerFromBytes(raw []byte) (*Signer, error) {
	switch len(raw) {
	case ed25519.PrivateKeySize:
		priv := ed25519.PrivateKey(append([]byte(nil), raw...))
		return &Signer{priv: priv, pub: priv.Public().(ed25519.PublicKey)}, nil
	case ed25519.SeedSize:
		priv := ed25519.NewKeyFromSeed(raw)
		return &Signer{priv: priv, pub: priv.Public().(ed25519.PublicKey)}, nil
	default:
		return nil, fmt.Errorf("audit signing key has unexpected length %d", len(raw))
	}
}

// PublicKeyHex is the hex-encoded Ed25519 public key.
func (s *Signer) PublicKeyHex() string {
	if s == nil {
		return ""
	}
	return hex.EncodeToString(s.pub)
}

// PublicKey returns a copy of the public key.
func (s *Signer) PublicKey() ed25519.PublicKey {
	if s == nil {
		return nil
	}
	return append(ed25519.PublicKey(nil), s.pub...)
}

// Sign returns a base64 Ed25519 signature over msg.
func (s *Signer) Sign(msg []byte) string {
	if s == nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(ed25519.Sign(s.priv, msg))
}

// ParsePublicKeyHex decodes a hex Ed25519 public key.
func ParsePublicKeyHex(h string) (ed25519.PublicKey, error) {
	raw, err := hex.DecodeString(h)
	if err != nil {
		return nil, err
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key length %d, want %d", len(raw), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}

// VerifySignature checks a base64 Ed25519 signature.
func VerifySignature(pub ed25519.PublicKey, msg []byte, sigB64 string) error {
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return fmt.Errorf("signature encoding: %w", err)
	}
	if len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("public key length %d", len(pub))
	}
	if !ed25519.Verify(pub, msg, sig) {
		return fmt.Errorf("signature mismatch")
	}
	return nil
}
