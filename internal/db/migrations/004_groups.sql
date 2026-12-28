-- Roles are GitLab's access levels: 10 guest, 20 reporter, 30 developer, 40 maintainer, 50 owner.
CREATE TABLE groups (
	id         INTEGER PRIMARY KEY,
	name       TEXT NOT NULL,
	path       TEXT NOT NULL UNIQUE COLLATE NOCASE, -- full path, e.g. acme or acme/platform
	created_at TEXT NOT NULL
);

CREATE TABLE group_members (
	group_id     INTEGER NOT NULL REFERENCES groups(id),
	user_id      INTEGER NOT NULL REFERENCES users(id),
	access_level INTEGER NOT NULL CHECK (access_level IN (10, 20, 30, 40, 50)),
	PRIMARY KEY (group_id, user_id)
);

-- project_id is the API's project id; projects themselves live on disk, not here.
CREATE TABLE project_members (
	project_id   INTEGER NOT NULL,
	user_id      INTEGER NOT NULL REFERENCES users(id),
	access_level INTEGER NOT NULL CHECK (access_level IN (10, 20, 30, 40, 50)),
	PRIMARY KEY (project_id, user_id)
);
