package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/leejianrong/gitlabanak/internal/gitstore"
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

func TestMergeRequestsSurviveARestart(t *testing.T) { eachBackend(t, testMergeRequestsSurviveARestart) }

func testMergeRequestsSurviveARestart(t *testing.T, mk backend) {
	dir := t.TempDir()
	srv, st := diskServer(t, dir, mk)
	commitFile(t, st, "main", "a", "1")
	if _, err := st.CreateBranch("feat", "main"); err != nil {
		t.Fatal(err)
	}
	do(t, http.MethodPost, srv.URL+"/api/v4/projects/100/merge_requests", auth, `{"source_branch":"feat","target_branch":"main","title":"keep me"}`)
	srv.Close()

	srv2, _ := diskServer(t, dir, mk)
	code, mr := get(t, srv2.URL+"/api/v4/projects/100/merge_requests/1", auth)
	if code != 200 || mr["title"] != "keep me" {
		t.Fatalf("after restart: %d %v", code, mr)
	}
	if code, next := do(t, http.MethodPost, srv2.URL+"/api/v4/projects/100/merge_requests", auth, `{"source_branch":"main","target_branch":"feat","title":"two"}`); code != 201 || next["iid"] != float64(2) || next["id"] == mr["id"] {
		t.Errorf("ids after restart: %d %v", code, next)
	}
}

func TestMergeCloseAndReopenAMergeRequest(t *testing.T) {
	base, mrs := mrServer(t)
	do(t, http.MethodPost, mrs, auth, `{"source_branch":"feat","target_branch":"main","title":"Add f"}`)

	code, out := do(t, http.MethodPut, mrs+"/1", auth, `{"state_event":"close"}`)
	if code != 200 || out["state"] != "closed" {
		t.Fatalf("close: %d %v", code, out)
	}
	if code, out := do(t, http.MethodPut, mrs+"/1/merge", auth, ""); code != 405 || out["message"] != "405 Method Not Allowed" {
		t.Errorf("merging a closed MR: %d %v", code, out)
	}
	if code, out := do(t, http.MethodPut, mrs+"/1", auth, `{"state_event":"reopen"}`); code != 200 || out["state"] != "opened" {
		t.Fatalf("reopen: %d %v", code, out)
	}
	if code, out := do(t, http.MethodPut, mrs+"/1/merge", auth, `{"sha":"`+strings.Repeat("0", 40)+`"}`); code != 409 || out["message"] != "SHA does not match HEAD of source branch" {
		t.Errorf("wrong sha: %d %v", code, out)
	}
	code, out = do(t, http.MethodPut, mrs+"/1/merge", auth, "")
	if code != 200 || out["state"] != "merged" || out["merge_commit_sha"] == nil {
		t.Fatalf("merge: %d %v", code, out)
	}
	_, main := get(t, base+"/api/v4/projects/100/repository/branches/main", auth)
	if main["commit"].(map[string]any)["id"] != out["merge_commit_sha"] {
		t.Errorf("main did not move to the merge commit: %v", main)
	}
	if code, f := get(t, base+"/api/v4/projects/100/repository/files/f2?ref=main", auth); code != 200 || f["file_name"] != "f2" {
		t.Errorf("merged file: %d %v", code, f)
	}
	if code, out := do(t, http.MethodPut, mrs+"/1/merge", auth, ""); code != 405 {
		t.Errorf("merging twice: %d %v", code, out)
	}
	if _, merged := list(t, mrs+"?state=merged"); len(merged) != 1 {
		t.Errorf("merged list: %v", merged)
	}
}

func TestMergeRequestWithConflictsIsNotAcceptable(t *testing.T) {
	srv, st := fileServer(t)
	commitFile(t, st, "main", "f", "base")
	if _, err := st.CreateBranch("feat", "main"); err != nil {
		t.Fatal(err)
	}
	for branch, content := range map[string]string{"feat": "theirs", "main": "ours"} {
		if _, err := st.Commit(branch, gitstore.Change{Op: gitstore.Update, Path: "f", Content: []byte(content), Message: "edit"}); err != nil {
			t.Fatal(err)
		}
	}
	mrs := srv.URL + "/api/v4/projects/100/merge_requests"
	do(t, http.MethodPost, mrs, auth, `{"source_branch":"feat","target_branch":"main","title":"x"}`)
	if code, out := do(t, http.MethodPut, mrs+"/1/merge", auth, ""); code != 406 || out["message"] != "Branch cannot be merged" {
		t.Errorf("conflict: %d %v", code, out)
	}
	if _, got := get(t, mrs+"/1", auth); got["state"] != "opened" {
		t.Errorf("state after a refused merge: %v", got["state"])
	}
}
