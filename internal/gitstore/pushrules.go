package gitstore

import (
	"context"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
)

// PushRule says how one ref may be updated by a push. A non-empty Deny refuses any change; a
// non-empty NoForce refuses a change that is not a fast-forward (and a delete). Both hold the
// text git shows next to "remote rejected".
type PushRule struct{ Deny, NoForce string }

// PushRules decides the rule for a ref (a full name such as refs/heads/main) and whether the
// update creates it or deletes it.
type PushRules func(ref string, create, del bool) PushRule

type rulesKey struct{}

// WithPushRules makes pushes served with the returned context follow f.
func WithPushRules(ctx context.Context, f PushRules) context.Context {
	return context.WithValue(ctx, rulesKey{}, f)
}

// screen removes the commands the rules refuse from req and returns their rejection per ref.
func screen(ctx context.Context, req *packp.ReferenceUpdateRequest) (rejected map[plumbing.ReferenceName]string, noForce map[plumbing.ReferenceName]string) {
	f, _ := ctx.Value(rulesKey{}).(PushRules)
	if f == nil {
		return nil, nil
	}
	rejected, noForce = map[plumbing.ReferenceName]string{}, map[plumbing.ReferenceName]string{}
	kept := req.Commands[:0:0]
	for _, c := range req.Commands {
		rule := f(c.Name.String(), c.Old.IsZero(), c.New.IsZero())
		switch {
		case rule.Deny != "":
			rejected[c.Name] = rule.Deny
			continue
		case rule.NoForce != "" && c.New.IsZero():
			rejected[c.Name] = rule.NoForce
			continue
		case rule.NoForce != "" && !c.Old.IsZero():
			noForce[c.Name] = rule.NoForce
		}
		kept = append(kept, c)
	}
	req.Commands = kept
	return rejected, noForce
}

// undoForced puts back any ref in noForce whose new commit does not descend from the old one,
// and returns the refs it reverted. The objects stay in the repository, unreachable.
func (s *Store) undoForced(req *packp.ReferenceUpdateRequest, noForce map[plumbing.ReferenceName]string) map[plumbing.ReferenceName]string {
	undone := map[plumbing.ReferenceName]string{}
	for _, c := range req.Commands {
		why, ok := noForce[c.Name]
		if !ok {
			continue
		}
		newC, err1 := s.repo.CommitObject(c.New)
		oldC, err2 := s.repo.CommitObject(c.Old)
		if err1 == nil && err2 == nil {
			if ff, err := oldC.IsAncestor(newC); err == nil && ff {
				continue
			}
		}
		if err := s.repo.Storer.SetReference(plumbing.NewHashReference(c.Name, c.Old)); err == nil {
			undone[c.Name] = why
		}
	}
	return undone
}
