package api

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

// protectedFixture is a project made through the API (so its main is protected by default) with a
// maintainer, a developer and a reporter.
type protectedFixture struct {
	srv             *httptest.Server
	id              string
	maint, dev, rep map[string]string
	base            string
}

func newProtectedFixture(t *testing.T) protectedFixture {
	t.Helper()
	srv := serviceServer(t)
	f := protectedFixture{srv: srv}
	_, f.maint = asUser(t, srv.URL, "maint")
	devID, dev := asUser(t, srv.URL, "dev")
	repID, rep := asUser(t, srv.URL, "rep")
	f.dev, f.rep = dev, rep
	code, p := do(t, "POST", srv.URL+"/api/v4/projects", f.maint, `{"path":"p"}`)
	if code != 201 {
		t.Fatalf("create project: %d %v", code, p)
	}
	f.id = fmt.Sprint(int(p["id"].(float64)))
	f.base = srv.URL + "/api/v4/projects/" + f.id
	for uid, level := range map[int]int{devID: 30, repID: 20} {
		if code, _ := do(t, "POST", f.base+"/members", f.maint, fmt.Sprintf(`{"user_id":%d,"access_level":%d}`, uid, level)); code != 201 {
			t.Fatalf("member: %d", code)
		}
	}
	return f
}

func (f protectedFixture) repoURL(who map[string]string) string {
	return strings.Replace(f.srv.URL, "http://", "http://x:"+who["PRIVATE-TOKEN"]+"@", 1) + "/maint/p.git"
}

func (f protectedFixture) clone(t *testing.T, who map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	mustGit(t, dir, "clone", "-q", f.repoURL(who), "c")
	return dir + "/c"
}

func TestANewProjectProtectsItsDefaultBranch(t *testing.T) {
	f := newProtectedFixture(t)
	_, got := get(t, f.base+"/protected_branches/main", f.maint)
	push, _ := got["push_access_levels"].([]any)
	merge, _ := got["merge_access_levels"].([]any)
	if len(push) != 1 || push[0].(map[string]any)["access_level"] != float64(40) || merge[0].(map[string]any)["access_level"] != float64(30) || got["allow_force_push"] != false {
		t.Errorf("default rule: %v", got)
	}
}

func TestPushToAProtectedBranch(t *testing.T) {
	needGit(t)
	f := newProtectedFixture(t)

	c := f.clone(t, f.dev)
	mustGit(t, c, "commit", "-q", "--allow-empty", "-m", "dev work")
	out, err := gitIn(t, c, "push", "origin", "main")
	if err == nil || !strings.Contains(out, "not allowed to push code to protected branches") {
		t.Fatalf("developer push to main: err=%v\n%s", err, out)
	}
	if out, err := gitIn(t, c, "push", "origin", "main:topic"); err != nil {
		t.Fatalf("developer push to another branch: %v\n%s", err, out)
	}
	if out, err := gitIn(t, c, "push", "origin", ":main"); err == nil || !strings.Contains(out, "not allowed to delete protected branches") {
		t.Fatalf("delete main: err=%v\n%s", err, out)
	}
	if out, err := gitIn(t, f.clone(t, f.rep), "push", "origin", "main:x"); err == nil {
		t.Fatalf("reporter push: %s", out)
	}

	m := f.clone(t, f.maint)
	mustGit(t, m, "commit", "-q", "--allow-empty", "-m", "maintainer work")
	if out, err := gitIn(t, m, "push", "origin", "main"); err != nil {
		t.Fatalf("maintainer push to main: %v\n%s", err, out)
	}
	head := func() any {
		_, b := get(t, f.base+"/repository/branches/main", f.maint)
		return b["commit"].(map[string]any)["id"]
	}
	before := head()
	mustGit(t, m, "commit", "-q", "--allow-empty", "--amend", "-m", "rewritten")
	if out, err := gitIn(t, m, "push", "--force", "origin", "main"); err == nil || !strings.Contains(out, "not allowed to force push") {
		t.Fatalf("force push: err=%v\n%s", err, out)
	}
	if head() != before {
		t.Fatal("the rejected force push still moved main")
	}
	if code, _ := do(t, "PATCH", f.base+"/protected_branches/main", f.maint, `{"allow_force_push":true}`); code != 200 {
		t.Fatalf("allow force push: %d", code)
	}
	if out, err := gitIn(t, m, "push", "--force", "origin", "main"); err != nil {
		t.Fatalf("force push when allowed: %v\n%s", err, out)
	}
}

