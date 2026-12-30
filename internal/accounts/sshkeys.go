package accounts

import (
	"context"
	"crypto/rsa"
	"database/sql"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

var (
	ErrKeyInvalid = errors.New("key is invalid")
	ErrKeyTaken   = errors.New("key has already been taken")
)

// SSHKey is a public key a user signs in with over SSH.
type SSHKey struct {
	ID          int
	UserID      int
	Title       string
	Key         string // authorized_keys form, without the comment
	Fingerprint string // SHA256:...
	CreatedAt   time.Time
}

// minRSABits is the smallest RSA key accepted. Only the algorithms listed in parseKey are taken.
const minRSABits = 2048

// parseKey checks a public key in authorized_keys form and returns it normalised.
func parseKey(text string) (ssh.PublicKey, string, error) {
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(strings.TrimSpace(text)))
	if err != nil || strings.ContainsAny(strings.TrimSpace(text), "\r\n") {
		return nil, "", ErrKeyInvalid
	}
	switch pub.Type() {
	case ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoSKED25519, ssh.KeyAlgoSKECDSA256:
	case ssh.KeyAlgoRSA:
		if c, ok := pub.(ssh.CryptoPublicKey); ok {
			if k, ok := c.CryptoPublicKey().(*rsa.PublicKey); !ok || k.N.BitLen() < minRSABits {
				return nil, "", ErrKeyInvalid
			}
		}
	default: // DSA and anything else we do not know
		return nil, "", ErrKeyInvalid
	}
	return pub, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))), nil
}

// AddSSHKey stores a key for a user. A key can belong to one user only.
func (s *Store) AddSSHKey(ctx context.Context, userID int, title, key string) (SSHKey, error) {
	pub, norm, err := parseKey(key)
	if err != nil {
		return SSHKey{}, err
	}
	if strings.TrimSpace(title) == "" {
		return SSHKey{}, ErrKeyInvalid
	}
	now := s.now().UTC()
	fp := ssh.FingerprintSHA256(pub)
	res, err := s.db.ExecContext(ctx, "INSERT INTO ssh_keys (user_id, title, key, fingerprint, created_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING",
		userID, title, norm, fp, now.Format(time.RFC3339))
	if err != nil {
		return SSHKey{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return SSHKey{}, ErrKeyTaken
	}
	id, _ := res.LastInsertId()
	return SSHKey{int(id), userID, title, norm, fp, now}, nil
}

// SSHKeys lists a user's keys, oldest first.
func (s *Store) SSHKeys(ctx context.Context, userID int) ([]SSHKey, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, user_id, title, key, fingerprint, created_at FROM ssh_keys WHERE user_id = ? ORDER BY id", userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []SSHKey
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// SSHKey returns one of a user's keys.
func (s *Store) SSHKey(ctx context.Context, userID, id int) (SSHKey, error) {
	k, err := scanKey(s.db.QueryRowContext(ctx, "SELECT id, user_id, title, key, fingerprint, created_at FROM ssh_keys WHERE id = ? AND user_id = ?", id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return k, ErrMissing
	}
	return k, err
}

// DeleteSSHKey removes one of a user's keys.
func (s *Store) DeleteSSHKey(ctx context.Context, userID, id int) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM ssh_keys WHERE id = ? AND user_id = ?", id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrMissing
	}
	return nil
}

func scanKey(row interface{ Scan(...any) error }) (SSHKey, error) {
	var k SSHKey
	var created string
	err := row.Scan(&k.ID, &k.UserID, &k.Title, &k.Key, &k.Fingerprint, &created)
	k.CreatedAt, _ = time.Parse(time.RFC3339, created)
	return k, err
}

// UserByKey finds the user a public key signs in as. Blocked users and unknown keys are ErrMissing.
func (s *Store) UserByKey(ctx context.Context, key ssh.PublicKey) (User, error) {
	var id int
	err := s.db.QueryRowContext(ctx, "SELECT user_id FROM ssh_keys WHERE fingerprint = ?", ssh.FingerprintSHA256(key)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrMissing
	}
	if err != nil {
		return User{}, err
	}
	u, err := s.Get(ctx, id)
	if err == nil && u.Blocked {
		return User{}, ErrMissing
	}
	return u, err
}
