CREATE TABLE users (
	id            INTEGER PRIMARY KEY,
	username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
	name          TEXT NOT NULL,
	email         TEXT NOT NULL DEFAULT '',
	password_hash TEXT, -- NULL: cannot log in with a password (bootstrap admin, external-only users)
	is_admin      INTEGER NOT NULL DEFAULT 0,
	state         TEXT NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'blocked')),
	created_at    TEXT NOT NULL
);

-- One row per external login (OIDC later): the provider's subject is the key, not the email.
CREATE TABLE identities (
	provider TEXT NOT NULL,
	subject  TEXT NOT NULL,
	user_id  INTEGER NOT NULL REFERENCES users(id),
	PRIMARY KEY (provider, subject)
);
