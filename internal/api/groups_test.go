package api

import (
	"fmt"
	"testing"
)

// asUser creates a user and a token for them and returns the auth header.
func asUser(t *testing.T, base, name string) (int, map[string]string) {
	t.Helper()
	_, u := do(t, "POST", base+"/api/v4/users", auth, fmt.Sprintf(`{"username":%q}`, name))
	id := int(u["id"].(float64))
	_, tok := do(t, "POST", fmt.Sprintf("%s/api/v4/users/%d/personal_access_tokens", base, id), auth, `{}`)
	return id, map[string]string{"PRIVATE-TOKEN": tok["token"].(string)}
}

func TestGroupsAndMembers(t *testing.T) {
	srv := serviceServer(t)
	anaID, ana := asUser(t, srv.URL, "ana")
	boID, bo := asUser(t, srv.URL, "bo")
	_, cy := asUser(t, srv.URL, "cy")

	code, g := do(t, "POST", srv.URL+"/api/v4/groups", ana, `{"name":"Acme","path":"acme"}`)
	if code != 201 || g["full_path"] != "acme" {
		t.Fatalf("create: %d %v", code, g)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/groups", bo, `{"path":"ACME"}`); code != 409 {
		t.Errorf("duplicate: %d", code)
	}
	if _, mine := list(t, srv.URL+"/api/v4/groups"); len(mine) != 1 { // list helper uses the admin token
		t.Errorf("admin sees all groups: %v", mine)
	}
	// Members: the creator is an owner; only owners manage.
	if code, _ := do(t, "POST", srv.URL+"/api/v4/groups/1/members", ana, fmt.Sprintf(`{"user_id":%d,"access_level":20}`, boID)); code != 201 {
		t.Fatalf("add member: %d", code)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/groups/1/members", bo, fmt.Sprintf(`{"user_id":%d,"access_level":50}`, boID)); code != 403 {
		t.Errorf("a reporter promoting themselves: %d", code)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/groups/1/members", ana, fmt.Sprintf(`{"user_id":%d,"access_level":35}`, boID)); code != 400 {
		t.Errorf("bad level: %d", code)
	}
	if code, _ := get(t, srv.URL+"/api/v4/groups/1", cy); code != 404 {
		t.Errorf("non-member sees the group: %d", code)
	}
	if code, _ := get(t, srv.URL+"/api/v4/groups/1", bo); code != 200 {
		t.Errorf("member cannot see the group: %d", code)
	}
	_ = anaID

	// Project members: the default project is group/project, so group "acme" does not cover it.
	if code, _ := do(t, "POST", srv.URL+"/api/v4/projects/100/members", bo, `{"user_id":2,"access_level":30}`); code != 404 {
		t.Errorf("non-member of the project: %d", code)
	}
	if code, m := do(t, "POST", srv.URL+"/api/v4/projects/100/members", auth, fmt.Sprintf(`{"user_id":%d,"access_level":30}`, boID)); code != 201 || m["access_level"] != float64(30) {
		t.Fatalf("admin adds a developer: %d %v", code, m)
	}
	if code, _ := do(t, "POST", srv.URL+"/api/v4/projects/100/members", bo, fmt.Sprintf(`{"user_id":%d,"access_level":30}`, boID)); code != 403 {
		t.Errorf("a developer managing members: %d", code)
	}
	if code, _ := get(t, srv.URL+"/api/v4/projects/100/members", bo); code != 200 {
		t.Errorf("a developer listing members: %d", code)
	}
	if code, _ := do(t, "DELETE", fmt.Sprintf("%s/api/v4/projects/100/members/%d", srv.URL, boID), auth, ""); code != 204 {
		t.Errorf("remove: %d", code)
	}
	if code, _ := get(t, srv.URL+"/api/v4/projects/100/members", bo); code != 404 {
		t.Errorf("removed member still sees the project: %d", code)
	}
}

func TestDoubleHasNoGroups(t *testing.T) {
	srv, _ := fileServer(t)
	if code, _ := do(t, "POST", srv.URL+"/api/v4/groups", auth, `{"path":"acme"}`); code != 501 {
		t.Errorf("groups in the double: %d", code)
	}
}
