-- Only the SHA-256 of a token is stored; the token itself is shown once, at creation.
CREATE TABLE personal_access_tokens (
	id         INTEGER PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id),
	name       TEXT NOT NULL,
	token_hash BLOB NOT NULL UNIQUE,
	scopes     TEXT NOT NULL, -- space separated
	created_at TEXT NOT NULL,
	revoked_at TEXT
);
