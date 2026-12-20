package tlsconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitSelfSignedAndChecklist(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, "datasafes3.env")
	res, err := Init(InitOptions{
		Mode:    ModeSelfSigned,
		Hosts:   []string{"localhost", "127.0.0.1"},
		OutDir:  filepath.Join(dir, "tls"),
		EnvFile: env,
		Days:    30,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidatePEMFiles(res.CertFile, res.KeyFile, []string{"localhost"}); err != nil {
		t.Fatal(err)
	}
	out := FormatChecklist(res)
	for _, want := range []string{"TLS init complete", "Verification checklist", "SIGHUP", "healthz"} {
		if !strings.Contains(out, want) {
			t.Fatalf("checklist missing %q\n%s", want, out)
		}
	}
	body, err := os.ReadFile(env)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "STORAGE_TLS_CERT_FILE=") {
		t.Fatalf("env %s", body)
	}
	if !strings.Contains(out, "UID 65532") {
		t.Fatalf("checklist missing container UID note\n%s", out)
	}
}

func TestInitOwnerKeepsKeyMode(t *testing.T) {
	dir := t.TempDir()
	res, err := Init(InitOptions{
		Mode:   ModeSelfSigned,
		Hosts:  []string{"localhost"},
		OutDir: filepath.Join(dir, "tls"),
		Days:   7,
		Owner:  "",
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(res.KeyFile)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("key mode %o", st.Mode().Perm())
	}
}

func TestInitInternalCAWithClientCert(t *testing.T) {
	dir := t.TempDir()
	res, err := Init(InitOptions{
		Mode:       ModeInternalCA,
		Hosts:      []string{"s3.example.com"},
		OutDir:     filepath.Join(dir, "tls"),
		CADir:      filepath.Join(dir, "ca"),
		ClientAuth: true,
		ClientCN:   "backup-agent",
		Days:       10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.CAFile == "" || res.ClientCert == "" {
		t.Fatalf("%+v", res)
	}
	if err := ValidatePEMFiles(res.ClientCert, res.ClientKey, nil); err != nil {
		t.Fatal(err)
	}
}

func TestInitPEMRejectsOpenKeyPermissions(t *testing.T) {
	dir := t.TempDir()
	certPEM, keyPEM, err := GenerateSelfSigned([]string{"localhost"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	cert := filepath.Join(dir, "c.pem")
	key := filepath.Join(dir, "k.pem")
	if err := os.WriteFile(cert, certPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, keyPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = Init(InitOptions{Mode: ModePEM, CertFile: cert, KeyFile: key, Hosts: []string{"localhost"}, OutDir: dir})
	if err == nil {
		t.Fatal("expected permission error")
	}
}

func TestInitPEMValidatesSAN(t *testing.T) {
	dir := t.TempDir()
	certPEM, keyPEM, _ := mustSelfSigned(t, []string{"localhost"})
	cert := filepath.Join(dir, "c.pem")
	key := filepath.Join(dir, "k.pem")
	if err := WritePEMFiles(cert, key, certPEM, keyPEM); err != nil {
		t.Fatal(err)
	}
	_, err := Init(InitOptions{Mode: ModePEM, CertFile: cert, KeyFile: key, Hosts: []string{"other.example"}, OutDir: dir})
	if err == nil {
		t.Fatal("expected SAN mismatch")
	}
}
