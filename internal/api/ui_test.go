package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

func TestUIAnswersOnlyPathsNoRouteClaims(t *testing.T) {
	h, err := New(Config{Token: token, UI: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ui")) }), Default: ProjectSpec{ID: 100, Path: "group/project", DefaultBranch: "main"},
		NewStore: func(_ int, b string) (*gitstore.Store, error) { return gitstore.New(b) }})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	for path, want := range map[string]int{"/": 200, "/projects/7/pipelines": 200, "/api/v4/projects/100": 401, "/_admin/state": 401, "/metrics": 401, "/group/project.git/info/refs": 401} {
		if code, _ := get(t, srv.URL+path, nil); code != want {
			t.Errorf("GET %s = %d, want %d", path, code, want)
		}
	}
	if code, _ := do(t, "POST", srv.URL+"/projects/7", nil, ""); code != 401 {
		t.Errorf("POST to a UI path = %d, want 401", code)
	}
}

// A browser answers a Basic challenge with a login dialog, which would hang a fetch from the UI.
// Only git, which sends credentials only after a challenge, gets one.
func TestOnlyGitGetsABasicChallenge(t *testing.T) {
	srv := serviceServer(t)
	for path, want := range map[string]string{
		"/api/v4/user":    "",
		"/api/v4/session": "",
		"/group/project.git/info/refs?service=git-upload-pack": `Basic realm="GitLab"`,
	} {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", srv.URL+path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if got := resp.Header.Get("WWW-Authenticate"); resp.StatusCode != 401 || got != want {
			t.Errorf("GET %s = %d, WWW-Authenticate %q, want 401 and %q", path, resp.StatusCode, got, want)
		}
	}
}
