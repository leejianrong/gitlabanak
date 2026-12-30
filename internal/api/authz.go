package api

import (
	"net/http"
	"strings"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/errs"
)

// guard wraps a route in service mode with the role it needs. A route with no rule below needs
// an instance admin, so a route added later fails closed until someone gives it a rule.
func (s *Server) guard(pattern string, h http.HandlerFunc) http.HandlerFunc {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok { // a pattern with no method, such as the "/" catch-all
		method, path = "", pattern
	}
	switch {
	case pattern == "POST /api/v4/session", isProbe(path), path == "/", isRunnerRoute(path), strings.Contains(path, "/members"):
		return h // no token needed; git (GIT-71) and runners (GIT-72) have their own checks; members check inline
	case path == "/api/v4/user", strings.HasPrefix(path, "/api/v4/user/"), path == "/api/v4/session", path == "/api/v4/projects", path == "/api/v4/ci/lint",
		strings.HasPrefix(path, "/api/v4/groups"), strings.Contains(path, "personal_access_tokens"),
		method == "GET" && strings.HasPrefix(path, "/api/v4/users"):
		return h // any signed-in user; the handler filters what they may see
	case path == "/api/v4/projects/{id}":
		return s.needRole(accounts.Guest, h)
	case strings.HasPrefix(path, "/api/v4/projects/{id}/protected_branches") && method != http.MethodGet:
		return s.needRole(accounts.Maintainer, h)
	case strings.HasPrefix(path, "/api/v4/projects/{id}/"):
		if method == http.MethodGet || strings.HasSuffix(path, "/ci/lint") {
			return s.needRole(accounts.Reporter, h)
		}
		return s.needRole(accounts.Developer, h)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if p, _ := caller(r); !p.user.IsAdmin {
			errForbidden.Write(w)
			return
		}
		h(w, r)
	}
}

// needRole answers 404 for a project the caller cannot see and 403 for one they can but may not use.
func (s *Server) needRole(level int, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, _ := caller(r)
		proj := s.lookup(r.PathValue("id"))
		if proj == nil {
			errs.ProjectNotFound.Write(w)
			return
		}
		have, err := s.cfg.Users.Role(r.Context(), p.user, proj.ID, proj.Path)
		switch {
		case err != nil:
			errs.Internal(err.Error()).Write(w)
		case have == 0:
			errs.ProjectNotFound.Write(w)
		case have < level:
			errForbidden.Write(w)
		default:
			h(w, r)
		}
	}
}

// isProbe is true for the endpoints a load balancer calls: no token, no rate limit, not logged.
func isProbe(path string) bool { return path == "/health" || path == "/ready" }