func TestAWildcardRuleStopsAPushCreatingTheBranch(t *testing.T) {
	needGit(t)
	f := newProtectedFixture(t)
	if code, _ := do(t, "POST", f.base+"/protected_branches", f.maint, `{"name":"release/*"}`); code != 201 {
		t.Fatalf("create rule: %d", code)
	}
	c := f.clone(t, f.dev)
	out, err := gitIn(t, c, "push", "origin", "main:release/1.0")
	if err == nil || !strings.Contains(out, "not allowed to create protected branches") {
		t.Fatalf("developer creating release/1.0: err=%v\n%s", err, out)
	}
	if out, err := gitIn(t, f.clone(t, f.maint), "push", "origin", "main:release/1.0"); err != nil {
		t.Fatalf("maintainer creating release/1.0: %v\n%s", err, out)
	}
}

func TestFilesAPIAndBranchCreationFollowProtection(t *testing.T) {
	f := newProtectedFixture(t)
	file := func(who map[string]string, branch string) int {
		code, _ := do(t, "POST", f.base+"/repository/files/a.txt", who, fmt.Sprintf(`{"branch":%q,"content":"x","commit_message":"m"}`, branch))
		return code
	}
	if code := file(f.dev, "main"); code != 403 {
		t.Errorf("developer writing main: %d", code)
	}
	if code, _ := do(t, "POST", f.base+"/repository/branches", f.dev, `{"branch":"topic","ref":"main"}`); code != 201 {
		t.Fatalf("developer creating topic: %d", code)
	}
	if code := file(f.dev, "topic"); code != 201 {
		t.Errorf("developer writing topic: %d", code)
	}
	if code := file(f.maint, "main"); code != 201 {
		t.Errorf("maintainer writing main: %d", code)
	}
	do(t, "POST", f.base+"/protected_branches", f.maint, `{"name":"rel-*"}`)
	if code, _ := do(t, "POST", f.base+"/repository/branches", f.dev, `{"branch":"rel-1","ref":"main"}`); code != 403 {
		t.Errorf("developer creating a protected name: %d", code)
	}
}

func TestMergeNeedsTheMergeLevelOfTheTarget(t *testing.T) {
	f := newProtectedFixture(t)
	do(t, "POST", f.base+"/repository/branches", f.dev, `{"branch":"topic","ref":"main"}`)
	do(t, "POST", f.base+"/repository/files/b.txt", f.dev, `{"branch":"topic","content":"x","commit_message":"m"}`)
	mr := func() string {
		_, m := do(t, "POST", f.base+"/merge_requests", f.dev, fmt.Sprintf(`{"source_branch":"topic","target_branch":"main","title":"t%d"}`, len(f.id)))
		return fmt.Sprint(int(m["iid"].(float64)))
	}
	iid := mr()
	if code, _ := do(t, "PUT", f.base+"/merge_requests/"+iid+"/merge", f.rep, `{}`); code != 403 {
		t.Errorf("reporter merging: %d", code)
	}
	do(t, "PATCH", f.base+"/protected_branches/main", f.maint, `{"merge_access_level":40}`)
	if code, _ := do(t, "PUT", f.base+"/merge_requests/"+iid+"/merge", f.dev, `{}`); code != 405 {
		t.Errorf("developer merging when only maintainers may: %d", code)
	}
	if code, _ := do(t, "PUT", f.base+"/merge_requests/"+iid+"/merge", f.maint, `{}`); code != 200 {
		t.Errorf("maintainer merging: %d", code)
	}
}

func TestProtectedBranchesAPI(t *testing.T) {
	f := newProtectedFixture(t)
	if code, _ := do(t, "POST", f.base+"/protected_branches", f.dev, `{"name":"x"}`); code != 403 {
		t.Errorf("developer creating a rule: %d", code)
	}
	if code, _ := get(t, f.base+"/protected_branches", f.rep); code != 200 {
		t.Errorf("reporter listing: %d", code)
	}
	if code, _ := do(t, "POST", f.base+"/protected_branches", f.maint, `{"name":"main"}`); code != 409 {
		t.Errorf("duplicate: %d", code)
	}
	if code, _ := do(t, "POST", f.base+"/protected_branches", f.maint, `{"name":"y","push_access_level":35}`); code != 400 {
		t.Errorf("odd level: %d", code)
	}
	if code, _ := do(t, "DELETE", f.base+"/protected_branches/main", f.maint, ""); code != 204 {
		t.Errorf("delete: %d", code)
	}
	if code, _ := get(t, f.base+"/protected_branches/main", f.maint); code != 404 {
		t.Errorf("after delete: %d", code)
	}
	if code, _ := do(t, "POST", f.base+"/repository/files/z.txt", f.dev, `{"branch":"main","content":"x","commit_message":"m"}`); code != 201 {
		t.Errorf("an unprotected main takes a developer's commit: %d", code)
	}
}

func TestTheDoubleHasNoProtectedBranches(t *testing.T) {
	srv, _ := fileServer(t)
	if code, _ := get(t, srv.URL+"/api/v4/projects/100/protected_branches", auth); code != 501 {
		t.Errorf("double: %d", code)
	}
}
