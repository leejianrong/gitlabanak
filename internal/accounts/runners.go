package accounts

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"time"
)

// Runner is who a runner token belongs to. It may take jobs for one project, or for every project
// under one group's path.
type Runner struct {
	ID        int
	ProjectID int    // set for a project runner
	GroupPath string // set for a group runner
}

// May reports whether the runner may take a job from the project with this id and path.
func (r Runner) May(projectID int, projectPath string) bool {
	if r.GroupPath != "" {
		return len(projectPath) > len(r.GroupPath) && projectPath[:len(r.GroupPath)+1] == r.GroupPath+"/"
	}
	return r.ProjectID == projectID
}

// newSecret is 160 random bits, hex, behind a prefix that says what kind of token it is.
func (s *Store) newSecret(prefix string) (string, error) {
	buf := make([]byte, 20)
	if _, err := io.ReadFull(s.rand, buf); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(buf), nil
}

// ResetRegistrationToken replaces the registration token of a project (projectID) or a group
// (groupID, the other 0) and returns the new one. It is shown once; only its hash is stored.
func (s *Store) ResetRegistrationToken(ctx context.Context, projectID, groupID int) (string, error) {
	plain, err := s.newSecret("grt-")
	if err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	if projectID != 0 {
		_, err = tx.ExecContext(ctx, "DELETE FROM runner_registration_tokens WHERE project_id = ?", projectID)
	} else {
		_, err = tx.ExecContext(ctx, "DELETE FROM runner_registration_tokens WHERE group_id = ?", groupID)
	}
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO runner_registration_tokens (project_id, group_id, token_hash, created_at) VALUES (NULLIF(?, 0), NULLIF(?, 0), ?, ?)",
		projectID, groupID, hashToken(plain), s.now().UTC().Format(time.RFC3339))
	if err != nil {
		return "", err
	}
	return plain, tx.Commit()
}

// Register exchanges a registration token for a new runner and its own token.
func (s *Store) Register(ctx context.Context, registration, description string) (Runner, string, error) {
	var projectID, groupID sql.NullInt64
	err := s.db.QueryRowContext(ctx, "SELECT project_id, group_id FROM runner_registration_tokens WHERE token_hash = ?", hashToken(registration)).Scan(&projectID, &groupID)
	if errors.Is(err, sql.ErrNoRows) {
		return Runner{}, "", ErrInvalid
	}
	if err != nil {
		return Runner{}, "", err
	}
	plain, err := s.newSecret("glrt-")
	if err != nil {
		return Runner{}, "", err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO runners (project_id, group_id, description, token_hash, created_at) VALUES (?, ?, ?, ?, ?)",
		projectID, groupID, description, hashToken(plain), s.now().UTC().Format(time.RFC3339))
	if err != nil {
		return Runner{}, "", err
	}
	r, err := s.RunnerByToken(ctx, plain)
	return r, plain, err
}

// RunnerByToken resolves a runner's own token, or returns ErrInvalid.
func (s *Store) RunnerByToken(ctx context.Context, plain string) (Runner, error) {
	var r Runner
	var projectID sql.NullInt64
	var groupPath sql.NullString
	err := s.db.QueryRowContext(ctx, "SELECT r.id, r.project_id, g.path FROM runners r LEFT JOIN groups g ON g.id = r.group_id WHERE r.token_hash = ?", hashToken(plain)).Scan(&r.ID, &projectID, &groupPath)
	if errors.Is(err, sql.ErrNoRows) {
		return Runner{}, ErrInvalid
	}
	r.ProjectID, r.GroupPath = int(projectID.Int64), groupPath.String
	return r, err
}

// DeleteRunner unregisters the runner that owns this token.
func (s *Store) DeleteRunner(ctx context.Context, plain string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM runners WHERE token_hash = ?", hashToken(plain))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrInvalid
	}
	return nil
}
