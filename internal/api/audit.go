package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/errs"
)

// statusWriter remembers the status code; Unwrap keeps http.ResponseController (and so streaming) working.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) Flush() { _ = http.NewResponseController(w.ResponseWriter).Flush() }

// audited says whether a request is a write worth a row: it is not a read, a clone, a lint check or
// a runner's job traffic (a trace update every few seconds would bury everything else), and either
// a signed-in user made it or it is a runner registering.
func audited(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return false
	}
	path := r.URL.Path
	if strings.HasSuffix(path, "/git-upload-pack") || strings.HasSuffix(path, "/ci/lint") || strings.HasPrefix(path, "/api/v4/jobs/") {
		return false
	}
	_, signedIn := caller(r)
	return signedIn || strings.HasPrefix(path, "/api/v4/runners")
}

// audit records the writes that go through h. Only the method, path, route, user, project and
// status are kept, so no token, password or body can reach the log.
func (s *Server) audit(route string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		h(sw, r)
		if !audited(r) {
			return
		}
		e := accounts.AuditEntry{Method: r.Method, Path: r.URL.Path, Route: route, Status: sw.status}
		if p, ok := caller(r); ok {
			e.UserID = p.user.ID
		}
		if proj := s.auditProject(r); proj != nil {
			e.ProjectID = proj.ID
		}
		_ = s.cfg.Users.Audit(r.Context(), e) // a full disk must not turn a finished write into an error
	}
}

func (s *Server) auditProject(r *http.Request) *Project {
	if id := r.PathValue("id"); id != "" && strings.HasPrefix(r.URL.Path, "/api/v4/projects/") {
		return s.lookup(id)
	}
	if repo, _, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), ".git/"); ok {
		return s.projectByPath(repo)
	}
	return nil
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.service(w, r); !ok {
		return
	}
	total, err := s.cfg.Users.AuditCount(r.Context())
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	from, to := paginate(w, r, total)
	page, err := s.cfg.Users.AuditPage(r.Context(), from, to-from)
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	out := []map[string]any{}
	for _, e := range page {
		out = append(out, map[string]any{
			"id": e.ID, "created_at": e.At.Format(time.RFC3339), "author_id": e.UserID, "method": e.Method,
			"path": e.Path, "route": e.Route, "project_id": e.ProjectID, "status": e.Status,
		})
	}
	writeJSON(w, http.StatusOK, out)
}
