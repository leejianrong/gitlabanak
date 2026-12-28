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

// The test double has one user that every token acts as.
var doubleUser = accounts.User{ID: 1, Username: "root", Name: "Administrator", IsAdmin: true}

func userJSON(r *http.Request, u accounts.User) map[string]any {
	state := "active"
	if u.Blocked {
		state = "blocked"
	}
	out := map[string]any{
		"id": u.ID, "username": u.Username, "name": u.Name, "state": state, "is_admin": u.IsAdmin,
		"avatar_url": "", "web_url": baseURL(r) + "/" + u.Username,
	}
	if !u.CreatedAt.IsZero() {
		out["created_at"] = u.CreatedAt.Format(time.RFC3339)
		out["email"] = u.Email
	}
	return out
}

// currentUser is root until personal access tokens (GIT-68) say who is calling.
func (s *Server) currentUser(w http.ResponseWriter, r *http.Request) {
	u := doubleUser
	if s.cfg.Users != nil {
		var err error
		if u, err = s.cfg.Users.Get(r.Context(), doubleUser.ID); err != nil {
			errs.Internal(err.Error()).Write(w)
			return
		}
	}
	writeJSON(w, http.StatusOK, userJSON(r, u))
}

func (s *Server) allUsers(r *http.Request) ([]accounts.User, error) {
	if s.cfg.Users == nil {
		return []accounts.User{doubleUser}, nil
	}
	return s.cfg.Users.List(r.Context())
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	all, err := s.allUsers(r)
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	out := []map[string]any{}
	for _, u := range all {
		if name := r.URL.Query().Get("username"); name == "" || name == u.Username {
			out = append(out, userJSON(r, u))
		}
	}
	from, to := paginate(w, r, len(out))
	writeJSON(w, http.StatusOK, out[from:to])
}

// The routes below need the user store, so they answer 501 in the test double.

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Users == nil {
		errs.NotImplemented.Write(w)
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	u, err := s.cfg.Users.Get(r.Context(), id)
	if err != nil {
		userError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, userJSON(r, u))
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Users == nil {
		errs.NotImplemented.Write(w)
		return
	}
	var in struct {
		Username, Name, Email, Password string
		Admin                           bool
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		errs.BadRequest("invalid JSON").Write(w)
		return
	}
	u, err := s.cfg.Users.Create(r.Context(), accounts.NewUser{Username: in.Username, Name: in.Name, Email: in.Email, Password: in.Password, Admin: in.Admin})
	if err != nil {
		userError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, userJSON(r, u))
}

func (s *Server) blockUser(w http.ResponseWriter, r *http.Request) { s.setBlocked(w, r, true) }

func (s *Server) unblockUser(w http.ResponseWriter, r *http.Request) { s.setBlocked(w, r, false) }

func (s *Server) setBlocked(w http.ResponseWriter, r *http.Request, blocked bool) {
	if s.cfg.Users == nil {
		errs.NotImplemented.Write(w)
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	if id == doubleUser.ID && blocked {
		errs.BadRequest("The bootstrap administrator cannot be blocked").Write(w)
		return
	}
	if err := s.cfg.Users.SetBlocked(r.Context(), id, blocked); err != nil {
		userError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, blocked)
}

func userError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, accounts.ErrMissing):
		errs.Err{Status: http.StatusNotFound, Key: "message", Text: "404 User Not Found"}.Write(w)
	case errors.Is(err, accounts.ErrExists):
		errs.Err{Status: http.StatusConflict, Key: "message", Text: "Username has already been taken"}.Write(w)
	case errors.Is(err, accounts.ErrInvalid):
		errs.BadRequest(err.Error()).Write(w)
	default:
		errs.Internal(err.Error()).Write(w)
	}
}
