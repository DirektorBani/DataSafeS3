package pki

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"testing"
	"time"
)

func TestIssueServerCertificate_SANsAndServerAuth(t *testing.T) {
	m := NewManager(t.TempDir())
	certPEM, keyPEM, notAfter, err := m.IssueServerCertificate([]string{"s3.example.com", "127.0.0.1"}, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if notAfter.Before(time.Now()) {
		t.Fatal("notAfter in the past")
	}
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		t.Fatal(err)
	}
	cert, err := ParseCertificatePEM(certPEM)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SignedByCA(cert); err != nil {
		t.Fatal(err)
	}
	if len(cert.DNSNames) != 1 || cert.DNSNames[0] != "s3.example.com" {
		t.Fatalf("dns %v", cert.DNSNames)
	}
	if len(cert.IPAddresses) != 1 || cert.IPAddresses[0].String() != "127.0.0.1" {
		t.Fatalf("ips %v", cert.IPAddresses)
	}
	found := false
	for _, u := range cert.ExtKeyUsage {
		if u == x509.ExtKeyUsageServerAuth {
			found = true
		}
	}
	if !found {
		t.Fatal("missing serverAuth")
	}
}

func TestWriteServerCertificate_andRenewal(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir)
	out := t.TempDir()
	certPath, keyPath, _, err := m.WriteServerCertificate(out, []string{"localhost"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
		t.Fatal(err)
	}
	pemBytes, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	if ServerCertNeedsRenewal(pemBytes, 2*time.Hour) != true {
		t.Fatal("expected renewal for 1h cert with 2h window")
	}
	if ServerCertNeedsRenewal(pemBytes, time.Minute) {
		t.Fatal("did not expect renewal yet")
	}
}

func TestIssueClientCertificate(t *testing.T) {
	m := NewManager(t.TempDir())
	certPEM, keyPEM, serial, _, err := m.IssueClientCertificate("backup-agent", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if serial == "" {
		t.Fatal("empty serial")
	}
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		t.Fatal(err)
	}
	cert, err := ParseCertificatePEM(certPEM)
	if err != nil {
		t.Fatal(err)
	}
	if cert.Subject.CommonName != "backup-agent" {
		t.Fatalf("cn %s", cert.Subject.CommonName)
	}
}
