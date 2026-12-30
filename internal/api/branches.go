package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/leejianrong/gitlabanak/internal/errs"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

func branchJSON(p *Project, b gitstore.Branch, protected bool) map[string]any {
	title, _, _ := strings.Cut(b.Message, "\n")
	return map[string]any{
		"name":      b.Name,
		"protected": protected,
		"default":   b.Name == p.DefaultBranch,
		"commit": map[string]any{
			"id":       b.CommitID,
			"short_id": b.CommitID[:8],
			"title":    title,
			"message":  b.Message,
		},
	}
}

func (s *Server) getBranch(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	b, err := p.Store.Branch(r.PathValue("name"))
	if errors.Is(err, gitstore.ErrBranchNotFound) {
		errs.BranchNotFound.Write(w)
		return
	}
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	writeJSON(w, http.StatusOK, branchJSON(p, b, s.isProtected(r, p, b.Name)))
}

func (s *Server) createBranch(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	var in struct {
		Branch string `json:"branch"`
		Ref    string `json:"ref"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		errs.BadRequest("invalid JSON body").Write(w)
		return
	}
	switch {
	case in.Branch == "":
		errs.Missing("branch").Write(w)
		return
	case in.Ref == "":
		errs.Missing("ref").Write(w)
		return
	}
	if !s.mayPush(w, r, p, in.Branch, "You are not allowed to create protected branches on this project.") {
		return
	}
	b, err := p.Store.CreateBranch(in.Branch, in.Ref)
	switch {
	case errors.Is(err, gitstore.ErrBranchExists):
		errs.BranchExists.Write(w)
	case errors.Is(err, gitstore.ErrInvalidBranch):
		errs.InvalidBranch.Write(w)
	case errors.Is(err, gitstore.ErrRefNotFound):
		errs.InvalidRef(in.Branch, in.Ref).Write(w)
	case err != nil:
		errs.Internal(err.Error()).Write(w)
	default:
		writeJSON(w, http.StatusCreated, branchJSON(p, b, s.isProtected(r, p, b.Name)))
	}
}

func (s *Server) listBranches(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	all, err := p.Store.Branches()
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	search := r.URL.Query().Get("search")
	match := slices.DeleteFunc(all, func(b gitstore.Branch) bool { return !strings.Contains(b.Name, search) })
	from, to := paginate(w, r, len(match))
	out := make([]map[string]any, 0, to-from)
	for _, b := range match[from:to] {
		out = append(out, branchJSON(p, b, s.isProtected(r, p, b.Name)))
	}
	writeJSON(w, http.StatusOK, out)
}
