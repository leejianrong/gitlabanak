-- A registration token lets a runner join one project or one group. Registering returns the
-- runner's own token, which is what it presents from then on. Both are stored as SHA-256 only.
CREATE TABLE runner_registration_tokens (
	id         INTEGER PRIMARY KEY,
	project_id INTEGER, -- exactly one of project_id and group_id is set
	group_id   INTEGER REFERENCES groups(id),
	token_hash BLOB NOT NULL UNIQUE,
	created_at TEXT NOT NULL,
	CHECK ((project_id IS NULL) <> (group_id IS NULL))
);

CREATE TABLE runners (
	id          INTEGER PRIMARY KEY,
	project_id  INTEGER,
	group_id    INTEGER REFERENCES groups(id),
	description TEXT NOT NULL DEFAULT '',
	token_hash  BLOB NOT NULL UNIQUE,
	created_at  TEXT NOT NULL
);
