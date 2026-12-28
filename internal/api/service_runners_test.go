package api

import (
	"encoding/json"
	"fmt"
	"testing"
)

func registerRunner(t *testing.T, base, registration string) (int, string) {
	t.Helper()
	resp, b := runnerCall(t, "POST", base+"/api/v4/runners", nil, []byte(fmt.Sprintf(`{"token":%q,"description":"r"}`, registration)))
	var out struct{ Token string }
	_ = json.Unmarshal(b, &out)
	return resp.StatusCode, out.Token
}

func TestServiceModeRunnersNeedARegistrationToken(t *testing.T) {
	srv, st := serviceServerWithStore(t)
	// Group ids: 1 is "group", which holds group/project; 2 is "other", which does not.
	do(t, "POST", srv.URL+"/api/v4/groups", auth, `{"path":"group"}`)
	do(t, "POST", srv.URL+"/api/v4/groups", auth, `{"path":"other"}`)
	devUser, dev := asUser(t, srv.URL, "dev")
	do(t, "POST", srv.URL+"/api/v4/projects/100/members", auth, fmt.Sprintf(`{"user_id":%d,"access_level":30}`, devUser))
	if code, _ := do(t, "POST", srv.URL+"/api/v4/projects/100/runners/reset_registration_token", dev, ""); code != 403 {
		t.Fatalf("a developer issuing a registration token: %d", code)
	}
	_, mine := do(t, "POST", srv.URL+"/api/v4/groups/1/runners/reset_registration_token", auth, "")
	_, others := do(t, "POST", srv.URL+"/api/v4/groups/2/runners/reset_registration_token", auth, "")
	groupReg, otherReg := mine["token"].(string), others["token"].(string)

	for _, tok := range []string{"", "made-up", "glrt-a"} {
		if code, _ := registerRunner(t, srv.URL, tok); code != 403 {
			t.Errorf("registering with %q: %d", tok, code)
		}
		if resp, _ := runnerCall(t, "POST", srv.URL+"/api/v4/jobs/request", nil, []byte(fmt.Sprintf(`{"token":%q}`, tok))); resp.StatusCode != 403 {
			t.Errorf("job request with %q: %d", tok, resp.StatusCode)
		}
		if resp, _ := runnerCall(t, "POST", srv.URL+"/api/v4/runners/verify", nil, []byte(fmt.Sprintf(`{"token":%q}`, tok))); resp.StatusCode != 403 {
			t.Errorf("verify %q: %d", tok, resp.StatusCode)
		}
	}
	code, runner := registerRunner(t, srv.URL, groupReg)
	if code != 201 || runner == "" || runner == groupReg {
		t.Fatalf("register: %d %q", code, runner)
	}
	_, outsider := registerRunner(t, srv.URL, otherReg)
	if resp, _ := runnerCall(t, "POST", srv.URL+"/api/v4/runners/verify", nil, []byte(fmt.Sprintf(`{"token":%q}`, runner))); resp.StatusCode != 200 {
		t.Errorf("verify the runner's own token: %d", resp.StatusCode)
	}

	commitFile(t, st, "main", ".gitlab-ci.yml", "a:\n  script: [x]\n")
	if code, out := do(t, "POST", srv.URL+"/api/v4/projects/100/pipeline", auth, `{"ref":"main"}`); code != 201 {
		t.Fatalf("pipeline: %d %v", code, out)
	}
	if poll(t, srv.URL, outsider) != nil {
		t.Fatal("a runner of another group took this project's job")
	}
	if poll(t, srv.URL, runner) == nil {
		t.Fatal("the project's group runner got no job")
	}
	if resp, _ := runnerCall(t, "DELETE", srv.URL+"/api/v4/runners", nil, []byte(fmt.Sprintf(`{"token":%q}`, runner))); resp.StatusCode != 204 {
		t.Errorf("unregister: %d", resp.StatusCode)
	}
	if resp, _ := runnerCall(t, "POST", srv.URL+"/api/v4/jobs/request", nil, []byte(fmt.Sprintf(`{"token":%q}`, runner))); resp.StatusCode != 403 {
		t.Errorf("a deleted runner polls: %d", resp.StatusCode)
	}
	// Resetting replaces the old registration token.
	do(t, "POST", srv.URL+"/api/v4/groups/1/runners/reset_registration_token", auth, "")
	if code, _ := registerRunner(t, srv.URL, groupReg); code != 403 {
		t.Errorf("the old registration token still works: %d", code)
	}
}
