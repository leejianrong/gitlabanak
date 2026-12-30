package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/errs"
)

const (
	sessionCookie = "gitlabanak_session"
	sessionTTL    = 24 * time.Hour
	loginsPerMin  = 10 // per client address; an argon2 check is slow, but not slow enough to ignore
)

// csrfToken is derived from the session secret, so nothing more is stored. The browser gets it
// from the login response and sends it back in X-CSRF-Token; a page on another site can neither
// read it nor the HttpOnly cookie it comes from.
func csrfToken(secret string) string {
	h := sha256.Sum256([]byte("csrf:" + secret))
	return hex.EncodeToString(h[:])
}

func (s *Server) setSessionCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.external != nil && s.external.Scheme == "https",
	})
}

// sessionAuth authenticates an API request that carries only the session cookie. Writes also need
// the CSRF header; without it the request is refused like any unauthenticated one.
func (s *Server) sessionAuth(r *http.Request) (principal, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || !strings.HasPrefix(r.URL.Path, "/api/v4/") {
		return principal{}, false
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
	default:
		if r.Header.Get("X-CSRF-Token") != csrfToken(c.Value) {
			return principal{}, false
		}
	}
	u, err := s.cfg.Users.Session(r.Context(), c.Value)
	if err != nil {
		return principal{}, false
	}
	return principal{u, []string{"api"}}, true
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if ok, wait := s.logins.allow(s.clientIP(r)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"message": "Retry later"})
		return
	}
	var in struct{ Username, Password string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		errs.BadRequest("invalid JSON").Write(w)
		return
	}
	u, err := s.cfg.Users.CheckPassword(r.Context(), in.Username, in.Password)
	if err != nil {
		errs.Unauthorized.Write(w)
		return
	}
	secret, err := s.cfg.Users.CreateSession(r.Context(), u.ID, sessionTTL)
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	s.setSessionCookie(w, secret, int(sessionTTL.Seconds()))
	_ = s.cfg.Users.Audit(r.Context(), accounts.AuditEntry{UserID: u.ID, Method: r.Method, Path: r.URL.Path, Route: "POST /api/v4/session", Status: http.StatusCreated})
	writeJSON(w, http.StatusCreated, map[string]any{"user": userJSON(r, u), "csrf_token": csrfToken(secret)})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = s.cfg.Users.EndSession(r.Context(), c.Value)
	}
	s.setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

// currentSession tells a page that has just loaded who it is signed in as, and gives it the CSRF
// token again, since the page keeps that in memory only.
func (s *Server) currentSession(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(sessionCookie)
	p, ok := caller(r)
	if err != nil || !ok {
		errs.Unauthorized.Write(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": userJSON(r, p.user), "csrf_token": csrfToken(c.Value)})
}
