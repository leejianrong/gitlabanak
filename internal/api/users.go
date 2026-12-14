package api

import "net/http"

// The one user every token acts as.
func userJSON(r *http.Request) map[string]any {
	return map[string]any{
		"id": 1, "username": "root", "name": "Administrator", "state": "active", "is_admin": true,
		"avatar_url": "", "web_url": "http://" + r.Host + "/root",
	}
}

func (s *Server) currentUser(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, userJSON(r))
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	if u := r.URL.Query().Get("username"); u == "" || u == "root" {
		out = append(out, userJSON(r))
	}
	from, to := paginate(w, r, len(out))
	writeJSON(w, http.StatusOK, out[from:to])
}
