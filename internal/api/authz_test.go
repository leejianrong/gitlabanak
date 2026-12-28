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
