package accounts

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// GitLab's access levels.
const (
	Guest      = 10
	Reporter   = 20
	Developer  = 30
	Maintainer = 40
	Owner      = 50
)

var ErrLevel = errors.New("invalid access level")

type Group struct {
	ID        int
	Name      string
	Path      string
	CreatedAt time.Time
}

type Member struct {
	User  User
	Level int
}

func validLevel(l int) bool { return l >= Guest && l <= Owner && l%10 == 0 }

// CreateGroup makes a group whose first member, as owner, is its creator.
func (s *Store) CreateGroup(ctx context.Context, name, path string, creator int) (Group, error) {
	if !usernameRE.MatchString(strings.ReplaceAll(path, "/", "-")) {
		return Group{}, ErrInvalid
	}
	if name == "" {
		name = path
	}
	top, _, _ := strings.Cut(path, "/")
	if s.exists(ctx, "SELECT 1 FROM users WHERE lower(username) = lower(?)", top) {
		return Group{}, ErrExists
	}
	now := s.now().UTC()
	res, err := s.db.ExecContext(ctx, "INSERT INTO groups (name, path, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING", name, path, now.Format(time.RFC3339))
	if err != nil {
		return Group{}, err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return Group{}, ErrExists
	}
	id, _ := res.LastInsertId()
	return Group{int(id), name, path, now}, s.SetGroupMember(ctx, int(id), creator, Owner)
}

func scanGroup(row interface{ Scan(...any) error }) (Group, error) {
	var g Group
	var created string
	err := row.Scan(&g.ID, &g.Name, &g.Path, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return g, ErrMissing
	}
	g.CreatedAt, _ = time.Parse(time.RFC3339, created)
	return g, err
}

func (s *Store) Group(ctx context.Context, id int) (Group, error) {
	return scanGroup(s.db.QueryRowContext(ctx, "SELECT id, name, path, created_at FROM groups WHERE id = ?", id))
}

// Groups lists every group, or only those the user belongs to when userID is not 0.
func (s *Store) Groups(ctx context.Context, userID int) ([]Group, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, path, created_at FROM groups WHERE ?1 = 0 OR id IN (SELECT group_id FROM group_members WHERE user_id = ?1) ORDER BY id", userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Group
	for rows.Next() {
		g, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) SetGroupMember(ctx context.Context, groupID, userID, level int) error {
	return s.setMember(ctx, "group_members", "group_id", groupID, userID, level)
}

func (s *Store) SetProjectMember(ctx context.Context, projectID, userID, level int) error {
	return s.setMember(ctx, "project_members", "project_id", projectID, userID, level)
}

func (s *Store) setMember(ctx context.Context, table, col string, id, userID, level int) error {
	if !validLevel(level) {
		return ErrLevel
	}
	if _, err := s.Get(ctx, userID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO "+table+" ("+col+", user_id, access_level) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET access_level = excluded.access_level", id, userID, level)
	return err
}

func (s *Store) RemoveGroupMember(ctx context.Context, groupID, userID int) error {
	return s.removeMember(ctx, "group_members", "group_id", groupID, userID)
}

func (s *Store) RemoveProjectMember(ctx context.Context, projectID, userID int) error {
	return s.removeMember(ctx, "project_members", "project_id", projectID, userID)
}

func (s *Store) removeMember(ctx context.Context, table, col string, id, userID int) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM "+table+" WHERE "+col+" = ? AND user_id = ?", id, userID)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrMissing
	}
	return nil
}

func (s *Store) GroupMembers(ctx context.Context, groupID int) ([]Member, error) {
	return s.members(ctx, "group_members", "group_id", groupID)
}

func (s *Store) ProjectMembers(ctx context.Context, projectID int) ([]Member, error) {
	return s.members(ctx, "project_members", "project_id", projectID)
}

func (s *Store) members(ctx context.Context, table, col string, id int) ([]Member, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT u.id, u.username, u.name, u.email, u.is_admin, u.state, u.created_at, m.access_level FROM "+table+" m JOIN users u ON u.id = m.user_id WHERE m."+col+" = ? ORDER BY u.id", id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Member
	for rows.Next() {
		var m Member
		var state, created string
		if err := rows.Scan(&m.User.ID, &m.User.Username, &m.User.Name, &m.User.Email, &m.User.IsAdmin, &state, &created, &m.Level); err != nil {
			return nil, err
		}
		m.User.Blocked = state == "blocked"
		m.User.CreatedAt, _ = time.Parse(time.RFC3339, created)
		out = append(out, m)
	}
	return out, rows.Err()
}

// Role is the user's access level on a project, or 0 for none. An admin is an owner of everything.
// A project also inherits the level of the user's membership in every group whose path is a
// prefix of the project's path (group acme covers acme/web and acme/platform/api).
func (s *Store) Role(ctx context.Context, u User, projectID int, projectPath string) (int, error) {
	if u.IsAdmin && !u.Blocked {
		return Owner, nil
	}
	if u.Blocked {
		return 0, nil
	}
	var level sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT MAX(l) FROM (
		SELECT access_level AS l FROM project_members WHERE project_id = ?1 AND user_id = ?2
		UNION ALL
		SELECT m.access_level FROM group_members m JOIN groups g ON g.id = m.group_id
		WHERE m.user_id = ?2 AND substr(?3, 1, length(g.path) + 1) = g.path || '/')`, projectID, u.ID, projectPath).Scan(&level)
	return int(level.Int64), err
}

// GroupLevel is the user's level in one group (admins are owners), or 0.
func (s *Store) GroupLevel(ctx context.Context, u User, groupID int) (int, error) {
	if u.IsAdmin && !u.Blocked {
		return Owner, nil
	}
	var level sql.NullInt64
	err := s.db.QueryRowContext(ctx, "SELECT access_level FROM group_members WHERE group_id = ? AND user_id = ?", groupID, u.ID).Scan(&level)
	if errors.Is(err, sql.ErrNoRows) || u.Blocked {
		return 0, nil
	}
	return int(level.Int64), err
}

// exists reports whether the query returns a row.
func (s *Store) exists(ctx context.Context, query string, args ...any) bool {
	var one int
	return s.db.QueryRowContext(ctx, query, args...).Scan(&one) == nil
}
