-- Append-only: nothing in the code updates or deletes these rows.
CREATE TABLE audit_log (
	id         INTEGER PRIMARY KEY,
	created_at TEXT NOT NULL,
	user_id    INTEGER, -- NULL for a request no signed-in user made, such as a runner registering
	method     TEXT NOT NULL,
	path       TEXT NOT NULL,
	route      TEXT NOT NULL,
	project_id INTEGER,
	status     INTEGER NOT NULL
);
