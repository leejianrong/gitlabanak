package gitstore

import (
	"errors"
	"testing"
)

func TestMergeCombinesDisjointChangesAndIsDeterministic(t *testing.T) {
	run := func() (string, *Store) {
		s := mustNew(t)
		commit(t, s, "main", Create, "keep", "k")
		commit(t, s, "main", Create, "dir/gone", "g")
		commit(t, s, "main", Create, "same", "s")
		if _, err := s.CreateBranch("feat", "main"); err != nil {
			t.Fatal(err)
		}
		commit(t, s, "feat", Create, "dir/new", "n")
		commit(t, s, "feat", Update, "keep", "k2")
		commit(t, s, "feat", Delete, "dir/gone", "")
		commit(t, s, "feat", Update, "same", "both")
		commit(t, s, "main", Create, "mainonly", "m")
		commit(t, s, "main", Update, "same", "both") // the same edit on both sides is not a conflict
		id, err := s.Merge("main", "feat", "")
		if err != nil {
			t.Fatal(err)
		}
		return id, s
	}
	id1, s := run()
	if id2, _ := run(); id1 != id2 {
		t.Errorf("merge ids differ: %s %s", id1, id2)
	}
	want := map[string]string{"keep": "k2", "dir/new": "n", "mainonly": "m", "same": "both"}
	for path, content := range want {
		if f, err := s.Read("main", path); err != nil || string(f.Content) != content {
			t.Errorf("%s: %v %q", path, err, f.Content)
		}
	}
	if _, err := s.Read("main", "dir/gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted file still there: %v", err)
	}
	c, _ := s.CommitByID(id1)
	if len(c.ParentIDs) != 2 || c.Title != "Merge branch 'feat' into 'main'" {
		t.Errorf("merge commit: %+v", c)
	}
}

func TestMergeConflictAndNothingToMerge(t *testing.T) {
	s := mustNew(t)
	commit(t, s, "main", Create, "f", "base")
	if _, err := s.CreateBranch("feat", "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Merge("main", "feat", ""); !errors.Is(err, ErrNothingToMerge) {
		t.Errorf("no new commits: %v", err)
	}
	commit(t, s, "feat", Update, "f", "theirs")
	commit(t, s, "main", Update, "f", "ours")
	before, _ := s.Branch("main")
	if _, err := s.Merge("main", "feat", ""); !errors.Is(err, ErrConflict) {
		t.Errorf("conflict: %v", err)
	}
	if after, _ := s.Branch("main"); after.CommitID != before.CommitID {
		t.Error("a conflicting merge moved the branch")
	}
	if _, err := s.Merge("main", "nope", ""); !errors.Is(err, ErrBranchNotFound) {
		t.Errorf("missing source: %v", err)
	}
}
