package siem

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sampleEvent() Event {
	return Event{
		ID:           "evt-1",
		Timestamp:    time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC),
		User:         "alice",
		Action:       "login",
		ResourceType: "session",
		ResourceName: "alice",
		IPAddress:    "10.0.0.8",
		Seq:          12,
		Hash:         "abc",
		Severity:     6,
	}
}

func TestCEFFormat(t *testing.T) {
	msg := FormatCEFMessage(sampleEvent())
	if !strings.HasPrefix(msg, "CEF:0|DataSafeS3|DataSafeS3|1.0|login|login|") {
		t.Fatalf("cef header: %s", msg)
	}
	for _, want := range []string{"suser=alice", "act=login", "src=10.0.0.8", "cn1=12", "cs3=abc"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("missing %s in %s", want, msg)
		}
	}
}

func TestLEEFFormat(t *testing.T) {
	msg := FormatLEEFMessage(sampleEvent())
	if !strings.HasPrefix(msg, "LEEF:2.0|DataSafeS3|DataSafeS3|1.0|login|") {
		t.Fatalf("leef header: %s", msg)
	}
	if !strings.Contains(msg, "usrName=alice") || !strings.Contains(msg, "\t") {
		t.Fatalf("leef attrs: %s", msg)
	}
}

func TestRFC5424Format(t *testing.T) {
	cfg := Config{Format: FormatRFC5424, Hostname: "node-a", AppName: "datasafe", Facility: 16}.Normalize()
	frame := FormatMessage(cfg, sampleEvent())
	if !strings.HasPrefix(frame, "<134>1 ") {
		t.Fatalf("pri: %s", frame)
	}
	if !strings.Contains(frame, "node-a datasafe") {
		t.Fatalf("host/app: %s", frame)
	}
	if !strings.Contains(frame, `[datasafe@32473 seq="12"`) {
		t.Fatalf("sd: %s", frame)
	}
	if !strings.Contains(frame, "action=login") {
		t.Fatalf("body: %s", frame)
	}
}

func TestTCPDelivery(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		line, _ := bufio.NewReader(conn).ReadString('\n')
		got <- line
	}()
	cfg := Config{Enabled: true, Address: ln.Addr().String(), Protocol: ProtocolTCP, Format: FormatCEF, Hostname: "h", AppName: "datasafe"}
	client := NewClient(cfg)
	defer client.Close()
	frame := FormatMessage(cfg, sampleEvent())
	if err := client.Send(context.Background(), frame); err != nil {
		t.Fatal(err)
	}
	select {
	case line := <-got:
		if !strings.Contains(line, "CEF:0|DataSafeS3") {
			t.Fatalf("got %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for syslog frame")
	}
}

func TestTLSAndMTLSDelivery(t *testing.T) {
	dir := t.TempDir()
	caCert, caKey := mustCert(t, nil, nil, "siem-ca", true)
	srvCert, srvKey := mustCert(t, caCert, caKey, "localhost", false)
	cliCert, cliKey := mustCert(t, caCert, caKey, "datasafe-client", false)

	caFile := writePEM(t, dir, "ca.pem", "CERTIFICATE", caCert.Raw)
	srvCertFile := writePEM(t, dir, "server.pem", "CERTIFICATE", srvCert.Raw)
	srvKeyFile := writeKey(t, dir, "server.key", srvKey)
	cliCertFile := writePEM(t, dir, "client.pem", "CERTIFICATE", cliCert.Raw)
	cliKeyFile := writeKey(t, dir, "client.key", cliKey)

	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	tlsCert, err := tls.LoadX509KeyPair(srvCertFile, srvKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{tlsCert},
		ClientCAs:    pool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		line, _ := bufio.NewReader(conn).ReadString('\n')
		got <- line
	}()

	cfg := Config{
		Enabled:     true,
		Address:     ln.Addr().String(),
		Protocol:    ProtocolTLS,
		Format:      FormatLEEF,
		TLSCAFile:   caFile,
		TLSCertFile: cliCertFile,
		TLSKeyFile:  cliKeyFile,
		Hostname:    "h",
		AppName:     "datasafe",
	}
	client := NewClient(cfg)
	defer client.Close()
	if err := client.Send(context.Background(), FormatMessage(cfg, sampleEvent())); err != nil {
		t.Fatal(err)
	}
	select {
	case line := <-got:
		if !strings.Contains(line, "LEEF:2.0|DataSafeS3") {
			t.Fatalf("got %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for TLS syslog frame")
	}
}

func mustCert(t *testing.T, parent *x509.Certificate, parentKey *ecdsa.PrivateKey, cn string, ca bool) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	if ca {
		tmpl.IsCA = true
		tmpl.KeyUsage |= x509.KeyUsageCertSign
		tmpl.BasicConstraintsValid = true
	}
	signer := tmpl
	signerKey := key
	if parent != nil {
		signer = parent
		signerKey = parentKey
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, signer, &key.PublicKey, signerKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert, key
}

func writePEM(t *testing.T, dir, name, typ string, der []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeKey(t *testing.T, dir, name string, key *ecdsa.PrivateKey) string {
	t.Helper()
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return writePEM(t, dir, name, "EC PRIVATE KEY", der)
}
