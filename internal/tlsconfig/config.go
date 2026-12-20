package tlsconfig

import (
	"crypto/tls"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/DirektorBani/datasafe/internal/cluster/pki"
)

const (
	ModeOff        = "off"
	ModePEM        = "pem"
	ModeInternalCA = "internal-ca"
	ModeSelfSigned = "self-signed"
	ModeACME       = "acme"

	ClientAuthNone              = "none"
	ClientAuthRequest           = "request"
	ClientAuthRequire           = "require"
	ClientAuthVerifyIfGiven     = "verify-if-given"
	ClientAuthRequireAndVerify  = "require-and-verify"
	DefaultMinVersion           = "1.2"
	LetsEncryptDirectoryURL     = "https://acme-v02.api.letsencrypt.org/directory"
	LetsEncryptStagingDirectory = "https://acme-staging-v02.api.letsencrypt.org/directory"
)

// Config is the native TLS termination configuration for one listener.
type Config struct {
	Enabled          bool
	Mode             string
	CertFile         string
	KeyFile          string
	CertDir          string
	Hosts            []string
	MinVersion       uint16
	ClientAuth       string
	ClientCAFile     string
	DataDir          string
	InternalCADir    string
	RotateBefore     time.Duration
	CertTTL          time.Duration
	ACMEEmail        string
	ACMEDomains      []string
	ACMEDirectoryURL string
	ACMECacheDir     string
	ACMEHTTPAddr     string
	Watch            bool
	ConsoleAddr      string
	ConsoleDir       string
	ConsoleTLS       bool
}

// LoadFromEnv reads STORAGE_TLS_* and STORAGE_CONSOLE_* variables.
func LoadFromEnv(dataDir string) (Config, error) {
	cfg := Config{
		Mode:             strings.ToLower(strings.TrimSpace(os.Getenv("STORAGE_TLS_MODE"))),
		CertFile:         strings.TrimSpace(os.Getenv("STORAGE_TLS_CERT_FILE")),
		KeyFile:          strings.TrimSpace(os.Getenv("STORAGE_TLS_KEY_FILE")),
		CertDir:          strings.TrimSpace(os.Getenv("STORAGE_TLS_CERT_DIR")),
		ClientAuth:       strings.ToLower(strings.TrimSpace(os.Getenv("STORAGE_TLS_CLIENT_AUTH"))),
		ClientCAFile:     strings.TrimSpace(os.Getenv("STORAGE_TLS_CLIENT_CA_FILE")),
		DataDir:          dataDir,
		InternalCADir:    strings.TrimSpace(os.Getenv("STORAGE_TLS_INTERNAL_CA_DIR")),
		ACMEEmail:        strings.TrimSpace(os.Getenv("STORAGE_TLS_ACME_EMAIL")),
		ACMEDirectoryURL: strings.TrimSpace(os.Getenv("STORAGE_TLS_ACME_DIRECTORY_URL")),
		ACMECacheDir:     strings.TrimSpace(os.Getenv("STORAGE_TLS_ACME_CACHE_DIR")),
		ACMEHTTPAddr:     strings.TrimSpace(os.Getenv("STORAGE_TLS_ACME_HTTP_ADDR")),
		ConsoleAddr:      strings.TrimSpace(os.Getenv("STORAGE_CONSOLE_ADDR")),
		ConsoleDir:       strings.TrimSpace(os.Getenv("STORAGE_CONSOLE_DIR")),
		Watch:            true,
		RotateBefore:     30 * 24 * time.Hour,
		CertTTL:          90 * 24 * time.Hour,
	}
	if cfg.CertDir == "" && dataDir != "" {
		cfg.CertDir = filepath.Join(dataDir, "tls")
	}
	if cfg.InternalCADir == "" {
		cfg.InternalCADir = pki.CertDirFromEnv(dataDir)
	}
	if cfg.ACMECacheDir == "" && cfg.CertDir != "" {
		cfg.ACMECacheDir = filepath.Join(cfg.CertDir, "acme")
	}
	if cfg.ACMEHTTPAddr == "" {
		cfg.ACMEHTTPAddr = ":80"
	}
	if cfg.ACMEDirectoryURL == "" {
		cfg.ACMEDirectoryURL = LetsEncryptDirectoryURL
	}
	cfg.Hosts = splitCSV(os.Getenv("STORAGE_TLS_HOSTS"))
	cfg.ACMEDomains = splitCSV(os.Getenv("STORAGE_TLS_ACME_DOMAINS"))
	if v := strings.TrimSpace(os.Getenv("STORAGE_TLS_MIN_VERSION")); v != "" {
		min, err := parseMinVersion(v)
		if err != nil {
			return Config{}, err
		}
		cfg.MinVersion = min
	} else {
		cfg.MinVersion = tls.VersionTLS12
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_TLS_ROTATE_BEFORE")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("STORAGE_TLS_ROTATE_BEFORE: %w", err)
		}
		cfg.RotateBefore = d
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_TLS_CERT_TTL")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("STORAGE_TLS_CERT_TTL: %w", err)
		}
		cfg.CertTTL = d
	}
	if envTruthy("STORAGE_TLS_ENABLED") {
		cfg.Enabled = true
	}
	if cfg.Mode == "" {
		switch {
		case envTruthy("STORAGE_TLS_ACME") || len(cfg.ACMEDomains) > 0:
			cfg.Mode = ModeACME
		case cfg.CertFile != "" && cfg.KeyFile != "":
			cfg.Mode = ModePEM
		case cfg.Enabled:
			cfg.Mode = ModeInternalCA
		default:
			cfg.Mode = ModeOff
		}
	}
	if cfg.Mode != ModeOff && cfg.Mode != "" {
		cfg.Enabled = true
	}
	if cfg.ClientAuth == "" {
		if cfg.ClientCAFile != "" {
			cfg.ClientAuth = ClientAuthRequireAndVerify
		} else {
			cfg.ClientAuth = ClientAuthNone
		}
	}
	if _, err := clientAuthType(cfg.ClientAuth); err != nil {
		return Config{}, err
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_CONSOLE_TLS")); v != "" {
		cfg.ConsoleTLS = envTruthy("STORAGE_CONSOLE_TLS")
	} else {
		cfg.ConsoleTLS = cfg.Enabled
	}
	if cfg.Enabled {
		if err := cfg.validate(); err != nil {
			return Config{}, err
		}
	}
	return cfg, nil
}

