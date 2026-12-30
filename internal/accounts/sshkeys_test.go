package accounts

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func authorized(t *testing.T, pub any, comment string) string {
	t.Helper()
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))) + " " + comment
}

func TestSSHKeys(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	ana, _ := s.Create(ctx, NewUser{Username: "ana"})
	bo, _ := s.Create(ctx, NewUser{Username: "bo"})
	edPub, _, _ := ed25519.GenerateKey(rand.Reader)
	ed := authorized(t, edPub, "ana@laptop")

	k, err := s.AddSSHKey(ctx, ana.ID, "laptop", ed)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(k.Fingerprint, "SHA256:") || strings.Contains(k.Key, "ana@laptop") {
		t.Errorf("fingerprint %q, stored key %q (the comment should be dropped)", k.Fingerprint, k.Key)
	}
	if _, err := s.AddSSHKey(ctx, bo.ID, "copy", ed); !errors.Is(err, ErrKeyTaken) {
		t.Errorf("same key for another user: %v", err)
	}
	if _, err := s.AddSSHKey(ctx, ana.ID, "again", "ssh-ed25519 AAAAnotakey"); !errors.Is(err, ErrKeyInvalid) {
		t.Errorf("garbled key: %v", err)
	}

	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if _, err := s.AddSSHKey(ctx, ana.ID, "ecdsa", authorized(t, &ec.PublicKey, "")); err != nil {
		t.Errorf("ecdsa: %v", err)
	}
	weak, _ := rsa.GenerateKey(rand.Reader, 1024)
	if _, err := s.AddSSHKey(ctx, ana.ID, "weak", authorized(t, &weak.PublicKey, "")); !errors.Is(err, ErrKeyInvalid) {
		t.Errorf("1024-bit RSA: %v", err)
	}
	if _, err := s.AddSSHKey(ctx, ana.ID, "", authorized(t, ec.Public(), "")); !errors.Is(err, ErrKeyInvalid) {
		t.Errorf("no title: %v", err)
	}
	if _, err := s.AddSSHKey(ctx, ana.ID, "two lines", ed+"\n"+ed); !errors.Is(err, ErrKeyInvalid) {
		t.Errorf("two keys in one: %v", err)
	}

	mine, _ := s.SSHKeys(ctx, ana.ID)
	if theirs, _ := s.SSHKeys(ctx, bo.ID); len(mine) != 2 || len(theirs) != 0 {
		t.Errorf("listing: ana %d, bo %d", len(mine), len(theirs))
	}
	if err := s.DeleteSSHKey(ctx, bo.ID, k.ID); !errors.Is(err, ErrMissing) {
		t.Errorf("deleting someone else's key: %v", err)
	}
	if err := s.DeleteSSHKey(ctx, ana.ID, k.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSSHKey(ctx, bo.ID, "now free", ed); err != nil {
		t.Errorf("after deletion the key is free: %v", err)
	}
}

func TestUserByKeyStopsAtBlockedUsers(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	ana, _ := s.Create(ctx, NewUser{Username: "ana"})
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	sshPub, _ := ssh.NewPublicKey(pub)
	if _, err := s.UserByKey(ctx, sshPub); !errors.Is(err, ErrMissing) {
		t.Fatalf("unknown key: %v", err)
	}
	if _, err := s.AddSSHKey(ctx, ana.ID, "k", authorized(t, pub, "")); err != nil {
		t.Fatal(err)
	}
	if u, err := s.UserByKey(ctx, sshPub); err != nil || u.Username != "ana" {
		t.Fatalf("known key: %v %v", u, err)
	}
	if err := s.SetBlocked(ctx, ana.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserByKey(ctx, sshPub); !errors.Is(err, ErrMissing) {
		t.Errorf("blocked user's key: %v", err)
	}
}
