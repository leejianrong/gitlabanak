package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/leejianrong/gitlabanak/internal/ci"
	"github.com/leejianrong/gitlabanak/internal/errs"
)

// Runner-facing routes authenticate with the runner's token in the body, or the job's token in
// the JOB-TOKEN header, not PRIVATE-TOKEN. docs/spike-runner.md records what gitlab-runner sends.
func isRunnerRoute(path string) bool {
	return strings.HasPrefix(path, "/api/v4/runners") || strings.HasPrefix(path, "/api/v4/jobs/")
}

func randomToken() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// runners gives each distinct runner token a number. Any non-empty token is accepted: there is
// no way to create a runner in the UI of a test double.
type runners struct {
	mu  sync.Mutex
	ids map[string]int
}

func (r *runners) id(token string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ids == nil {
		r.ids = map[string]int{}
	}
	if _, ok := r.ids[token]; !ok {
		r.ids[token] = len(r.ids) + 1
	}
	return r.ids[token]
}

func runnerBody(r *http.Request) (token, description string) {
	var in struct {
		Token       string `json:"token"`
		Description string `json:"description"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	return in.Token, in.Description
}

func runnerToken(r *http.Request) string {
	t, _ := runnerBody(r)
	return t
}

// registerRunner serves POST /runners (registration) and POST /runners/verify.
func (s *Server) registerRunner(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.Users != nil {
			s.serviceRunner(w, r, status == http.StatusCreated)
			return
		}
		tok := runnerToken(r)
		if tok == "" {
			writeJSON(w, http.StatusForbidden, map[string]string{"message": "403 Forbidden"})
			return
		}
		writeJSON(w, status, map[string]any{"id": s.registry.id(tok), "token": tok, "token_expires_at": nil})
	}
}

func (s *Server) unregisterRunner(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Users != nil {
		s.serviceUnregister(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// requestJob serves POST /jobs/request: the oldest pending job, or 204.
func (s *Server) requestJob(w http.ResponseWriter, r *http.Request) {
	tok := runnerToken(r)
	if tok == "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "403 Forbidden"})
		return
	}
	id, may := s.registry.id(tok), func(*Project) bool { return true }
	if s.cfg.Users != nil {
		run, err := s.cfg.Users.RunnerByToken(r.Context(), tok)
		if err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"message": "403 Forbidden"})
			return
		}
		id, may = run.ID, func(p *Project) bool { return run.May(p.ID, p.Path) }
	}
	s.runMu.Lock()
	ref := s.claim(id, may)
	var payload map[string]any
	if ref != nil {
		payload = s.jobPayload(r, ref)
		s.savePipelines(ref.project)
	}
	s.runMu.Unlock()
	if ref == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusCreated, payload)
}

// jobPayload is the job as gitlab-runner expects to receive it. Callers hold s.runMu.
func (s *Server) jobPayload(r *http.Request, ref *jobRef) map[string]any {
	j, pl, p := ref.job, ref.pipeline, ref.project
	vars := ci.Resolve(pl.Vars, ci.VarsOf(j.Config["variables"]))
	base := baseURL(r)
	repo := scheme(r) + "://gitlab-ci-token:" + j.Token + "@" + r.Host + "/" + p.Path + ".git"
	for k, v := range map[string]string{
		"CI_JOB_ID": strconv.Itoa(j.ID), "CI_JOB_NAME": j.Name, "CI_JOB_STAGE": j.Stage, "CI_JOB_TOKEN": j.Token,
		"CI_PIPELINE_ID": strconv.Itoa(pl.ID), "CI_PIPELINE_IID": strconv.Itoa(pl.IID), "CI_SERVER_URL": base,
		"CI_REPOSITORY_URL": repo, "CI_API_V4_URL": base + "/api/v4", "CI_JOB_STATUS": "running",
	} {
		vars[k] = v
	}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	list := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		list = append(list, map[string]any{"key": k, "value": vars[k], "public": !strings.Contains(k, "TOKEN"), "masked": strings.Contains(k, "TOKEN")})
	}

	refspec, refType := "+refs/heads/"+pl.Ref+":refs/remotes/origin/"+pl.Ref, "branch"
	if pl.Tag {
		refspec, refType = "+refs/tags/"+pl.Ref+":refs/tags/"+pl.Ref, "tag"
	}
	out := map[string]any{
		"id": j.ID, "token": j.Token, "allow_git_fetch": true,
		"job_info":    map[string]any{"name": j.Name, "stage": j.Stage, "project_id": p.ID, "project_name": p.Path[strings.LastIndex(p.Path, "/")+1:]},
		"git_info":    map[string]any{"repo_url": repo, "ref": pl.Ref, "sha": pl.SHA, "before_sha": strings.Repeat("0", 40), "ref_type": refType, "refspecs": []string{refspec}, "depth": gitDepth(vars)},
		"runner_info": map[string]any{"timeout": 3600},
		"variables":   list,
		"steps":       steps(j.Config),
		"services":    servicesPayload(j.Config["services"]),
		"cache":       cachePayload(j.Config["cache"], vars),
		"credentials": []any{},
		"features":    map[string]any{},
	}
	switch img := j.Config["image"].(type) {
	case string:
		out["image"] = map[string]any{"name": img}
	case map[string]any:
		out["image"] = img
	}
	if a, ok := j.Config["artifacts"].(map[string]any); ok {
		a["artifact_type"], a["artifact_format"] = "archive", "zip"
		if _, set := a["when"]; !set {
			a["when"] = "on_success"
		}
		out["artifacts"] = []any{a}
	}
	out["dependencies"] = s.dependencies(ref)
	return out
}

// cachePayload turns cache: (one block or a list) into the runner's entries. key: is expanded with
// the job's variables; key:files is not hashed, so a key without a plain string is "default"
// (with its prefix, if any).
func cachePayload(v any, vars map[string]string) []any {
	var blocks []any
	switch c := v.(type) {
	case map[string]any:
		blocks = []any{c}
	case []any:
		blocks = c
	}
	out := []any{}
	for _, b := range blocks {
		c, _ := b.(map[string]any)
		key, prefix := "default", ""
		switch k := c["key"].(type) {
		case string:
			key = k
		case map[string]any:
			prefix, _ = k["prefix"].(string)
			if prefix != "" {
				key = prefix + "-default"
			}
		}
		policy, when := "pull-push", "on_success"
		if p, ok := c["policy"].(string); ok {
			policy = p
		}
		if w, ok := c["when"].(string); ok {
			when = w
		}
		untracked, _ := c["untracked"].(bool)
		paths := []any{}
		if ps, ok := c["paths"].([]any); ok {
			paths = ps
		}
		out = append(out, map[string]any{"key": ci.Resolve(vars, map[string]string{"": key})[""], "paths": paths, "policy": policy, "when": when, "untracked": untracked})
	}
	return out
}

// gitDepth is GIT_DEPTH when it is a positive number, else 0 (a full clone).
func gitDepth(vars map[string]string) int {
	n, err := strconv.Atoi(vars["GIT_DEPTH"])
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// servicesPayload turns services: (names, or maps with alias, entrypoint and command) into the
// runner's image entries.
func servicesPayload(v any) []any {
	out := []any{}
	list, _ := v.([]any)
	for _, it := range list {
		switch sv := it.(type) {
		case string:
			out = append(out, map[string]any{"name": sv})
		case map[string]any:
			e := map[string]any{"name": sv["name"]}
			for _, k := range []string{"alias", "entrypoint", "command"} {
				if x, ok := sv[k]; ok {
					e[k] = x
				}
			}
			out = append(out, e)
		}
	}
	return out
}

// steps maps before_script and script to the runner's "script" step, and after_script to its own.
func steps(cfg map[string]any) []map[string]any {
	script := append(lines(cfg["before_script"]), lines(cfg["script"])...)
	out := []map[string]any{{"name": "script", "script": script, "timeout": 3600, "when": "on_success", "allow_failure": false}}
	if after := lines(cfg["after_script"]); len(after) > 0 {
		out = append(out, map[string]any{"name": "after_script", "script": after, "timeout": 300, "when": "always", "allow_failure": true})
	}
	return out
}

func lines(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, e := range x {
			out = append(out, lines(e)...)
		}
		return out
	}
	return nil
}

// dependencies lists the jobs whose artifacts this job should download: dependencies: when
// set, else its needs, else every job of an earlier stage that uploaded something.
func (s *Server) dependencies(ref *jobRef) []map[string]any {
	j, pl := ref.job, ref.pipeline
	var from []*PipelineJob
	idx := slices.Index(pl.Stages, j.Stage)
	noArtifacts := ci.NoArtifacts(j.Config["needs"])
	for _, o := range pl.Jobs {
		var want bool
		switch deps := j.Config["dependencies"].(type) {
		case []any:
			want = slices.Contains(lines(deps), o.Name)
		default:
			if len(j.Needs) > 0 {
				want = slices.Contains(j.Needs, o.Name) && !noArtifacts[o.Name]
			} else {
				want = slices.Index(pl.Stages, o.Stage) < idx
			}
		}
		if want && o.Artifact != nil {
			from = append(from, o)
		}
	}
	out := []map[string]any{}
	for _, o := range from {
		out = append(out, map[string]any{"id": o.ID, "name": o.Name, "token": o.Token,
			"artifacts_file": map[string]any{"filename": o.Artifact.Filename, "size": len(o.Artifact.Data)}})
	}
	return out
}

// jobByToken finds the job a JOB-TOKEN header or body token belongs to.
func (s *Server) jobFor(r *http.Request, token string) *jobRef {
	id, err := strconv.Atoi(r.PathValue("jid"))
	ref := s.jobIndex[id]
	if err != nil || ref == nil || ref.job.Token != token {
		return nil
	}
	return ref
}

// jobAuth finds the job the token belongs to and answers 403 if there is none. In service mode a
// job's token stops working when the job stops running (401), except for the statuses in also.
func (s *Server) jobAuth(w http.ResponseWriter, r *http.Request, token string, also ...string) *jobRef {
	ref := s.jobFor(r, token)
	switch {
	case ref == nil:
		forbidden(w)
	case s.cfg.Users != nil && ref.job.Status != "running" && !slices.Contains(also, ref.job.Status):
		errs.Unauthorized.Write(w)
	default:
		return ref
	}
	return nil
}

func jobToken(r *http.Request) string {
	if t := r.Header.Get("JOB-TOKEN"); t != "" {
		return t
	}
	return r.URL.Query().Get("token")
}

func forbidden(w http.ResponseWriter) {
	writeJSON(w, http.StatusForbidden, map[string]string{"message": "403 Forbidden"})
}

// patchTrace serves PATCH /jobs/:id/trace. Content-Range gives the offset of the chunk; the
// reply's Range header says how many bytes the server now holds.
func (s *Server) patchTrace(w http.ResponseWriter, r *http.Request) {
	chunk, _ := io.ReadAll(r.Body)
	s.runMu.Lock()
	defer s.runMu.Unlock()
	ref := s.jobAuth(w, r, jobToken(r), "canceled") // a cancelled job's runner still reads its status here
	if ref == nil {
		return
	}
	j := ref.job
	start := 0
	if from, _, ok := strings.Cut(r.Header.Get("Content-Range"), "-"); ok {
		start, _ = strconv.Atoi(from)
	}
	w.Header().Set("Job-Status", j.Status)
	w.Header().Set("X-GitLab-Trace-Update-Interval", "3")
	if start > len(j.Trace) {
		w.Header().Set("Range", "0-"+strconv.Itoa(len(j.Trace)))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	if j.TraceFull { // keep the runner's offsets moving or it retries forever
		w.Header().Set("Range", "0-"+strconv.Itoa(start+len(chunk)))
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if skip := len(j.Trace) - start; skip < len(chunk) {
		add := chunk[skip:]
		if room := int(s.cfg.MaxTraceBytes) - len(j.Trace); len(add) > room {
			add = append(add[:room:room], fmt.Sprintf("\nJob's log exceeded limit of %d bytes.\nJob execution will continue but no more output will be collected.\n", s.cfg.MaxTraceBytes)...)
			j.TraceFull = true
		}
		j.Trace = append(j.Trace, add...)
		if s.cfg.State != nil {
			keep("trace", s.cfg.State.AppendTrace(j.ID, add))
		}
		if j.TraceFull {
			s.savePipelines(ref.project)
			w.Header().Set("Range", "0-"+strconv.Itoa(start+len(chunk)))
			w.WriteHeader(http.StatusAccepted)
			return
		}
	}
	w.Header().Set("Range", "0-"+strconv.Itoa(len(j.Trace)))
	w.WriteHeader(http.StatusAccepted)
}

// updateJob serves PUT /jobs/:id: the runner reports success or failed.
func (s *Server) updateJob(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
		State string `json:"state"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	s.runMu.Lock()
	defer s.runMu.Unlock()
	ref := s.jobAuth(w, r, in.Token)
	if ref == nil {
		return
	}
	j := ref.job
	w.Header().Set("X-GitLab-Trace-Update-Interval", "3")
	if in.State != "running" { // the runner repeats running as a keep-alive
		if err := s.move(j, in.State); err != nil {
			w.Header().Set("Job-Status", j.Status)
			forbidden(w)
			return
		}
		s.advance(ref.pipeline)
		s.savePipelines(ref.project)
	}
	w.Header().Set("Job-Status", j.Status)
	w.WriteHeader(http.StatusOK)
}

// uploadArtifacts serves POST /jobs/:id/artifacts: the zip is kept as bytes.
func (s *Server) uploadArtifacts(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "400 Bad request"})
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "400 Bad request"})
		return
	}
	defer func() { _ = file.Close() }()
	data, _ := io.ReadAll(file)
	if int64(len(data)) > s.cfg.MaxArtifactBytes {
		errs.TooLarge.Write(w)
		return
	}
	s.runMu.Lock()
	defer s.runMu.Unlock()
	ref := s.jobAuth(w, r, jobToken(r))
	if ref == nil {
		return
	}
	ref.job.Artifact = &Artifact{Filename: hdr.Filename, Data: data}
	if s.cfg.State != nil {
		keep("artifact", s.cfg.State.SaveArtifact(ref.job.ID, data))
	}
	s.savePipelines(ref.project)
	writeJSON(w, http.StatusCreated, map[string]any{"id": ref.job.ID, "size": len(data)})
}

