package api

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func newKeyText(t *testing.T, comment string) string {
	t.Helper()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))) + " " + comment
}

func TestSSHKeysOverHTTP(t *testing.T) {
	srv := serviceServer(t)
	anaID, ana := asUser(t, srv.URL, "ana")
	_, bo := asUser(t, srv.URL, "bo")
	key := newKeyText(t, "ana@laptop")
	body := fmt.Sprintf(`{"title":"laptop","key":%q}`, key)

	code, k := do(t, "POST", srv.URL+"/api/v4/user/keys", ana, body)
	if code != 201 || k["title"] != "laptop" || !strings.HasPrefix(fmt.Sprint(k["fingerprint_sha256"]), "SHA256:") {
		t.Fatalf("add: %d %v", code, k)
	}
	if code, b := do(t, "POST", srv.URL+"/api/v4/user/keys", bo, body); code != 400 || !strings.Contains(fmt.Sprint(b["message"]), "already been taken") {
		t.Errorf("same key for another user: %d %v", code, b)
	}
	if code, b := do(t, "POST", srv.URL+"/api/v4/user/keys", ana, `{"title":"x","key":"ssh-ed25519 nope"}`); code != 400 || !strings.Contains(fmt.Sprint(b["message"]), "invalid") {
		t.Errorf("bad key: %d %v", code, b)
	}
	id := fmt.Sprint(int(k["id"].(float64)))
	if code, _ := get(t, srv.URL+"/api/v4/user/keys/"+id, bo); code != 404 {
		t.Errorf("another user reading it by id: %d", code)
	}
	if code, _ := do(t, "DELETE", srv.URL+"/api/v4/user/keys/"+id, bo, ""); code != 404 {
		t.Errorf("another user deleting it: %d", code)
	}
	if code, _ := do(t, "POST", fmt.Sprintf("%s/api/v4/users/%d/keys", srv.URL, anaID), bo, fmt.Sprintf(`{"title":"mine now","key":%q}`, newKeyText(t, ""))); code != 403 {
		t.Errorf("adding a key to someone else: %d", code)
	}
	if code, _ := do(t, "POST", fmt.Sprintf("%s/api/v4/users/%d/keys", srv.URL, anaID), auth, fmt.Sprintf(`{"title":"by admin","key":%q}`, newKeyText(t, ""))); code != 201 {
		t.Errorf("admin adding a key for a user: %d", code)
	}
	if code, _ := do(t, "DELETE", srv.URL+"/api/v4/user/keys/"+id, ana, ""); code != 204 {
		t.Errorf("delete: %d", code)
	}
	if code, _ := get(t, srv.URL+"/api/v4/user/keys/"+id, ana); code != 404 {
		t.Errorf("after delete: %d", code)
	}
}

func TestTheDoubleHasNoUserKeys(t *testing.T) {
	srv, _ := fileServer(t)
	if code, _ := get(t, srv.URL+"/api/v4/user/keys", auth); code != 501 {
		t.Errorf("double: %d", code)
	}
}
