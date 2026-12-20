package tlsconfig

import (
	"context"
	"crypto/tls"
	"testing"

	"golang.org/x/crypto/acme"
)

func TestACMEConfigUsesDirectoryAndALPN(t *testing.T) {
	dir := t.TempDir()
	mgr := New(Config{
		Enabled:          true,
		Mode:             ModeACME,
		ACMEDomains:      []string{"s3.example.com"},
		ACMEDirectoryURL: "https://acme.example.internal/directory",
		ACMECacheDir:     dir,
		ACMEHTTPAddr:     "off",
		MinVersion:       tls.VersionTLS12,
		ClientAuth:       ClientAuthNone,
		Watch:            false,
	}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := mgr.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	cfg := mgr.TLSConfig()
	if cfg.GetCertificate == nil {
		t.Fatal("missing GetCertificate")
	}
	found := false
	for _, p := range cfg.NextProtos {
		if p == acme.ALPNProto {
			found = true
		}
	}
	if !found {
		t.Fatalf("NextProtos %v", cfg.NextProtos)
	}
	st := mgr.Status()
	if st.Mode != ModeACME || st.ACMEDirectory != "https://acme.example.internal/directory" {
		t.Fatalf("%+v", st)
	}
}
