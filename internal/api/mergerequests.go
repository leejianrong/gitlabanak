package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/leejianrong/gitlabanak/internal/errs"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

// MergeRequest is one merge request of a project. State is opened, closed or merged.
type MergeRequest struct {
	ID, IID                    int
	Title, Description         string
	SourceBranch, TargetBranch string
	State                      string
	CreatedAt, UpdatedAt       time.Time
	MergeCommitSHA             string
}

type mergeRequests struct {
	mu   sync.Mutex
	list []*MergeRequest
}

func (m *mergeRequests) snapshot() []*MergeRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.list)
}

func (m *mergeRequests) get(iid int) *MergeRequest {
	for _, mr := range m.snapshot() {
		if mr.IID == iid {
			return mr
		}
	}
	return nil
}

// view is a copy of mr taken under the lock, so a handler can render it while another updates it.
func (m *mergeRequests) view(mr *MergeRequest) MergeRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return *mr
}

func (s *Server) mrJSON(r *http.Request, p *Project, mr MergeRequest) map[string]any {
	var sha, merged any
	if b, err := p.Store.Branch(mr.SourceBranch); err == nil {
		sha = b.CommitID
	}
	if mr.MergeCommitSHA != "" {
		merged = mr.MergeCommitSHA
	}
	return map[string]any{
		"id": mr.ID, "iid": mr.IID, "project_id": p.ID, "title": mr.Title, "description": mr.Description, "state": mr.State,
		"source_branch": mr.SourceBranch, "target_branch": mr.TargetBranch, "source_project_id": p.ID, "target_project_id": p.ID,
		"sha": sha, "merge_commit_sha": merged, "draft": false, "work_in_progress": false,
		"created_at": mr.CreatedAt.UTC().Format(gitlabTime), "updated_at": mr.UpdatedAt.UTC().Format(gitlabTime),
		"author":  map[string]any{"id": 1, "username": "root", "name": "Administrator", "state": "active"},
		"web_url": baseURL(r) + "/" + p.Path + "/-/merge_requests/" + strconv.Itoa(mr.IID),
	}
}

func (s *Server) mr(w http.ResponseWriter, r *http.Request) (*Project, *MergeRequest) {
	p := s.project(w, r)
	if p == nil {
		return nil, nil
	}
	iid, _ := strconv.Atoi(r.PathValue("iid"))
	mr := p.mrs.get(iid)
	if mr == nil {
		errs.MRNotFound.Write(w)
		return nil, nil
	}
	return p, mr
}

func (s *Server) createMR(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	var in struct{ SourceBranch, TargetBranch, Title, Description string }
	var raw map[string]string
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		errs.BadRequest("invalid JSON body").Write(w)
		return
	}
	in.SourceBranch, in.TargetBranch, in.Title, in.Description = raw["source_branch"], raw["target_branch"], raw["title"], raw["description"]
	for _, f := range [][2]string{{"source_branch", in.SourceBranch}, {"target_branch", in.TargetBranch}, {"title", in.Title}} {
		if f[1] == "" {
			errs.Missing(f[0]).Write(w)
			return
		}
	}
	switch {
	case in.SourceBranch == in.TargetBranch:
		errs.BadRequest("You can't use same project/branch for source and target").Write(w)
		return
	case !hasBranch(p, in.SourceBranch):
		errs.BadRequest("Source branch does not exist").Write(w)
		return
	case !hasBranch(p, in.TargetBranch):
		errs.BadRequest("Target branch does not exist").Write(w)
		return
	}
	p.mrs.mu.Lock()
	for _, o := range p.mrs.list {
		if o.State == "opened" && o.SourceBranch == in.SourceBranch && o.TargetBranch == in.TargetBranch {
			p.mrs.mu.Unlock()
			errs.Err{Status: http.StatusConflict, Key: "message", Text: fmt.Sprintf("Another open merge request already exists for this source branch: !%d", o.IID)}.Write(w)
			return
		}
	}
	now := s.now()
	mr := &MergeRequest{ID: int(s.mrIDs.Add(1)), IID: len(p.mrs.list) + 1, Title: in.Title, Description: in.Description,
		SourceBranch: in.SourceBranch, TargetBranch: in.TargetBranch, State: "opened", CreatedAt: now, UpdatedAt: now}
	p.mrs.list = append(p.mrs.list, mr)
	p.mrs.mu.Unlock()
	s.saveMRs(p)
	writeJSON(w, http.StatusCreated, s.mrJSON(r, p, p.mrs.view(mr)))
}

func hasBranch(p *Project, name string) bool {
	_, err := p.Store.Branch(name)
	return !errors.Is(err, gitstore.ErrBranchNotFound)
}

func (s *Server) getMR(w http.ResponseWriter, r *http.Request) {
	if p, mr := s.mr(w, r); mr != nil {
		writeJSON(w, http.StatusOK, s.mrJSON(r, p, p.mrs.view(mr)))
	}
}

