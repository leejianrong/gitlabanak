package api

import (
	"strings"
	"testing"
)

func TestShallowCloneAndDeepen(t *testing.T) {
	needGit(t)
	srv, st := fileServer(t)
	for _, f := range []string{"a", "b", "c", "d"} {
		commitFile(t, st, "main", f, f)
	}
	url := strings.Replace(srv.URL, "http://", "http://x:"+token+"@", 1) + "/group/project.git"
	dir := t.TempDir()
	count := func(c string) string { return mustGit(t, c, "rev-list", "--count", "HEAD") }

	mustGit(t, dir, "clone", "-q", "--depth", "1", url, "c")
	c := dir + "/c"
	if got := count(c); got != "1" {
		t.Fatalf("depth 1 clone has %s commits", got)
	}
	mustGit(t, c, "fetch", "-q", "--deepen", "2")
	if got := count(c); got != "3" {
		t.Errorf("after --deepen 2: %s commits", got)
	}
	mustGit(t, c, "fetch", "-q", "--unshallow")
	if got := count(c); got != "5" { // four files and the initial commit
		t.Errorf("after --unshallow: %s commits", got)
	}
	commitFile(t, st, "main", "e", "e")
	mustGit(t, c, "pull", "-q", "--ff-only")
	if got := mustGit(t, c, "log", "-1", "--format=%s"); !strings.Contains(got, "e") {
		t.Errorf("pull after unshallow: %q", got)
	}
}

func TestAShallowCloneKeepsFetchingNewCommits(t *testing.T) {
	needGit(t)
	srv, st := fileServer(t)
	commitFile(t, st, "main", "a", "a")
	url := strings.Replace(srv.URL, "http://", "http://x:"+token+"@", 1) + "/group/project.git"
	dir := t.TempDir()
	mustGit(t, dir, "clone", "-q", "--depth", "1", url, "c")
	c := dir + "/c"
	commitFile(t, st, "main", "b", "b")
	commitFile(t, st, "main", "c", "c")
	mustGit(t, c, "pull", "-q", "--ff-only")
	if got := mustGit(t, c, "rev-list", "--count", "HEAD"); got != "3" {
		t.Errorf("a shallow clone after a pull has %s commits, want 3 (the tip it had and two new ones)", got)
	}
	if mustGit(t, c, "rev-parse", "--is-shallow-repository") != "true" {
		t.Error("the clone stopped being shallow")
	}
	mustGit(t, c, "fsck")
}
