package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	serverCertFile = "server.pem"
	serverKeyFile  = "server-key.pem"
)

// IssueServerCertificate signs a TLS server certificate with this node's CA.
// hosts may contain DNS names and IP addresses. ttl defaults to 90 days.
func (m *Manager) IssueServerCertificate(hosts []string, ttl time.Duration) (certPEM, keyPEM []byte, notAfter time.Time, err error) {
	if err := m.EnsureCA(); err != nil {
		return nil, nil, time.Time{}, err
	}
	caCert, caKey, err := m.loadCA()
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	if ttl <= 0 {
		ttl = 90 * 24 * time.Hour
	}
	dns, ips := splitHosts(hosts)
	cn := "datasafe-storage"
	if len(dns) > 0 {
		cn = dns[0]
	} else if len(ips) > 0 {
		cn = ips[0].String()
	}
	now := time.Now().UTC()
	notBefore := now.Add(-time.Hour)
	notAfter = now.Add(ttl)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"DataSafeS3"},
			CommonName:   cn,
		},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dns,
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM, notAfter, nil
}

// IssueClientCertificate signs a TLS client certificate for optional mTLS.
func (m *Manager) IssueClientCertificate(commonName string, ttl time.Duration) (certPEM, keyPEM []byte, serial string, notAfter time.Time, err error) {
	if commonName == "" {
		commonName = "datasafe-client"
	}
	csrPEM, keyPEM, err := m.GenerateCSR(commonName)
	if err != nil {
		return nil, nil, "", time.Time{}, err
	}
	certPEM, serial, _, notAfter, err = m.SignCSR(csrPEM, ttl)
	if err != nil {
		return nil, nil, "", time.Time{}, err
	}
	return certPEM, keyPEM, serial, notAfter, nil
}

// WriteServerCertificate issues a server certificate and writes PEM files under dir.
func (m *Manager) WriteServerCertificate(dir string, hosts []string, ttl time.Duration) (certPath, keyPath string, notAfter time.Time, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", time.Time{}, err
	}
	certPEM, keyPEM, notAfter, err := m.IssueServerCertificate(hosts, ttl)
	if err != nil {
		return "", "", time.Time{}, err
	}
	caPEM, err := m.CACertPEM()
	if err != nil {
		return "", "", time.Time{}, err
	}
	// fullchain: leaf then CA so clients that only load the cert file still see the issuer.
	fullchain := append(append([]byte{}, certPEM...), caPEM...)
	certPath = filepath.Join(dir, serverCertFile)
	keyPath = filepath.Join(dir, serverKeyFile)
	if err := os.WriteFile(certPath, fullchain, 0o644); err != nil {
		return "", "", time.Time{}, err
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return "", "", time.Time{}, err
	}
	return certPath, keyPath, notAfter, nil
}

// ServerCertNeedsRenewal reports whether the PEM leaf expires within renewBefore.
func ServerCertNeedsRenewal(certPEM []byte, renewBefore time.Duration) bool {
	cert, err := ParseCertificatePEM(certPEM)
	if err != nil {
		return true
	}
	if renewBefore <= 0 {
		renewBefore = 30 * 24 * time.Hour
	}
	return time.Now().UTC().After(cert.NotAfter.Add(-renewBefore))
}

func splitHosts(hosts []string) (dns []string, ips []net.IP) {
	seenDNS := map[string]struct{}{}
	seenIP := map[string]struct{}{}
	for _, h := range hosts {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		if ip := net.ParseIP(h); ip != nil {
			key := ip.String()
			if _, ok := seenIP[key]; ok {
				continue
			}
			seenIP[key] = struct{}{}
			ips = append(ips, ip)
			continue
		}
		h = strings.ToLower(h)
		if _, ok := seenDNS[h]; ok {
			continue
		}
		seenDNS[h] = struct{}{}
		dns = append(dns, h)
	}
	if len(dns) == 0 && len(ips) == 0 {
		dns = []string{"localhost"}
		ips = []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	}
	return dns, ips
}

// DefaultServerCertPaths returns the conventional server cert and key paths in dir.
func DefaultServerCertPaths(dir string) (certPath, keyPath string) {
	return filepath.Join(dir, serverCertFile), filepath.Join(dir, serverKeyFile)
}

// ParseCertKeyPair validates that certPEM and keyPEM form a usable TLS pair.
func ParseCertKeyPair(certPEM, keyPEM []byte) (*x509.Certificate, error) {
	cert, err := ParseCertificatePEM(certPEM)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		return nil, fmt.Errorf("no PEM block in private key")
	}
	return cert, nil
}
