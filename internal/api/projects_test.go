package api

import (
	"net/http"
	"net/url"
	"testing"
)

func TestListAndLookUpProjects(t *testing.T) {
	srv, _ := fileServer(t)
	for _, body := range []string{`{"id":101,"path":"other/api"}`, `{"id":102,"path":"group/web"}`} {
		if code, out := do(t, http.MethodPost, srv.URL+"/_admin/projects", auth, body); code != 201 {
			t.Fatalf("create: %d %v", code, out)
		}
	}
	h, all := list(t, srv.URL+"/api/v4/projects")
	if len(all) != 3 || h.Get("X-Total") != "3" || all[0]["id"] != float64(100) || all[2]["id"] != float64(102) {
		t.Fatalf("list: %v %v", h, all)
	}
	h, page := list(t, srv.URL+"/api/v4/projects?per_page=2&page=2")
	if len(page) != 1 || h.Get("X-Total-Pages") != "2" || h.Get("X-Next-Page") != "" {
		t.Errorf("page 2: %v %v", h, page)
	}
	if _, found := list(t, srv.URL+"/api/v4/projects?search=WEB"); len(found) != 1 || found[0]["path_with_namespace"] != "group/web" {
		t.Errorf("search: %v", found)
	}

	code, p := get(t, srv.URL+"/api/v4/projects/"+url.PathEscape("group/project"), auth)
	if code != 200 || p["id"] != float64(100) || p["path"] != "project" || p["name"] != "project" || p["namespace"].(map[string]any)["full_path"] != "group" {
		t.Errorf("by path: %d %v", code, p)
	}
	if code, p := get(t, srv.URL+"/api/v4/projects/"+url.PathEscape("group/nope"), auth); code != 404 || p["message"] != "404 Project Not Found" {
		t.Errorf("unknown path: %d %v", code, p)
	}
	if code, _ := get(t, srv.URL+"/api/v4/projects/"+url.PathEscape("group/project")+"/repository/branches/main", auth); code != 200 {
		t.Errorf("a sub-route by path: %d", code)
	}
}
