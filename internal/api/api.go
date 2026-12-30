// Package api serves the GitLab v4 REST surface.
package api

import (
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/errs"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
	"github.com/leejianrong/gitlabanak/internal/state"
)

type Project struct {
	ID            int
	Path          string // namespace/name, used in clone URLs
	DefaultBranch string
	Store         *gitstore.Store
	pipes         pipelines
	mrs           mergeRequests
}

type ProjectSpec struct {
	ID            int
	Path          string
	DefaultBranch string
}

// Config describes a server. NewStore must return the store for a project, creating it
// if needed. WipeAll, when set, deletes every stored project (used by reset).
type Config struct {
	Token                           string
	Default                         ProjectSpec      // exists at start and again after reset
	Extra                           []*Project       // already-open projects found on disk at start; reset removes them
	Now                             func() time.Time // for job times; defaults to time.Now
	NewToken                        func() string    // for job tokens; defaults to random hex
	NewStore                        func(id int, branch string) (*gitstore.Store, error)
	WipeAll                         func() error
	SavePath                        func(id int, path string) error // keeps a project's clone path across restarts
	TemplatesDir                    string                          // where include:template files are read from; empty means they are skipped with a warning
	UI                              http.Handler                    // when set (service mode), serves the web UI for paths no API or git route claims
	Ready                           func(context.Context) error     // nil means always ready; service mode pings the database
	State                           state.Store                     // when set, pipelines, merge requests, traces and artifacts are kept here
	ExternalURL                     string                          // scheme and host clients reach us on (behind a TLS proxy); empty means http plus the Host header
	RatePerToken, RatePerIP         int                             // requests a minute for each token and each client address; 0 means no limit
	Users                           *accounts.Store                 // service mode only; nil means the test double's one fixed user
	MaxArtifactBytes, MaxTraceBytes int64                           // per job; 0 means GitLab's default of 100 MiB
}

type Server struct {
	cfg Config
	log requestLog

	mu       sync.RWMutex
	projects map[int]*Project

	mrIDs               atomic.Int64
	pipelineIDs, jobIDs atomic.Int64 // never reset, so ids stay unique across projects and resets

	runMu    sync.Mutex // guards every pipeline's and job's status, trace and artifacts
	jobIndex map[int]*jobRef
	now      func() time.Time
	newToken func() string
	registry runners
	external *url.URL // parsed Config.ExternalURL, or nil
	patterns []string // every route registered, for the route-walking test
	metrics  metrics
	logins   *limiter     // service mode: login attempts by client address
	limited  atomic.Int64 // requests answered 429
}

// NewServer is New that also returns the Server, for ServeSSH.
func NewServer(cfg Config) (*Server, http.Handler, error) { return build(cfg) }

// New returns the full handler. The token guards everything except /health.
func New(cfg Config) (http.Handler, error) {
	_, h, err := build(cfg)
	return h, err
}

// router records the patterns it serves, so a test can walk every route.
type router struct {
	*http.ServeMux
	patterns []string
	wrap     func(pattern string, h http.HandlerFunc) http.HandlerFunc // nil in the double
	measure  func(pattern string, h http.HandlerFunc) http.HandlerFunc
}

func (r *router) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	r.patterns = append(r.patterns, pattern)
	if r.wrap != nil {
		h = r.wrap(pattern, h)
	}
	r.ServeMux.HandleFunc(pattern, r.measure(pattern, h))
}

