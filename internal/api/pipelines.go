package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leejianrong/gitlabanak/internal/ci"
	"github.com/leejianrong/gitlabanak/internal/errs"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

const ciFile = ".gitlab-ci.yml"

// Pipeline is a pipeline held as data. Nothing runs it, so a job stays pending, created or
// manual until a runner reports otherwise (0.5.0).
type Pipeline struct {
	ID, IID, ProjectID int
	SHA, Ref, Source   string
	Tag                bool
	Status             string
	YamlErrors         string
	CreatedAt          time.Time
	Stages             []string
	Name               string
	Vars               map[string]string // the predefined variables
	Jobs               []*PipelineJob
}

// PipelineJob is guarded by Server.runMu once it is published.
type PipelineJob struct {
	ID                    int
	Name, Stage           string
	Status                string
	Needs                 []string
	AllowFailure          bool
	When                  string
	Config                map[string]any // after extends and default
	Token                 string
	Runner                int
	Trace                 []byte `yaml:"-"`
	TraceFull             bool   // the trace hit its size limit; later chunks are acknowledged and dropped
	Artifact              *Artifact
	StartedAt, FinishedAt time.Time
	Retried               bool // a retry replaced this job; it is kept for its trace and artifacts
}

type Artifact struct {
	Filename string
	Data     []byte `yaml:"-"`
}

// jobRef finds a job from its id.
type jobRef struct {
	project  *Project
	pipeline *Pipeline
	job      *PipelineJob
}

// pipelines is the per-project list. ids come from the server so they are unique across projects.
type pipelines struct {
	mu   sync.Mutex
	list []*Pipeline
}

// attach makes pushes, REST commits and branch creations on p create pipelines.
func (s *Server) attach(p *Project) {
	p.Store.OnRefUpdate(func(c gitstore.RefChange) { s.onRefUpdate(p, c) })
}

func (s *Server) onRefUpdate(p *Project, c gitstore.RefChange) {
	ref, isBranch := strings.CutPrefix(c.Ref, "refs/heads/")
	ref, isTag := strings.CutPrefix(ref, "refs/tags/")
	if !isBranch && !isTag {
		return
	}
	// A push without a CI file, or whose rules select no job, creates no pipeline.
	plan, commit, ok := s.plan(p, c.SHA, ref, isTag)
	if !ok || plan.Skip || len(plan.Errors) == 0 && len(plan.Jobs) == 0 {
		return
	}
	s.addPipeline(p, s.newPipeline(p, c.SHA, ref, isTag, "push", commit.CommittedAt, plan, s.predefined(p, commit, ref, isTag, "push")))
}

// plan reads the CI file at sha and expands it for ref. ok is false when there is no file.
func (s *Server) plan(p *Project, sha, ref string, tag bool) (ci.Plan, gitstore.CommitDetail, bool) {
	f, err := p.Store.Read(sha, ciFile)
	if err != nil {
		return ci.Plan{}, gitstore.CommitDetail{}, false
	}
	commit, err := p.Store.CommitByID(sha)
	if err != nil {
		return ci.Plan{}, gitstore.CommitDetail{}, false
	}
	return ci.BuildPlan(string(f.Content), readLocal(p.Store, sha), s.predefined(p, commit, ref, tag, "push"), s.ciOptions()...), commit, true
}

func (s *Server) predefined(p *Project, c gitstore.CommitDetail, ref string, tag bool, source string) map[string]string {
	v := map[string]string{
		"GITLAB_CI": "true", "CI_SERVER": "yes",
		"CI_COMMIT_SHA": c.ID, "CI_COMMIT_SHORT_SHA": c.ID[:8], "CI_COMMIT_REF_NAME": ref,
		"CI_COMMIT_TITLE": c.Title, "CI_COMMIT_MESSAGE": c.Message,
		"CI_PROJECT_ID": strconv.Itoa(p.ID), "CI_PROJECT_PATH": p.Path, "CI_PROJECT_NAME": p.Path[strings.LastIndex(p.Path, "/")+1:],
		"CI_DEFAULT_BRANCH": p.DefaultBranch, "CI_PIPELINE_SOURCE": source,
		"CI_COMMIT_REF_SLUG": refSlug(ref), "CI_COMMIT_BEFORE_SHA": strings.Repeat("0", 40),
		"CI_PROJECT_NAMESPACE": path.Dir(p.Path), "CI_COMMIT_TIMESTAMP": c.CommittedAt.UTC().Format(time.RFC3339),
		"CI_COMMIT_AUTHOR": c.AuthorName + " <" + c.AuthorEmail + ">",
	}
	if tag {
		v["CI_COMMIT_TAG"] = ref
	} else {
		v["CI_COMMIT_BRANCH"] = ref
	}
	return v
}

