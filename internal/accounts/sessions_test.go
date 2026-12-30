package accounts

import (
	mrand "math/rand"
	"path/filepath"
	"testing"
	"time"

	"github.com/leejianrong/gitlabanak/internal/db"
)

func TestSessionsExpireEndAndStopWhenTheUserIsBlocked(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	s := New(d, func() time.Time { return now }, mrand.New(mrand.NewSource(1)))
	ctx := t.Context()
	u, err := s.Create(ctx, NewUser{Username: "ana", Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}

	secret, err := s.CreateSession(ctx, u.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Session(ctx, secret); err != nil || got.ID != u.ID {
		t.Fatalf("session: %+v %v", got, err)
	}
	if _, err := s.Session(ctx, "gls-made-up"); err == nil {
		t.Error("an unknown secret was accepted")
	}
	if _, _, err := s.Authenticate(ctx, secret); err == nil {
		t.Error("a session secret works as an API token")
	}

	now = now.Add(time.Hour)
	if _, err := s.Session(ctx, secret); err == nil {
		t.Error("an expired session was accepted")
	}
	now = now.Add(-time.Hour)

	if err := s.SetBlocked(ctx, u.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, secret); err == nil {
		t.Error("a blocked user's session was accepted")
	}
	if err := s.SetBlocked(ctx, u.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := s.EndSession(ctx, secret); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, secret); err == nil {
		t.Error("an ended session was accepted")
	}
}
