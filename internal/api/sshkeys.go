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

func keyJSON(k accounts.SSHKey) map[string]any {
	return map[string]any{
		"id": k.ID, "title": k.Title, "key": k.Key, "fingerprint_sha256": k.Fingerprint,
		"created_at": k.CreatedAt.Format(time.RFC3339), "expires_at": nil, "usage_type": "auth",
	}
}

func keyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, accounts.ErrKeyInvalid):
		errs.BadRequest("Key is invalid").Write(w)
	case errors.Is(err, accounts.ErrKeyTaken):
		errs.BadRequest("Key has already been taken").Write(w)
	case errors.Is(err, accounts.ErrMissing):
		errs.Err{Status: http.StatusNotFound, Key: "message", Text: "404 Key Not Found"}.Write(w)
	default:
		errs.Internal(err.Error()).Write(w)
	}
}

// keyOwner is the user a keys route acts on: the caller for /user/keys, the user in the path for
// /users/:id/keys. Changing another user's keys needs an administrator, which the guard checks.
func (s *Server) keyOwner(w http.ResponseWriter, r *http.Request) (int, bool) {
	p, ok := s.service(w, r)
	if !ok {
		return 0, false
	}
	if r.PathValue("id") == "" {
		return p.user.ID, true
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	if _, err := s.cfg.Users.Get(r.Context(), id); err != nil {
		userError(w, err)
		return 0, false
	}
	return id, true
}

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.keyOwner(w, r)
	if !ok {
		return
	}
	all, err := s.cfg.Users.SSHKeys(r.Context(), uid)
	if err != nil {
		keyError(w, err)
		return
	}
	out := []map[string]any{}
	for _, k := range all {
		out = append(out, keyJSON(k))
	}
	from, to := paginate(w, r, len(out))
	writeJSON(w, http.StatusOK, out[from:to])
}

func (s *Server) getKey(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.keyOwner(w, r)
	if !ok {
		return
	}
	id, _ := strconv.Atoi(r.PathValue("kid"))
	k, err := s.cfg.Users.SSHKey(r.Context(), uid, id)
	if err != nil {
		keyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, keyJSON(k))
}

func (s *Server) addKey(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.keyOwner(w, r)
	if !ok {
		return
	}
	var in struct{ Title, Key string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		errs.BadRequest("invalid JSON").Write(w)
		return
	}
	k, err := s.cfg.Users.AddSSHKey(r.Context(), uid, in.Title, in.Key)
	if err != nil {
		keyError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, keyJSON(k))
}

func (s *Server) deleteKey(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.keyOwner(w, r)
	if !ok {
		return
	}
	id, _ := strconv.Atoi(r.PathValue("kid"))
	if err := s.cfg.Users.DeleteSSHKey(r.Context(), uid, id); err != nil {
		keyError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
