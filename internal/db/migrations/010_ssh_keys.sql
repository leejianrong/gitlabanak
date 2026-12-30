-- key is the authorized_keys form without the comment; fingerprint is SHA256:<base64>, unique
-- across the instance so a key identifies one user.
CREATE TABLE ssh_keys (
	id          INTEGER PRIMARY KEY,
	user_id     INTEGER NOT NULL REFERENCES users(id),
	title       TEXT NOT NULL,
	key         TEXT NOT NULL,
	fingerprint TEXT NOT NULL UNIQUE,
	created_at  TEXT NOT NULL
);
CREATE INDEX ssh_keys_user ON ssh_keys (user_id);
