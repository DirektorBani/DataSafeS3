package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunTLSInitSelfSigned(t *testing.T) {
	dir := t.TempDir()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	err = runTLS([]string{"init", "--mode", "self-signed", "--hosts", "localhost,127.0.0.1", "--out-dir", filepath.Join(dir, "tls"), "--env-file", filepath.Join(dir, "env")})
	_ = w.Close()
	os.Stdout = old
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	out := buf.String()
	for _, want := range []string{"TLS init complete", "Verification checklist", "SIGHUP"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "tls", "server.pem")); err != nil {
		t.Fatal(err)
	}
}

func TestRunTLSInitPEM(t *testing.T) {
	dir := t.TempDir()
	tlsDir := filepath.Join(dir, "tls")
	if err := runTLS([]string{"init", "--mode", "self-signed", "--out-dir", tlsDir, "--hosts", "localhost"}); err != nil {
		t.Fatal(err)
	}
	if err := runTLS([]string{"init", "--mode", "pem", "--cert", filepath.Join(tlsDir, "server.pem"), "--key", filepath.Join(tlsDir, "server-key.pem"), "--hosts", "localhost", "--out-dir", dir}); err != nil {
		t.Fatal(err)
	}
}
