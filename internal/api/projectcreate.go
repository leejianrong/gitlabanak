package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/errs"
)

var projectSlug = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$`)

// createProjectAPI serves POST /projects. With no namespace_id the project goes in the caller's own
// namespace and they own it; in a group the caller needs maintainer.
func (s *Server) createProjectAPI(w http.ResponseWriter, r *http.Request) {
	who, ok := s.service(w, r)
	if !ok {
		return
	}
	var in struct {
		Name          string `json:"name"`
		Path          string `json:"path"`
		NamespaceID   int    `json:"namespace_id"`
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		errs.BadRequest("invalid JSON").Write(w)
		return
	}
	if in.Path == "" {
		in.Path = in.Name
	}
	if !projectSlug.MatchString(in.Path) || strings.HasSuffix(in.Path, ".git") || strings.HasSuffix(in.Path, ".atom") {
		errs.BadRequest("path is missing or invalid").Write(w)
		return
	}
	if in.DefaultBranch == "" {
		in.DefaultBranch = "main"
	}
	ns, personal := who.user.Username, true
	if in.NamespaceID != 0 {
		g, err := s.cfg.Users.Group(r.Context(), in.NamespaceID)
		level := 0
		if err == nil {
			level, err = s.cfg.Users.GroupLevel(r.Context(), who.user, g.ID)
		}
		switch {
		case errors.Is(err, accounts.ErrMissing) || (err == nil && level == 0):
			errs.Err{Status: http.StatusNotFound, Key: "message", Text: "404 Namespace Not Found"}.Write(w)
			return
		case err != nil:
			errs.Internal(err.Error()).Write(w)
			return
		case level < accounts.Maintainer:
			errForbidden.Write(w)
			return
		}
		ns, personal = g.Path, false
	}
	full := ns + "/" + in.Path

	s.mu.Lock()
	defer s.mu.Unlock()
	next := 100
	for id, p := range s.projects {
		if strings.EqualFold(p.Path, full) {
			errs.Err{Status: http.StatusBadRequest, Key: "message", Text: "Failed to create repository: path has already been taken"}.Write(w)
			return
		}
		next = max(next, id+1)
	}
	p, err := s.addProject(r.Context(), next, full, in.DefaultBranch)
	if err == nil && personal {
		err = s.cfg.Users.SetProjectMember(r.Context(), p.ID, who.user.ID, accounts.Owner)
	}
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	writeJSON(w, http.StatusCreated, projectJSON(r, p))
}
