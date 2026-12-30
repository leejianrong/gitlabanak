package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/db"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

var wildcard = regexp.MustCompile(`\{[^}]*\}`)

// openRoutes calls every registered route, plus the git paths the catch-all serves, with the given
// credentials and returns the "METHOD path" of each one that did not answer 401.
func openRoutes(t *testing.T, header http.Header) []string {
	t.Helper()
	s, h, err := build(Config{
		Token:    token,
		Default:  ProjectSpec{ID: 100, Path: "group/project", DefaultBranch: "main"},
		NewStore: func(_ int, branch string) (*gitstore.Store, error) { return gitstore.New(branch) },
	})
	if err != nil {
		t.Fatal(err)
	}
	probes := []string{"GET /group/project.git/info/refs?service=git-upload-pack", "POST /group/project.git/git-upload-pack", "POST /group/project.git/git-receive-pack", "GET /api/v4/not-built"}
	for _, p := range s.patterns {
		if p != "/" { // the catch-all is covered by the git and unknown paths above
			probes = append(probes, wildcard.ReplaceAllString(p, "1"))
		}
	}
	var open []string
	for _, probe := range probes {
		method, path, _ := strings.Cut(probe, " ")
		req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
		req.Header = header.Clone()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			open = append(open, probe)
		}
	}
	slices.Sort(open)
	return open
}

// The runner routes take any token today (GIT-72 and GIT-73 replace that), and /health is open on
// purpose. This list may only shrink: a new route that answers without credentials fails here.
var knownOpen = []string{
	"DELETE /api/v4/runners",
	"GET /api/v4/jobs/1/artifacts",
	"GET /health",
	"GET /ready",
	"PATCH /api/v4/jobs/1/trace",
	"POST /api/v4/jobs/1/artifacts",
	"POST /api/v4/jobs/request",
	"POST /api/v4/runners",
	"POST /api/v4/runners/verify",
	"PUT /api/v4/jobs/1",
}

func TestRoutesThatAnswerWithoutAValidToken(t *testing.T) {
	for name, header := range map[string]http.Header{
		"no token":  {},
		"bad token": {"Private-Token": {"wrong"}},
	} {
		got := openRoutes(t, header)
		t.Logf("%s: %d routes answer something other than 401:\n  %s", name, len(got), strings.Join(got, "\n  "))
		if !slices.Equal(got, knownOpen) {
			t.Errorf("%s: open routes changed.\n got %q\nwant %q", name, got, knownOpen)
		}
	}
}

// What a signed-in user with no role anywhere may do in service mode. Everything else must refuse.
var openToAnyUser = []string{
	"GET /health", "GET /ready", "GET /api/v4/user", "DELETE /api/v4/session", "GET /api/v4/session", "GET /api/v4/users", "GET /api/v4/users/1", "GET /api/v4/projects", "GET /api/v4/groups",
	"GET /api/v4/personal_access_tokens", "POST /api/v4/groups", "POST /api/v4/users/1/personal_access_tokens",
	"POST /api/v4/ci/lint", "DELETE /api/v4/personal_access_tokens/1", "GET /api/v4/user/keys", "GET /api/v4/users/1/keys",
}

// In service mode only /health and /ready answer a caller with no credentials or a made-up one. The runner
// routes take their token from the body, so the probe sends one there too.
func TestServiceModeHasNoOpenRoutes(t *testing.T) {
	s, h, _ := serviceBuild(t)
	for _, p := range s.patterns {
		if p == "/" || p == "GET /health" || p == "GET /ready" {
			continue
		}
		probe := wildcard.ReplaceAllString(strings.Replace(p, "projects/{id}", "projects/100", 1), "1")
		method, path, _ := strings.Cut(probe, " ")
		for _, hdr := range []http.Header{{}, {"Private-Token": {"made-up"}, "Job-Token": {"made-up"}}} {
			req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(`{"token":"made-up"}`))
			req.Header = hdr.Clone()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code/100 == 2 {
				t.Errorf("%s answered %d to %v", probe, rec.Code, hdr)
			}
		}
	}
}

// A user who belongs to nothing gets no further than the list above: every other route answers 401, 403,
// 404 or 501, never a success. This is the walk that keeps a new route from shipping unguarded.
func serviceBuild(t *testing.T) (*Server, http.Handler, *accounts.Store) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	users := accounts.New(d, nil, nil)
	_ = users.EnsureRoot(t.Context())
	_, _, _ = users.CreateToken(t.Context(), 1, "spare", nil) // walks revoke token 1; the bootstrap token must not be it
	_ = users.EnsureToken(t.Context(), 1, "bootstrap", token, []string{"api"})
	s, h, err := build(Config{
		Token: token, Users: users,
		Default:  ProjectSpec{ID: 100, Path: "group/project", DefaultBranch: "main"},
		NewStore: func(_ int, branch string) (*gitstore.Store, error) { return gitstore.New(branch) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, h, users
}

func TestServiceModeRoutesRefuseAUserWithNoRole(t *testing.T) {
	s, h, users := serviceBuild(t)
	nobody, _ := users.Create(t.Context(), accounts.NewUser{Username: "nobody"})
	_, _, _ = users.CreateToken(t.Context(), nobody.ID, "spare", nil) // the walk revokes token 1, so it must not be the one in use
	_, plain, _ := users.CreateToken(t.Context(), nobody.ID, "t", nil)
	var wrong []string
	for _, p := range s.patterns {
		if p == "/" {
			continue
		}
		probe := wildcard.ReplaceAllString(strings.Replace(p, "projects/{id}", "projects/100", 1), "1") // 100 is the project that exists
		method, path, _ := strings.Cut(probe, " ")
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader("{}"))
		req.Header.Set("PRIVATE-TOKEN", plain)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code/100 == 2 && !slices.Contains(openToAnyUser, probe) {
			wrong = append(wrong, probe+" -> "+strconv.Itoa(rec.Code))
		}
	}
	if len(wrong) > 0 {
		t.Errorf("a user with no role got through on:\n  %s", strings.Join(wrong, "\n  "))
	}
}