func (s *Server) updateMR(w http.ResponseWriter, r *http.Request) {
	p, mr := s.mr(w, r)
	if mr == nil {
		return
	}
	var in map[string]string
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		errs.BadRequest("invalid JSON body").Write(w)
		return
	}
	if t := in["target_branch"]; t != "" && !hasBranch(p, t) {
		errs.BadRequest("Target branch does not exist").Write(w)
		return
	}
	p.mrs.mu.Lock()
	switch in["state_event"] {
	case "close":
		if mr.State == "opened" {
			mr.State = "closed"
		}
	case "reopen":
		if mr.State == "closed" {
			mr.State = "opened"
		}
	}
	for k, dst := range map[string]*string{"title": &mr.Title, "description": &mr.Description, "target_branch": &mr.TargetBranch} {
		if v, ok := in[k]; ok && v != "" || ok && k == "description" {
			*dst = v
		}
	}
	mr.UpdatedAt = s.now()
	p.mrs.mu.Unlock()
	s.saveMRs(p)
	writeJSON(w, http.StatusOK, s.mrJSON(r, p, p.mrs.view(mr)))
}

func (s *Server) listMRs(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	q := r.URL.Query()
	var match []MergeRequest
	for _, mr := range p.mrs.snapshot() {
		v := p.mrs.view(mr)
		if (q.Get("state") == "" || q.Get("state") == "all" || q.Get("state") == v.State) &&
			(q.Get("target_branch") == "" || q.Get("target_branch") == v.TargetBranch) &&
			(q.Get("source_branch") == "" || q.Get("source_branch") == v.SourceBranch) {
			match = append(match, v)
		}
	}
	if q.Get("sort") != "asc" {
		slices.Reverse(match)
	}
	from, to := paginate(w, r, len(match))
	out := make([]map[string]any, 0, to-from)
	for _, v := range match[from:to] {
		out = append(out, s.mrJSON(r, p, v))
	}
	writeJSON(w, http.StatusOK, out)
}

// mergeMR serves PUT .../merge: a merge commit on the target, then state merged.
func (s *Server) mergeMR(w http.ResponseWriter, r *http.Request) {
	p, mr := s.mr(w, r)
	if mr == nil {
		return
	}
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	if a, err := s.accessTo(r, p, mr.TargetBranch); err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	} else if !a.MayMerge {
		errs.Err{Status: http.StatusMethodNotAllowed, Key: "message", Text: "405 Method Not Allowed"}.Write(w)
		return
	}
	merged, fail := s.merge(p, mr, in)
	if fail != nil {
		fail.Write(w)
		return
	}
	s.saveMRs(p)
	writeJSON(w, http.StatusOK, s.mrJSON(r, p, merged))
}

func (s *Server) merge(p *Project, mr *MergeRequest, in map[string]any) (MergeRequest, *errs.Err) {
	p.mrs.mu.Lock()
	defer p.mrs.mu.Unlock()
	if mr.State != "opened" {
		return MergeRequest{}, &errs.Err{Status: http.StatusMethodNotAllowed, Key: "message", Text: "405 Method Not Allowed"}
	}
	if want, _ := in["sha"].(string); want != "" {
		if b, err := p.Store.Branch(mr.SourceBranch); err != nil || b.CommitID != want {
			return MergeRequest{}, &errs.Err{Status: http.StatusConflict, Key: "message", Text: "SHA does not match HEAD of source branch"}
		}
	}
	msg, _ := in["merge_commit_message"].(string)
	if msg == "" {
		msg = fmt.Sprintf("Merge branch '%s' into '%s'\n\n%s\n\nSee merge request %s!%d", mr.SourceBranch, mr.TargetBranch, mr.Title, p.Path, mr.IID)
	}
	id, err := p.Store.Merge(mr.TargetBranch, mr.SourceBranch, msg)
	switch {
	case errors.Is(err, gitstore.ErrConflict), errors.Is(err, gitstore.ErrNothingToMerge), errors.Is(err, gitstore.ErrBranchNotFound):
		return MergeRequest{}, &errs.Err{Status: http.StatusNotAcceptable, Key: "message", Text: "Branch cannot be merged"}
	case err != nil:
		e := errs.Internal(err.Error())
		return MergeRequest{}, &e
	}
	mr.State, mr.MergeCommitSHA, mr.UpdatedAt = "merged", id, s.now()
	return *mr, nil
}

// mrCommits lists the commits on the source branch that the target does not have, newest first.
func (s *Server) mrCommits(w http.ResponseWriter, r *http.Request) {
	p, mr := s.mr(w, r)
	if mr == nil {
		return
	}
	v := p.mrs.view(mr)
	src, err := p.Store.Log(v.SourceBranch)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	have := map[string]bool{}
	if tgt, err := p.Store.Log(v.TargetBranch); err == nil {
		for _, c := range tgt {
			have[c.ID] = true
		}
	}
	var fresh []gitstore.CommitDetail
	for _, c := range src {
		if !have[c.ID] {
			fresh = append(fresh, c)
		}
	}
	from, to := paginate(w, r, len(fresh))
	out := make([]map[string]any, 0, to-from)
	for _, c := range fresh[from:to] {
		out = append(out, commitJSON(r, c, p))
	}
	writeJSON(w, http.StatusOK, out)
}
