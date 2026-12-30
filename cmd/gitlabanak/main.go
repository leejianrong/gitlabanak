package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"golang.org/x/crypto/ssh"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/api"
	"github.com/leejianrong/gitlabanak/internal/db"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
	"github.com/leejianrong/gitlabanak/internal/state"
	"github.com/leejianrong/gitlabanak/web"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "lint" {
		os.Exit(lintCommand(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) == 3 && (os.Args[1] == "backup" || os.Args[1] == "restore") {
		if err := archive(os.Args[1], os.Getenv("GITLAB_DATA_DIR"), os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, os.Args[1]+":", err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	var level slog.Level
	_ = level.UnmarshalText([]byte(env("LOG_LEVEL", "info")))
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})))

	token := os.Getenv("GITLAB_PRIVATE_TOKEN")
	if token == "" {
		return &configError{"GITLAB_PRIVATE_TOKEN is required"}
	}
	id, err := strconv.Atoi(env("GITLAB_DEFAULT_PROJECT_ID", "100"))
	if err != nil {
		return &configError{"GITLAB_DEFAULT_PROJECT_ID must be an integer"}
	}
	branch := env("GITLAB_DEFAULT_BRANCH", "main")
	maxArtifact, err := strconv.ParseInt(env("GITLAB_MAX_ARTIFACT_BYTES", "0"), 10, 64)
	if err != nil {
		return &configError{"GITLAB_MAX_ARTIFACT_BYTES must be an integer"}
	}
	maxTrace, err := strconv.ParseInt(env("GITLAB_MAX_TRACE_BYTES", "0"), 10, 64)
	if err != nil {
		return &configError{"GITLAB_MAX_TRACE_BYTES must be an integer"}
	}
	service := env("GITLAB_MODE", "double") == "service"
	ratePerToken, ratePerIP := 0, 0 // the double has no limit; service mode defaults to 600 and 3000 a minute
	if service {
		ratePerToken, ratePerIP = 600, 3000
	}
	for name, dst := range map[string]*int{"GITLAB_RATE_PER_TOKEN": &ratePerToken, "GITLAB_RATE_PER_IP": &ratePerIP} {
		if v := os.Getenv(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return &configError{name + " must be a number of requests per minute, 0 for no limit"}
			}
			*dst = n
		}
	}
	cfg := api.Config{
		RatePerToken:     ratePerToken,
		RatePerIP:        ratePerIP,
		Token:            token,
		MaxArtifactBytes: maxArtifact,
		MaxTraceBytes:    maxTrace,
		TemplatesDir:     os.Getenv("GITLAB_TEMPLATES_DIR"),
		ExternalURL:      os.Getenv("GITLAB_EXTERNAL_URL"),
		Default:          api.ProjectSpec{ID: id, Path: env("GITLAB_DEFAULT_PROJECT_PATH", "group/project"), DefaultBranch: branch},
		NewStore:         func(_ int, branch string) (*gitstore.Store, error) { return gitstore.New(branch) },
	}
	dir := os.Getenv("GITLAB_DATA_DIR")
	database, err := openMode(env("GITLAB_MODE", "double"), dir)
	if err != nil {
		return err
	}
	switch {
	case database != nil: // service mode: the registry, snapshots and traces are in the database
		defer func() { _ = database.Close() }()
		cfg.Ready = database.PingContext
		sq := state.NewSQL(database, filepath.Join(dir, "artifacts"))
		cfg.State = sq
		cfg.UI = web.Handler()
		if err := persist(&cfg, filepath.Join(dir, "projects"), sq.SaveProject, sq.ProjectPath); err != nil {
			return err
		}
		cfg.Users = accounts.New(database, nil, nil)
		if err := cfg.Users.EnsureRoot(context.Background()); err != nil {
			return err
		}
		// GITLAB_PRIVATE_TOKEN becomes root's first token; after that it is revoked like any other.
		if err := cfg.Users.EnsureToken(context.Background(), 1, "bootstrap", token, []string{"api"}); err != nil {
			return err
		}
	case dir != "":
		root := filepath.Join(dir, "projects")
		save, saved := sidecars(root)
		if err := persist(&cfg, root, save, saved); err != nil {
			return err
		}
		cfg.State = state.Files(filepath.Join(dir, "state"))
	}
	apiServer, handler, err := api.NewServer(cfg)
	if err != nil {
		return err
	}
	sshAddr := os.Getenv("GITLAB_SSH_ADDR")
	if sshAddr != "" && cfg.Users == nil {
		return &configError{"GITLAB_SSH_ADDR needs GITLAB_MODE=service"}
	}

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", env("LISTEN_ADDR", ":8080"))
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	slog.Info("listening", "addr", ln.Addr().String(), "project", id, "branch", branch)
	stop, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	grace, err := time.ParseDuration(env("GITLAB_SHUTDOWN_TIMEOUT", "30s"))
	if err != nil {
		return &configError{"GITLAB_SHUTDOWN_TIMEOUT must be a duration such as 30s"}
	}
	if sshAddr != "" {
		sshDone, err := startSSH(stop, apiServer, sshAddr, filepath.Join(dir, "ssh_host_ed25519_key"), grace)
		if err != nil {
			return err
		}
		defer func() { <-sshDone }()
	}
	return serve(stop, srv, ln, grace)
}

