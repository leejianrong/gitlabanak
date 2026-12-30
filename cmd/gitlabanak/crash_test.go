package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain lets the tests run the real server: the test binary started with this variable set is
// the server, so no separate build step is needed.
func TestMain(m *testing.M) {
	if os.Getenv("GITLABANAK_AS_SERVER") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// serverProcess starts the server in service mode on dir and returns its URL and the process.
func serverProcess(t *testing.T, dir string) (string, *exec.Cmd) {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	cmd := exec.CommandContext(t.Context(), os.Args[0])
	cmd.Env = append(os.Environ(), "GITLABANAK_AS_SERVER=1", "GITLAB_MODE=service", "GITLAB_DATA_DIR="+dir,
		"GITLAB_PRIVATE_TOKEN=t", "LISTEN_ADDR="+addr)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	for range 200 {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", "http://"+addr+"/ready", nil)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				return "http://" + addr, cmd
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("server did not become ready")
	return "", nil
}

func id(t *testing.T, body string) int {
	t.Helper()
	var v struct{ ID int }
	if err := json.Unmarshal([]byte(body), &v); err != nil || v.ID == 0 {
		t.Fatalf("no id in %q (%v)", body, err)
	}
	return v.ID
}

// Everything the server acknowledged is still there after kill -9: accounts, a token, a group,
// a commit and a pipeline. SIGKILL gives it no chance to flush anything at exit.
func TestKillNineLosesNothingAcknowledged(t *testing.T) {
	dir := t.TempDir()
	base, cmd := serverProcess(t, dir)
	api := base + "/api/v4"
	must := func(want int, method, path, body string) string {
		t.Helper()
		code, out := call(t, method, api+path, body)
		if code != want {
			t.Fatalf("%s %s = %d %s", method, path, code, out)
		}
		return out
	}
	user := id(t, must(201, "POST", "/users", `{"username":"ana","password":"a long passphrase"}`))
	var tok struct{ Token string }
	_ = json.Unmarshal([]byte(must(201, "POST", fmt.Sprintf("/users/%d/personal_access_tokens", user), `{"name":"laptop","scopes":["api"]}`)), &tok)
	must(201, "POST", "/groups", `{"path":"acme"}`)
	must(201, "POST", "/projects/100/repository/files/a.txt", `{"branch":"main","commit_message":"add a","content":"hello"}`)
	must(201, "POST", "/projects/100/repository/files/.gitlab-ci.yml", `{"branch":"main","commit_message":"ci","content":"job:\n  script: [echo hi]\n"}`)
	pipeline := id(t, must(201, "POST", "/projects/100/pipeline", `{"ref":"main"}`))
	if code, out := call(t, "POST", base+"/_admin/projects", `{"id":7,"path":"acme/tools"}`); code != 201 {
		t.Fatalf("register a project: %d %s", code, out)
	}

	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()

	base, _ = serverProcess(t, dir)
	api = base + "/api/v4"
	if code, out := callAs(t, tok.Token, "GET", api+"/user", ""); code != 200 || !strings.Contains(out, `"ana"`) {
		t.Errorf("the user or her token is gone: %d %s", code, out)
	}
	if _, out := call(t, "GET", api+"/groups", ""); !strings.Contains(out, "acme") {
		t.Errorf("the group is gone: %s", out)
	}
	if code, out := call(t, "GET", api+"/projects/100/repository/files/a.txt?ref=main", ""); code != 200 || !strings.Contains(out, "aGVsbG8=") {
		t.Errorf("the committed file is gone: %d %s", code, out)
	}
	if code, out := call(t, "GET", fmt.Sprintf("%s/projects/100/pipelines/%d", api, pipeline), ""); code != 200 {
		t.Errorf("the pipeline is gone: %d %s", code, out)
	}
	if _, out := call(t, "GET", api+"/projects/7", ""); !strings.Contains(out, `"acme/tools"`) {
		t.Errorf("the registered project or its path is gone: %s", out)
	}
	// repositories and artifacts are the only files besides the database
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if n := e.Name(); !strings.HasPrefix(n, "gitlabanak.db") && n != "projects" && n != "artifacts" {
			t.Errorf("service mode wrote %q under the data directory", n)
		}
	}
	repos, _ := os.ReadDir(filepath.Join(dir, "projects"))
	for _, e := range repos {
		if !strings.HasSuffix(e.Name(), ".git") {
			t.Errorf("service mode wrote %q next to the repositories", e.Name())
		}
	}
}
