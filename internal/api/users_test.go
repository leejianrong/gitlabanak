package api

import "testing"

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
