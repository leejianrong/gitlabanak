package api

import (
	"net/http"
	"strings"
)

// isLogin is the one API call that cannot carry a credential yet.
func (s *Server) isLogin(r *http.Request) bool {
	return s.cfg.Users != nil && r.Method == http.MethodPost && r.URL.Path == "/api/v4/session"
}

// isUI is true for a read the web UI answers: it has no secrets, so it needs no token. The API,
// admin, probe, metrics and git paths are never the UI's.
func (s *Server) isUI(r *http.Request) bool {
	if s.cfg.UI == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	p := r.URL.Path
	return !strings.HasPrefix(p, "/api/") && !strings.HasPrefix(p, "/_admin/") && !isProbe(p) && p != "/metrics" && !strings.Contains(p, ".git/")
}
