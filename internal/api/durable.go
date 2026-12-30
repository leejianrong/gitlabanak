package api

import (
	"log/slog"

	"gopkg.in/yaml.v3"
)

// With Config.State set, pipelines, merge requests, traces and artifacts are kept there and
// reloaded at start. Writes are best effort: a failure is logged and the request still succeeds,
// because a test double that fails a runner's request over a full disk is worse than one that
// forgets.

// keep logs a failed write to the state store.
func keep(what string, err error) {
	if err != nil {
		slog.Error("keeping state", "what", what, "error", err)
	}
}

// savePipelines writes a project's pipelines and jobs. Callers hold s.runMu.
func (s *Server) savePipelines(p *Project) {
	if s.cfg.State == nil {
		return
	}
	data, err := yaml.Marshal(p.pipes.snapshot())
	if err != nil {
		slog.Error("encoding pipelines", "project", p.ID, "error", err)
		return
	}
	keep("pipelines", s.cfg.State.SaveSnapshot("pipelines", p.ID, data))
}

// saveMRs writes a project's merge requests.
func (s *Server) saveMRs(p *Project) {
	if s.cfg.State == nil {
		return
	}
	p.mrs.mu.Lock()
	data, err := yaml.Marshal(p.mrs.list)
	p.mrs.mu.Unlock()
	if err != nil {
		slog.Error("encoding merge requests", "project", p.ID, "error", err)
		return
	}
	keep("merge requests", s.cfg.State.SaveSnapshot("merge_requests", p.ID, data))
}

func (s *Server) restoreMRs(p *Project) error {
	data, err := s.cfg.State.LoadSnapshot("merge_requests", p.ID)
	if err == nil && data != nil {
		err = yaml.Unmarshal(data, &p.mrs.list)
	}
	for _, mr := range p.mrs.list {
		s.mrIDs.Store(max(s.mrIDs.Load(), int64(mr.ID)))
	}
	return err
}

// restore reloads the pipelines of every open project. A job that was running when the server
// stopped cannot be resumed, so it is marked failed.
func (s *Server) restore() error {
	if s.cfg.State == nil {
		return nil
	}
	s.runMu.Lock()
	defer s.runMu.Unlock()
	for _, p := range s.projects {
		if err := s.restoreMRs(p); err != nil {
			return err
		}
		data, err := s.cfg.State.LoadSnapshot("pipelines", p.ID)
		if err != nil {
			return err
		}
		if data == nil {
			continue
		}
		var list []*Pipeline
		if err := yaml.Unmarshal(data, &list); err != nil {
			return err
		}
		for _, pl := range list {
			s.pipelineIDs.Store(max(s.pipelineIDs.Load(), int64(pl.ID)))
			for _, j := range pl.Jobs {
				s.jobIDs.Store(max(s.jobIDs.Load(), int64(j.ID)))
				j.Trace, _ = s.cfg.State.Trace(j.ID)
				if j.Artifact != nil {
					if j.Artifact.Data, _ = s.cfg.State.Artifact(j.ID); j.Artifact.Data == nil {
						j.Artifact = nil
					}
				}
				if j.Status == "running" {
					_ = s.move(j, "failed")
				}
				s.jobIndex[j.ID] = &jobRef{p, pl, j}
			}
			s.advance(pl)
		}
		p.pipes.list = list
		s.savePipelines(p)
	}
	return nil
}
