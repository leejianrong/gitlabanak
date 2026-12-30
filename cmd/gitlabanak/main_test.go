package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leejianrong/gitlabanak/internal/api"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

func start(t *testing.T, root string) *httptest.Server {
	t.Helper()
	cfg := api.Config{
		Token:    "t",
		Default:  api.ProjectSpec{ID: 100, DefaultBranch: "main"},
		NewStore: func(_ int, b string) (*gitstore.Store, error) { return gitstore.New(b) },
	}
	if root != "" {
		save, saved := sidecars(root)
		if err := persist(&cfg, root, save, saved); err != nil {
			t.Fatal(err)
		}
	}
	h, err := api.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func call(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	return callAs(t, "t", method, url, body)
}

func callAs(t *testing.T, token, method, url, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("PRIVATE-TOKEN", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestDataSurvivesARestartAndResetWipesIt(t *testing.T) {
	root := filepath.Join(t.TempDir(), "projects")
	first := start(t, root)
	if code, out := call(t, "POST", first.URL+"/_admin/projects", `{"id":101,"default_branch":"trunk"}`); code != 201 {
		t.Fatalf("create project: %d %s", code, out)
	}
	for _, id := range []string{"100", "101"} {
		if code, out := call(t, "POST", first.URL+"/api/v4/projects/"+id+"/repository/files/f.txt", `{"branch":"`+map[string]string{"100": "main", "101": "trunk"}[id]+`","content":"hi","commit_message":"m"}`); code != 201 {
			t.Fatalf("write to %s: %d %s", id, code, out)
		}
	}

	second := start(t, root) // same directory, as after a container restart
	if code, out := call(t, "GET", second.URL+"/api/v4/projects/101/repository/files/f.txt?ref=trunk", ""); code != 200 {
		t.Fatalf("project 101 lost across restart: %d %s", code, out)
	}
	if code, out := call(t, "GET", second.URL+"/api/v4/projects/100/repository/files/f.txt?ref=main", ""); code != 200 {
		t.Fatalf("project 100 lost across restart: %d %s", code, out)
	}

	if code, _ := call(t, "POST", second.URL+"/_admin/reset", ""); code != 204 {
		t.Fatalf("reset: %d", code)
	}
	if code, _ := call(t, "GET", second.URL+"/api/v4/projects/101", ""); code != 404 {
		t.Error("project 101 survived reset")
	}
	if code, _ := call(t, "GET", second.URL+"/api/v4/projects/100/repository/files/f.txt?ref=main", ""); code != 404 {
		t.Error("file survived reset")
	}
	third := start(t, root)
	if code, _ := call(t, "GET", third.URL+"/api/v4/projects/101", ""); code != 404 {
		t.Error("project 101 came back after reset and restart")
	}
}

func TestMemoryModeWritesNothingToDisk(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	srv := start(t, "")
	call(t, "POST", srv.URL+"/api/v4/projects/100/repository/files/f.txt", `{"branch":"main","content":"x","commit_message":"m"}`)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("memory mode left files behind: %v %v", entries, err)
	}
}

func TestProjectPathSurvivesARestart(t *testing.T) {
	root := filepath.Join(t.TempDir(), "projects")
	first := start(t, root)
	if code, out := call(t, "POST", first.URL+"/_admin/projects", `{"id":101,"path":"team/app"}`); code != 201 {
		t.Fatalf("create project: %d %s", code, out)
	}
	second := start(t, root)
	if _, out := call(t, "GET", second.URL+"/api/v4/projects/101", ""); !strings.Contains(out, `"path_with_namespace":"team/app"`) {
		t.Fatalf("path lost across restart: %s", out)
	}
	if code, _ := call(t, "GET", second.URL+"/team/app.git/info/refs?service=git-upload-pack", ""); code != 200 {
		t.Fatalf("clone URL not served after restart: %d", code)
	}
}

func TestOpenMode(t *testing.T) {
	if d, err := openMode("double", ""); d != nil || err != nil {
		t.Fatalf("double opens nothing: %v %v", d, err)
	}
	for _, tc := range [][2]string{{"service", ""}, {"prod", t.TempDir()}} {
		var ce *configError
		if _, err := openMode(tc[0], tc[1]); !errors.As(err, &ce) {
			t.Fatalf("%v: want a config error, got %v", tc, err)
		}
	}
	dir := filepath.Join(t.TempDir(), "data")
	d, err := openMode("service", dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = d.Close()
	if _, err := os.Stat(filepath.Join(dir, "gitlabanak.db")); err != nil {
		t.Fatal(err)
	}
}

// A request that is running when the stop signal arrives finishes; a new one is refused.
func TestServeLetsARunningRequestFinishOnShutdown(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "done")
	})}
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stop, signal := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- serve(stop, srv, ln, 10*time.Second) }()

	got := make(chan string, 1)
	go func() {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", "http://"+ln.Addr().String()+"/", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			got <- err.Error()
			return
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		got <- string(b)
	}()
	<-started
	signal()
	time.Sleep(50 * time.Millisecond) // let Shutdown close the listener
	req, _ := http.NewRequestWithContext(t.Context(), "GET", "http://"+ln.Addr().String()+"/", nil)
	if resp, err := http.DefaultClient.Do(req); err == nil {
		_ = resp.Body.Close()
		t.Fatal("a new request was accepted after the stop signal")
	}
	close(release)
	if body := <-got; body != "done" {
		t.Fatalf("running request got %q, want done", body)
	}
	if err := <-served; err != nil {
		t.Fatalf("serve returned %v after a clean stop", err)
	}
}
