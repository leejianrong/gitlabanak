package gitstore

import (
	"errors"
	"testing"
)

func TestTagsLightweightAnnotatedAndErrors(t *testing.T) {
	s := mustNew(t)
	id := commit(t, s, "main", Create, "a", "1")
	var seen []RefChange
	s.OnRefUpdate(func(c RefChange) { seen = append(seen, c) })

	light, err := s.CreateTag("v1", "main", "")
	if err != nil || light.Target != id || light.Message != "" || light.Commit.ID != id {
		t.Fatalf("lightweight: %+v %v", light, err)
	}
	ann, err := s.CreateTag("v2", id, "release two\n")
	if err != nil || ann.Target == id || ann.Message != "release two\n" || ann.Commit.ID != id {
		t.Fatalf("annotated: %+v %v", ann, err)
	}
	if _, err := s.CreateTag("v3", id, "release three"); err != nil || len(seen) != 3 || seen[0] != (RefChange{"refs/tags/v1", id}) {
		t.Errorf("notifications: %v", seen)
	}
	if _, err := s.CreateTag("v1", "main", ""); !errors.Is(err, ErrTagExists) {
		t.Errorf("duplicate: %v", err)
	}
	if _, err := s.CreateTag("bad name", "main", ""); !errors.Is(err, ErrInvalidTag) {
		t.Errorf("invalid name: %v", err)
	}
	if _, err := s.CreateTag("v4", "nope", ""); !errors.Is(err, ErrRefNotFound) {
		t.Errorf("unknown ref: %v", err)
	}
	if b, err := s.CreateBranch("from-tag", "v2"); err != nil || b.CommitID != id {
		t.Errorf("a branch from an annotated tag: %v %v", b, err)
	}
	all, _ := s.Tags()
	if len(all) != 3 || all[0].Name != "v1" || all[2].Name != "v3" {
		t.Errorf("tags: %+v", all)
	}
	if err := s.DeleteTag("v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Tag("v1"); !errors.Is(err, ErrTagNotFound) {
		t.Errorf("after delete: %v", err)
	}
	if err := s.DeleteTag("v1"); !errors.Is(err, ErrTagNotFound) {
		t.Errorf("second delete: %v", err)
	}
}
