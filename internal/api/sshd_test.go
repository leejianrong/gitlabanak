package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/db"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

type sshUser struct {
	hdr map[string]string
	id  int
	key string // path of the private key file
}

type sshFixture struct {
	users          *accounts.Store
	http           *httptest.Server
	port           string
	maint, dev, rp sshUser
	stranger       sshUser
}

func needSSH(t *testing.T) {
	t.Helper()
	needGit(t)
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh not installed")
	}
}

// newKeyFile writes a fresh ed25519 private key in OpenSSH format and registers its public half for the user.
func newKeyFile(t *testing.T, users *accounts.Store, uid int, name string) string {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "id_"+name)
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	k, _ := ssh.NewPublicKey(pub)
	if _, err := users.AddSSHKey(t.Context(), uid, name, string(ssh.MarshalAuthorizedKey(k))); err != nil {
		t.Fatal(err)
	}
	return path
}

func newSSHFixture(t *testing.T) *sshFixture {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	users := accounts.New(d, nil, nil)
	_ = users.EnsureRoot(t.Context())
	_ = users.EnsureToken(t.Context(), 1, "bootstrap", token, []string{"api"})
	s, h, err := build(Config{
		Token: token, Users: users,
		Default:  ProjectSpec{ID: 100, Path: "group/project", DefaultBranch: "main"},
		NewStore: func(_ int, branch string) (*gitstore.Store, error) { return gitstore.New(branch) },
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &sshFixture{users: users, http: httptest.NewServer(h)}
	t.Cleanup(f.http.Close)

	person := func(name string) sshUser {
		id, hdr := asUser(t, f.http.URL, name)
		return sshUser{hdr: hdr, id: id, key: newKeyFile(t, users, id, name)}
	}
	f.maint, f.dev, f.rp, f.stranger = person("maint"), person("dev"), person("rep"), person("stranger")
	if code, p := do(t, "POST", f.http.URL+"/api/v4/projects", f.maint.hdr, `{"path":"p"}`); code != 201 {
		t.Fatalf("create project: %d %v", code, p)
	} else {
		base := fmt.Sprintf("%s/api/v4/projects/%v/members", f.http.URL, p["id"])
		do(t, "POST", base, f.maint.hdr, fmt.Sprintf(`{"user_id":%d,"access_level":30}`, f.dev.id))
		do(t, "POST", base, f.maint.hdr, fmt.Sprintf(`{"user_id":%d,"access_level":20}`, f.rp.id))
	}

	_, hostPriv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(hostPriv)
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.ServeSSH(ctx, ln, signer, time.Second) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("ServeSSH: %v", err)
		}
	})
	_, f.port, _ = net.SplitHostPort(ln.Addr().String())
	return f
}

func (f *sshFixture) url(path string) string { return "ssh://git@127.0.0.1:" + f.port + "/" + path }

// gitSSH runs git with the real ssh client, signing in with the key file.
func (f *sshFixture) gitSSH(t *testing.T, key, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir,
		"GIT_SSH_COMMAND=ssh -i "+key+" -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (f *sshFixture) clone(t *testing.T, u sshUser) string {
	t.Helper()
	dir := t.TempDir()
	if out, err := f.gitSSH(t, u.key, dir, "clone", "-q", f.url("maint/p.git"), "c"); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	return dir + "/c"
}

func TestGitOverSSH(t *testing.T) {
	needSSH(t)
	f := newSSHFixture(t)
	m := f.clone(t, f.maint)
	r := f.clone(t, f.rp)

	// a 2 MB file, so the pack is large enough to arrive in several reads
	blob := make([]byte, 2<<20)
	_, _ = rand.Read(blob)
	if err := os.WriteFile(m+"/big.bin", blob, 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, m, "add", ".")
	mustGit(t, m, "commit", "-q", "-m", "big")
	if out, err := f.gitSSH(t, f.maint.key, m, "push", "origin", "HEAD:main"); err != nil {
		t.Fatalf("maintainer push: %v\n%s", err, out)
	}
	// an incremental fetch: the client lists commits it has (have lines) and the server must answer from them
	for i := 0; i < 40; i++ {
		mustGit(t, m, "commit", "-q", "--allow-empty", "-m", fmt.Sprintf("c%d", i))
	}
	if out, err := f.gitSSH(t, f.maint.key, m, "push", "origin", "HEAD:main"); err != nil {
		t.Fatalf("second push: %v\n%s", err, out)
	}
	if out, err := f.gitSSH(t, f.rp.key, r, "pull", "-q", "origin", "main"); err != nil {
		t.Fatalf("reporter fetch: %v\n%s", err, out)
	}
	if got, want := mustGit(t, r, "rev-parse", "HEAD"), mustGit(t, m, "rev-parse", "HEAD"); got != want {
		t.Errorf("after the fetch the reporter has %s, want %s", got, want)
	}
	if info, err := os.Stat(r + "/big.bin"); err != nil || info.Size() != int64(len(blob)) {
		t.Errorf("big.bin did not arrive intact: %v", err)
	}

	// a delete-only push carries no pack and no end of stream
	mustGit(t, m, "branch", "gone")
	if out, err := f.gitSSH(t, f.maint.key, m, "push", "origin", "gone"); err != nil {
		t.Fatalf("create gone: %v\n%s", err, out)
	}
	if out, err := f.gitSSH(t, f.maint.key, m, "push", "origin", ":gone"); err != nil {
		t.Fatalf("delete gone: %v\n%s", err, out)
	}
	if out, err := f.gitSSH(t, f.maint.key, m, "ls-remote", "--heads", "origin"); err != nil || strings.Contains(out, "gone") {
		t.Errorf("ls-remote: %v\n%s", err, out)
	}
}

