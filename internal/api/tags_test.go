package api

import (
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestTagEndpointsAndTheirErrors(t *testing.T) {
	srv, st := fileServer(t)
	id := commitFile(t, st, "main", "a", "1")
	base := srv.URL + "/api/v4/projects/100/repository/tags"

	code, light := do(t, http.MethodPost, base+"?tag_name=v1&ref=main", auth, "")
	if code != 201 || light["name"] != "v1" || light["message"] != nil || light["target"] != id || light["commit"].(map[string]any)["id"] != id {
		t.Fatalf("lightweight: %d %v", code, light)
	}
	code, ann := do(t, http.MethodPost, base, auth, `{"tag_name":"rel/2","ref":"`+id+`","message":"two"}`)
	if code != 201 || ann["message"] != "two" || ann["target"] == id {
		t.Fatalf("annotated: %d %v", code, ann)
	}
	if code, got := get(t, base+"/"+url.PathEscape("rel/2"), auth); code != 200 || got["name"] != "rel/2" {
		t.Errorf("get with a slash in the name: %d %v", code, got)
	}
	if _, all := list(t, base); len(all) != 2 {
		t.Errorf("list: %v", all)
	}
	if _, found := list(t, base+"?search=rel"); len(found) != 1 {
		t.Errorf("search: %v", found)
	}
	if _, byName := list(t, base+"?order_by=name&sort=desc"); byName[0]["name"] != "v1" {
		t.Errorf("order_by name desc: %v", byName)
	}

	check := func(what, method, url, body string, wantCode int, wantMsg any) {
		t.Helper()
		code, out := do(t, method, url, auth, body)
		if code != wantCode || (wantMsg != nil && !reflect.DeepEqual(out["message"], wantMsg) && out["error"] != wantMsg) {
			t.Errorf("%s: %d %v", what, code, out)
		}
	}
	check("duplicate", http.MethodPost, base+"?tag_name=v1&ref=main", "", 409, "Tag v1 already exists")
	check("bad ref", http.MethodPost, base+"?tag_name=v9&ref=nope", "", 400, "Target nope is invalid")
	check("bad name", http.MethodPost, base+"?tag_name=a%20b&ref=main", "", 400, "Tag name invalid")
	check("no name", http.MethodPost, base+"?ref=main", "", 400, "tag_name is missing")
	check("no ref", http.MethodPost, base+"?tag_name=v9", "", 400, "ref is missing")
	check("missing tag", http.MethodGet, base+"/nope", "", 404, "404 Tag Not Found")
	check("delete", http.MethodDelete, base+"/v1", "", 204, nil)
	check("delete again", http.MethodDelete, base+"/v1", "", 404, "404 Tag Not Found")
}

func TestARESTTagShowsOnFetchAndAPushedTagGetsATagPipeline(t *testing.T) {
	needGit(t)
	srv, st := fileServer(t)
	commitFile(t, st, "main", ".gitlab-ci.yml", "release:\n  script: [x]\n  rules:\n    - if: '$CI_COMMIT_TAG'\n")
	before := len(pipelineList(t, srv.URL, ""))
	code, _ := do(t, http.MethodPost, srv.URL+"/api/v4/projects/100/repository/tags?tag_name=v1&ref=main", auth, "")
	if code != 201 {
		t.Fatalf("create: %d", code)
	}
	tag := pipelineList(t, srv.URL, "?ref=v1")
	if len(tag) != 1 || len(pipelineList(t, srv.URL, "")) != before+1 {
		t.Fatalf("tag pipelines: %v", tag)
	}
	if _, one := get(t, fmt.Sprintf("%s/api/v4/projects/100/pipelines/%v", srv.URL, tag[0]["id"]), auth); one["tag"] != true {
		t.Errorf("tag flag: %v", one)
	}

	url := strings.Replace(srv.URL, "http://", "http://x:"+token+"@", 1) + "/group/project.git"
	dir := t.TempDir()
	mustGit(t, dir, "clone", "-q", url, "c")
	if got := mustGit(t, dir+"/c", "tag", "--list"); got != "v1" {
		t.Errorf("tags after clone: %q", got)
	}
	if _, err := st.CreateTag("v2", "main", "later"); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir+"/c", "fetch", "-q", "--tags")
	if got := mustGit(t, dir+"/c", "tag", "--list"); got != "v1\nv2" {
		t.Errorf("tags after fetch --tags: %q", got)
	}
}