func build(cfg Config) (*Server, http.Handler, error) {
	s := &Server{cfg: cfg, now: cfg.Now, newToken: cfg.NewToken}
	if s.now == nil {
		s.now = time.Now
	}
	if s.newToken == nil {
		s.newToken = randomToken
	}
	if cfg.ExternalURL != "" {
		u, err := url.Parse(cfg.ExternalURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.Trim(u.Path, "/") != "" {
			return nil, nil, fmt.Errorf("GITLAB_EXTERNAL_URL must be a scheme and host such as https://git.example.com, got %q", cfg.ExternalURL)
		}
		s.external = u
	}
	if err := s.load(); err != nil {
		return nil, nil, err
	}
	for _, p := range cfg.Extra {
		s.projects[p.ID] = p
		s.attach(p)
	}
	s.cfg.MaxArtifactBytes = cmp.Or(cfg.MaxArtifactBytes, defaultLimit)
	s.cfg.MaxTraceBytes = cmp.Or(cfg.MaxTraceBytes, defaultLimit)
	if err := s.restore(); err != nil {
		return nil, nil, err
	}
	mux := &router{ServeMux: http.NewServeMux(), measure: s.measure}
	if s.cfg.Users != nil {
		mux.wrap = func(pattern string, h http.HandlerFunc) http.HandlerFunc {
			return s.audit(pattern, s.guard(pattern, h))
		}
	}
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		if cfg.Ready != nil && cfg.Ready(r.Context()) != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not ready"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /metrics", s.scrape)
	if s.cfg.Users != nil {
		s.logins = &limiter{perMinute: loginsPerMin, now: s.now}
		mux.HandleFunc("POST /api/v4/session", s.login)
		mux.HandleFunc("GET /api/v4/session", s.currentSession)
		mux.HandleFunc("DELETE /api/v4/session", s.logout)
	}
	mux.HandleFunc("GET /api/v4/user", s.currentUser)
	mux.HandleFunc("GET /api/v4/users", s.listUsers)
	mux.HandleFunc("POST /api/v4/users", s.createUser)
	mux.HandleFunc("GET /api/v4/users/{id}", s.getUser)
	mux.HandleFunc("POST /api/v4/users/{id}/personal_access_tokens", s.createToken)
	mux.HandleFunc("GET /api/v4/personal_access_tokens", s.listTokens)
	mux.HandleFunc("DELETE /api/v4/personal_access_tokens/{id}", s.revokeToken)
	mux.HandleFunc("POST /api/v4/users/{id}/block", s.blockUser)
	mux.HandleFunc("POST /api/v4/users/{id}/unblock", s.unblockUser)
	mux.HandleFunc("GET /api/v4/user/keys", s.listKeys)
	mux.HandleFunc("POST /api/v4/user/keys", s.addKey)
	mux.HandleFunc("GET /api/v4/user/keys/{kid}", s.getKey)
	mux.HandleFunc("DELETE /api/v4/user/keys/{kid}", s.deleteKey)
	mux.HandleFunc("GET /api/v4/users/{id}/keys", s.listKeys)
	mux.HandleFunc("POST /api/v4/users/{id}/keys", s.addKey)
	mux.HandleFunc("DELETE /api/v4/users/{id}/keys/{kid}", s.deleteKey)
	mux.HandleFunc("POST /api/v4/groups", s.createGroup)
	mux.HandleFunc("GET /api/v4/groups", s.listGroups)
	mux.HandleFunc("GET /api/v4/groups/{id}", s.getGroup)
	for _, scope := range []struct {
		prefix string
		h      http.HandlerFunc
	}{{"groups", s.groupMembers}, {"projects", s.projectMembers}} {
		base := "/api/v4/" + scope.prefix + "/{id}/members"
		mux.HandleFunc("GET "+base, scope.h)
		mux.HandleFunc("POST "+base, scope.h)
		mux.HandleFunc("PUT "+base+"/{uid}", scope.h)
		mux.HandleFunc("DELETE "+base+"/{uid}", scope.h)
	}
	mux.HandleFunc("POST /api/v4/projects/{id}/runners/reset_registration_token", s.resetProjectRegistration)
	mux.HandleFunc("POST /api/v4/groups/{id}/runners/reset_registration_token", s.resetGroupRegistration)
	mux.HandleFunc("GET /api/v4/audit_events", s.listAudit)
	mux.HandleFunc("GET /api/v4/projects", s.listProjects)
	mux.HandleFunc("POST /api/v4/projects", s.createProjectAPI)
	mux.HandleFunc("GET /api/v4/projects/{id}", s.getProject)
	const files = "/api/v4/projects/{id}/repository/files/{path...}"
	mux.HandleFunc("GET "+files, s.getFile)
	mux.HandleFunc("POST "+files, s.changeFile(gitstore.Create))
	mux.HandleFunc("PUT "+files, s.changeFile(gitstore.Update))
	mux.HandleFunc("DELETE "+files, s.changeFile(gitstore.Delete))
	mux.HandleFunc("GET /api/v4/projects/{id}/protected_branches", s.listProtected)
	mux.HandleFunc("POST /api/v4/projects/{id}/protected_branches", s.protect(true))
	mux.HandleFunc("GET /api/v4/projects/{id}/protected_branches/{name...}", s.getProtected)
	mux.HandleFunc("PATCH /api/v4/projects/{id}/protected_branches/{name...}", s.protect(false))
	mux.HandleFunc("DELETE /api/v4/projects/{id}/protected_branches/{name...}", s.unprotect)
	mux.HandleFunc("GET /api/v4/projects/{id}/repository/branches", s.listBranches)
	mux.HandleFunc("GET /api/v4/projects/{id}/repository/branches/{name...}", s.getBranch)
	mux.HandleFunc("POST /api/v4/projects/{id}/repository/branches", s.createBranch)
	mux.HandleFunc("GET /api/v4/projects/{id}/repository/tags", s.listTags)
	mux.HandleFunc("POST /api/v4/projects/{id}/repository/tags", s.createTag)
	mux.HandleFunc("GET /api/v4/projects/{id}/repository/tags/{name...}", s.getTag)
	mux.HandleFunc("DELETE /api/v4/projects/{id}/repository/tags/{name...}", s.deleteTag)
	mux.HandleFunc("GET /api/v4/projects/{id}/repository/commits", s.listCommits)
	mux.HandleFunc("GET /api/v4/projects/{id}/repository/commits/{sha}", s.getCommit)
	mux.HandleFunc("GET /api/v4/projects/{id}/repository/commits/{sha}/diff", s.commitDiff)
	mux.HandleFunc("GET /api/v4/projects/{id}/repository/tree", s.getTree)
	mux.HandleFunc("POST /api/v4/ci/lint", s.lintInstance)
	mux.HandleFunc("POST /api/v4/projects/{id}/ci/lint", s.lintProject)
	mux.HandleFunc("GET /api/v4/projects/{id}/ci/lint", s.lintRepoFile)
	mux.HandleFunc("POST /api/v4/runners", s.registerRunner(http.StatusCreated))
	mux.HandleFunc("POST /api/v4/runners/verify", s.registerRunner(http.StatusOK))
	mux.HandleFunc("DELETE /api/v4/runners", s.unregisterRunner)
	mux.HandleFunc("POST /api/v4/jobs/request", s.requestJob)
	mux.HandleFunc("PATCH /api/v4/jobs/{jid}/trace", s.patchTrace)
	mux.HandleFunc("PUT /api/v4/jobs/{jid}", s.updateJob)
	mux.HandleFunc("POST /api/v4/jobs/{jid}/artifacts", s.uploadArtifacts)
	mux.HandleFunc("GET /api/v4/jobs/{jid}/artifacts", s.downloadArtifacts)
	mux.HandleFunc("GET /api/v4/projects/{id}/merge_requests", s.listMRs)
	mux.HandleFunc("POST /api/v4/projects/{id}/merge_requests", s.createMR)
	mux.HandleFunc("GET /api/v4/projects/{id}/merge_requests/{iid}", s.getMR)
	mux.HandleFunc("PUT /api/v4/projects/{id}/merge_requests/{iid}", s.updateMR)
	mux.HandleFunc("PUT /api/v4/projects/{id}/merge_requests/{iid}/merge", s.mergeMR)
	mux.HandleFunc("GET /api/v4/projects/{id}/merge_requests/{iid}/commits", s.mrCommits)
	mux.HandleFunc("GET /api/v4/projects/{id}/pipelines", s.listPipelines)
	mux.HandleFunc("GET /api/v4/projects/{id}/pipelines/{pid}", s.getPipeline)
	mux.HandleFunc("GET /api/v4/projects/{id}/pipelines/{pid}/jobs", s.pipelineJobs)
	mux.HandleFunc("POST /api/v4/projects/{id}/pipeline", s.createPipeline)
	mux.HandleFunc("POST /api/v4/projects/{id}/pipelines/{pid}/retry", s.retryPipeline)
	mux.HandleFunc("POST /api/v4/projects/{id}/pipelines/{pid}/cancel", s.cancelPipeline)
	mux.HandleFunc("POST /api/v4/projects/{id}/jobs/{jid}/retry", s.retryJobHandler)
	mux.HandleFunc("POST /api/v4/projects/{id}/jobs/{jid}/cancel", s.cancelJob)
	mux.HandleFunc("GET /api/v4/projects/{id}/jobs/{jid}", s.getJob)
	mux.HandleFunc("GET /api/v4/projects/{id}/jobs/{jid}/trace", s.getTrace)
	mux.HandleFunc("GET /api/v4/projects/{id}/jobs/{jid}/artifacts", s.getJobArtifacts)
	mux.HandleFunc("POST /_admin/reset", s.reset)
	mux.HandleFunc("POST /_admin/projects", s.createProject)
	mux.HandleFunc("GET /_admin/requests", s.listRequests)
	mux.HandleFunc("GET /_admin/state", s.state)
	// Anything else is an endpoint we have not built. Say so, and the request log shows who called it.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if s.isUI(r) {
			s.cfg.UI.ServeHTTP(w, r)
		} else if !s.gitHTTP(w, r) {
			errs.NotImplemented.Write(w)
		}
	})
	s.patterns = mux.patterns
	return s, recoverPanics(s.limit(s.record(s.public(s.auth(mux))))), nil
}

