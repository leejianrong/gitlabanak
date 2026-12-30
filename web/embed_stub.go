//go:build !ui

package web

import "net/http"

// Handler says this build has no UI.
func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("This build of GitLabAnak has no web UI. Use the image, or build with -tags ui after `make web`.\n"))
	})
}
