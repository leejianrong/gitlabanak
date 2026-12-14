package gitstore

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

var (
	ErrConflict       = errors.New("branches conflict")
	ErrNothingToMerge = errors.New("nothing to merge")
)

// Merge merges the source branch into target with a merge commit and returns its id. The commit
// is stamped one second after the later parent, so the same merge gives the same id on any run.
// Files are merged whole: a path changed differently on both sides is a conflict.
func (s *Store) Merge(target, source, message string) (string, error) {
	id, err := s.merge(target, source, message)
	if err == nil {
		s.notify(RefChange{plumbing.NewBranchReferenceName(target).String(), id})
	}
	return id, err
}

func (s *Store) merge(target, source, message string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ours, err := s.branchCommit(target)
	if err != nil {
		return "", err
	}
	theirs, err := s.branchCommit(source)
	if err != nil {
		return "", err
	}
	bases, err := ours.MergeBase(theirs)
	if err != nil {
		return "", err
	}
	if len(bases) == 0 {
		return "", ErrConflict
	}
	base := bases[0]
	if base.Hash == theirs.Hash {
		return "", ErrNothingToMerge
	}
	baseTree, err := base.Tree()
	if err != nil {
		return "", err
	}
	oursTree, err := ours.Tree()
	if err != nil {
		return "", err
	}
	theirsTree, err := theirs.Tree()
	if err != nil {
		return "", err
	}
	changes, err := object.DiffTree(baseTree, theirsTree)
	if err != nil {
		return "", err
	}
	root := oursTree
	for _, ch := range changes {
		from, to := ch.From, ch.To
		path := to.Name
		if path == "" {
			path = from.Name
		}
		cur, _ := root.FindEntry(path)
		var curHash, fromHash, toHash plumbing.Hash
		if cur != nil {
			curHash = cur.Hash
		}
		fromHash, toHash = from.TreeEntry.Hash, to.TreeEntry.Hash
		if curHash == toHash {
			continue
		}
		if curHash != fromHash {
			return "", ErrConflict
		}
		c := Change{Path: path}
		switch {
		case from.Name == "":
			c.Op = Create
		case to.Name == "":
			c.Op = Delete
		default:
			c.Op = Update
		}
		if c.Op != Delete {
			if c.Content, err = s.blobContent(toHash); err != nil {
				return "", err
			}
		}
		h, _, err := s.edit(root, strings.Split(path, "/"), c)
		if err != nil {
			return "", err
		}
		if root, err = s.repo.TreeObject(h); err != nil {
			return "", err
		}
	}
	when := ours.Committer.When
	if theirs.Committer.When.After(when) {
		when = theirs.Committer.When
	}
	if message == "" {
		message = fmt.Sprintf("Merge branch '%s' into '%s'", source, target)
	}
	sig := object.Signature{Name: "GitLabAnak", Email: "gitlabanak@localhost", When: when.Add(1e9)}
	obj := s.repo.Storer.NewEncodedObject()
	mc := &object.Commit{Author: sig, Committer: sig, Message: message, TreeHash: root.Hash, ParentHashes: []plumbing.Hash{ours.Hash, theirs.Hash}}
	if err := mc.Encode(obj); err != nil {
		return "", err
	}
	id, err := s.repo.Storer.SetEncodedObject(obj)
	if err != nil {
		return "", err
	}
	if err := s.repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(target), id)); err != nil {
		return "", err
	}
	return id.String(), nil
}

func (s *Store) branchCommit(name string) (*object.Commit, error) {
	ref, err := s.repo.Reference(plumbing.NewBranchReferenceName(name), true)
	if err != nil {
		return nil, ErrBranchNotFound
	}
	return s.repo.CommitObject(ref.Hash())
}

func (s *Store) blobContent(h plumbing.Hash) ([]byte, error) {
	b, err := s.repo.BlobObject(h)
	if err != nil {
		return nil, err
	}
	r, err := b.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return io.ReadAll(r)
}
