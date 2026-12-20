package api

import (
	"net/http"

	"github.com/DirektorBani/datasafe/internal/auth"
	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/DirektorBani/datasafe/internal/security"
	"github.com/DirektorBani/datasafe/internal/security/fieldenc"
)

func (s *Server) handleSecurityStatus(w http.ResponseWriter, r *http.Request) {
	registryCount := 0
	var fe *fieldenc.Service
	if reporter, ok := s.meta.(metadata.FieldEncryptionReporter); ok {
		registryCount = reporter.EncryptionRegistryCount()
		fe = reporter.FieldEnc()
	}
	if fe == nil {
		var err error
		fe, err = fieldenc.FromEnv()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	tlsStatus := map[string]any{
		"enabled":         false,
		"mode":            "off",
		"native_go_tls":   true,
		"gost_proxy_mode": false,
		"hot_reload":      false,
	}
	if s.cfg.TLSStatus != nil {
		st := s.cfg.TLSStatus()
		tlsStatus = map[string]any{
			"enabled":         st.Enabled,
			"mode":            st.Mode,
			"min_version":     st.MinVersion,
			"client_auth":     st.ClientAuth,
			"cert_file":       st.CertFile,
			"subject":         st.Subject,
			"dns_names":       st.DNSNames,
			"hot_reload":      st.HotReload,
			"acme_directory":  st.ACMEDirectory,
			"console_addr":    st.ConsoleAddr,
			"console_tls":     st.ConsoleTLS,
			"last_reload_ok":  st.LastReloadOK,
			"reload_error":    st.ReloadError,
			"native_go_tls":   st.NativeGoTLS,
			"gost_proxy_mode": st.GOSTProxyMode,
		}
		if !st.NotAfter.IsZero() {
			tlsStatus["not_after"] = st.NotAfter
		}
		if !st.LastReload.IsZero() {
			tlsStatus["last_reload"] = st.LastReload
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"weak_secrets":       security.WeakEnvVars(),
		"doc":                security.JWTSecretsDocPath(),
		"field_encryption":   fe.Status(registryCount),
		"operator_write_all": auth.OperatorWriteAllEnabled(),
		"tls":                tlsStatus,
	})
}