// newPipeline turns a plan into a pipeline: failed with yaml_errors when the plan has errors.
// created_at is the commit time, not the wall clock, so repeated runs give identical output.
func (s *Server) newPipeline(p *Project, sha, ref string, tag bool, source string, at time.Time, plan ci.Plan, predefined map[string]string) *Pipeline {
	pl := &Pipeline{ID: int(s.pipelineIDs.Add(1)), ProjectID: p.ID, SHA: sha, Ref: ref, Tag: tag, Source: source, Status: "pending", CreatedAt: at, Stages: plan.Stages, Name: plan.Name, Vars: predefined}
	if len(plan.Errors) > 0 {
		pl.Status, pl.YamlErrors = "failed", strings.Join(plan.Errors, "\n")
		return pl
	}
	first := ""
	if len(plan.Jobs) > 0 {
		first = plan.Jobs[0].Stage
	}
	for _, j := range plan.Jobs {
		status := "created"
		switch {
		case j.When == "manual":
			status = "manual"
		case j.Stage == first && len(j.Needs) == 0:
			status = "pending"
		}
		pl.Jobs = append(pl.Jobs, &PipelineJob{ID: int(s.jobIDs.Add(1)), Name: j.Name, Stage: j.Stage, Status: status, Needs: j.Needs, AllowFailure: j.AllowFailure, When: j.When, Config: j.Config, Token: s.newToken()})
	}
	return pl
}

// addPipeline publishes a pipeline: it gets its project-local number and its jobs become findable.
func (s *Server) addPipeline(p *Project, pl *Pipeline) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	p.pipes.mu.Lock()
	pl.IID = len(p.pipes.list) + 1
	p.pipes.list = append(p.pipes.list, pl)
	p.pipes.mu.Unlock()
	for _, j := range pl.Jobs {
		s.jobIndex[j.ID] = &jobRef{p, pl, j}
	}
	s.savePipelines(p)
}

func (ps *pipelines) snapshot() []*Pipeline {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return slices.Clone(ps.list)
}

func (ps *pipelines) get(id int) *Pipeline {
	for _, pl := range ps.snapshot() {
		if pl.ID == id {
			return pl
		}
	}
	return nil
}

func (s *Server) pipelineJSON(r *http.Request, p *Project, pl *Pipeline, full bool) map[string]any {
	t := pl.CreatedAt.UTC().Format(gitlabTime)
	out := map[string]any{
		"id": pl.ID, "iid": pl.IID, "project_id": pl.ProjectID, "sha": pl.SHA, "ref": pl.Ref, "name": pl.Name,
		"status": pl.Status, "source": pl.Source, "created_at": t, "updated_at": t,
		"web_url": baseURL(r) + "/" + p.Path + "/-/pipelines/" + strconv.Itoa(pl.ID),
	}
	if full {
		var yamlErrors any
		if pl.YamlErrors != "" {
			yamlErrors = pl.YamlErrors
		}
		out["tag"], out["yaml_errors"] = pl.Tag, yamlErrors
		out["before_sha"] = strings.Repeat("0", 40)
		out["started_at"], out["finished_at"], out["committed_at"], out["duration"], out["queued_duration"], out["coverage"], out["user"] = nil, nil, nil, nil, nil, nil, nil
	}
	return out
}

func jobJSON(r *http.Request, p *Project, pl *Pipeline, j *PipelineJob) map[string]any {
	t := pl.CreatedAt.UTC().Format(gitlabTime)
	needs := j.Needs
	if needs == nil {
		needs = []string{}
	}
	var artifactsFile any
	if j.Artifact != nil {
		artifactsFile = map[string]any{"filename": j.Artifact.Filename, "size": len(j.Artifact.Data)}
	}
	return map[string]any{
		"artifacts_file": artifactsFile,
		"id":             j.ID, "status": j.Status, "stage": j.Stage, "name": j.Name, "ref": pl.Ref, "tag": pl.Tag,
		"coverage": nil, "allow_failure": j.AllowFailure, "created_at": t, "started_at": stamp(j.StartedAt), "finished_at": stamp(j.FinishedAt),
		"duration": duration(j), "queued_duration": nil, "user": nil,
		"pipeline": map[string]any{"id": pl.ID, "project_id": pl.ProjectID, "ref": pl.Ref, "sha": pl.SHA, "status": pl.Status},
		"web_url":  baseURL(r) + "/" + p.Path + "/-/jobs/" + strconv.Itoa(j.ID),
		"needs":    needs, // not in GitLab's jobs API; lets tests see the dependency graph
	}
}

