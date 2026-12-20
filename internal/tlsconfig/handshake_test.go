package tlsconfig

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/DirektorBani/datasafe/internal/cluster/pki"
)

func TestTLSHandshakeAndHealthz(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile, pool := writeTestCert(t, dir, []string{"localhost", "127.0.0.1"})
	mgr := startTestManager(t, Config{
		Enabled:    true,
		Mode:       ModePEM,
		CertFile:   certFile,
		KeyFile:    keyFile,
		MinVersion: tls.VersionTLS12,
		ClientAuth: ClientAuthNone,
		Watch:      false,
	})
	addr, shutdown := serveTLS(t, mgr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer shutdown()

	client := tlsClient(pool, nil, tls.VersionTLS12)
	resp, err := client.Get("https://" + addr + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if resp.TLS == nil || resp.TLS.Version < tls.VersionTLS12 {
		t.Fatalf("tls version %#v", resp.TLS)
	}
}

func TestTLSRejectsTLS11(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile, pool := writeTestCert(t, dir, []string{"127.0.0.1"})
	mgr := startTestManager(t, Config{
		Enabled: true, Mode: ModePEM, CertFile: certFile, KeyFile: keyFile,
		MinVersion: tls.VersionTLS12, ClientAuth: ClientAuthNone, Watch: false,
	})
	addr, shutdown := serveTLS(t, mgr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer shutdown()
	client := tlsClient(pool, nil, tls.VersionTLS11)
	_, err := client.Get("https://" + addr + "/")
	if err == nil {
		t.Fatal("expected TLS 1.1 handshake to fail")
	}
}

func TestHotReloadSwapsCertWithoutDroppingListener(t *testing.T) {
	dir := t.TempDir()
	certFile := filepath.Join(dir, "server.pem")
	keyFile := filepath.Join(dir, "server-key.pem")
	certA, keyA, poolA := mustSelfSigned(t, []string{"localhost", "127.0.0.1"})
	if err := WritePEMFiles(certFile, keyFile, certA, keyA); err != nil {
		t.Fatal(err)
	}
	mgr := startTestManager(t, Config{
		Enabled: true, Mode: ModePEM, CertFile: certFile, KeyFile: keyFile,
		MinVersion: tls.VersionTLS12, ClientAuth: ClientAuthNone, Watch: true, CertDir: dir,
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	})}
	go func() { _ = srv.Serve(tls.NewListener(ln, mgr.TLSConfig())) }()
	defer srv.Close()

	fp1 := peerFingerprint(t, addr, poolA)
	// Keep the listener: replace files and reload. In-flight TCP accept must still work.
	certB, keyB, poolB := mustSelfSigned(t, []string{"localhost", "127.0.0.1"})
	if err := WritePEMFiles(certFile, keyFile, certB, keyB); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Reload(); err != nil {
		t.Fatal(err)
	}
	fp2 := peerFingerprint(t, addr, poolB)
	if fp1 == fp2 {
		t.Fatal("expected a new certificate fingerprint after reload")
	}
	client := tlsClient(poolB, nil, tls.VersionTLS12)
	resp, err := client.Get("https://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ln.Addr().String() != addr {
		t.Fatal("listener address changed")
	}
}

func TestMTLSAcceptAndReject(t *testing.T) {
	dir := t.TempDir()
	ca := pki.NewManager(filepath.Join(dir, "ca"))
	certPath, keyPath, _, err := ca.WriteServerCertificate(dir, []string{"localhost", "127.0.0.1"}, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	caPEM, err := ca.CACertPEM()
	if err != nil {
		t.Fatal(err)
	}
	caFile := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(caFile, caPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	clientCertPEM, clientKeyPEM, _, _, err := ca.IssueClientCertificate("backup-agent", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	clientPair, err := tls.X509KeyPair(clientCertPEM, clientKeyPEM)
	if err != nil {
		t.Fatal(err)
	}

	mgr := startTestManager(t, Config{
		Enabled: true, Mode: ModePEM, CertFile: certPath, KeyFile: keyPath,
		MinVersion: tls.VersionTLS12, ClientAuth: ClientAuthRequireAndVerify,
		ClientCAFile: caFile, Watch: false, InternalCADir: ca.Dir(),
	})
	var gotCN string
	addr, shutdown := serveTLS(t, mgr, AttachIdentity(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, ok := IdentityFromRequest(r); ok {
			gotCN = id.CommonName
		}
		_, _ = io.WriteString(w, "ok")
	})))
	defer shutdown()

	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)

	noCert := tlsClient(pool, nil, tls.VersionTLS12)
	if _, err := noCert.Get("https://" + addr + "/"); err == nil {
		t.Fatal("expected mTLS reject without client cert")
	}

	withCert := tlsClient(pool, &clientPair, tls.VersionTLS12)
	resp, err := withCert.Get("https://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if gotCN != "backup-agent" {
		t.Fatalf("cn %q", gotCN)
	}

	other := pki.NewManager(filepath.Join(dir, "other-ca"))
	badCert, badKey, _, _, err := other.IssueClientCertificate("intruder", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	badPair, err := tls.X509KeyPair(badCert, badKey)
	if err != nil {
		t.Fatal(err)
	}
	badClient := tlsClient(pool, &badPair, tls.VersionTLS12)
	if _, err := badClient.Get("https://" + addr + "/"); err == nil {
		t.Fatal("expected reject for cert signed by another CA")
	}
}

func TestInternalCAModeIssuesAndServes(t *testing.T) {
	dir := t.TempDir()
	mgr := startTestManager(t, Config{
		Enabled: true, Mode: ModeInternalCA, CertDir: filepath.Join(dir, "tls"),
		InternalCADir: filepath.Join(dir, "ca"), Hosts: []string{"localhost", "127.0.0.1"},
		MinVersion: tls.VersionTLS12, ClientAuth: ClientAuthNone, Watch: false,
		CertTTL: 24 * time.Hour, RotateBefore: time.Hour, DataDir: dir,
	})
	caPEM, err := os.ReadFile(filepath.Join(dir, "ca", "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("ca pem")
	}
	addr, shutdown := serveTLS(t, mgr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer shutdown()
	client := tlsClient(pool, nil, tls.VersionTLS13)
	resp, err := client.Get("https://" + addr + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

func startTestManager(t *testing.T, cfg Config) *Manager {
	t.Helper()
	mgr := New(cfg, nil)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		mgr.Close()
	})
	if err := mgr.Start(ctx); err != nil {
		t.Fatal(err)
	}
	return mgr
}

func serveTLS(t *testing.T, mgr *Manager, h http.Handler) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go func() { _ = srv.Serve(tls.NewListener(ln, mgr.TLSConfig())) }()
	return ln.Addr().String(), func() { _ = srv.Close() }
}

func tlsClient(pool *x509.CertPool, clientCert *tls.Certificate, maxVersion uint16) *http.Client {
	cfg := &tls.Config{
		RootCAs:    pool,
		MinVersion: tls.VersionTLS10,
		MaxVersion: maxVersion,
		ServerName: "localhost",
	}
	if maxVersion == tls.VersionTLS11 {
		cfg.ServerName = "localhost"
		cfg.InsecureSkipVerify = false
	}
	if clientCert != nil {
		cfg.Certificates = []tls.Certificate{*clientCert}
	}
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: cfg,
		},
	}
}

func writeTestCert(t *testing.T, dir string, hosts []string) (string, string, *x509.CertPool) {
	t.Helper()
	certPEM, keyPEM, pool := mustSelfSigned(t, hosts)
	certFile := filepath.Join(dir, "server.pem")
	keyFile := filepath.Join(dir, "server-key.pem")
	if err := WritePEMFiles(certFile, keyFile, certPEM, keyPEM); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile, pool
}

func mustSelfSigned(t *testing.T, hosts []string) ([]byte, []byte, *x509.CertPool) {
	t.Helper()
	certPEM, keyPEM, err := GenerateSelfSigned(hosts, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(certPEM) {
		t.Fatal("pool")
	}
	return certPEM, keyPEM, pool
}

func peerFingerprint(t *testing.T, addr string, pool *x509.CertPool) string {
	t.Helper()
	conn, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		t.Fatal("no peer cert")
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certs[0].Raw}))
}
