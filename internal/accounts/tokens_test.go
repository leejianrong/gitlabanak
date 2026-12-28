package accounts

import (
	"errors"
	"strings"
	"testing"
)

func TestTokens(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	ana, _ := s.Create(ctx, NewUser{Username: "ana"})
	tok, plain, err := s.CreateToken(ctx, ana.ID, "ci", []string{"read_api"})
	if err != nil || !strings.HasPrefix(plain, "glpat-") || len(plain) != 6+40 {
		t.Fatalf("create: %+v %q %v", tok, plain, err)
	}
	var stored []byte
	_ = s.db.QueryRowContext(ctx, "SELECT token_hash FROM personal_access_tokens WHERE id = ?", tok.ID).Scan(&stored)
	if len(stored) != 32 || strings.Contains(string(stored), plain) {
		t.Fatalf("only a SHA-256 is stored, got %d bytes", len(stored))
	}
	u, scopes, err := s.Authenticate(ctx, plain)
	if err != nil || u.ID != ana.ID || len(scopes) != 1 || scopes[0] != "read_api" {
		t.Fatalf("authenticate: %+v %v %v", u, scopes, err)
	}
	if _, _, err := s.Authenticate(ctx, plain+"x"); !errors.Is(err, ErrInvalid) {
		t.Fatal("wrong token")
	}
	if _, _, err := s.CreateToken(ctx, ana.ID, "x", []string{"root"}); !errors.Is(err, ErrScope) {
		t.Fatalf("unknown scope: %v", err)
	}
	if all, _ := s.ListTokens(ctx, ana.ID); len(all) != 1 || all[0].Revoked {
		t.Fatalf("list: %+v", all)
	}
	other, _ := s.Create(ctx, NewUser{Username: "bo"})
	if err := s.RevokeToken(ctx, other.ID, tok.ID); !errors.Is(err, ErrMissing) {
		t.Fatalf("revoking someone else's token: %v", err)
	}
	if err := s.RevokeToken(ctx, ana.ID, tok.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Authenticate(ctx, plain); !errors.Is(err, ErrInvalid) {
		t.Fatal("a revoked token must fail")
	}
	_, plain2, _ := s.CreateToken(ctx, ana.ID, "again", nil)
	_ = s.SetBlocked(ctx, ana.ID, true)
	if _, _, err := s.Authenticate(ctx, plain2); !errors.Is(err, ErrInvalid) {
		t.Fatal("a blocked user's token must fail")
	}
	if err := s.EnsureToken(ctx, other.ID, "boot", "fixed-token", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureToken(ctx, other.ID, "boot", "fixed-token", nil); err != nil {
		t.Fatalf("EnsureToken twice: %v", err)
	}
}