func (s *Server) listPipelines(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	s.runMu.Lock()
	defer s.runMu.Unlock()
	q := r.URL.Query()
	all := p.pipes.snapshot()
	var match []*Pipeline
	for _, pl := range all {
		if (q.Get("ref") == "" || q.Get("ref") == pl.Ref) && (q.Get("sha") == "" || q.Get("sha") == pl.SHA) &&
			(q.Get("status") == "" || q.Get("status") == pl.Status) && (q.Get("source") == "" || q.Get("source") == pl.Source) {
			match = append(match, pl)
		}
	}
	if q.Get("sort") != "asc" {
		slices.Reverse(match)
	}
	from, to := paginate(w, r, len(match))
	out := make([]map[string]any, 0, to-from)
	for _, pl := range match[from:to] {
		out = append(out, s.pipelineJSON(r, p, pl, false))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) pipelineOr404(w http.ResponseWriter, r *http.Request) (*Project, *Pipeline) {
	p := s.project(w, r)
	if p == nil {
		return nil, nil
	}
	id, _ := strconv.Atoi(r.PathValue("pid"))
	pl := p.pipes.get(id)
	if pl == nil {
		errs.PipelineNotFound.Write(w)
	}
	return p, pl
}

func (s *Server) getPipeline(w http.ResponseWriter, r *http.Request) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	if p, pl := s.pipelineOr404(w, r); pl != nil {
		writeJSON(w, http.StatusOK, s.pipelineJSON(r, p, pl, true))
	}
}

func (s *Server) pipelineJobs(w http.ResponseWriter, r *http.Request) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	p, pl := s.pipelineOr404(w, r)
	if pl == nil {
		return
	}
	jobs := pl.Jobs
	if r.URL.Query().Get("include_retried") != "true" {
		jobs = pl.live()
	}
	from, to := paginate(w, r, len(jobs))
	out := make([]map[string]any, 0, to-from)
	// Newest first, as GitLab lists them: the last job of the last stage comes first.
	for i := len(jobs) - 1 - from; i >= len(jobs)-to; i-- {
		out = append(out, jobJSON(r, p, pl, jobs[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

// createPipeline serves POST .../pipeline {ref}: a pipeline for the ref's head, source api.
// Unlike a push, a broken file or an empty pipeline is refused with 400 and nothing is created.
func (s *Server) createPipeline(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	ref := r.URL.Query().Get("ref")
	if ref == "" {
		var in struct {
			Ref string `json:"ref"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		ref = in.Ref
	}
	if ref == "" {
		errs.Missing("ref").Write(w)
		return
	}
	commit, err := p.Store.CommitByID(ref)
	if errors.Is(err, gitstore.ErrRefNotFound) {
		errs.WritePipelineBase(w, "Reference not found")
		return
	}
	f, err := p.Store.Read(commit.ID, ciFile)
	if err != nil {
		errs.WritePipelineBase(w, "Missing CI config file")
		return
	}
	vars := s.predefined(p, commit, ref, false, "api")
	plan := ci.BuildPlan(string(f.Content), readLocal(p.Store, commit.ID), vars, s.ciOptions()...)
	if plan.Skip {
		plan.Errors = []string{"Pipeline filtered out by workflow rules."}
	} else if len(plan.Errors) == 0 && len(plan.Jobs) == 0 {
		plan.Errors = []string{"No stages / jobs for this pipeline."}
	}
	if len(plan.Errors) > 0 {
		errs.WritePipelineBase(w, plan.Errors...)
		return
	}
	pl := s.newPipeline(p, commit.ID, ref, false, "api", commit.CommittedAt, plan, vars)
	s.addPipeline(p, pl)
	s.runMu.Lock()
	defer s.runMu.Unlock()
	writeJSON(w, http.StatusCreated, s.pipelineJSON(r, p, pl, true))
}

// stamp formats a time, or null for the zero value.
func stamp(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(gitlabTime)
}

func duration(j *PipelineJob) any {
	if j.StartedAt.IsZero() || j.FinishedAt.IsZero() {
		return nil
	}
	return j.FinishedAt.Sub(j.StartedAt).Seconds()
}

// refSlug is CI_COMMIT_REF_SLUG: lowercased, anything outside a-z0-9 becomes "-", at most 63 characters, no edge dashes.
func refSlug(ref string) string {
	b := []byte(strings.ToLower(ref))
	for i, c := range b {
		if c < 'a' || c > 'z' {
			if c < '0' || c > '9' {
				b[i] = '-'
			}
		}
	}
	return strings.Trim(string(b[:min(len(b), 63)]), "-")
}
