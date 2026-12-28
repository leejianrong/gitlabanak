package api

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/db"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

func TestCurrentUserAndLookupByUsername(t *testing.T) {
	srv, _ := fileServer(t)
	code, me := get(t, srv.URL+"/api/v4/user", auth)
	if code != 200 || me["username"] != "root" || me["id"] != float64(1) || me["state"] != "active" || me["is_admin"] != true {
		t.Errorf("/user: %d %v", code, me)
	}
	if code, _ := get(t, srv.URL+"/api/v4/user", nil); code != 401 {
		t.Errorf("/user without a token: %d", code)
	}
	if _, found := list(t, srv.URL+"/api/v4/users?username=root"); len(found) != 1 || found[0]["id"] != float64(1) {
		t.Errorf("by username: %v", found)
	}
	if _, none := list(t, srv.URL+"/api/v4/users?username=nobody"); len(none) != 0 {
		t.Errorf("unknown username: %v", none)
	}
	if _, all := list(t, srv.URL+"/api/v4/users"); len(all) != 1 {
		t.Errorf("all: %v", all)
	}
}

func serviceServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv, _ := serviceServerWithStore(t)
	return srv
}

func serviceServerWithStore(t *testing.T) (*httptest.Server, *gitstore.Store) {
	t.Helper()
	var st *gitstore.Store
	d, err := db.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	users := accounts.New(d, nil, nil)
	if err := users.EnsureRoot(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := users.EnsureToken(t.Context(), 1, "bootstrap", token, []string{"api"}); err != nil {
		t.Fatal(err)
	}
	h, err := New(Config{
		Token: token, Users: users,
		Default: ProjectSpec{ID: 100, Path: "group/project", DefaultBranch: "main"},
		NewStore: func(_ int, branch string) (*gitstore.Store, error) {
			var err error
			st, err = gitstore.New(branch)
			return st, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, st
}

func TestServiceModeUsers(t *testing.T) {
	srv := serviceServer(t)
	code, me := get(t, srv.URL+"/api/v4/user", auth)
	if code != 200 || me["username"] != "root" || me["created_at"] == nil {
		t.Fatalf("/user: %d %v", code, me)
	}
	code, ana := do(t, "POST", srv.URL+"/api/v4/users", auth, `{"username":"ana","email":"ana@example.com","password":"correct horse"}`)
	if code != 201 || ana["id"] != float64(2) || ana["state"] != "active" || ana["is_admin"] != false {
		t.Fatalf("create: %d %v", code, ana)
	}
	if strings.Contains(fmt.Sprint(ana), "correct horse") || ana["password"] != nil {
		t.Fatalf("response leaks the password: %v", ana)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/users", auth, `{"username":"Ana"}`); code != 409 {
		t.Errorf("duplicate: %d", code)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/users", auth, `{"username":"b","password":"short"}`); code != 400 {
		t.Errorf("weak password: %d", code)
	}
	if _, all := list(t, srv.URL+"/api/v4/users"); len(all) != 2 {
		t.Errorf("list: %v", all)
	}
	if code, got := get(t, srv.URL+"/api/v4/users/2", auth); code != 200 || got["username"] != "ana" {
		t.Errorf("get: %d %v", code, got)
	}
	if code, _ := get(t, srv.URL+"/api/v4/users/9", auth); code != 404 {
		t.Errorf("unknown: %d", code)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/users/2/block", auth, ""); code != 201 {
		t.Errorf("block: %d", code)
	}
	if _, got := get(t, srv.URL+"/api/v4/users/2", auth); got["state"] != "blocked" {
		t.Errorf("after block: %v", got)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/users/1/block", auth, ""); code != 400 {
		t.Errorf("blocking root: %d", code)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/users/2/unblock", auth, ""); code != 201 {
		t.Errorf("unblock: %d", code)
	}
}

func TestDoubleHasNoUserManagement(t *testing.T) {
	srv, _ := fileServer(t)
	if code, _ := do(t, "POST", srv.URL+"/api/v4/users", auth, `{"username":"ana"}`); code != 501 {
		t.Errorf("create in the double: %d", code)
	}
}

func TestRequestLogNeverHoldsAPassword(t *testing.T) {
	srv := serviceServer(t)
	do(t, "POST", srv.URL+"/api/v4/users", auth, `{"username":"ana","password":"correct horse"}`)
	req, _ := http.NewRequestWithContext(t.Context(), "GET", srv.URL+"/_admin/requests", nil)
	req.Header.Set("PRIVATE-TOKEN", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "/api/v4/users") || strings.Contains(string(b), "correct horse") {
		t.Fatalf("request log: %s", b)
	}
}

func TestPersonalAccessTokens(t *testing.T) {
	srv := serviceServer(t)
	do(t, "POST", srv.URL+"/api/v4/users", auth, `{"username":"ana"}`)
	code, ro := do(t, "POST", srv.URL+"/api/v4/users/1/personal_access_tokens", auth, `{"name":"ro","scopes":["read_api"]}`)
	plain, _ := ro["token"].(string)
	if code != 201 || plain == "" {
		t.Fatalf("create: %d %v", code, ro)
	}
	readOnly := map[string]string{"PRIVATE-TOKEN": plain}
	if code, me := get(t, srv.URL+"/api/v4/user", readOnly); code != 200 || me["username"] != "root" {
		t.Fatalf("read with a read_api token: %d %v", code, me)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/users", readOnly, `{"username":"eve"}`); code != 401 {
		t.Errorf("a read-only token wrote: %d", code)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/users/1/personal_access_tokens", auth, `{"scopes":["sudo"]}`); code != 400 {
		t.Errorf("unknown scope: %d", code)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/users/1/personal_access_tokens", map[string]string{"PRIVATE-TOKEN": plain}, `{}`); code != 401 {
		t.Errorf("read_api minted a token: %d", code)
	}
	// An ordinary user: own tokens only.
	_, mine := do(t, "POST", srv.URL+"/api/v4/users/2/personal_access_tokens", auth, `{"name":"mine"}`)
	anaAuth := map[string]string{"PRIVATE-TOKEN": mine["token"].(string)}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/users/1/personal_access_tokens", anaAuth, `{}`); code != 403 {
		t.Errorf("minting for someone else: %d", code)
	}
	if _, me := get(t, srv.URL+"/api/v4/user", anaAuth); me["username"] != "ana" {
		t.Errorf("/user should be the caller: %v", me)
	}
	if code, _ := do(t, "DELETE", srv.URL+"/api/v4/personal_access_tokens/"+fmt.Sprint(int(mine["id"].(float64))), anaAuth, ""); code != 204 {
		t.Errorf("revoke: %d", code)
	}
	if code, _ := get(t, srv.URL+"/api/v4/user", anaAuth); code != 401 {
		t.Errorf("revoked token: %d", code)
	}
	if code, _ := get(t, srv.URL+"/api/v4/user", map[string]string{"PRIVATE-TOKEN": "nope"}); code != 401 {
		t.Errorf("unknown token: %d", code)
	}
}
