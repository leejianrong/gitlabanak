package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

func externalServer(t *testing.T, external string) (*httptest.Server, *gitstore.Store) {
	t.Helper()
	var st *gitstore.Store
	h, err := New(Config{
		Token: token, ExternalURL: external,
		Default: ProjectSpec{ID: 100, Path: "group/project", DefaultBranch: "main"},
		NewStore: func(_ int, b string) (*gitstore.Store, error) {
			var err error
			st, err = gitstore.New(b)
			return st, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, st
}

func pageOf(t *testing.T, url string) string {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	req.Header.Set("PRIVATE-TOKEN", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return string(b) + resp.Header.Get("Link")
}

func TestExternalURLReplacesTheHostInAbsoluteURLs(t *testing.T) {
	srv, _ := externalServer(t, "https://git.example.com")
	host := strings.TrimPrefix(srv.URL, "http://")
	got := pageOf(t, srv.URL+"/api/v4/users")
	if !strings.Contains(got, "https://git.example.com/root") || strings.Contains(got, host) {
		t.Errorf("web_url should use the external URL: %s", got)
	}
}

func TestRunnersAreGivenTheExternalURLToCloneFrom(t *testing.T) {
	srv, st := externalServer(t, "https://git.example.com")
	commitFile(t, st, "main", ".gitlab-ci.yml", "j:\n  script: [x]\n")
	j := poll(t, srv.URL, "glrt-a")
	repo := j["git_info"].(map[string]any)["repo_url"].(string)
	if !strings.HasPrefix(repo, "https://gitlab-ci-token:") || !strings.HasSuffix(repo, "@git.example.com/group/project.git") {
		t.Errorf("repo_url %q", repo)
	}
}

func TestProjectsCarryCloneAndWebURLs(t *testing.T) {
	srv, _ := externalServer(t, "https://git.example.com")
	got := pageOf(t, srv.URL+"/api/v4/projects/100")
	for _, want := range []string{`"http_url_to_repo":"https://git.example.com/group/project.git"`, `"web_url":"https://git.example.com/group/project"`} {
		if !strings.Contains(got, want) {
			t.Errorf("project lacks %s: %s", want, got)
		}
	}
}

func TestWithoutAnExternalURLTheHostHeaderIsUsed(t *testing.T) {
	srv, _ := externalServer(t, "")
	got := pageOf(t, srv.URL+"/api/v4/users")
	if !strings.Contains(got, srv.URL+"/root") {
		t.Errorf("web_url should use the Host header: %s", got)
	}
}

func TestAnExternalURLMustBeASchemeAndHost(t *testing.T) {
	for _, bad := range []string{"git.example.com", "ftp://x", "https://x/prefix", "https://"} {
		_, err := New(Config{Token: token, ExternalURL: bad, Default: ProjectSpec{ID: 100, Path: "g/p", DefaultBranch: "main"},
			NewStore: func(_ int, b string) (*gitstore.Store, error) { return gitstore.New(b) }})
		if err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}
