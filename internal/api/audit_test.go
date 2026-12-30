package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every route that writes adds exactly one audit entry; a route that only reads adds none.
func TestEachWriteRouteAddsOneAuditEntry(t *testing.T) {
	s, h, users := serviceBuild(t)
	for _, p := range s.patterns {
		method, path, ok := strings.Cut(p, " ")
		if !ok || method == "GET" || strings.HasPrefix(path, "/api/v4/jobs/") || strings.HasSuffix(path, "/ci/lint") || p == "POST /api/v4/session" {
			continue // reads, the catch-all, runner job traffic, lint checks and login (audited on success; see sessions_test.go) are not walked
		}
		before, _ := users.AuditCount(t.Context())
		probe := wildcard.ReplaceAllString(strings.Replace(path, "projects/{id}", "projects/100", 1), "1")
		req := httptest.NewRequestWithContext(t.Context(), method, probe, strings.NewReader("{}"))
		req.Header.Set("PRIVATE-TOKEN", token)
		h.ServeHTTP(httptest.NewRecorder(), req)
		if after, _ := users.AuditCount(t.Context()); after != before+1 {
			t.Errorf("%s added %d audit entries", p, after-before)
		}
	}
	before, _ := users.AuditCount(t.Context())
	for _, probe := range []string{"/api/v4/user", "/api/v4/projects/100/repository/tree", "/api/v4/audit_events"} {
		req := httptest.NewRequestWithContext(t.Context(), "GET", probe, nil)
		req.Header.Set("PRIVATE-TOKEN", token)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	if after, _ := users.AuditCount(t.Context()); after != before {
		t.Errorf("reads added %d entries", after-before)
	}
}

func TestAuditLogHoldsWhoWhatAndNoSecrets(t *testing.T) {
	srv := serviceServer(t)
	_, dev := asUser(t, srv.URL, "dev")
	do(t, "POST", srv.URL+"/api/v4/users", auth, `{"username":"zed","password":"hunter2-hunter2"}`)
	_, tok := do(t, "POST", srv.URL+"/api/v4/users/3/personal_access_tokens", auth, `{"name":"x"}`)
	do(t, "POST", srv.URL+"/api/v4/projects/100/repository/files/a.txt", auth, `{"branch":"main","commit_message":"m","content":"c"}`)
	do(t, "POST", srv.URL+"/api/v4/projects/100/repository/files/b.txt", dev, `{"branch":"main","commit_message":"m","content":"c"}`)

	req, _ := http.NewRequestWithContext(t.Context(), "GET", srv.URL+"/api/v4/audit_events?per_page=100", nil)
	req.Header.Set("PRIVATE-TOKEN", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var sb strings.Builder
	_, _ = fmt.Fprint(&sb, resp.Header.Get("X-Total"), " ")
	buf := make([]byte, 1<<16)
	n, _ := resp.Body.Read(buf)
	body := sb.String() + string(buf[:n])
	for _, secret := range []string{"hunter2", tok["token"].(string), token} {
		if strings.Contains(body, secret) {
			t.Fatalf("the audit log holds a secret %q: %s", secret, body)
		}
	}
	for _, want := range []string{`"author_id":1`, `"project_id":100`, `"status":404`, `"route":"POST /api/v4/projects/{id}/repository/files/{path...}"`, `"status":201`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s in %s", want, body)
		}
	}
	if code, _ := get(t, srv.URL+"/api/v4/audit_events", dev); code != 403 {
		t.Errorf("a non-admin reading the audit log: %d", code)
	}
}
