package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

const (
	sshHandshakeTimeout = 10 * time.Second
	sshConnsPerMinute   = 120 // new connections from one address
)

// sshIdleTimeout: no bytes from the client for this long ends the session. A variable so a test can shorten it.
var sshIdleTimeout = 2 * time.Minute

var sshCommand = regexp.MustCompile(`^git[- ](upload-pack|receive-pack) '?/?([^']+?)'?$`)

// ServeSSH accepts git-over-SSH connections on ln until ctx is done, then closes them. Only
// public-key sign-in as the user "git" is offered, and the only commands are git-upload-pack and
// git-receive-pack: there is no shell. Authorization is the same as for git over HTTP. When ctx is
// done it stops accepting and gives open sessions grace to finish before cutting them.
func (s *Server) ServeSSH(ctx context.Context, ln net.Listener, hostKey ssh.Signer, grace time.Duration) error {
	if s.cfg.Users == nil {
		return errors.New("git over SSH needs service mode")
	}
	cfg := &ssh.ServerConfig{
		MaxAuthTries: 6,
		PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() != "git" {
				return nil, errors.New("connect as the user git")
			}
			u, err := s.cfg.Users.UserByKey(ctx, key)
			if err != nil {
				return nil, errors.New("unknown key")
			}
			return &ssh.Permissions{Extensions: map[string]string{"uid": strconv.Itoa(u.ID)}}, nil
		},
	}
	cfg.AddHostKey(hostKey)
	limit := &limiter{perMinute: sshConnsPerMinute, now: s.now}

	var wg sync.WaitGroup
	conns := map[net.Conn]struct{}{}
	var mu sync.Mutex
	closeAll := func() {
		mu.Lock()
		defer mu.Unlock()
		for c := range conns {
			_ = c.Close()
		}
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
		time.AfterFunc(grace, closeAll)
	}()
	for {
		nc, err := ln.Accept()
		if err != nil {
			if ctx.Err() == nil {
				closeAll()
			}
			wg.Wait()
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		host, _, _ := net.SplitHostPort(nc.RemoteAddr().String())
		if ok, _ := limit.allow(host); !ok {
			_ = nc.Close()
			continue
		}
		mu.Lock()
		conns[nc] = struct{}{}
		mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.sshConn(ctx, nc, cfg)
			mu.Lock()
			delete(conns, nc)
			mu.Unlock()
		}()
	}
}

func (s *Server) sshConn(ctx context.Context, nc net.Conn, cfg *ssh.ServerConfig) {
	defer func() { _ = nc.Close() }()
	_ = nc.SetDeadline(time.Now().Add(sshHandshakeTimeout))
	conn, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		return
	}
	_ = nc.SetDeadline(time.Time{})
	defer func() { _ = conn.Close() }()
	go ssh.DiscardRequests(reqs)
	uid, _ := strconv.Atoi(conn.Permissions.Extensions["uid"])
	for nch := range chans {
		if nch.ChannelType() != "session" {
			_ = nch.Reject(ssh.UnknownChannelType, "only sessions")
			continue
		}
		ch, creqs, err := nch.Accept()
		if err != nil {
			return
		}
		go s.sshSession(ctx, uid, ch, creqs)
	}
}

// sshSession handles one session channel: it waits for the exec request and runs the one command.
func (s *Server) sshSession(ctx context.Context, uid int, ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer func() { _ = ch.Close() }()
	for req := range reqs {
		switch req.Type {
		case "env": // GIT_PROTOCOL asks for protocol v2, which is not offered; git falls back
			_ = req.Reply(true, nil)
		case "exec":
			var in struct{ Command string }
			if ssh.Unmarshal(req.Payload, &in) != nil {
				_ = req.Reply(false, nil)
				return
			}
			_ = req.Reply(true, nil)
			status := s.runGit(ctx, uid, in.Command, ch)
			_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(status)}))
			return
		default: // shell, pty-req and the rest
			_ = req.Reply(false, nil)
		}
	}
}

// idleReader closes the channel when the client sends nothing for the timeout, so a stalled push
// cannot hold a repository's lock.
type idleReader struct {
	ch      ssh.Channel
	timeout time.Duration
}

func (r idleReader) Read(p []byte) (int, error) {
	t := time.AfterFunc(r.timeout, func() { _ = r.ch.Close() })
	defer t.Stop()
	return r.ch.Read(p)
}

// runGit runs a command for the user and returns the exit status.
func (s *Server) runGit(ctx context.Context, uid int, command string, ch ssh.Channel) int {
	fail := func(status int, text string) int {
		_, _ = fmt.Fprintf(ch.Stderr(), "fatal: %s\n", text)
		return status
	}
	m := sshCommand.FindStringSubmatch(command)
	if m == nil {
		return fail(1, "only git-upload-pack and git-receive-pack are available over SSH")
	}
	service := "git-" + m[1]
	repo := strings.TrimSuffix(m[2], ".git")
	u, err := s.cfg.Users.Get(ctx, uid)
	if err != nil || u.Blocked {
		return fail(1, "your account is not active")
	}
	audit := func(status int) {
		_ = s.cfg.Users.Audit(ctx, accounts.AuditEntry{UserID: u.ID, Method: "SSH", Path: "/" + repo + ".git/" + service, Route: "SSH " + service, Status: status})
	}
	p := s.projectByPath(repo)
	if p == nil {
		audit(http.StatusNotFound)
		return fail(1, "repository not found")
	}
	push := service == gitstore.ReceivePack
	if status, text := s.gitAccess(ctx, u, p, push); status != 0 {
		audit(status)
		if status == http.StatusInternalServerError {
			slog.Error("ssh access check failed", "repo", repo)
		}
		return fail(1, text)
	}
	if push {
		rules, err := s.pushRules(ctx, u, p)
		if err != nil {
			return fail(1, "internal error")
		}
		ctx = gitstore.WithPushRules(ctx, rules)
	}
	if err := p.Store.ServeSession(ctx, service, idleReader{ch, sshIdleTimeout}, ch); err != nil && !errors.Is(err, io.EOF) {
		slog.Warn("ssh git session ended with an error", "service", service, "repo", repo, "err", err)
		audit(http.StatusInternalServerError)
		return fail(1, "the server could not finish the request")
	}
	audit(http.StatusOK)
	return 0
}
