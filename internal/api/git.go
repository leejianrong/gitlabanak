package api

import (
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/errs"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

// gitHTTP serves git's smart HTTP protocol at /<namespace>/<name>.git/... and reports whether
// the request was one. Clients authenticate with any username and the token as password.
func (s *Server) gitHTTP(w http.ResponseWriter, r *http.Request) bool {
	repo, rest, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), ".git/")
	if !ok {
		return false
	}
	var service string
	switch {
	case r.Method == http.MethodGet && rest == "info/refs":
		service = r.URL.Query().Get("service")
	case r.Method == http.MethodPost && (rest == gitstore.UploadPack || rest == gitstore.ReceivePack):
		service = rest
	default:
		return false
	}
	if service != gitstore.UploadPack && service != gitstore.ReceivePack {
		http.Error(w, "unsupported service", http.StatusForbidden)
		return true
	}
	p := s.projectByPath(repo)
	if p == nil {
		http.Error(w, "repository not found", http.StatusNotFound)
		return true
	}
	if !s.mayUseRepo(w, r, p, service) {
		return true
	}
	w.Header().Set("Cache-Control", "no-cache")
	if rest == "info/refs" {
		w.Header().Set("Content-Type", "application/x-"+service+"-advertisement")
		if err := p.Store.Advertise(service, w); err != nil {
			errs.Internal(err.Error()).Write(w)
		}
		return true
	}
	body := io.Reader(r.Body)
	if r.Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(r.Body)
		if err != nil {
			errs.BadRequest("bad gzip body").Write(w)
			return true
		}
		defer func() { _ = zr.Close() }()
		body = zr
	}
	w.Header().Set("Content-Type", "application/x-"+service+"-result")
	ctx := r.Context()
	if service == gitstore.ReceivePack {
		rules, err := s.pushRules(r, p)
		if err != nil {
			errs.Internal(err.Error()).Write(w)
			return true
		}
		if rules != nil {
			ctx = gitstore.WithPushRules(ctx, rules)
		}
	}
	if err := p.Store.Serve(ctx, service, body, w); err != nil {
		slog.Error("git service failed", "service", service, "err", err)
		errs.Internal(err.Error()).Write(w)
	}
	return true
}

// mayUseRepo is the service-mode check for git over HTTP: cloning needs reporter, pushing developer.
// A project the caller has no role on does not exist as far as git is told. A request with no
// signed-in user is a CI job's token, which may clone its own project and never push.
func (s *Server) mayUseRepo(w http.ResponseWriter, r *http.Request, p *Project, service string) bool {
	if s.cfg.Users == nil {
		return true
	}
	push := service == gitstore.ReceivePack
	who, ok := caller(r)
	if !ok { // a running job's token: its own project, fetch only
		if job, _ := r.Context().Value(jobProjectKey{}).(*Project); job != p || push {
			http.Error(w, "a job token reaches only its own project, and cannot push", http.StatusForbidden)
			return false
		}
		return true
	}
	level, err := s.cfg.Users.Role(r.Context(), who.user, p.ID, p.Path)
	need := accounts.Reporter
	if push {
		need = accounts.Developer
	}
	switch {
	case err != nil:
		http.Error(w, "internal error", http.StatusInternalServerError)
	case level == 0:
		http.Error(w, "repository not found", http.StatusNotFound)
	case level < need:
		http.Error(w, "forbidden", http.StatusForbidden)
	default:
		return true
	}
	return false
}

func (s *Server) projectByPath(path string) *Project {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.projects {
		if p.Path == path {
			return p
		}
	}
	return nil
}
