package accounts

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leejianrong/gitlabanak/internal/db"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	clock := func() time.Time { return time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC) }
	return New(d, clock, bytes.NewReader(bytes.Repeat([]byte{7}, 1024)))
}

func TestCreateGetListAndDuplicates(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	u, err := s.Create(ctx, NewUser{Username: "Ana", Email: "ana@example.com", Password: "correct horse"})
	if err != nil || u.ID != 1 || u.Name != "Ana" || u.IsAdmin || u.CreatedAt.Year() != 2026 {
		t.Fatalf("create: %+v %v", u, err)
	}
	if _, err := s.Create(ctx, NewUser{Username: "ana"}); !errors.Is(err, ErrExists) {
		t.Fatalf("usernames are case-insensitive: %v", err)
	}
	for _, bad := range []NewUser{{Username: ""}, {Username: "a b"}, {Username: "ok", Password: "short"}} {
		if _, err := s.Create(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: want ErrInvalid, got %v", bad, err)
		}
	}
	if got, _ := s.ByUsername(ctx, "ANA"); got.ID != 1 {
		t.Fatalf("lookup: %+v", got)
	}
	if _, err := s.Get(ctx, 99); !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
	if all, _ := s.List(ctx); len(all) != 1 {
		t.Fatalf("list: %+v", all)
	}
}

func TestPasswords(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	u, _ := s.Create(ctx, NewUser{Username: "ana", Password: "correct horse"})
	if _, err := s.Create(ctx, NewUser{Username: "nopw"}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.CheckPassword(ctx, "ana", "correct horse"); err != nil || got.ID != u.ID {
		t.Fatalf("right password: %v", err)
	}
	for _, c := range [][2]string{{"ana", "wrong horse"}, {"ana", ""}, {"nopw", ""}, {"nobody", "x"}} {
		if _, err := s.CheckPassword(ctx, c[0], c[1]); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%v: want ErrInvalid, got %v", c, err)
		}
	}
	var hash string
	_ = s.db.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id = ?", u.ID).Scan(&hash)
	if !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, "correct horse") {
		t.Fatalf("stored hash: %q", hash)
	}
	if err := s.SetBlocked(ctx, u.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckPassword(ctx, "ana", "correct horse"); !errors.Is(err, ErrInvalid) {
		t.Fatal("a blocked user must not log in")
	}
	_ = s.SetBlocked(ctx, u.ID, false)
	if _, err := s.CheckPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatalf("unblocked: %v", err)
	}
	if err := s.SetBlocked(ctx, 99, true); !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
}

func TestIdentitiesAndRoot(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	for range 2 {
		if err := s.EnsureRoot(ctx); err != nil {
			t.Fatal(err)
		}
	}
	root, _ := s.Get(ctx, 1)
	if root.Username != "root" || !root.IsAdmin {
		t.Fatalf("root: %+v", root)
	}
	ana, _ := s.Create(ctx, NewUser{Username: "ana"})
	if err := s.LinkIdentity(ctx, ana.ID, "oidc:acme", "sub-123"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ByIdentity(ctx, "oidc:acme", "sub-123"); err != nil || got.ID != ana.ID {
		t.Fatalf("by identity: %+v %v", got, err)
	}
	if _, err := s.ByIdentity(ctx, "oidc:acme", "other"); !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
	if err := s.LinkIdentity(ctx, root.ID, "oidc:acme", "sub-123"); err == nil {
		t.Fatal("one external identity cannot belong to two users")
	}
}
