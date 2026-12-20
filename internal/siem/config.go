package siem

import (
	"os"
	"strings"

	"github.com/DirektorBani/datasafe/internal/metadata"
)

// ConfigFromEnv reads STORAGE_SIEM_*. Empty address leaves the sink disabled
// unless the console later saves an address.
func ConfigFromEnv() Config {
	cfg := Config{
		Enabled:     envTruthy("STORAGE_SIEM_ENABLED"),
		Address:     strings.TrimSpace(os.Getenv("STORAGE_SIEM_ADDRESS")),
		Protocol:    strings.TrimSpace(os.Getenv("STORAGE_SIEM_PROTOCOL")),
		Format:      strings.TrimSpace(os.Getenv("STORAGE_SIEM_FORMAT")),
		TLSCAFile:   strings.TrimSpace(os.Getenv("STORAGE_SIEM_TLS_CA_FILE")),
		TLSCertFile: strings.TrimSpace(os.Getenv("STORAGE_SIEM_TLS_CERT_FILE")),
		TLSKeyFile:  strings.TrimSpace(os.Getenv("STORAGE_SIEM_TLS_KEY_FILE")),
		Hostname:    strings.TrimSpace(os.Getenv("STORAGE_SIEM_HOSTNAME")),
		AppName:     strings.TrimSpace(os.Getenv("STORAGE_SIEM_APP_NAME")),
	}
	if cfg.Address != "" && !cfg.Enabled && os.Getenv("STORAGE_SIEM_ENABLED") == "" {
		cfg.Enabled = true
	}
	return cfg.Normalize()
}

// Merge overlays env on top of console-saved settings. A non-empty env field wins.
func Merge(saved metadata.SIEMConfig, env Config) Config {
	out := Config{
		Enabled:     saved.Enabled,
		Address:     saved.Address,
		Protocol:    saved.Protocol,
		Format:      saved.Format,
		TLSCAFile:   saved.TLSCAFile,
		TLSCertFile: saved.TLSCertFile,
		TLSKeyFile:  saved.TLSKeyFile,
		Hostname:    saved.Hostname,
		AppName:     saved.AppName,
	}
	if env.Address != "" {
		out.Address = env.Address
		out.Enabled = env.Enabled || env.Address != ""
	}
	if envTruthy("STORAGE_SIEM_ENABLED") {
		out.Enabled = true
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_SIEM_ENABLED")); v == "false" || v == "0" {
		out.Enabled = false
	}
	if env.Protocol != "" && os.Getenv("STORAGE_SIEM_PROTOCOL") != "" {
		out.Protocol = env.Protocol
	}
	if os.Getenv("STORAGE_SIEM_FORMAT") != "" {
		out.Format = env.Format
	}
	if env.TLSCAFile != "" {
		out.TLSCAFile = env.TLSCAFile
	}
	if env.TLSCertFile != "" {
		out.TLSCertFile = env.TLSCertFile
	}
	if env.TLSKeyFile != "" {
		out.TLSKeyFile = env.TLSKeyFile
	}
	if env.Hostname != "" && os.Getenv("STORAGE_SIEM_HOSTNAME") != "" {
		out.Hostname = env.Hostname
	}
	if env.AppName != "" && os.Getenv("STORAGE_SIEM_APP_NAME") != "" {
		out.AppName = env.AppName
	}
	return out.Normalize()
}

func envTruthy(key string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	return v == "1" || v == "true" || v == "yes"
}
