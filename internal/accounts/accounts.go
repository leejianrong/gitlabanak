// Package accounts is service mode's user store: users, local passwords and external
// identities, on the SQLite database from internal/db (ADR-0007).
package accounts

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"regexp"
	"time"
)

var (
	ErrExists  = errors.New("username already taken")
	ErrInvalid = errors.New("invalid username or password")
	ErrMissing = errors.New("no such user")
)

type User struct {
	ID        int
	Username  string
	Name      string
	Email     string
	IsAdmin   bool
	Blocked   bool
	CreatedAt time.Time
}

type NewUser struct {
	Username, Name, Email string
	Password              string // empty: the user cannot log in with a password
	Admin                 bool
}

type Store struct {
	db   *sql.DB
	now  func() time.Time
	rand io.Reader
}

// New takes the clock and randomness so tests are deterministic. Nil means time.Now and crypto/rand.
func New(db *sql.DB, now func() time.Time, rnd io.Reader) *Store {
	if now == nil {
		now = time.Now
	}
	if rnd == nil {
		rnd = rand.Reader
	}
	return &Store{db, now, rnd}
}

var usernameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,254}$`)

const minPassword = 8

const cols = "id, username, name, email, is_admin, state, created_at"

func scan(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var state, created string
	err := row.Scan(&u.ID, &u.Username, &u.Name, &u.Email, &u.IsAdmin, &state, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrMissing
	}
	u.Blocked = state == "blocked"
	u.CreatedAt, _ = time.Parse(time.RFC3339, created)
	return u, err
}

func (s *Store) Create(ctx context.Context, n NewUser) (User, error) {
	if !usernameRE.MatchString(n.Username) || (n.Password != "" && len(n.Password) < minPassword) {
		return User{}, ErrInvalid
	}
	if s.exists(ctx, "SELECT 1 FROM groups WHERE lower(path) = lower(?1) OR substr(lower(path), 1, length(?1) + 1) = lower(?1) || '/'", n.Username) {
		return User{}, ErrExists // a username and a group path are one namespace
	}
	var hash any
	if n.Password != "" {
		h, err := hashPassword(s.rand, n.Password)
		if err != nil {
			return User{}, err
		}
		hash = h
	}
	if n.Name == "" {
		n.Name = n.Username
	}
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO users (username, name, email, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING",
		n.Username, n.Name, n.Email, hash, n.Admin, s.now().UTC().Format(time.RFC3339))
	if err != nil {
		return User{}, err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return User{}, ErrExists
	}
	return s.ByUsername(ctx, n.Username)
}

func (s *Store) Get(ctx context.Context, id int) (User, error) {
	return scan(s.db.QueryRowContext(ctx, "SELECT "+cols+" FROM users WHERE id = ?", id))
}

func (s *Store) ByUsername(ctx context.Context, name string) (User, error) {
	return scan(s.db.QueryRowContext(ctx, "SELECT "+cols+" FROM users WHERE username = ?", name))
}

func (s *Store) List(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+cols+" FROM users ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []User
	for rows.Next() {
		u, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetBlocked blocks or unblocks a user. A blocked user fails CheckPassword.
func (s *Store) SetBlocked(ctx context.Context, id int, blocked bool) error {
	state := "active"
	if blocked {
		state = "blocked"
	}
	res, err := s.db.ExecContext(ctx, "UPDATE users SET state = ? WHERE id = ?", state, id)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrMissing
	}
	return nil
}

// CheckPassword returns the user when the password is right and the account is active.
func (s *Store) CheckPassword(ctx context.Context, username, pw string) (User, error) {
	var hash sql.NullString
	err := s.db.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE username = ?", username).Scan(&hash)
	if err != nil || !hash.Valid || !checkPassword(hash.String, pw) {
		return User{}, ErrInvalid
	}
	u, err := s.ByUsername(ctx, username)
	if err != nil || u.Blocked {
		return User{}, ErrInvalid
	}
	return u, nil
}

// LinkIdentity ties an external login (provider, subject) to a user.
func (s *Store) LinkIdentity(ctx context.Context, userID int, provider, subject string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO identities (provider, subject, user_id) VALUES (?, ?, ?)", provider, subject, userID)
	return err
}

func (s *Store) ByIdentity(ctx context.Context, provider, subject string) (User, error) {
	return scan(s.db.QueryRowContext(ctx,
		"SELECT "+cols+" FROM users WHERE id = (SELECT user_id FROM identities WHERE provider = ? AND subject = ?)", provider, subject))
}

// EnsureRoot creates the bootstrap admin (id 1) on first start. It has no password: the
// configured admin token acts as this user until personal access tokens exist.
func (s *Store) EnsureRoot(ctx context.Context) error {
	_, err := s.Create(ctx, NewUser{Username: "root", Name: "Administrator", Admin: true})
	if errors.Is(err, ErrExists) {
		return nil
	}
	return err
}
