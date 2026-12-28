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

func tokenJSON(t accounts.Token) map[string]any {
	return map[string]any{
		"id": t.ID, "name": t.Name, "revoked": t.Revoked, "scopes": t.Scopes, "user_id": t.UserID,
		"active": !t.Revoked, "created_at": t.CreatedAt.Format(time.RFC3339),
	}
}

// createToken makes a token for a user: the caller themselves, or any user when the caller is an admin.
// The token text is in this response and nowhere else; only its hash is stored.
func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	p, ok := caller(r)
	if !ok {
		errs.NotImplemented.Write(w)
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	if id != p.user.ID && !p.user.IsAdmin {
		errs.Err{Status: http.StatusForbidden, Key: "message", Text: "403 Forbidden"}.Write(w)
		return
	}
	var in struct {
		Name   string
		Scopes []string
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		errs.BadRequest("invalid JSON").Write(w)
		return
	}
	t, plain, err := s.cfg.Users.CreateToken(r.Context(), id, in.Name, in.Scopes)
	switch {
	case errors.Is(err, accounts.ErrScope):
		errs.BadRequest("scopes does not have a valid value").Write(w)
	case err != nil:
		errs.Internal(err.Error()).Write(w)
	default:
		out := tokenJSON(t)
		out["token"] = plain
		writeJSON(w, http.StatusCreated, out)
	}
}

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) {
	p, ok := caller(r)
	if !ok {
		errs.NotImplemented.Write(w)
		return
	}
	all, err := s.cfg.Users.ListTokens(r.Context(), p.user.ID)
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	out := []map[string]any{}
	for _, t := range all {
		out = append(out, tokenJSON(t))
	}
	from, to := paginate(w, r, len(out))
	writeJSON(w, http.StatusOK, out[from:to])
}

func (s *Server) revokeToken(w http.ResponseWriter, r *http.Request) {
	p, ok := caller(r)
	if !ok {
		errs.NotImplemented.Write(w)
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	if err := s.cfg.Users.RevokeToken(r.Context(), p.user.ID, id); err != nil {
		userError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
