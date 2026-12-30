package accounts

import (
	"context"
	"database/sql"
	"strings"
)

// Protection is a rule for the branches whose name matches Name (an exact name, or a pattern in
// which * matches any run of characters). Push and Merge are the lowest access level allowed to
// do it, or 0 for no one.
type Protection struct {
	Name           string
	Push, Merge    int
	AllowForcePush bool
}

func validBranchLevel(l int) bool { return l == 0 || l == Developer || l == Maintainer }

// Protections lists a project's rules by name.
func (s *Store) Protections(ctx context.Context, projectID int) ([]Protection, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name, push_level, merge_level, allow_force_push FROM protected_branches WHERE project_id = ? ORDER BY name", projectID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Protection
	for rows.Next() {
		var p Protection
		if err := rows.Scan(&p.Name, &p.Push, &p.Merge, &p.AllowForcePush); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetProtection adds or replaces the rule with p.Name.
func (s *Store) SetProtection(ctx context.Context, projectID int, p Protection) error {
	if p.Name == "" || !validBranchLevel(p.Push) || !validBranchLevel(p.Merge) {
		return ErrLevel
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO protected_branches (project_id, name, push_level, merge_level, allow_force_push) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (project_id, name) DO UPDATE SET push_level = excluded.push_level, merge_level = excluded.merge_level, allow_force_push = excluded.allow_force_push`,
		projectID, p.Name, p.Push, p.Merge, p.AllowForcePush)
	return err
}

// DeleteProtection removes a rule and reports whether it existed.
func (s *Store) DeleteProtection(ctx context.Context, projectID int, name string) (bool, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM protected_branches WHERE project_id = ? AND name = ?", projectID, name)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// Protection returns the rule with exactly this name.
func (s *Store) Protection(ctx context.Context, projectID int, name string) (Protection, bool, error) {
	var p Protection
	err := s.db.QueryRowContext(ctx, "SELECT name, push_level, merge_level, allow_force_push FROM protected_branches WHERE project_id = ? AND name = ?", projectID, name).
		Scan(&p.Name, &p.Push, &p.Merge, &p.AllowForcePush)
	if err == sql.ErrNoRows {
		return p, false, nil
	}
	return p, err == nil, err
}

// Matches reports whether branch is covered by the rule.
func (p Protection) Matches(branch string) bool { return glob(p.Name, branch) }

// glob matches name against pattern, where * matches any run of characters, slashes included.
func glob(pattern, name string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == name
	}
	if !strings.HasPrefix(name, parts[0]) {
		return false
	}
	name = name[len(parts[0]):]
	for _, mid := range parts[1 : len(parts)-1] {
		i := strings.Index(name, mid)
		if i < 0 {
			return false
		}
		name = name[i+len(mid):]
	}
	return strings.HasSuffix(name, parts[len(parts)-1])
}

// Branch is what a user at a level may do to a branch under a set of rules.
type Branch struct{ Protected, MayPush, MayMerge, MayForcePush bool }

// Access evaluates the rules for branch and a user at level. A branch no rule matches is open to
// anyone who can write to the project. When rules overlap, any rule that allows an action wins.
func Access(rules []Protection, branch string, level int) Branch {
	b := Branch{MayPush: true, MayMerge: true, MayForcePush: true}
	for _, r := range rules {
		if !r.Matches(branch) {
			continue
		}
		if !b.Protected { // the first match turns the defaults off
			b = Branch{Protected: true}
		}
		b.MayPush = b.MayPush || (r.Push != 0 && level >= r.Push)
		b.MayMerge = b.MayMerge || (r.Merge != 0 && level >= r.Merge)
		b.MayForcePush = b.MayForcePush || (r.AllowForcePush && r.Push != 0 && level >= r.Push)
	}
	return b
}
