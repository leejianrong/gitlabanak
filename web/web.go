// Package web serves the single-page UI (ADR-0008). Built with -tags ui it embeds web/dist;
// without the tag it embeds nothing and says so, so Go-only builds never need Node.
package web

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// spa serves files from fsys, and index.html for any path that is not a file, so client-side
// routes survive a reload.
func spa(fsys fs.FS) http.Handler {
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if st, err := fs.Stat(fsys, name); err != nil || st.IsDir() {
			r.URL.Path = "/"
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		files.ServeHTTP(w, r)
	})
}
