package tlsconfig

import (
	"crypto/tls"
	"testing"
)

func TestLoadFromEnvPEMEnablesTLS(t *testing.T) {
	t.Setenv("STORAGE_TLS_CERT_FILE", "/tmp/cert.pem")
	t.Setenv("STORAGE_TLS_KEY_FILE", "/tmp/key.pem")
	t.Setenv("STORAGE_TLS_MODE", "")
	t.Setenv("STORAGE_TLS_ENABLED", "")
	cfg, err := LoadFromEnv(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Enabled || cfg.Mode != ModePEM {
		t.Fatalf("%+v", cfg)
	}
	if cfg.MinVersion != tls.VersionTLS12 {
		t.Fatalf("min %d", cfg.MinVersion)
	}
}

func TestLoadFromEnvOffByDefault(t *testing.T) {
	t.Setenv("STORAGE_TLS_ENABLED", "")
	t.Setenv("STORAGE_TLS_MODE", "")
	t.Setenv("STORAGE_TLS_CERT_FILE", "")
	t.Setenv("STORAGE_TLS_KEY_FILE", "")
	t.Setenv("STORAGE_TLS_ACME", "")
	t.Setenv("STORAGE_TLS_ACME_DOMAINS", "")
	cfg, err := LoadFromEnv(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Enabled {
		t.Fatal("tls should stay off for reverse-proxy setups")
	}
}

func TestModernCipherSuitesExcludeLegacy(t *testing.T) {
	for _, id := range ModernCipherSuites() {
		if id == tls.TLS_RSA_WITH_AES_128_CBC_SHA {
			t.Fatal("legacy suite")
		}
	}
}
