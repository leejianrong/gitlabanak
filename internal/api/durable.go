package api

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"

	"gopkg.in/yaml.v3"
)

// With Config.StateDir set, pipelines are kept on disk: <dir>/pipelines/<project>.yaml holds
// every pipeline and job of a project, and <dir>/jobs/<job>.trace and .artifact hold the bytes.
// Writes are best effort: a failure is logged and the request still succeeds, because a test
// double that fails a runner's request over a full disk is worse than one that forgets.

func (s *Server) stateFile(parts ...string) string {
	return filepath.Join(append([]string{s.cfg.StateDir}, parts...)...)
}

func (s *Server) writeState(path string, data []byte, appendTo bool) {
	if s.cfg.StateDir == "" {
		return
	}
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if err == nil && appendTo {
		var f *os.File
		if f, err = os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			_, err = f.Write(data)
			err = errors.Join(err, f.Close())
		}
	} else if err == nil {
		tmp := path + ".tmp"
		if err = os.WriteFile(tmp, data, 0o644); err == nil {
			err = os.Rename(tmp, path)
		}
	}
	if err != nil {
		slog.Error("keeping state", "path", path, "error", err)
	}
}

// savePipelines writes a project's pipelines and jobs. Callers hold s.runMu.
func (s *Server) savePipelines(p *Project) {
	if s.cfg.StateDir == "" {
		return
	}
	data, err := yaml.Marshal(p.pipes.snapshot())
	if err != nil {
		slog.Error("encoding pipelines", "project", p.ID, "error", err)
		return
	}
	s.writeState(s.stateFile("pipelines", strconv.Itoa(p.ID)+".yaml"), data, false)
}

// saveMRs writes a project's merge requests.
func (s *Server) saveMRs(p *Project) {
	if s.cfg.StateDir == "" {
		return
	}
	p.mrs.mu.Lock()
	data, err := yaml.Marshal(p.mrs.list)
	p.mrs.mu.Unlock()
	if err != nil {
		slog.Error("encoding merge requests", "project", p.ID, "error", err)
		return
	}
	s.writeState(s.stateFile("merge_requests", strconv.Itoa(p.ID)+".yaml"), data, false)
}

func (s *Server) restoreMRs(p *Project) error {
	data, err := os.ReadFile(s.stateFile("merge_requests", strconv.Itoa(p.ID)+".yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = yaml.Unmarshal(data, &p.mrs.list)
	}
	for _, mr := range p.mrs.list {
		s.mrIDs.Store(max(s.mrIDs.Load(), int64(mr.ID)))
	}
	return err
}

func (s *Server) jobFile(id int, kind string) string {
	return s.stateFile("jobs", strconv.Itoa(id)+"."+kind)
}

// restore reloads the pipelines of every open project. A job that was running when the server
// stopped cannot be resumed, so it is marked failed.
func (s *Server) restore() error {
	if s.cfg.StateDir == "" {
		return nil
	}
	s.runMu.Lock()
	defer s.runMu.Unlock()
	for _, p := range s.projects {
		if err := s.restoreMRs(p); err != nil {
			return err
		}
		data, err := os.ReadFile(s.stateFile("pipelines", strconv.Itoa(p.ID)+".yaml"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var list []*Pipeline
		if err == nil {
			err = yaml.Unmarshal(data, &list)
		}
		if err != nil {
			return err
		}
		for _, pl := range list {
			s.pipelineIDs.Store(max(s.pipelineIDs.Load(), int64(pl.ID)))
			for _, j := range pl.Jobs {
				s.jobIDs.Store(max(s.jobIDs.Load(), int64(j.ID)))
				j.Trace, _ = os.ReadFile(s.jobFile(j.ID, "trace"))
				if j.Artifact != nil {
					if j.Artifact.Data, err = os.ReadFile(s.jobFile(j.ID, "artifact")); err != nil {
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