func (c Config) validate() error {
	switch c.Mode {
	case ModePEM:
		if c.CertFile == "" || c.KeyFile == "" {
			return fmt.Errorf("STORAGE_TLS_CERT_FILE and STORAGE_TLS_KEY_FILE are required for TLS mode pem")
		}
	case ModeInternalCA, ModeSelfSigned:
		if c.CertDir == "" {
			return fmt.Errorf("STORAGE_TLS_CERT_DIR is required for TLS mode %s", c.Mode)
		}
	case ModeACME:
		if len(c.ACMEDomains) == 0 && len(c.Hosts) == 0 {
			return fmt.Errorf("STORAGE_TLS_ACME_DOMAINS is required for TLS mode acme")
		}
	case ModeOff:
		return nil
	default:
		return fmt.Errorf("unknown STORAGE_TLS_MODE %q", c.Mode)
	}
	if c.ClientAuth != ClientAuthNone && c.ClientAuth != ClientAuthRequest && c.ClientAuth != ClientAuthRequire {
		if c.ClientCAFile == "" && c.Mode != ModeInternalCA {
			return fmt.Errorf("STORAGE_TLS_CLIENT_CA_FILE is required for client auth %s", c.ClientAuth)
		}
	}
	return nil
}

func parseMinVersion(v string) (uint16, error) {
	switch strings.TrimSpace(v) {
	case "1.2", "TLS1.2", "tls1.2":
		return tls.VersionTLS12, nil
	case "1.3", "TLS1.3", "tls1.3":
		return tls.VersionTLS13, nil
	default:
		return 0, fmt.Errorf("STORAGE_TLS_MIN_VERSION must be 1.2 or 1.3")
	}
}

func clientAuthType(mode string) (tls.ClientAuthType, error) {
	switch mode {
	case "", ClientAuthNone:
		return tls.NoClientCert, nil
	case ClientAuthRequest:
		return tls.RequestClientCert, nil
	case ClientAuthRequire:
		return tls.RequireAnyClientCert, nil
	case ClientAuthVerifyIfGiven:
		return tls.VerifyClientCertIfGiven, nil
	case ClientAuthRequireAndVerify:
		return tls.RequireAndVerifyClientCert, nil
	default:
		return 0, fmt.Errorf("unknown STORAGE_TLS_CLIENT_AUTH %q", mode)
	}
}

func splitCSV(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func envTruthy(key string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	if v == "" {
		return false
	}
	if b, err := strconv.ParseBool(v); err == nil {
		return b
	}
	return v == "yes" || v == "on"
}

// ModernCipherSuites is the TLS 1.2 suite list. TLS 1.3 suites are fixed by crypto/tls.
func ModernCipherSuites() []uint16 {
	return []uint16{
		tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
		tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
		tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
		tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
		tls.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256,
		tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256,
	}
}
