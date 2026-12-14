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

func tagJSON(r *http.Request, p *Project, t gitstore.Tag) map[string]any {
	var message any
	if t.Message != "" {
		message = strings.TrimSuffix(t.Message, "\n")
	}
	return map[string]any{
		"name": t.Name, "message": message, "target": t.Target, "protected": false, "release": nil,
		"commit": commitJSON(r, t.Commit, p), "created_at": t.Commit.CommittedAt.UTC().Format(gitlabTime),
	}
}

func (s *Server) listTags(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	all, err := p.Store.Tags()
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	q := r.URL.Query()
	var match []gitstore.Tag
	for _, t := range all {
		if strings.Contains(t.Name, q.Get("search")) {
			match = append(match, t)
		}
	}
	if q.Get("order_by") != "name" { // GitLab's default is the newest commit first
		slices.SortStableFunc(match, func(a, b gitstore.Tag) int { return b.Commit.CommittedAt.Compare(a.Commit.CommittedAt) })
	}
	if q.Get("sort") == "asc" && q.Get("order_by") != "name" || q.Get("sort") == "desc" && q.Get("order_by") == "name" {
		slices.Reverse(match)
	}
	from, to := paginate(w, r, len(match))
	out := make([]map[string]any, 0, to-from)
	for _, t := range match[from:to] {
		out = append(out, tagJSON(r, p, t))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getTag(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	t, err := p.Store.Tag(r.PathValue("name"))
	if err != nil {
		errs.TagNotFound.Write(w)
		return
	}
	writeJSON(w, http.StatusOK, tagJSON(r, p, t))
}

func (s *Server) createTag(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	var in struct {
		Name    string `json:"tag_name"`
		Ref     string `json:"ref"`
		Message string `json:"message"`
	}
	q := r.URL.Query()
	in.Name, in.Ref, in.Message = q.Get("tag_name"), q.Get("ref"), q.Get("message")
	if r.ContentLength != 0 {
		_ = json.NewDecoder(r.Body).Decode(&in)
	}
	switch {
	case in.Name == "":
		errs.Missing("tag_name").Write(w)
		return
	case in.Ref == "":
		errs.Missing("ref").Write(w)
		return
	}
	t, err := p.Store.CreateTag(in.Name, in.Ref, in.Message)
	switch {
	case errors.Is(err, gitstore.ErrInvalidTag):
		errs.InvalidTag.Write(w)
	case errors.Is(err, gitstore.ErrTagExists):
		errs.TagExists(in.Name).Write(w)
	case errors.Is(err, gitstore.ErrRefNotFound):
		errs.TargetInvalid(in.Ref).Write(w)
	case err != nil:
		errs.Internal(err.Error()).Write(w)
	default:
		writeJSON(w, http.StatusCreated, tagJSON(r, p, t))
	}
}

func (s *Server) deleteTag(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	if err := p.Store.DeleteTag(r.PathValue("name")); err != nil {
		errs.TagNotFound.Write(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
