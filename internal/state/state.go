// Package state keeps what the API server must not lose across a restart: a snapshot per project
// (pipelines and their jobs, merge requests), job traces and job artifacts. Files is the test
// double's layout under a directory; SQL is service mode's, in the SQLite database (ADR-0007).
package state

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

// Store is what the API server needs. A Load of something never saved returns nil, nil.
type Store interface {
	SaveSnapshot(kind string, project int, data []byte) error
	LoadSnapshot(kind string, project int) ([]byte, error)
	AppendTrace(job int, data []byte) error
	Trace(job int) ([]byte, error)
	SaveArtifact(job int, data []byte) error
	Artifact(job int) ([]byte, error)
	Wipe() error
}

// Files keeps everything as files under dir: <kind>/<project>.yaml, jobs/<job>.trace and .artifact.
type Files string

func (f Files) path(parts ...string) string {
	return filepath.Join(append([]string{string(f)}, parts...)...)
}

func (f Files) SaveSnapshot(kind string, project int, data []byte) error {
	return writeFile(f.path(kind, strconv.Itoa(project)+".yaml"), data)
}

func (f Files) LoadSnapshot(kind string, project int) ([]byte, error) {
	return readFile(f.path(kind, strconv.Itoa(project)+".yaml"))
}

func (f Files) AppendTrace(job int, data []byte) error {
	p := f.path("jobs", strconv.Itoa(job)+".trace")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	w, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return errors.Join(err, w.Close())
}

func (f Files) Trace(job int) ([]byte, error) {
	return readFile(f.path("jobs", strconv.Itoa(job)+".trace"))
}

func (f Files) SaveArtifact(job int, data []byte) error {
	return writeFile(f.path("jobs", strconv.Itoa(job)+".artifact"), data)
}

func (f Files) Artifact(job int) ([]byte, error) {
	return readFile(f.path("jobs", strconv.Itoa(job)+".artifact"))
}

func (f Files) Wipe() error { return os.RemoveAll(string(f)) }

// SQL keeps snapshots and traces in the database and artifact bytes as files under artifactDir,
// since an artifact can be large. It also holds the project registry (see the Project methods).
type SQL struct {
	db          *sql.DB
	artifactDir string
}

func NewSQL(db *sql.DB, artifactDir string) *SQL { return &SQL{db, artifactDir} }

func (s *SQL) SaveSnapshot(kind string, project int, data []byte) error {
	_, err := s.db.ExecContext(context.Background(),
		"INSERT INTO project_state (project_id, kind, data) VALUES (?, ?, ?) ON CONFLICT (project_id, kind) DO UPDATE SET data = excluded.data",
		project, kind, data)
	return err
}

func (s *SQL) LoadSnapshot(kind string, project int) ([]byte, error) {
	return one(s.db.QueryRowContext(context.Background(), "SELECT data FROM project_state WHERE project_id = ? AND kind = ?", project, kind))
}

func (s *SQL) AppendTrace(job int, data []byte) error {
	_, err := s.db.ExecContext(context.Background(),
		"INSERT INTO job_traces (job_id, data) VALUES (?, ?) ON CONFLICT (job_id) DO UPDATE SET data = data || excluded.data", job, data)
	return err
}

func (s *SQL) Trace(job int) ([]byte, error) {
	return one(s.db.QueryRowContext(context.Background(), "SELECT data FROM job_traces WHERE job_id = ?", job))
}

func (s *SQL) SaveArtifact(job int, data []byte) error {
	return writeFile(filepath.Join(s.artifactDir, strconv.Itoa(job)), data)
}

func (s *SQL) Artifact(job int) ([]byte, error) {
	return readFile(filepath.Join(s.artifactDir, strconv.Itoa(job)))
}

// Wipe forgets every project, snapshot, trace and artifact (what /_admin/reset asks for).
func (s *SQL) Wipe() error {
	for _, table := range []string{"projects", "project_state", "job_traces"} {
		if _, err := s.db.ExecContext(context.Background(), "DELETE FROM "+table); err != nil {
			return err
		}
	}
	return os.RemoveAll(s.artifactDir)
}

// SaveProject records a project's clone path, so it comes back after a restart.
func (s *SQL) SaveProject(id int, path string) error {
	_, err := s.db.ExecContext(context.Background(),
		"INSERT INTO projects (id, path) VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET path = excluded.path", id, path)
	return err
}

// ProjectPath returns the clone path saved for a project, and whether there is one.
func (s *SQL) ProjectPath(id int) (string, bool) {
	var p string
	err := s.db.QueryRowContext(context.Background(), "SELECT path FROM projects WHERE id = ?", id).Scan(&p)
	return p, err == nil
}

func one(row *sql.Row) ([]byte, error) {
	var b []byte
	if err := row.Scan(&b); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return b, nil
}

func readFile(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return b, err
}

// writeFile replaces path whole: a reader sees the old bytes or the new ones, never half.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