// downloadArtifacts serves GET /jobs/:id/artifacts to a runner holding the job's token.
func (s *Server) downloadArtifacts(w http.ResponseWriter, r *http.Request) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	ref := s.jobFor(r, jobToken(r))
	if ref == nil {
		forbidden(w)
		return
	}
	if ref.job.Artifact == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "404 Not Found"})
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	_, _ = w.Write(ref.job.Artifact.Data)
}

// runningJob returns the project of the job that token belongs to, if that job is running now.
func (s *Server) runningJob(token string) *Project {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	for _, r := range s.jobIndex {
		if r.job.Status == "running" && subtle.ConstantTimeCompare([]byte(r.job.Token), []byte(token)) == 1 {
			return r.project
		}
	}
	return nil
}

func (s *Server) projectJob(w http.ResponseWriter, r *http.Request) *jobRef {
	p := s.project(w, r)
	if p == nil {
		return nil
	}
	id, _ := strconv.Atoi(r.PathValue("jid"))
	ref := s.jobIndex[id]
	if ref == nil || ref.project != p {
		errs.PipelineNotFound.Write(w)
		return nil
	}
	return ref
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	if ref := s.projectJob(w, r); ref != nil {
		writeJSON(w, http.StatusOK, jobJSON(r, ref.project, ref.pipeline, ref.job))
	}
}

func (s *Server) getTrace(w http.ResponseWriter, r *http.Request) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	if ref := s.projectJob(w, r); ref != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(ref.job.Trace)
	}
}

func (s *Server) getJobArtifacts(w http.ResponseWriter, r *http.Request) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	if ref := s.projectJob(w, r); ref != nil {
		if ref.job.Artifact == nil {
			errs.NotFoundMsg("404 Not Found").Write(w)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(ref.job.Artifact.Data)
	}
}
