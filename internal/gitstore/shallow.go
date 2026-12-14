package gitstore

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
)

// go-git's server refuses any request that mentions a shallow commit, so shallow and deepen
// requests are answered here: the shallow-update section, a NAK, then a pack of the commits
// within the depth and everything they contain. Only deepen <n> is supported, not
// deepen-since or deepen-not. The pack may repeat objects the client already has, which git accepts.

const unlimited = 1 << 30

func (s *Store) shallowUploadPack(req *packp.UploadPackRequest, done bool, w io.Writer) error {
	depth, deepening := unlimited, false
	switch d := req.Depth.(type) {
	case packp.DepthCommits:
		if d > 0 {
			depth, deepening = int(d), true
		}
	case nil:
	default:
		return fmt.Errorf("deepen-since and deepen-not are not supported")
	}
	clientShallow := map[plumbing.Hash]bool{}
	for _, h := range req.Shallows {
		clientShallow[h] = true
	}
	haves := map[plumbing.Hash]bool{}
	for _, h := range req.Haves {
		haves[h] = true
	}

	// Find each reachable commit's smallest distance from the wants (a want is at 1). A commit
	// at the depth limit, or one the client holds as shallow when it is not asking for more,
	// has its parents cut off, and a cut commit that has parents is a new shallow boundary.
	seen := map[plumbing.Hash]int{}
	commits := map[plumbing.Hash]*object.Commit{}
	var queue []plumbing.Hash
	start := func(h plumbing.Hash, d int) {
		if c, err := s.repo.CommitObject(h); err == nil { // a want that is not a commit is skipped
			commits[h] = c
			if old, ok := seen[h]; !ok || d < old {
				seen[h] = d
				queue = append(queue, h)
			}
		}
	}
	for _, h := range req.Wants {
		start(h, 1)
	}
	if req.Capabilities.Supports(capability.DeepenRelative) && deepening {
		for h := range clientShallow { // deepen N counts from the commits the client already has
			start(h, 0)
		}
	}
	cut := func(h plumbing.Hash) bool { return seen[h] >= depth || clientShallow[h] && !deepening }
	for len(queue) > 0 {
		h := queue[0]
		queue = queue[1:]
		if cut(h) {
			continue
		}
		for _, ph := range commits[h].ParentHashes {
			if _, err := s.repo.CommitObject(ph); err != nil {
				return err
			}
			start(ph, seen[h]+1)
		}
	}
	var order []*object.Commit
	var boundary []plumbing.Hash
	for h, c := range commits {
		order = append(order, c)
		if cut(h) && c.NumParents() > 0 {
			boundary = append(boundary, h)
		}
	}

	sortHashes(boundary)
	var upd packp.ShallowUpdate
	isBoundary := map[plumbing.Hash]bool{}
	for _, h := range boundary {
		isBoundary[h] = true
		if !clientShallow[h] {
			upd.Shallows = append(upd.Shallows, h)
		}
	}
	for h := range clientShallow {
		if _, in := seen[h]; in && !isBoundary[h] {
			upd.Unshallows = append(upd.Unshallows, h)
		}
	}
	sortHashes(upd.Unshallows)
	if deepening {
		if err := upd.Encode(w); err != nil {
			return err
		}
	}
	if !done && len(req.Haves) == 0 { // the client repeats the request with "done" once it has the shallow list
		return nil
	}
	if err := pktline.NewEncoder(w).EncodeString("NAK\n"); err != nil {
		return err
	}
	if !done {
		return nil
	}

	objs := map[plumbing.Hash]bool{}
	for _, c := range order {
		if haves[c.Hash] && !clientShallow[c.Hash] {
			continue
		}
		objs[c.Hash] = true
		tree, err := c.Tree()
		if err != nil {
			return err
		}
		objs[tree.Hash] = true
		walker := object.NewTreeWalker(tree, true, nil)
		for {
			_, e, err := walker.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return err
			}
			objs[e.Hash] = true
		}
		walker.Close()
	}
	hashes := make([]plumbing.Hash, 0, len(objs))
	for h := range objs {
		hashes = append(hashes, h)
	}
	sortHashes(hashes)
	_, err := packfile.NewEncoder(w, s.repo.Storer, false).Encode(hashes, 10)
	return err
}

func sortHashes(hs []plumbing.Hash) {
	slices.SortFunc(hs, func(a, b plumbing.Hash) int { return bytes.Compare(a[:], b[:]) })
}
