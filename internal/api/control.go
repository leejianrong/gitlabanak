package api

import (
	"net/http"
	"slices"

	"github.com/leejianrong/gitlabanak/internal/errs"
)

var forbiddenJob = errs.Err{Status: http.StatusForbidden, Key: "message", Text: "403 Forbidden"}

// retryJob adds a fresh copy of j to its pipeline and marks j Retried. Callers hold s.runMu.
func (s *Server) retryJob(ref *jobRef) *PipelineJob {
	old := ref.job
	old.Retried = true
	nj := &PipelineJob{ID: int(s.jobIDs.Add(1)), Name: old.Name, Stage: old.Stage, Status: "created", Needs: old.Needs,
		AllowFailure: old.AllowFailure, When: old.When, Config: old.Config, Token: s.newToken()}
	if nj.When == "manual" {
		nj.Status = "manual"
	}
	ref.pipeline.Jobs = append(ref.pipeline.Jobs, nj)
	s.jobIndex[nj.ID] = &jobRef{ref.project, ref.pipeline, nj}
	return nj
}

func (s *Server) retryPipeline(w http.ResponseWriter, r *http.Request) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	p, pl := s.pipelineOr404(w, r)
	if pl == nil {
		return
	}
	for _, j := range pl.live() {
		if slices.Contains([]string{"failed", "canceled", "skipped"}, j.Status) {
			s.retryJob(&jobRef{p, pl, j})
		}
	}
	s.advance(pl)
	s.savePipelines(p)
	writeJSON(w, http.StatusCreated, s.pipelineJSON(r, p, pl, true))
}

func (s *Server) cancelPipeline(w http.ResponseWriter, r *http.Request) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	p, pl := s.pipelineOr404(w, r)
	if pl == nil {
		return
	}
	for _, j := range pl.live() {
		_ = s.move(j, "canceled") // finished jobs refuse, and stay as they are
	}
	s.advance(pl)
	s.savePipelines(p)
	writeJSON(w, http.StatusOK, s.pipelineJSON(r, p, pl, true))
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	_, ref := s.projectJob(w, r)
	if ref == nil {
		return
	}
	if ref.job.Retried || s.move(ref.job, "canceled") != nil {
		forbiddenJob.Write(w)
		return
	}
	s.advance(ref.pipeline)
	s.savePipelines(ref.project)
	writeJSON(w, http.StatusCreated, jobJSON(r, ref.project, ref.pipeline, ref.job))
}

func (s *Server) retryJobHandler(w http.ResponseWriter, r *http.Request) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	_, ref := s.projectJob(w, r)
	if ref == nil {
		return
	}
	if ref.job.Retried || !slices.Contains([]string{"failed", "canceled", "success", "skipped"}, ref.job.Status) {
		forbiddenJob.Write(w)
		return
	}
	nj := s.retryJob(ref)
	for _, j := range ref.pipeline.live() { // what was skipped for lack of this job gets another chance
		if j.Status == "skipped" {
			s.retryJob(&jobRef{ref.project, ref.pipeline, j})
		}
	}
	s.advance(ref.pipeline)
	s.savePipelines(ref.project)
	writeJSON(w, http.StatusCreated, jobJSON(r, ref.project, ref.pipeline, nj))
}