func TestSSHFollowsRolesAndProtection(t *testing.T) {
	needSSH(t)
	f := newSSHFixture(t)
	d := f.clone(t, f.dev)
	mustGit(t, d, "commit", "-q", "--allow-empty", "-m", "dev")
	if out, err := f.gitSSH(t, f.dev.key, d, "push", "origin", "HEAD:main"); err == nil || !strings.Contains(out, "not allowed to push code to protected branches") {
		t.Errorf("developer to protected main: err=%v\n%s", err, out)
	}
	if out, err := f.gitSSH(t, f.dev.key, d, "push", "origin", "HEAD:topic"); err != nil {
		t.Errorf("developer to topic: %v\n%s", err, out)
	}
	r := f.clone(t, f.rp)
	mustGit(t, r, "commit", "-q", "--allow-empty", "-m", "rep")
	if out, err := f.gitSSH(t, f.rp.key, r, "push", "origin", "HEAD:rep"); err == nil || !strings.Contains(out, "forbidden") {
		t.Errorf("reporter push: err=%v\n%s", err, out)
	}
	if out, err := f.gitSSH(t, f.stranger.key, t.TempDir(), "clone", f.url("maint/p.git")); err == nil || !strings.Contains(out, "repository not found") {
		t.Errorf("stranger clone: err=%v\n%s", err, out)
	}
	if out, err := f.gitSSH(t, f.maint.key, t.TempDir(), "clone", f.url("maint/nothing.git")); err == nil || !strings.Contains(out, "repository not found") {
		t.Errorf("no such repository: err=%v\n%s", err, out)
	}
	rows, _ := f.users.AuditPage(t.Context(), 0, 50)
	var sawPush bool
	for _, e := range rows {
		sawPush = sawPush || (e.Method == "SSH" && e.Route == "SSH git-receive-pack" && e.Status == 403)
	}
	if !sawPush {
		t.Errorf("the refused SSH push is not in the audit log: %+v", rows)
	}
}

func TestSSHSignInRules(t *testing.T) {
	needSSH(t)
	f := newSSHFixture(t)
	other := filepath.Join(t.TempDir(), "unregistered")
	if out, err := exec.CommandContext(t.Context(), "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", other).CombinedOutput(); err != nil {
		t.Skipf("ssh-keygen: %v %s", err, out)
	}
	if out, err := f.gitSSH(t, other, t.TempDir(), "ls-remote", f.url("maint/p.git")); err == nil || !strings.Contains(out, "Permission denied") {
		t.Errorf("an unregistered key: err=%v\n%s", err, out)
	}
	if out, err := f.gitSSH(t, f.maint.key, t.TempDir(), "ls-remote", "ssh://root@127.0.0.1:"+f.port+"/maint/p.git"); err == nil || !strings.Contains(out, "Permission denied") {
		t.Errorf("a user name other than git: err=%v\n%s", err, out)
	}
	run := func(args ...string) string {
		cmd := exec.CommandContext(t.Context(), "ssh", append([]string{"-i", f.maint.key, "-p", f.port, "-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes",
			"-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR", "git@127.0.0.1"}, args...)...)
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	if out := run("ls", "-la"); !strings.Contains(out, "only git-upload-pack and git-receive-pack") {
		t.Errorf("a shell command: %q", out)
	}
	if err := f.users.SetBlocked(t.Context(), f.dev.id, true); err != nil {
		t.Fatal(err)
	}
	if out, err := f.gitSSH(t, f.dev.key, t.TempDir(), "ls-remote", f.url("maint/p.git")); err == nil || !strings.Contains(out, "Permission denied") {
		t.Errorf("a blocked user's key: err=%v\n%s", err, out)
	}
}

// A client that starts a push and then says nothing must not hold the repository forever.
func TestAStalledSSHPushIsCutOff(t *testing.T) {
	needSSH(t)
	old := sshIdleTimeout
	sshIdleTimeout = 300 * time.Millisecond
	t.Cleanup(func() { sshIdleTimeout = old })
	f := newSSHFixture(t)

	conn := f.dial(t, f.maint)
	sess, err := conn.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	stdin, _ := sess.StdinPipe()
	stdout, _ := sess.StdoutPipe()
	if err := sess.Start("git-receive-pack 'maint/p.git'"); err != nil {
		t.Fatal(err)
	}
	_ = stdin // never written to: the client has gone quiet
	finished := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, stdout) // the advertisement, then the end of the stream once the server cuts us off
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("the server never cut off a client that sent nothing")
	}
}

func (f *sshFixture) dial(t *testing.T, u sshUser) *ssh.Client {
	t.Helper()
	raw, err := os.ReadFile(u.key)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := ssh.Dial("tcp", "127.0.0.1:"+f.port, &ssh.ClientConfig{
		User: "git", Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // a test against a local server
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// A connection that is already open must not outlive the account: blocking the user stops new commands.
func TestBlockingAUserStopsTheirOpenSSHConnection(t *testing.T) {
	needSSH(t)
	f := newSSHFixture(t)
	conn := f.dial(t, f.dev)
	if err := f.users.SetBlocked(t.Context(), f.dev.id, true); err != nil {
		t.Fatal(err)
	}
	sess, err := conn.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	out, err := sess.CombinedOutput("git-upload-pack 'maint/p.git'")
	if err == nil || !strings.Contains(string(out), "not active") {
		t.Errorf("a blocked user's open connection ran a command: err=%v %q", err, out)
	}
}
