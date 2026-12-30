package accounts

import (
	"errors"
	"testing"
)

func TestGroupsMembersAndRoles(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	_ = s.EnsureRoot(ctx)
	ana, _ := s.Create(ctx, NewUser{Username: "ana"})
	bo, _ := s.Create(ctx, NewUser{Username: "bo"})
	cy, _ := s.Create(ctx, NewUser{Username: "cy"})

	g, err := s.CreateGroup(ctx, "Acme", "acme", ana.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateGroup(ctx, "", "ACME", bo.ID); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate path: %v", err)
	}
	if _, err := s.CreateGroup(ctx, "", "bad path", bo.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad path: %v", err)
	}
	_ = s.SetGroupMember(ctx, g.ID, bo.ID, Reporter)
	_ = s.SetProjectMember(ctx, 7, bo.ID, Developer)
	_ = s.SetProjectMember(ctx, 7, cy.ID, Guest)
	if err := s.SetGroupMember(ctx, g.ID, bo.ID, 35); !errors.Is(err, ErrLevel) {
		t.Fatalf("level: %v", err)
	}
	if err := s.SetGroupMember(ctx, g.ID, 99, Guest); !errors.Is(err, ErrMissing) {
		t.Fatalf("unknown user: %v", err)
	}

	for _, c := range []struct {
		name string
		u    User
		id   int
		path string
		want int
	}{
		{"owner via group", ana, 7, "acme/web", Owner},
		{"group beats nothing", bo, 8, "acme/web", Reporter},
		{"project beats group", bo, 7, "acme/web", Developer},
		{"project only", cy, 7, "acme/web", Guest},
		{"no membership", cy, 8, "acme/web", 0},
		{"prefix is a whole path part", ana, 9, "acmeco/web", 0},
		{"nested path", ana, 10, "acme/platform/api", Owner},
	} {
		if got, err := s.Role(ctx, c.u, c.id, c.path); err != nil || got != c.want {
			t.Errorf("%s: got %d %v, want %d", c.name, got, err, c.want)
		}
	}
	root, _ := s.Get(ctx, 1)
	if got, _ := s.Role(ctx, root, 8, "x/y"); got != Owner {
		t.Errorf("admin: %d", got)
	}
	_ = s.SetBlocked(ctx, ana.ID, true)
	ana, _ = s.Get(ctx, ana.ID)
	if got, _ := s.Role(ctx, ana, 7, "acme/web"); got != 0 {
		t.Errorf("blocked user has role %d", got)
	}

	if m, _ := s.GroupMembers(ctx, g.ID); len(m) != 2 || m[1].User.Username != "bo" || m[1].Level != Reporter {
		t.Errorf("group members: %+v", m)
	}
	if m, _ := s.ProjectMembers(ctx, 7); len(m) != 2 {
		t.Errorf("project members: %+v", m)
	}
	if gs, _ := s.Groups(ctx, bo.ID); len(gs) != 1 {
		t.Errorf("bo's groups: %+v", gs)
	}
	if gs, _ := s.Groups(ctx, cy.ID); len(gs) != 0 {
		t.Errorf("cy's groups: %+v", gs)
	}
	if gs, _ := s.Groups(ctx, 0); len(gs) != 1 {
		t.Errorf("all groups: %+v", gs)
	}
	if err := s.RemoveProjectMember(ctx, 7, cy.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveProjectMember(ctx, 7, cy.ID); !errors.Is(err, ErrMissing) {
		t.Fatalf("second remove: %v", err)
	}
	if err := s.RemoveGroupMember(ctx, g.ID, bo.ID); err != nil {
		t.Fatal(err)
	}
}

// A group path and a username are one namespace: roles are inherited by path prefix, so a group
// named like a user would hand its members that user's projects.
func TestGroupsAndUsersShareANamespace(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	_ = s.EnsureRoot(ctx)
	ana, _ := s.Create(ctx, NewUser{Username: "ana"})
	if _, err := s.CreateGroup(ctx, "", "Ana", ana.ID); !errors.Is(err, ErrExists) {
		t.Errorf("group named like a user: %v", err)
	}
	if _, err := s.CreateGroup(ctx, "", "ana/team", ana.ID); !errors.Is(err, ErrExists) {
		t.Errorf("subgroup under a user: %v", err)
	}
	if _, err := s.CreateGroup(ctx, "", "acme/web", ana.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, NewUser{Username: "ACME"}); !errors.Is(err, ErrExists) {
		t.Errorf("user named like a group: %v", err)
	}
}

func TestUnderscoreInAUsernameIsNotAWildcard(t *testing.T) {
	s := newStore(t)
	_ = s.EnsureRoot(t.Context())
	root, _ := s.ByUsername(t.Context(), "root")
	if _, err := s.CreateGroup(t.Context(), "", "axb/team", root.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(t.Context(), NewUser{Username: "a_b"}); err != nil {
		t.Errorf("a_b is not axb: %v", err)
	}
}
