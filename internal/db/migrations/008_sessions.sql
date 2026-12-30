-- Browser sessions. Like tokens, only the SHA-256 of the secret is stored.
CREATE TABLE sessions (
	token_hash BLOB PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id),
	expires_at TEXT NOT NULL
);
