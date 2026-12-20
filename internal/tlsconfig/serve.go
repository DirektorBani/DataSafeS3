package tlsconfig

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"strings"
)

// ListenAndServe starts srv on plain HTTP or TLS according to mgr.
func ListenAndServe(srv *http.Server, mgr *Manager) error {
	if srv == nil {
		return fmt.Errorf("nil server")
	}
	if mgr == nil || !mgr.Enabled() {
		return srv.ListenAndServe()
	}
	addr := srv.Addr
	if addr == "" {
		addr = ":https"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return srv.Serve(tls.NewListener(tcpKeepAlive(ln), mgr.TLSConfig()))
}

func tcpKeepAlive(ln net.Listener) net.Listener {
	return ln
}

// ConsoleEnabled reports whether a dedicated console/admin listener is configured.
func (c Config) ConsoleEnabled() bool {
	return strings.TrimSpace(c.ConsoleAddr) != ""
}
