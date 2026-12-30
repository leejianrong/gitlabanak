-- push_level and merge_level are access levels (30 developer, 40 maintainer) or 0 for no one.
CREATE TABLE protected_branches (
	project_id        INTEGER NOT NULL,
	name              TEXT NOT NULL,           -- a branch name, or a pattern with * in it
	push_level        INTEGER NOT NULL CHECK (push_level IN (0, 30, 40)),
	merge_level       INTEGER NOT NULL CHECK (merge_level IN (0, 30, 40)),
	allow_force_push  INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (project_id, name)
);
