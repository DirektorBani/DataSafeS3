package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/DirektorBani/datasafe/internal/tlsconfig"
)

func (s *Server) logActivity(r *http.Request, action, resourceType, resourceName string) {
	info, ok := authFrom(r)
	user := "system"
	if ok {
		user = info.Username
	}
	s.logActivityRequest(r, user, clientIP(r), action, resourceType, resourceName)
}

func (s *Server) logActivityRequest(r *http.Request, user, ip, action, resourceType, resourceName string) {
	rec := metadata.ActivityRecord{
		User:         user,
		Action:       action,
		ResourceType: resourceType,
		ResourceName: resourceName,
		IPAddress:    ip,
		Timestamp:    time.Now().UTC(),
	}
	if id, ok := tlsconfig.IdentityFromRequest(r); ok {
		rec.ClientCertCN = id.CommonName
		rec.ClientCertSAN = stringsJoinSAN(id)
	}
	s.writeActivity(rec)
}

func (s *Server) logActivityAs(user, ip, action, resourceType, resourceName string) {
	s.writeActivity(metadata.ActivityRecord{
		User:         user,
		Action:       action,
		ResourceType: resourceType,
		ResourceName: resourceName,
		IPAddress:    ip,
		Timestamp:    time.Now().UTC(),
	})
}

func (s *Server) writeActivity(rec metadata.ActivityRecord) {
	_ = s.meta.AppendActivity(rec)
	s.forwardActivityToSIEM(rec)
	slog.Info("activity",
		"event", "activity",
		"user", rec.User,
		"action", rec.Action,
		"resource_type", rec.ResourceType,
		"resource", rec.ResourceName,
		"ip_address", rec.IPAddress,
		"client_cert_cn", rec.ClientCertCN,
		"client_cert_san", rec.ClientCertSAN,
	)
}

func stringsJoinSAN(id tlsconfig.PeerIdentity) string {
	sans := id.SANs()
	if len(sans) == 0 {
		return ""
	}
	out := sans[0]
	for i := 1; i < len(sans); i++ {
		out += "," + sans[i]
	}
	return out
}
