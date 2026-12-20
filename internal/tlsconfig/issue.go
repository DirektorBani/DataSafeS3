package tlsconfig

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/DirektorBani/datasafe/internal/cluster/pki"
)

func (m *Manager) ensureIssuedCert() error {
	if err := os.MkdirAll(m.cfg.CertDir, 0o700); err != nil {
		return err
	}
	certFile, keyFile := m.certPaths()
	need := true
	if certPEM, err := os.ReadFile(certFile); err == nil {
		if _, err := os.Stat(keyFile); err == nil && !pki.ServerCertNeedsRenewal(certPEM, m.cfg.RotateBefore) {
			need = false
		}
	}
	if !need {
		return nil
	}
	hosts := m.cfg.Hosts
	if m.cfg.Mode == ModeSelfSigned {
		return writeSelfSigned(certFile, keyFile, hosts, m.cfg.CertTTL)
	}
	if m.pki == nil {
		m.pki = pki.NewManager(m.cfg.InternalCADir)
	}
	if _, _, _, err := m.pki.WriteServerCertificate(m.cfg.CertDir, hosts, m.cfg.CertTTL); err != nil {
		return err
	}
	// Honour explicit cert/key paths by copying if they differ from the default names.
	defCert, defKey := pki.DefaultServerCertPaths(m.cfg.CertDir)
	if certFile != defCert {
		if err := copyFile(defCert, certFile, 0o644); err != nil {
			return err
		}
	}
	if keyFile != defKey {
		if err := copyFile(defKey, keyFile, 0o600); err != nil {
			return err
		}
	}
	m.logger.Info("tls internal CA issued server certificate", "cert", certFile, "ca_dir", m.cfg.InternalCADir)
	return nil
}

func (m *Manager) rotateLoop(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			certFile, _ := m.certPaths()
			pemBytes, err := os.ReadFile(certFile)
			if err != nil || pki.ServerCertNeedsRenewal(pemBytes, m.cfg.RotateBefore) {
				if err := m.ensureIssuedCert(); err != nil {
					m.logger.Error("tls rotate", "err", err)
					continue
				}
				if err := m.Reload(); err != nil {
					m.logger.Error("tls rotate reload", "err", err)
				}
			}
		}
	}
}

func writeSelfSigned(certFile, keyFile string, hosts []string, ttl time.Duration) error {
	certPEM, keyPEM, err := GenerateSelfSigned(hosts, ttl)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(certFile), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(certFile, certPEM, 0o644); err != nil {
		return err
	}
	return os.WriteFile(keyFile, keyPEM, 0o600)
}

// GenerateSelfSigned creates a PEM certificate and key for the given hosts.
func GenerateSelfSigned(hosts []string, ttl time.Duration) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	if ttl <= 0 {
		ttl = 90 * 24 * time.Hour
	}
	dns, ips := splitHostList(hosts)
	cn := "datasafe-storage"
	if len(dns) > 0 {
		cn = dns[0]
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"DataSafeS3"},
			CommonName:   cn,
		},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(ttl),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dns,
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), nil
}

func splitHostList(hosts []string) ([]string, []net.IP) {
	var dns []string
	var ips []net.IP
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			ips = append(ips, ip)
			continue
		}
		if h != "" {
			dns = append(dns, h)
		}
	}
	if len(dns) == 0 && len(ips) == 0 {
		dns = []string{"localhost"}
		ips = []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	}
	return dns, ips
}

func copyFile(src, dst string, mode os.FileMode) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	return os.WriteFile(dst, b, mode)
}

// WritePEMFiles writes cert and key with production permissions.
func WritePEMFiles(certFile, keyFile string, certPEM, keyPEM []byte) error {
	if err := os.MkdirAll(filepath.Dir(certFile), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(certFile, certPEM, 0o644); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(keyFile), 0o700); err != nil {
		return err
	}
	return os.WriteFile(keyFile, keyPEM, 0o600)
}

// ValidatePEMFiles checks that the pair loads, the key is not world-readable,
// and SANs cover required hosts.
func ValidatePEMFiles(certFile, keyFile string, hosts []string) error {
	pair, err := tlsLoad(certFile, keyFile)
	if err != nil {
		return err
	}
	st, err := os.Stat(keyFile)
	if err != nil {
		return err
	}
	if st.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("private key %s permissions %o are too open; want 0600", keyFile, st.Mode().Perm())
	}
	leaf, err := x509.ParseCertificate(pair)
	if err != nil {
		return err
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return fmt.Errorf("certificate is not valid at current time (notBefore=%s notAfter=%s)", leaf.NotBefore.Format(time.RFC3339), leaf.NotAfter.Format(time.RFC3339))
	}
	for _, h := range hosts {
		if err := leaf.VerifyHostname(h); err != nil {
			return fmt.Errorf("SAN check for %s: %w", h, err)
		}
	}
	return nil
}

func tlsLoad(certFile, keyFile string) ([]byte, error) {
	pair, err := os.ReadFile(certFile)
	if err != nil {
		return nil, err
	}
	cert, err := pki.ParseCertificatePEM(pair)
	if err != nil {
		return nil, err
	}
	if _, err := os.ReadFile(keyFile); err != nil {
		return nil, err
	}
	if _, err := tls.LoadX509KeyPair(certFile, keyFile); err != nil {
		return nil, err
	}
	return cert.Raw, nil
}
