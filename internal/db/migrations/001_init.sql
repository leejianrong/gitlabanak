-- Service mode state lives here. Later migrations add users, tokens, groups and the audit log.
CREATE TABLE settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