type schemeKey struct{}

// baseURL is how a client reaches us: the external URL when one is set, else http plus the Host header.
func baseURL(r *http.Request) string { return scheme(r) + "://" + r.Host }

func scheme(r *http.Request) string {
	if sc, ok := r.Context().Value(schemeKey{}).(string); ok {
		return sc
	}
	return "http"
}

// public makes every handler see the external host and scheme, so absolute URLs are right behind a proxy.
func (s *Server) public(next http.Handler) http.Handler {
	if s.external == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(context.WithValue(r.Context(), schemeKey{}, s.external.Scheme))
		r.Host = s.external.Host
		next.ServeHTTP(w, r)
	})
}

func (s *Server) project(w http.ResponseWriter, r *http.Request) *Project {
	p := s.lookup(r.PathValue("id"))
	if p == nil {
		errs.ProjectNotFound.Write(w)
		return nil
	}
	return p
}

// lookup finds a project by numeric id or by its url-decoded path_with_namespace.
func (s *Server) lookup(idOrPath string) *Project {
	id, err := strconv.Atoi(idOrPath)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err == nil {
		return s.projects[id]
	}
	for _, p := range s.projects {
		if p.Path == idOrPath {
			return p
		}
	}
	return nil
}

func projectJSON(r *http.Request, p *Project) map[string]any {
	ns, name := path.Split(p.Path)
	ns = strings.TrimSuffix(ns, "/")
	return map[string]any{
		"id": p.ID, "name": name, "path": name, "path_with_namespace": p.Path, "name_with_namespace": strings.ReplaceAll(p.Path, "/", " / "),
		"default_branch": p.DefaultBranch, "http_url_to_repo": baseURL(r) + "/" + p.Path + ".git", "web_url": baseURL(r) + "/" + p.Path,
		"namespace": map[string]any{"name": ns, "path": ns, "full_path": ns},
	}
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	if p := s.project(w, r); p != nil {
		out := projectJSON(r, p)
		level := accounts.Owner // the double has one administrator
		if who, ok := caller(r); ok {
			level, _ = s.cfg.Users.Role(r.Context(), who.user, p.ID, p.Path)
		}
		out["permissions"] = map[string]any{"project_access": map[string]any{"access_level": level}}
		writeJSON(w, http.StatusOK, out)
	}
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	search := strings.ToLower(r.URL.Query().Get("search"))
	s.mu.RLock()
	var match []*Project
	for _, p := range s.projects {
		if strings.Contains(strings.ToLower(p.Path), search) {
			match = append(match, p)
		}
	}
	s.mu.RUnlock()
	if who, ok := caller(r); ok { // service mode: only projects the caller has a role on
		match = slices.DeleteFunc(match, func(p *Project) bool {
			level, err := s.cfg.Users.Role(r.Context(), who.user, p.ID, p.Path)
			return err != nil || level == 0
		})
	}
	slices.SortFunc(match, func(a, b *Project) int { return a.ID - b.ID })
	from, to := paginate(w, r, len(match))
	out := make([]map[string]any, 0, to-from)
	for _, p := range match[from:to] {
		out = append(out, projectJSON(r, p))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isProbe(r.URL.Path) && !isRunnerRoute(r.URL.Path) && !s.isUI(r) && !s.isLogin(r) {
			var ok bool
			if r, ok = s.authenticate(r); !ok {
				if strings.Contains(r.URL.Path, ".git/") { // git sends credentials only after a challenge; a browser would show a login dialog
					w.Header().Set("WWW-Authenticate", `Basic realm="GitLab"`)
				}
				errs.Unauthorized.Write(w)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type principalKey struct{}

// jobProjectKey carries the project of a running job whose token authenticated a git request.
type jobProjectKey struct{}

// principal is who a service-mode request is acting as, and what its token allows.
type principal struct {
	user   accounts.User
	scopes []string
}

// authenticate checks the request's token. In service mode it resolves a personal access
// token to a user and scope and puts them in the context; in the double, only the one
// configured token is valid.
func (s *Server) authenticate(r *http.Request) (*http.Request, bool) {
	got := r.Header.Get("PRIVATE-TOKEN")
	if got == "" {
		got = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	if _, pass, ok := r.BasicAuth(); ok { // git: any username, the token as password
		got = pass
		if job := s.runningJob(pass); job != nil && strings.Contains(r.URL.Path, ".git/") {
			// a runner cloning with gitlab-ci-token:<job token>; in service mode only its own project
			return r.WithContext(context.WithValue(r.Context(), jobProjectKey{}, job)), true
		}
	}
	if s.cfg.Users != nil && got == "" {
		if p, ok := s.sessionAuth(r); ok {
			return r.WithContext(context.WithValue(r.Context(), principalKey{}, p)), true
		}
	}
	if s.cfg.Users == nil {
		return r, subtle.ConstantTimeCompare([]byte(got), []byte(s.cfg.Token)) == 1
	}
	u, scopes, err := s.cfg.Users.Authenticate(r.Context(), got)
	if err != nil || !scopeAllows(scopes, r) {
		return r, false
	}
	return r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{u, scopes})), true
}

// scopeAllows maps a token's scopes to what a request does. A token that cannot do this gets 401.
func scopeAllows(scopes []string, r *http.Request) bool {
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	git := strings.Contains(r.URL.Path, ".git/")
	return slices.ContainsFunc(scopes, func(sc string) bool {
		switch sc {
		case "api":
			return true
		case "read_api":
			return read && !git
		case "read_repository":
			return git && (read || strings.HasSuffix(r.URL.Path, "/git-upload-pack"))
		case "write_repository":
			return git
		}
		return false
	})
}

func caller(r *http.Request) (principal, bool) {
	p, ok := r.Context().Value(principalKey{}).(principal)
	return p, ok
}

// recoverPanics keeps one bad request from taking the server down. Version 0.2.0
// crashed in its error handler, so this is a requirement and not a nicety.
func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				slog.Error("panic in handler", "path", r.URL.Path, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
				errs.Internal(fmt.Sprint(v)).Write(w)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// load builds the start state: just the default project.
func (s *Server) load() error {
	s.runMu.Lock()
	s.jobIndex = map[int]*jobRef{}
	s.runMu.Unlock()
	st, err := s.cfg.NewStore(s.cfg.Default.ID, s.cfg.Default.DefaultBranch)
	if err != nil {
		return err
	}
	p := &Project{ID: s.cfg.Default.ID, Path: s.cfg.Default.Path, DefaultBranch: s.cfg.Default.DefaultBranch, Store: st}
	s.projects = map[int]*Project{p.ID: p}
	s.attach(p)
	return nil
}
