package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestCreateProjectInAPersonalNamespace(t *testing.T) {
	srv := serviceServer(t)
	_, dev := asUser(t, srv.URL, "dev")
	_, other := asUser(t, srv.URL, "other")
	code, p := do(t, "POST", srv.URL+"/api/v4/projects", dev, `{"name":"Tool","path":"tool"}`)
	if code != 201 || p["path_with_namespace"] != "dev/tool" || p["default_branch"] != "main" {
		t.Fatalf("create: %d %v", code, p)
	}
	url := fmt.Sprintf("%s/api/v4/projects/%v", srv.URL, p["id"])
	_, got := get(t, url, dev)
	perms, _ := got["permissions"].(map[string]any)
	if access, _ := perms["project_access"].(map[string]any); access["access_level"] != float64(50) {
		t.Errorf("the creator should own it: %v", got["permissions"])
	}
	if code, _ := get(t, url, other); code != 404 {
		t.Errorf("a stranger sees the project: %d", code)
	}
	if code, body := do(t, "POST", srv.URL+"/api/v4/projects", dev, `{"path":"tool"}`); code != 400 || !strings.Contains(fmt.Sprint(body["message"]), "has already been taken") {
		t.Errorf("duplicate: %d %v", code, body)
	}
}

func TestCreateProjectInAGroupNeedsMaintainer(t *testing.T) {
	srv := serviceServer(t)
	ownerID, owner := asUser(t, srv.URL, "owner")
	devID, dev := asUser(t, srv.URL, "dev")
	mntID, mnt := asUser(t, srv.URL, "mnt")
	_, g := do(t, "POST", srv.URL+"/api/v4/groups", owner, `{"name":"Acme","path":"acme"}`)
	_ = ownerID
	for id, level := range map[int]int{devID: 30, mntID: 40} {
		if code, _ := do(t, "POST", fmt.Sprintf("%s/api/v4/groups/%v/members", srv.URL, g["id"]), owner, fmt.Sprintf(`{"user_id":%d,"access_level":%d}`, id, level)); code != 201 {
			t.Fatalf("add member: %d", code)
		}
	}
	body := fmt.Sprintf(`{"path":"web","namespace_id":%v}`, g["id"])
	if code, _ := do(t, "POST", srv.URL+"/api/v4/projects", dev, body); code != 403 {
		t.Errorf("developer: %d", code)
	}
	code, p := do(t, "POST", srv.URL+"/api/v4/projects", mnt, body)
	if code != 201 || p["path_with_namespace"] != "acme/web" {
		t.Fatalf("maintainer: %d %v", code, p)
	}
	_, got := get(t, fmt.Sprintf("%s/api/v4/projects/%v", srv.URL, p["id"]), dev)
	if got["path_with_namespace"] != "acme/web" {
		t.Errorf("a group member should see it: %v", got)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/projects", mnt, `{"path":"x","namespace_id":9999}`); code != 404 {
		t.Errorf("unknown namespace: %d", code)
	}
}

func TestCreateProjectRejectsBadPaths(t *testing.T) {
	srv := serviceServer(t)
	_, dev := asUser(t, srv.URL, "dev")
	for _, path := range []string{"", "a b", "x.git", "-", "../up", ".hidden"} {
		if code, _ := do(t, "POST", srv.URL+"/api/v4/projects", dev, fmt.Sprintf(`{"path":%q}`, path)); code != http.StatusBadRequest {
			t.Errorf("path %q: %d", path, code)
		}
	}
}

func TestTheDoubleCannotCreateProjectsThisWay(t *testing.T) {
	srv, _ := fileServer(t)
	if code, _ := do(t, "POST", srv.URL+"/api/v4/projects", auth, `{"path":"x"}`); code != 501 {
		t.Errorf("double: %d", code)
	}
}
