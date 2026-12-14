package gitstore

import (
	"errors"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

var (
	ErrTagNotFound = errors.New("tag not found")
	ErrTagExists   = errors.New("tag already exists")
	ErrInvalidTag  = errors.New("invalid tag name")
)

// Tag is a tag and the commit it ends up at. Message is empty for a lightweight tag; Target is
// the tag object for an annotated tag and the commit otherwise.
type Tag struct {
	Name, Message, Target string
	Commit                CommitDetail
}

func (s *Store) tag(name string) (Tag, error) {
	ref, err := s.repo.Reference(plumbing.NewTagReferenceName(name), true)
	if err != nil {
		return Tag{}, ErrTagNotFound
	}
	t := Tag{Name: name, Target: ref.Hash().String()}
	hash := ref.Hash()
	if obj, err := s.repo.TagObject(hash); err == nil {
		t.Message = obj.Message
		hash = obj.Target
	}
	c, err := s.repo.CommitObject(hash)
	if err != nil {
		return Tag{}, err
	}
	t.Commit = detail(c)
	return t, nil
}

// Tag returns one tag.
func (s *Store) Tag(name string) (Tag, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tag(name)
}

// Tags lists every tag by name.
func (s *Store) Tags() ([]Tag, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	iter, err := s.repo.Tags()
	if err != nil {
		return nil, err
	}
	var out []Tag
	_ = iter.ForEach(func(r *plumbing.Reference) error {
		if t, err := s.tag(r.Name().Short()); err == nil {
			out = append(out, t)
		}
		return nil
	})
	slices.SortFunc(out, func(a, b Tag) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// CreateTag tags ref (a branch, tag or commit sha). A non-empty message makes an annotated tag,
// stamped with the tagged commit's time so the same call always gives the same tag.
func (s *Store) CreateTag(name, ref, message string) (Tag, error) {
	refName := plumbing.NewTagReferenceName(name)
	if name == "" || refName.Validate() != nil {
		return Tag{}, ErrInvalidTag
	}
	s.mu.Lock()
	if _, err := s.repo.Reference(refName, true); err == nil {
		s.mu.Unlock()
		return Tag{}, ErrTagExists
	}
	c, err := s.commitAt(ref)
	if err != nil {
		s.mu.Unlock()
		return Tag{}, err
	}
	target := c.Hash
	if message != "" {
		tagger := object.Signature{Name: "GitLabAnak", Email: "gitlabanak@localhost", When: c.Committer.When}
		obj := s.repo.Storer.NewEncodedObject()
		if err := (&object.Tag{Name: name, Tagger: tagger, Message: message, TargetType: plumbing.CommitObject, Target: c.Hash}).Encode(obj); err != nil {
			s.mu.Unlock()
			return Tag{}, err
		}
		if target, err = s.repo.Storer.SetEncodedObject(obj); err != nil {
			s.mu.Unlock()
			return Tag{}, err
		}
	}
	if err := s.repo.Storer.SetReference(plumbing.NewHashReference(refName, target)); err != nil {
		s.mu.Unlock()
		return Tag{}, err
	}
	t, err := s.tag(name)
	s.mu.Unlock()
	if err == nil {
		s.notify(RefChange{refName.String(), t.Commit.ID})
	}
	return t, err
}

// DeleteTag removes a tag.
func (s *Store) DeleteTag(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	refName := plumbing.NewTagReferenceName(name)
	if _, err := s.repo.Reference(refName, true); err != nil {
		return ErrTagNotFound
	}
	return s.repo.Storer.RemoveReference(refName)
}
