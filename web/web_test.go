package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), "GET", path, nil))
	return rec
}

func TestSPAServesFilesAndFallsBackToIndexForRoutes(t *testing.T) {
	h := spa(fstest.MapFS{
		"index.html":    {Data: []byte("<title>app</title>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	})
	if rec := get(t, h, "/assets/app.js"); rec.Code != 200 || rec.Body.String() != "console.log(1)" {
		t.Errorf("asset: %d %q", rec.Code, rec.Body)
	}
	for _, p := range []string{"/", "/projects/7/pipelines", "/assets"} {
		if rec := get(t, h, p); rec.Code != 200 || !strings.Contains(rec.Body.String(), "<title>app</title>") {
			t.Errorf("%s: %d %q", p, rec.Code, rec.Body)
		}
	}
	if csp := get(t, h, "/").Header().Get("Content-Security-Policy"); csp != "default-src 'self'" {
		t.Errorf("CSP = %q", csp)
	}
}
