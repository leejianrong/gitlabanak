package accounts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
)

// Scopes a personal access token can carry. api allows everything; read_api only safe methods.
var Scopes = []string{"api", "read_api", "read_repository", "write_repository"}

var ErrScope = errors.New("unknown scope")

type Token struct {
	ID        int
	UserID    int
	Name      string
	Scopes    []string
	CreatedAt time.Time
	Revoked   bool
}

func hashToken(plain string) []byte {
	h := sha256.Sum256([]byte(plain))
	return h[:]
}

// CreateToken makes a token for a user and returns it with its plain text, which is not stored.
func (s *Store) CreateToken(ctx context.Context, userID int, name string, scopes []string) (Token, string, error) {
	buf := make([]byte, 20) // 160 bits
	if _, err := io.ReadFull(s.rand, buf); err != nil {
		return Token{}, "", err
	}
	plain := "glpat-" + hex.EncodeToString(buf)
	t, err := s.addToken(ctx, userID, name, plain, scopes)
	return t, plain, err
}

// EnsureToken stores a given token (the bootstrap admin's) once; it is a no-op if it is already there.
func (s *Store) EnsureToken(ctx context.Context, userID int, name, plain string, scopes []string) error {
	_, err := s.addToken(ctx, userID, name, plain, scopes)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return nil
	}
	return err
}

func (s *Store) addToken(ctx context.Context, userID int, name, plain string, scopes []string) (Token, error) {
	if len(scopes) == 0 {
		scopes = []string{"api"}
	}
	for _, sc := range scopes {
		if !slices.Contains(Scopes, sc) {
			return Token{}, ErrScope
		}
	}
	if name == "" {
		name = "token"
	}
	now := s.now().UTC()
	res, err := s.db.ExecContext(ctx, "INSERT INTO personal_access_tokens (user_id, name, token_hash, scopes, created_at) VALUES (?, ?, ?, ?, ?)",
		userID, name, hashToken(plain), strings.Join(scopes, " "), now.Format(time.RFC3339))
	if err != nil {
		return Token{}, err
	}
	id, _ := res.LastInsertId()
	return Token{ID: int(id), UserID: userID, Name: name, Scopes: scopes, CreatedAt: now}, nil
}

// ListTokens returns a user's tokens, revoked ones included.
func (s *Store) ListTokens(ctx context.Context, userID int) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, user_id, name, scopes, created_at, revoked_at IS NOT NULL FROM personal_access_tokens WHERE user_id = ? ORDER BY id", userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Token
	for rows.Next() {
		var t Token
		var scopes, created string
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &scopes, &created, &t.Revoked); err != nil {
			return nil, err
		}
		t.Scopes = strings.Fields(scopes)
		t.CreatedAt, _ = time.Parse(time.RFC3339, created)
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeToken revokes one of the user's own tokens.
func (s *Store) RevokeToken(ctx context.Context, userID, id int) error {
	res, err := s.db.ExecContext(ctx, "UPDATE personal_access_tokens SET revoked_at = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL",
		s.now().UTC().Format(time.RFC3339), id, userID)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrMissing
	}
	return nil
}

// Authenticate resolves a plain token to its user and scopes. Unknown, revoked and blocked-user tokens fail.
func (s *Store) Authenticate(ctx context.Context, plain string) (User, []string, error) {
	var userID int
	var scopes string
	err := s.db.QueryRowContext(ctx, "SELECT user_id, scopes FROM personal_access_tokens WHERE token_hash = ? AND revoked_at IS NULL", hashToken(plain)).Scan(&userID, &scopes)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, nil, ErrInvalid
	}
	if err != nil {
		return User{}, nil, err
	}
	u, err := s.Get(ctx, userID)
	if err != nil || u.Blocked {
		return User{}, nil, ErrInvalid
	}
	return u, strings.Fields(scopes), nil
}
