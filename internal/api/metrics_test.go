package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func scrape(t *testing.T, base string, hdr map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "GET", base+"/metrics", nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestMetricsCountRequestsByRouteAndStatus(t *testing.T) {
	srv := newServer(t)
	for _, path := range []string{"/api/v4/projects/100", "/api/v4/projects/100", "/api/v4/projects/7"} {
		get(t, srv.URL+path, auth)
	}
	code, text := scrape(t, srv.URL, auth)
	if code != 200 {
		t.Fatalf("scrape: %d", code)
	}
	for _, want := range []string{
		`gitlabanak_http_requests_total{route="GET /api/v4/projects/{id}",status="200"} 2`,
		`gitlabanak_http_requests_total{route="GET /api/v4/projects/{id}",status="404"} 1`,
		`gitlabanak_http_request_seconds_count{route="GET /api/v4/projects/{id}",status="200"} 2`,
		`gitlabanak_http_request_seconds_sum{route="GET /api/v4/projects/{id}",status="200"} `,
		`gitlabanak_jobs{status="running"} 0`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("scrape lacks %q:\n%s", want, text)
		}
	}
	if code, _ := scrape(t, srv.URL, nil); code != 401 {
		t.Errorf("anonymous scrape: %d", code)
	}
}

func TestMetricsCountRateLimitedRequests(t *testing.T) {
	var clock atomic.Int64
	h := limited(t, 0, 1, "", func() time.Time { return time.Unix(clock.Load(), 0) })
	hit(t, h, token, "1.1.1.1:1", "")
	if rec := hit(t, h, token, "1.1.1.1:1", ""); rec.Code != 429 {
		t.Fatalf("second request: %d", rec.Code)
	}
	clock.Add(60)
	rec := scrapeHandler(t, h, "2.2.2.2:1")
	if !strings.Contains(rec, "gitlabanak_rate_limited_total 1\n") {
		t.Errorf("429 not counted:\n%s", rec)
	}
}

func TestMetricsAreForAdminsOnlyInServiceMode(t *testing.T) {
	srv := serviceServer(t)
	_, dev := asUser(t, srv.URL, "dev")
	if code, _ := scrape(t, srv.URL, dev); code != 403 {
		t.Errorf("a plain user scraped: %d", code)
	}
	if code, _ := scrape(t, srv.URL, auth); code != 200 {
		t.Errorf("an admin could not scrape: %d", code)
	}
}

func scrapeHandler(t *testing.T, h http.Handler, addr string) string {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), "GET", "/metrics", nil)
	req.RemoteAddr = addr
	req.Header.Set("PRIVATE-TOKEN", token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Body.String()
}
