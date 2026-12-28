package api

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

func limited(t *testing.T, perToken, perIP int, external string, now func() time.Time) http.Handler {
	t.Helper()
	h, err := New(Config{
		Token: token, RatePerToken: perToken, RatePerIP: perIP, ExternalURL: external, Now: now,
		Default:  ProjectSpec{ID: 100, Path: "group/project", DefaultBranch: "main"},
		NewStore: func(_ int, branch string) (*gitstore.Store, error) { return gitstore.New(branch) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func hit(t *testing.T, h http.Handler, tok, addr, xff string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(t.Context(), "GET", "/api/v4/user", nil)
	req.RemoteAddr = addr
	req.Header.Set("PRIVATE-TOKEN", tok)
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestBurstOverTheTokenLimitGets429WithRetryAfter(t *testing.T) {
	var clock atomic.Int64
	now := func() time.Time { return time.Unix(clock.Load(), 0) }
	h := limited(t, 3, 0, "", now)
	for i := range 3 {
		if rec := hit(t, h, token, "1.1.1.1:1", ""); rec.Code != 200 {
			t.Fatalf("request %d: %d", i, rec.Code)
		}
	}
	rec := hit(t, h, token, "1.1.1.1:1", "")
	if secs, _ := strconv.Atoi(rec.Header().Get("Retry-After")); rec.Code != 429 || secs < 1 {
		t.Fatalf("over the limit: %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if rec := hit(t, h, "another-token", "1.1.1.1:1", ""); rec.Code != 401 {
		t.Fatalf("a different token has its own bucket: %d", rec.Code)
	}
	clock.Add(20) // 3 a minute is one every 20 seconds
	if rec := hit(t, h, token, "1.1.1.1:1", ""); rec.Code != 200 {
		t.Fatalf("after the refill: %d", rec.Code)
	}
	health := httptest.NewRecorder()
	for range 10 {
		h.ServeHTTP(health, httptest.NewRequestWithContext(t.Context(), "GET", "/health", nil))
	}
	if health.Code != 200 {
		t.Fatalf("health is never limited: %d", health.Code)
	}
}

func TestAddressLimitCoversUnauthenticatedFloods(t *testing.T) {
	h := limited(t, 0, 2, "", nil)
	for range 2 {
		hit(t, h, "guess", "9.9.9.9:5", "")
	}
	if rec := hit(t, h, "guess-3", "9.9.9.9:6", ""); rec.Code != 429 {
		t.Fatalf("same address, new port and token: %d", rec.Code)
	}
	if rec := hit(t, h, "guess", "8.8.8.8:5", ""); rec.Code != 401 {
		t.Fatalf("another address: %d", rec.Code)
	}
}

func TestBehindAProxyTheForwardedAddressCounts(t *testing.T) {
	h := limited(t, 0, 1, "https://git.example.com", nil)
	hit(t, h, token, "10.0.0.1:1", "spoofed, 5.5.5.5")
	if rec := hit(t, h, token, "10.0.0.1:1", "spoofed-2, 5.5.5.5"); rec.Code != 429 {
		t.Fatalf("same client behind the proxy: %d", rec.Code)
	}
	if rec := hit(t, h, token, "10.0.0.1:1", "6.6.6.6"); rec.Code != 200 {
		t.Fatalf("another client behind the proxy: %d", rec.Code)
	}
}
