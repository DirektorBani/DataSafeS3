package tlsconfig

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/DirektorBani/datasafe/internal/cluster/pki"
)

// InitOptions is the non-interactive input for storage-cli tls init.
type InitOptions struct {
	Mode       string
	Hosts      []string
	OutDir     string
	CertFile   string
	KeyFile    string
	CADir      string
	EnvFile    string
	ClientAuth bool
	ClientCN   string
	Days       int
	DataDir    string
	Owner      string // optional uid:gid applied after writing PEM files
}

// InitResult is printed as a verification checklist.
type InitResult struct {
	Mode       string
	CertFile   string
	KeyFile    string
	CAFile     string
	ClientCert string
	ClientKey  string
	EnvFile    string
	Checks     []string
	Warnings   []string
}

// Init generates or validates TLS material and optionally updates an env file.
func Init(opts InitOptions) (InitResult, error) {
	if opts.Mode == "" {
		opts.Mode = ModeSelfSigned
	}
	opts.Mode = strings.ToLower(strings.TrimSpace(opts.Mode))
	if opts.OutDir == "" {
		opts.OutDir = "./tls"
	}
	if opts.Days <= 0 {
		opts.Days = 825
	}
	if len(opts.Hosts) == 0 {
		opts.Hosts = []string{"localhost", "127.0.0.1"}
	}
	if err := os.MkdirAll(opts.OutDir, 0o700); err != nil {
		return InitResult{}, err
	}
	res := InitResult{Mode: opts.Mode}
	ttl := time.Duration(opts.Days) * 24 * time.Hour
	switch opts.Mode {
	case ModePEM:
		if opts.CertFile == "" || opts.KeyFile == "" {
			return InitResult{}, fmt.Errorf("pem mode requires --cert and --key")
		}
		res.CertFile = opts.CertFile
		res.KeyFile = opts.KeyFile
	case ModeSelfSigned:
		certPEM, keyPEM, err := GenerateSelfSigned(opts.Hosts, ttl)
		if err != nil {
			return InitResult{}, err
		}
		res.CertFile = filepath.Join(opts.OutDir, "server.pem")
		res.KeyFile = filepath.Join(opts.OutDir, "server-key.pem")
		if err := WritePEMFiles(res.CertFile, res.KeyFile, certPEM, keyPEM); err != nil {
			return InitResult{}, err
		}
	case ModeInternalCA:
		caDir := opts.CADir
		if caDir == "" {
			caDir = filepath.Join(opts.OutDir, "ca")
		}
		mgr := pki.NewManager(caDir)
		if err := mgr.EnsureCA(); err != nil {
			return InitResult{}, err
		}
		certPath, keyPath, _, err := mgr.WriteServerCertificate(opts.OutDir, opts.Hosts, ttl)
		if err != nil {
			return InitResult{}, err
		}
		res.CertFile = certPath
		res.KeyFile = keyPath
		res.CAFile = filepath.Join(caDir, "ca.pem")
		if opts.ClientAuth {
			cn := opts.ClientCN
			if cn == "" {
				cn = "datasafe-client"
			}
			cPEM, kPEM, _, _, err := mgr.IssueClientCertificate(cn, ttl)
			if err != nil {
				return InitResult{}, err
			}
			res.ClientCert = filepath.Join(opts.OutDir, "client.pem")
			res.ClientKey = filepath.Join(opts.OutDir, "client-key.pem")
			if err := WritePEMFiles(res.ClientCert, res.ClientKey, cPEM, kPEM); err != nil {
				return InitResult{}, err
			}
		}
	default:
		return InitResult{}, fmt.Errorf("unknown mode %q (self-signed, internal-ca, pem)", opts.Mode)
	}
	if err := ValidatePEMFiles(res.CertFile, res.KeyFile, opts.Hosts); err != nil {
		return InitResult{}, err
	}
	if err := applyOwner(opts.Owner, res); err != nil {
		return InitResult{}, err
	}
	res.Checks = append(res.Checks,
		"certificate and private key load as a pair",
		"certificate is currently valid",
		"SAN list covers: "+strings.Join(opts.Hosts, ", "),
		"private key permissions are 0600 or tighter",
		"in the official container, PEM files must be readable by UID 65532 (storage-cli tls init --owner 65532:65532)",
	)
	if opts.EnvFile != "" {
		if err := writeEnvFile(opts.EnvFile, opts, res); err != nil {
			return InitResult{}, err
		}
		res.EnvFile = opts.EnvFile
		res.Checks = append(res.Checks, "wrote TLS variables to "+opts.EnvFile)
	}
	res.Checks = append(res.Checks,
		"set STORAGE_TLS_CERT_FILE and STORAGE_TLS_KEY_FILE (or STORAGE_TLS_MODE)",
		"restart the server or send SIGHUP after replacing PEM files",
		"verify with: curl --cacert <ca-or-cert> https://<host>:9000/healthz",
	)
	return res, nil
}

