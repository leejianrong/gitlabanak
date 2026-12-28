package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/errs"
)

var errForbidden = errs.Err{Status: http.StatusForbidden, Key: "message", Text: "403 Forbidden"}

func groupJSON(g accounts.Group) map[string]any {
	return map[string]any{"id": g.ID, "name": g.Name, "path": g.Path, "full_path": g.Path, "created_at": g.CreatedAt.Format(time.RFC3339)}
}

func memberJSON(r *http.Request, m accounts.Member) map[string]any {
	out := userJSON(r, m.User)
	out["access_level"] = m.Level
	return out
}

// service returns the caller, or answers 501 in the test double, which has no accounts.
func (s *Server) service(w http.ResponseWriter, r *http.Request) (principal, bool) {
	p, ok := caller(r)
	if !ok {
		errs.NotImplemented.Write(w)
	}
	return p, ok
}

func (s *Server) createGroup(w http.ResponseWriter, r *http.Request) {
	p, ok := s.service(w, r)
	if !ok {
		return
	}
	var in struct{ Name, Path string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		errs.BadRequest("invalid JSON").Write(w)
		return
	}
	g, err := s.cfg.Users.CreateGroup(r.Context(), in.Name, in.Path, p.user.ID)
	if err != nil {
		userError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, groupJSON(g))
}

func (s *Server) listGroups(w http.ResponseWriter, r *http.Request) {
	p, ok := s.service(w, r)
	if !ok {
		return
	}
	only := p.user.ID // admins see every group
	if p.user.IsAdmin {
		only = 0
	}
	all, err := s.cfg.Users.Groups(r.Context(), only)
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	out := []map[string]any{}
	for _, g := range all {
		out = append(out, groupJSON(g))
	}
	from, to := paginate(w, r, len(out))
	writeJSON(w, http.StatusOK, out[from:to])
}

// members is the add, list, set and remove of one membership table, for a group or a project.
type members struct {
	list   func() ([]accounts.Member, error)
	set    func(user, level int) error
	remove func(user int) error
}

// group looks up the group in the path for a caller who may see it (404 otherwise), and the caller's level.
func (s *Server) group(w http.ResponseWriter, r *http.Request) (accounts.Group, principal, int, bool) {
	p, ok := s.service(w, r)
	if !ok {
		return accounts.Group{}, p, 0, false
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	g, err := s.cfg.Users.Group(r.Context(), id)
	level := 0
	if err == nil {
		level, err = s.cfg.Users.GroupLevel(r.Context(), p.user, g.ID)
	}
	if errors.Is(err, accounts.ErrMissing) || (err == nil && level == 0) {
		errs.Err{Status: http.StatusNotFound, Key: "message", Text: "404 Group Not Found"}.Write(w)
		return g, p, 0, false
	}
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return g, p, 0, false
	}
	return g, p, level, true
}

func (s *Server) getGroup(w http.ResponseWriter, r *http.Request) {
	if g, _, _, ok := s.group(w, r); ok {
		writeJSON(w, http.StatusOK, groupJSON(g))
	}
}

func (s *Server) groupMembers(w http.ResponseWriter, r *http.Request) {
	g, _, level, ok := s.group(w, r)
	if !ok {
		return
	}
	u := s.cfg.Users
	s.members(w, r, level >= accounts.Owner, members{
		func() ([]accounts.Member, error) { return u.GroupMembers(r.Context(), g.ID) },
		func(user, l int) error { return u.SetGroupMember(r.Context(), g.ID, user, l) },
		func(user int) error { return u.RemoveGroupMember(r.Context(), g.ID, user) },
	})
}

func (s *Server) projectMembers(w http.ResponseWriter, r *http.Request) {
	p, ok := s.service(w, r)
	if !ok {
		return
	}
	proj := s.project(w, r)
	if proj == nil {
		return
	}
	level, err := s.cfg.Users.Role(r.Context(), p.user, proj.ID, proj.Path)
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	if level == 0 {
		errs.ProjectNotFound.Write(w)
		return
	}
	u := s.cfg.Users
	s.members(w, r, level >= accounts.Maintainer, members{
		func() ([]accounts.Member, error) { return u.ProjectMembers(r.Context(), proj.ID) },
		func(user, l int) error { return u.SetProjectMember(r.Context(), proj.ID, user, l) },
		func(user int) error { return u.RemoveProjectMember(r.Context(), proj.ID, user) },
	})
}

// members serves GET (list), POST and PUT (add or change) and DELETE for a membership table. A
// caller who can see the group or project may list; only one who may manage can change.
func (s *Server) members(w http.ResponseWriter, r *http.Request, manage bool, m members) {
	if r.Method == http.MethodGet {
		all, err := m.list()
		if err != nil {
			errs.Internal(err.Error()).Write(w)
			return
		}
		out := []map[string]any{}
		for _, x := range all {
			out = append(out, memberJSON(r, x))
		}
		from, to := paginate(w, r, len(out))
		writeJSON(w, http.StatusOK, out[from:to])
		return
	}
	if !manage {
		errForbidden.Write(w)
		return
	}
	uid, _ := strconv.Atoi(r.PathValue("uid"))
	if r.Method == http.MethodDelete {
		if err := m.remove(uid); err != nil {
			userError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var in struct {
		UserID      int `json:"user_id"`
		AccessLevel int `json:"access_level"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		errs.BadRequest("invalid JSON").Write(w)
		return
	}
	if uid == 0 {
		uid = in.UserID
	}
	if err := m.set(uid, in.AccessLevel); err != nil {
		if errors.Is(err, accounts.ErrLevel) {
			errs.BadRequest("access_level does not have a valid value").Write(w)
			return
		}
		userError(w, err)
		return
	}
	u, err := s.cfg.Users.Get(r.Context(), uid)
	if err != nil {
		userError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, memberJSON(r, accounts.Member{User: u, Level: in.AccessLevel}))
}