// startSSH serves git over SSH until stop is done. The returned channel closes once it has drained.
func startSSH(stop context.Context, s *api.Server, addr, keyPath string, grace time.Duration) (<-chan struct{}, error) {
	key, err := loadHostKey(keyPath)
	if err != nil {
		return nil, err
	}
	ln, err := (&net.ListenConfig{}).Listen(stop, "tcp", addr)
	if err != nil {
		return nil, err
	}
	slog.Info("git over SSH", "addr", ln.Addr().String(), "host_key", ssh.FingerprintSHA256(key.PublicKey()))
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := s.ServeSSH(stop, ln, key, grace); err != nil {
			slog.Error("ssh server stopped", "err", err)
		}
	}()
	return done, nil
}

// serve runs srv until stop is done, then stops accepting and gives running requests up to
// grace to finish, so a push in flight is not cut. The caller closes the database after.
func serve(stop context.Context, srv *http.Server, ln net.Listener, grace time.Duration) error {
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	select {
	case err := <-failed:
		return err
	case <-stop.Done():
	}
	slog.Info("stopping", "grace", grace.String())
	ctx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	return srv.Shutdown(ctx)
}

// sidecars remembers a project's clone path in <root>/<id>.path, for the test double.
func sidecars(root string) (save func(int, string) error, saved func(int) (string, bool)) {
	sidecar := func(id int) string { return filepath.Join(root, strconv.Itoa(id)+".path") }
	save = func(id int, p string) error {
		if err := os.MkdirAll(root, 0o755); err != nil {
			return err
		}
		return os.WriteFile(sidecar(id), []byte(p), 0o644)
	}
	saved = func(id int) (string, bool) { p, err := os.ReadFile(sidecar(id)); return string(p), err == nil }
	return save, saved
}

// persist keeps every project as a bare git repository under root, and reopens the ones
// already there so a restart loses nothing.
func persist(cfg *api.Config, root string, save func(id int, path string) error, saved func(id int) (string, bool)) error {
	path := func(id int) string { return filepath.Join(root, strconv.Itoa(id)+".git") }
	cfg.NewStore = func(id int, branch string) (*gitstore.Store, error) { return gitstore.Open(path(id), branch) }
	cfg.WipeAll = func() error { return os.RemoveAll(root) }
	cfg.SavePath = save

	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		id, err := strconv.Atoi(strings.TrimSuffix(e.Name(), ".git"))
		if err != nil || id == cfg.Default.ID {
			continue
		}
		st, err := gitstore.Open(path(id), "")
		if err != nil {
			return err
		}
		b, err := st.DefaultBranch()
		if err != nil {
			return err
		}
		clonePath := fmt.Sprintf("group/project-%d", id)
		if p, ok := saved(id); ok {
			clonePath = p
		}
		cfg.Extra = append(cfg.Extra, &api.Project{ID: id, Path: clonePath, DefaultBranch: b, Store: st})
	}
	return nil
}

// openMode checks GITLAB_MODE. The default, "double", is the test double and opens no database.
// "service" keeps its state in SQLite under the data directory (ADR-0007).
func openMode(mode, dataDir string) (*sql.DB, error) {
	switch mode {
	case "double":
		return nil, nil
	case "service":
		if dataDir == "" {
			return nil, &configError{"GITLAB_MODE=service needs GITLAB_DATA_DIR"}
		}
		if err := os.MkdirAll(dataDir, 0o755); err != nil {
			return nil, err
		}
		slog.Info("service mode", "db", filepath.Join(dataDir, "gitlabanak.db"))
		return db.Open(filepath.Join(dataDir, "gitlabanak.db"))
	}
	return nil, &configError{"GITLAB_MODE must be double or service, got " + strconv.Quote(mode)}
}

type configError struct{ msg string }

func (e *configError) Error() string { return e.msg }

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
