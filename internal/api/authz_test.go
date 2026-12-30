package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

func TestRolesDecideWhatAUserMayDo(t *testing.T) {
	srv := serviceServer(t)
	guestID, guest := asUser(t, srv.URL, "gus")
	repID, reporter := asUser(t, srv.URL, "rep")
	devID, dev := asUser(t, srv.URL, "dev")
	_, stranger := asUser(t, srv.URL, "str")
	for id, level := range map[int]int{guestID: 10, repID: 20, devID: 30} {
		if code, _ := do(t, "POST", srv.URL+"/api/v4/projects/100/members", auth, fmt.Sprintf(`{"user_id":%d,"access_level":%d}`, id, level)); code != 201 {
			t.Fatalf("add member %d: %d", id, code)
		}
	}
	file := srv.URL + "/api/v4/projects/100/repository/files/a.txt"
	create := `{"branch":"main","commit_message":"add","content":"hi"}`

	if code, _ := get(t, srv.URL+"/api/v4/projects/100", stranger); code != 404 {
		t.Errorf("a stranger sees the project: %d", code)
	}
	if code, _ := get(t, srv.URL+"/api/v4/projects/100", guest); code != 200 {
		t.Errorf("a guest cannot see the project: %d", code)
	}
	if code, _ := get(t, srv.URL+"/api/v4/projects/100/repository/tree", guest); code != 403 {
		t.Errorf("a guest reading the repository: %d", code)
	}
	if code, _ := get(t, srv.URL+"/api/v4/projects/100/repository/tree", reporter); code != 200 {
		t.Errorf("a reporter reading the repository: %d", code)
	}
	if code, _ := do(t, "POST", file, reporter, create); code != 403 {
		t.Errorf("a reporter creating a file: %d", code)
	}
	if code, _ := do(t, "POST", file, guest, create); code != 403 {
		t.Errorf("a guest creating a file: %d", code)
	}
	if code, _ := do(t, "POST", file, stranger, create); code != 404 {
		t.Errorf("a stranger creating a file: %d", code)
	}
	if code, out := do(t, "POST", file, dev, create); code != 201 {
		t.Errorf("a developer creating a file: %d %v", code, out)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/users", dev, `{"username":"x"}`); code != 403 {
		t.Errorf("a developer creating a user: %d", code)
	}
	if code, _ := get(t, srv.URL+"/_admin/state", dev); code != 403 {
		t.Errorf("a developer reading /_admin/state: %d", code)
	}
	if n := projectsSeenBy(t, srv.URL, stranger); n != 0 {
		t.Errorf("a stranger lists %d projects", n)
	}
	if n := projectsSeenBy(t, srv.URL, guest); n != 1 {
		t.Errorf("a guest lists %d projects, want 1", n)
	}
}

func projectsSeenBy(t *testing.T, base string, hdr map[string]string) int {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), "GET", base+"/api/v4/projects", nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out []map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return len(out)
}

func TestGitOverHTTPFollowsRoles(t *testing.T) {
	srv := serviceServer(t)
	guestID, guest := asUser(t, srv.URL, "gus")
	devID, dev := asUser(t, srv.URL, "dev")
	_, stranger := asUser(t, srv.URL, "str")
	for id, level := range map[int]int{guestID: 10, devID: 30} {
		do(t, "POST", srv.URL+"/api/v4/projects/100/members", auth, fmt.Sprintf(`{"user_id":%d,"access_level":%d}`, id, level))
	}
	status := func(hdr map[string]string, service string) int {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", srv.URL+"/group/project.git/info/refs?service="+service, nil)
		req.SetBasicAuth("anyone", hdr["PRIVATE-TOKEN"]) // git sends the token as the password
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	for _, c := range []struct {
		who     string
		hdr     map[string]string
		service string
		want    int
	}{
		{"stranger clone", stranger, "git-upload-pack", 404},
		{"stranger push", stranger, "git-receive-pack", 404},
		{"guest clone", guest, "git-upload-pack", 403},
		{"guest push", guest, "git-receive-pack", 403},
		{"developer clone", dev, "git-upload-pack", 200},
		{"developer push", dev, "git-receive-pack", 200},
		{"admin push", auth, "git-receive-pack", 200},
	} {
		if got := status(c.hdr, c.service); got != c.want {
			t.Errorf("%s: %d, want %d", c.who, got, c.want)
		}
	}
	if got := status(map[string]string{"PRIVATE-TOKEN": "nope"}, "git-upload-pack"); got != 401 {
		t.Errorf("bad token: %d", got)
	}
}

func TestProjectTellsTheCallerTheirAccessLevel(t *testing.T) {
	srv := serviceServer(t)
	devID, dev := asUser(t, srv.URL, "dev")
	_, rep := asUser(t, srv.URL, "rep")
	repID := devID + 1
	for id, level := range map[int]int{devID: 30, repID: 20} {
		if code, _ := do(t, "POST", srv.URL+"/api/v4/projects/100/members", auth, fmt.Sprintf(`{"user_id":%d,"access_level":%d}`, id, level)); code != 201 {
			t.Fatalf("add member: %d", code)
		}
	}
	level := func(hdr map[string]string) any {
		_, p := get(t, srv.URL+"/api/v4/projects/100", hdr)
		perms, _ := p["permissions"].(map[string]any)
		access, _ := perms["project_access"].(map[string]any)
		return access["access_level"]
	}
	if got := level(dev); got != float64(30) {
		t.Errorf("developer: %v", got)
	}
	if got := level(rep); got != float64(20) {
		t.Errorf("reporter: %v", got)
	}
	if got := level(auth); got != float64(50) {
		t.Errorf("admin: %v", got)
	}
}
