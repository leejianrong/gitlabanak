package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// browser sends one request the way a browser with a session would: a cookie, and no token.
func browser(t *testing.T, method, url, cookie, csrf, body string) (browserReply, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if cookie != "" {
		req.Header.Set("Cookie", sessionCookie+"="+cookie)
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return browserReply{resp.StatusCode, resp.Cookies()}, string(b)
}

// browserReply is what the tests need of a response, so no body is left open.
type browserReply struct {
	StatusCode int
	cookies    []*http.Cookie
}

func TestBrowserSessionLoginCSRFAndLogout(t *testing.T) {
	srv := serviceServer(t)
	_, ana := do(t, "POST", srv.URL+"/api/v4/users", auth, `{"username":"ana","password":"a long passphrase"}`)
	id := int(ana["id"].(float64))
	if code, _ := do(t, "POST", srv.URL+"/api/v4/projects/100/members", auth, fmt.Sprintf(`{"user_id":%d,"access_level":20}`, id)); code != 201 {
		t.Fatalf("add ana as reporter: %d", code)
	}
	login := func(pw string) (browserReply, string) {
		return browser(t, "POST", srv.URL+"/api/v4/session", "", "", fmt.Sprintf(`{"username":"ana","password":%q}`, pw))
	}

	if resp, _ := login("wrong"); resp.StatusCode != 401 || len(resp.cookies) != 0 {
		t.Fatalf("wrong password: %d, %d cookies", resp.StatusCode, len(resp.cookies))
	}
	resp, body := login("a long passphrase")
	if resp.StatusCode != 201 {
		t.Fatalf("login: %d %s", resp.StatusCode, body)
	}
	var out struct {
		CSRF string `json:"csrf_token"`
		User struct{ Username string }
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.CSRF == "" || out.User.Username != "ana" {
		t.Fatalf("login body: %s", body)
	}
	c := resp.cookies[0]
	if c.Name != sessionCookie || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge <= 0 {
		t.Fatalf("cookie: %+v", c)
	}
	if strings.Contains(body, c.Value) {
		t.Error("the session secret is in the response body")
	}

	if _, me := browser(t, "GET", srv.URL+"/api/v4/user", c.Value, "", ""); !strings.Contains(me, `"ana"`) {
		t.Errorf("a read with the cookie: %s", me)
	}
	if _, again := browser(t, "GET", srv.URL+"/api/v4/session", c.Value, "", ""); !strings.Contains(again, out.CSRF) || !strings.Contains(again, `"ana"`) {
		t.Errorf("GET /session after a reload: %s", again)
	}
	if code, _ := get(t, srv.URL+"/api/v4/session", auth); code != 401 {
		t.Errorf("GET /session with a token and no cookie: %d", code)
	}
	tokenURL := fmt.Sprintf("%s/api/v4/users/%d/personal_access_tokens", srv.URL, id)
	if r, _ := browser(t, "POST", tokenURL, c.Value, "", `{}`); r.StatusCode != 401 {
		t.Errorf("a write with the cookie and no CSRF header: %d", r.StatusCode)
	}
	if r, _ := browser(t, "POST", tokenURL, c.Value, "not-it", `{}`); r.StatusCode != 401 {
		t.Errorf("a write with a wrong CSRF header: %d", r.StatusCode)
	}
	if r, _ := browser(t, "POST", tokenURL, c.Value, out.CSRF, `{}`); r.StatusCode != 201 {
		t.Errorf("a write with the CSRF header: %d", r.StatusCode)
	}

	// the cookie is for the browser's API calls only
	if r, _ := browser(t, "GET", srv.URL+"/group/project.git/info/refs?service=git-upload-pack", c.Value, "", ""); r.StatusCode != 401 {
		t.Errorf("git over HTTP with the cookie: %d", r.StatusCode)
	}
	if code, _ := get(t, srv.URL+"/api/v4/user", map[string]string{"PRIVATE-TOKEN": c.Value}); code != 401 {
		t.Errorf("the session secret as an API token: %d", code)
	}

	if r, _ := browser(t, "DELETE", srv.URL+"/api/v4/session", c.Value, "", ""); r.StatusCode != 401 {
		t.Errorf("logout without the CSRF header: %d", r.StatusCode)
	}
	if r, _ := browser(t, "DELETE", srv.URL+"/api/v4/session", c.Value, out.CSRF, ""); r.StatusCode != 204 {
		t.Fatalf("logout: %d", r.StatusCode)
	}
	if r, _ := browser(t, "GET", srv.URL+"/api/v4/user", c.Value, "", ""); r.StatusCode != 401 {
		t.Errorf("the cookie after logout: %d", r.StatusCode)
	}

	_, events := list(t, srv.URL+"/api/v4/audit_events")
	var logins int
	for _, e := range events {
		if e["route"] == "POST /api/v4/session" && e["author_id"] == float64(id) {
			logins++
		}
	}
	if logins != 1 {
		t.Errorf("the audit log has %d logins by ana, want 1 (a failed attempt is not logged)", logins)
	}
}

func TestLoginIsRateLimitedByAddress(t *testing.T) {
	srv := serviceServer(t)
	var last int
	for range loginsPerMin + 1 {
		r, _ := browser(t, "POST", srv.URL+"/api/v4/session", "", "", `{"username":"x","password":"y"}`)
		last = r.StatusCode
	}
	if last != 429 {
		t.Errorf("attempt %d: %d, want 429", loginsPerMin+1, last)
	}
}
