package accounts

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// CreateSession starts a browser session for a user and returns its secret, which is not stored.
func (s *Store) CreateSession(ctx context.Context, userID int, ttl time.Duration) (string, error) {
	plain, err := s.newSecret("gls-")
	if err != nil {
		return "", err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)",
		hashToken(plain), userID, s.now().UTC().Add(ttl).Format(time.RFC3339))
	return plain, err
}

// Session resolves a session secret to its user. Unknown, expired and blocked-user sessions fail.
func (s *Store) Session(ctx context.Context, plain string) (User, error) {
	var userID int
	var expires string
	err := s.db.QueryRowContext(ctx, "SELECT user_id, expires_at FROM sessions WHERE token_hash = ?", hashToken(plain)).Scan(&userID, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrInvalid
	}
	if err != nil {
		return User{}, err
	}
	if at, _ := time.Parse(time.RFC3339, expires); !s.now().Before(at) {
		return User{}, ErrInvalid
	}
	u, err := s.Get(ctx, userID)
	if err != nil || u.Blocked {
		return User{}, ErrInvalid
	}
	return u, nil
}

// EndSession deletes a session; ending one that is already gone is not an error.
func (s *Store) EndSession(ctx context.Context, plain string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", hashToken(plain))
	return err
}
