package api

import (
	"net/http"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/errs"
)

// In service mode a runner registers with a project's or group's registration token and is then
// known by a token of its own. Nothing else is accepted (the double takes any token).

func refuseRunner(w http.ResponseWriter) {
	writeJSON(w, http.StatusForbidden, map[string]string{"message": "403 Forbidden"})
}

// serviceRunner serves POST /runners (register) and POST /runners/verify.
func (s *Server) serviceRunner(w http.ResponseWriter, r *http.Request, register bool) {
	tok, description := runnerBody(r)
	if !register {
		run, err := s.cfg.Users.RunnerByToken(r.Context(), tok)
		if err != nil {
			refuseRunner(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": run.ID, "token": tok, "token_expires_at": nil})
		return
	}
	run, own, err := s.cfg.Users.Register(r.Context(), tok, description)
	if err != nil {
		refuseRunner(w)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": run.ID, "token": own, "token_expires_at": nil})
}

func (s *Server) serviceUnregister(w http.ResponseWriter, r *http.Request) {
	if err := s.cfg.Users.DeleteRunner(r.Context(), runnerToken(r)); err != nil {
		refuseRunner(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// resetProjectRegistration and resetGroupRegistration issue a new registration token, shown once.
// Maintainers may do it for a project and owners for a group.
func (s *Server) resetProjectRegistration(w http.ResponseWriter, r *http.Request) {
	p, ok := s.service(w, r)
	if !ok {
		return
	}
	proj := s.project(w, r)
	if proj == nil {
		return
	}
	level, err := s.cfg.Users.Role(r.Context(), p.user, proj.ID, proj.Path)
	if err == nil && level < accounts.Maintainer {
		errForbidden.Write(w)
		return
	}
	s.issueRegistration(w, r, proj.ID, 0, err)
}

func (s *Server) resetGroupRegistration(w http.ResponseWriter, r *http.Request) {
	g, _, level, ok := s.group(w, r)
	if !ok {
		return
	}
	if level < accounts.Owner {
		errForbidden.Write(w)
		return
	}
	s.issueRegistration(w, r, 0, g.ID, nil)
}

func (s *Server) issueRegistration(w http.ResponseWriter, r *http.Request, projectID, groupID int, err error) {
	var tok string
	if err == nil {
		tok, err = s.cfg.Users.ResetRegistrationToken(r.Context(), projectID, groupID)
	}
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"token": tok})
}
