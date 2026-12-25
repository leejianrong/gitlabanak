package api

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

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

// In service mode only /health may be open (GIT-70 and GIT-72). It stays skipped until the mode exists (GIT-66).
func TestServiceModeHasNoOpenRoutes(t *testing.T) {
	t.Skip("service mode arrives with GIT-66; then build the server in that mode and want []string{\"GET /health\"}")
}
