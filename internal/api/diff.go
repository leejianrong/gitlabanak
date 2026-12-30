package api

import (
	"errors"
	"net/http"

	"github.com/leejianrong/gitlabanak/internal/errs"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

func (s *Server) commitDiff(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	files, err := p.Store.Diff(r.PathValue("sha"))
	switch {
	case errors.Is(err, gitstore.ErrRefNotFound):
		errs.CommitNotFound.Write(w)
		return
	case err != nil:
		errs.Internal(err.Error()).Write(w)
		return
	}
	from, to := paginate(w, r, len(files))
	out := make([]map[string]any, 0, to-from)
	for _, f := range files[from:to] {
		out = append(out, map[string]any{
			"old_path": f.OldPath, "new_path": f.NewPath, "new_file": f.New, "deleted_file": f.Deleted,
			"renamed_file": !f.New && !f.Deleted && f.OldPath != f.NewPath, "binary": f.Binary, "diff": f.Diff,
		})
	}
	writeJSON(w, http.StatusOK, out)
}