func writeEnvFile(path string, opts InitOptions, res InitResult) error {
	existing := ""
	if b, err := os.ReadFile(path); err == nil {
		existing = string(b)
	}
	lines := []string{
		"STORAGE_TLS_ENABLED=true",
		"STORAGE_TLS_MODE=" + opts.Mode,
		"STORAGE_TLS_CERT_FILE=" + res.CertFile,
		"STORAGE_TLS_KEY_FILE=" + res.KeyFile,
		"STORAGE_TLS_HOSTS=" + strings.Join(opts.Hosts, ","),
		"STORAGE_TLS_MIN_VERSION=1.2",
	}
	if res.CAFile != "" {
		lines = append(lines, "STORAGE_TLS_INTERNAL_CA_DIR="+filepath.Dir(res.CAFile))
	}
	if opts.ClientAuth && res.CAFile != "" {
		lines = append(lines,
			"STORAGE_TLS_CLIENT_AUTH=require-and-verify",
			"STORAGE_TLS_CLIENT_CA_FILE="+res.CAFile,
		)
	}
	block := strings.Join(lines, "\n") + "\n"
	filtered := stripTLSEnv(existing)
	if filtered != "" && !strings.HasSuffix(filtered, "\n") {
		filtered += "\n"
	}
	return os.WriteFile(path, []byte(filtered+block), 0o600)
}

func applyOwner(owner string, res InitResult) error {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return nil
	}
	uidStr, gidStr, ok := strings.Cut(owner, ":")
	if !ok {
		gidStr = uidStr
	}
	uid, err := strconv.Atoi(strings.TrimSpace(uidStr))
	if err != nil {
		return fmt.Errorf("--owner uid: %w", err)
	}
	gid, err := strconv.Atoi(strings.TrimSpace(gidStr))
	if err != nil {
		return fmt.Errorf("--owner gid: %w", err)
	}
	paths := []string{res.CertFile, res.KeyFile, res.CAFile, res.ClientCert, res.ClientKey}
	seenDir := map[string]struct{}{}
	for _, p := range paths {
		if p == "" {
			continue
		}
		if err := os.Chown(p, uid, gid); err != nil {
			return fmt.Errorf("chown %s to %d:%d: %w", p, uid, gid, err)
		}
		dir := filepath.Dir(p)
		if _, ok := seenDir[dir]; ok {
			continue
		}
		seenDir[dir] = struct{}{}
		if err := os.Chown(dir, uid, gid); err != nil {
			return fmt.Errorf("chown %s to %d:%d: %w", dir, uid, gid, err)
		}
	}
	return nil
}

func stripTLSEnv(s string) string {
	var keep []string
	for _, line := range strings.Split(s, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "STORAGE_TLS_") {
			continue
		}
		keep = append(keep, line)
	}
	return strings.TrimRight(strings.Join(keep, "\n"), "\n")
}

// FormatChecklist returns a concise operator checklist.
func FormatChecklist(res InitResult) string {
	var b strings.Builder
	b.WriteString("TLS init complete\n")
	b.WriteString("  mode: " + res.Mode + "\n")
	b.WriteString("  cert: " + res.CertFile + "\n")
	b.WriteString("  key:  " + res.KeyFile + "\n")
	if res.CAFile != "" {
		b.WriteString("  ca:   " + res.CAFile + "\n")
	}
	if res.ClientCert != "" {
		b.WriteString("  client cert: " + res.ClientCert + "\n")
		b.WriteString("  client key:  " + res.ClientKey + "\n")
	}
	if res.EnvFile != "" {
		b.WriteString("  env:  " + res.EnvFile + "\n")
	}
	b.WriteString("Verification checklist:\n")
	for _, c := range res.Checks {
		b.WriteString("  [ok] " + c + "\n")
	}
	for _, w := range res.Warnings {
		b.WriteString("  [warn] " + w + "\n")
	}
	return b.String()
}
