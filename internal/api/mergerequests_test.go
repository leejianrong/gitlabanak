package api

import (
	"net/http"
	"testing"
)

func mrServer(t *testing.T) (base string, mrs string) {
	t.Helper()
	srv, st := fileServer(t)
	commitFile(t, st, "main", "a", "1")
	for _, b := range []string{"feat", "other"} {
		if _, err := st.CreateBranch(b, "main"); err != nil {
			t.Fatal(err)
		}
	}
	commitFile(t, st, "feat", "f1", "1")
	commitFile(t, st, "feat", "f2", "2")
	return srv.URL, srv.URL + "/api/v4/projects/100/merge_requests"
}

func TestCreateGetUpdateAndListMergeRequests(t *testing.T) {
	_, mrs := mrServer(t)
	code, mr := do(t, http.MethodPost, mrs, auth, `{"source_branch":"feat","target_branch":"main","title":"Add f","description":"why"}`)
	if code != 201 || mr["iid"] != float64(1) || mr["state"] != "opened" || mr["source_branch"] != "feat" || mr["target_branch"] != "main" ||
		mr["title"] != "Add f" || mr["project_id"] != float64(100) || mr["merge_commit_sha"] != nil {
		t.Fatalf("create: %d %v", code, mr)
	}
	if code, got := get(t, mrs+"/1", auth); code != 200 || got["title"] != "Add f" || got["sha"] != mr["sha"] {
		t.Errorf("get: %d %v", code, got)
	}
	code, upd := do(t, http.MethodPut, mrs+"/1", auth, `{"title":"Renamed","target_branch":"other"}`)
	if code != 200 || upd["title"] != "Renamed" || upd["target_branch"] != "other" {
		t.Errorf("update: %d %v", code, upd)
	}
	do(t, http.MethodPost, mrs, auth, `{"source_branch":"other","target_branch":"main","title":"Second"}`)

	if h, all := list(t, mrs); len(all) != 2 || h.Get("X-Total") != "2" || all[0]["iid"] != float64(2) {
		t.Errorf("list is newest first: %v", all)
	}
	if _, got := list(t, mrs+"?target_branch=other"); len(got) != 1 || got[0]["iid"] != float64(1) {
		t.Errorf("target filter: %v", got)
	}
	if _, got := list(t, mrs+"?state=merged"); len(got) != 0 {
		t.Errorf("merged filter: %v", got)
	}
	if _, got := list(t, mrs+"?state=opened&source_branch=other"); len(got) != 1 {
		t.Errorf("source filter: %v", got)
	}
	if _, commits := list(t, mrs+"/1/commits"); len(commits) != 2 || commits[0]["title"] != "add f2" {
		t.Errorf("commits: %v", commits)
	}
}

func TestMergeRequestErrors(t *testing.T) {
	_, mrs := mrServer(t)
	for name, c := range map[string]struct {
		method, url, body string
		code              int
		msg               any
	}{
		"missing source": {"POST", mrs, `{"source_branch":"nope","target_branch":"main","title":"t"}`, 400, "Source branch does not exist"},
		"missing target": {"POST", mrs, `{"source_branch":"feat","target_branch":"nope","title":"t"}`, 400, "Target branch does not exist"},
		"same branch":    {"POST", mrs, `{"source_branch":"main","target_branch":"main","title":"t"}`, 400, "You can't use same project/branch for source and target"},
		"no title":       {"POST", mrs, `{"source_branch":"feat","target_branch":"main"}`, 400, nil},
		"unknown iid":    {"GET", mrs + "/99", "", 404, "404 Not found"},
		"unknown update": {"PUT", mrs + "/99", `{"title":"x"}`, 404, "404 Not found"},
	} {
		code, out := do(t, c.method, c.url, auth, c.body)
		if code != c.code || (c.msg != nil && out["message"] != c.msg) || (c.msg == nil && out["error"] != "title is missing") {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	do(t, http.MethodPost, mrs, auth, `{"source_branch":"feat","target_branch":"main","title":"first"}`)
	code, out := do(t, http.MethodPost, mrs, auth, `{"source_branch":"feat","target_branch":"main","title":"again"}`)
	if code != 409 || out["message"] != "Another open merge request already exists for this source branch: !1" {
		t.Errorf("duplicate: %d %v", code, out)
	}
}

func TestMergeRequestsSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	srv, st := diskServer(t, dir)
	commitFile(t, st, "main", "a", "1")
	if _, err := st.CreateBranch("feat", "main"); err != nil {
		t.Fatal(err)
	}
	do(t, http.MethodPost, srv.URL+"/api/v4/projects/100/merge_requests", auth, `{"source_branch":"feat","target_branch":"main","title":"keep me"}`)
	srv.Close()

	srv2, _ := diskServer(t, dir)
	code, mr := get(t, srv2.URL+"/api/v4/projects/100/merge_requests/1", auth)
	if code != 200 || mr["title"] != "keep me" {
		t.Fatalf("after restart: %d %v", code, mr)
	}
	if code, next := do(t, http.MethodPost, srv2.URL+"/api/v4/projects/100/merge_requests", auth, `{"source_branch":"main","target_branch":"feat","title":"two"}`); code != 201 || next["iid"] != float64(2) || next["id"] == mr["id"] {
		t.Errorf("ids after restart: %d %v", code, next)
	}
}
