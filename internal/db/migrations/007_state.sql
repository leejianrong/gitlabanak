-- What the API server keeps across a restart in service mode: the project registry, one snapshot
-- per project and kind (pipelines with their jobs, merge requests), and job traces.
-- Repositories and artifact bytes stay on disk.
CREATE TABLE projects (
	id   INTEGER PRIMARY KEY,
	path TEXT NOT NULL
);
CREATE TABLE project_state (
	project_id INTEGER NOT NULL,
	kind       TEXT NOT NULL,
	data       BLOB NOT NULL,
	PRIMARY KEY (project_id, kind)
);
CREATE TABLE job_traces (
	job_id INTEGER PRIMARY KEY,
	data   BLOB NOT NULL
);
