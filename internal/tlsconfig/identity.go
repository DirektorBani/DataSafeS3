package tlsconfig

import (
	"context"
	"crypto/x509"
	"net/http"
	"strings"
)

type ctxKey int

const peerCtxKey ctxKey = 1

// PeerIdentity is the verified (or presented) TLS client certificate identity.
type PeerIdentity struct {
	CommonName  string   `json:"common_name"`
	DNSNames    []string `json:"dns_names,omitempty"`
	IPAddresses []string `json:"ip_addresses,omitempty"`
	Emails      []string `json:"emails,omitempty"`
	URIs        []string `json:"uris,omitempty"`
	Serial      string   `json:"serial,omitempty"`
	Verified    bool     `json:"verified"`
}

// SANs returns DNS, IP, email, and URI names as a single list.
func (p PeerIdentity) SANs() []string {
	var out []string
	out = append(out, p.DNSNames...)
	out = append(out, p.IPAddresses...)
	out = append(out, p.Emails...)
	out = append(out, p.URIs...)
	return out
}

// IdentityFromCert extracts CN and SAN values from a client certificate.
func IdentityFromCert(cert *x509.Certificate, verified bool) PeerIdentity {
	if cert == nil {
		return PeerIdentity{}
	}
	id := PeerIdentity{
		CommonName: cert.Subject.CommonName,
		DNSNames:   append([]string{}, cert.DNSNames...),
		Emails:     append([]string{}, cert.EmailAddresses...),
		Serial:     strings.ToLower(cert.SerialNumber.Text(16)),
		Verified:   verified,
	}
	for _, ip := range cert.IPAddresses {
		id.IPAddresses = append(id.IPAddresses, ip.String())
	}
	for _, u := range cert.URIs {
		if u != nil {
			id.URIs = append(id.URIs, u.String())
		}
	}
	return id
}

// IdentityFromRequest returns the client certificate identity stored on the request.
func IdentityFromRequest(r *http.Request) (PeerIdentity, bool) {
	if r == nil {
		return PeerIdentity{}, false
	}
	if v, ok := r.Context().Value(peerCtxKey).(PeerIdentity); ok && (v.CommonName != "" || len(v.SANs()) > 0) {
		return v, true
	}
	return identityFromTLS(r)
}

func identityFromTLS(r *http.Request) (PeerIdentity, bool) {
	if r == nil || r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return PeerIdentity{}, false
	}
	verified := len(r.TLS.VerifiedChains) > 0
	return IdentityFromCert(r.TLS.PeerCertificates[0], verified), true
}

// AttachIdentity copies TLS client certificate CN/SAN into the request context.
func AttachIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, ok := identityFromTLS(r); ok {
			r = r.WithContext(context.WithValue(r.Context(), peerCtxKey, id))
		}
		next.ServeHTTP(w, r)
	})
}
