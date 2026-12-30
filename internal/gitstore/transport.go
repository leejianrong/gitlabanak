package gitstore

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
)

const (
	UploadPack  = "git-upload-pack"
	ReceivePack = "git-receive-pack"
)

// transport serves this store's repository through go-git's server, which has no HTTP layer of
// its own. Callers hold s.mu: go-git reads and writes the storage lazily.
func (s *Store) sessionEndpoint() (transport.Transport, *transport.Endpoint, error) {
	ep, err := transport.NewEndpoint("/repo")
	if err != nil {
		return nil, nil, err
	}
	return server.NewServer(server.MapLoader{ep.String(): s.repo.Storer}), ep, nil
}

// advRefs reads the reference advertisement for a service.
func (s *Store) advRefs(service string) (*packp.AdvRefs, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ep, err := s.sessionEndpoint()
	if err != nil {
		return nil, err
	}
	switch service {
	case UploadPack:
		sess, err := t.NewUploadPackSession(ep, nil)
		if err != nil {
			return nil, err
		}
		return sess.AdvertisedReferences()
	case ReceivePack:
		sess, err := t.NewReceivePackSession(ep, nil)
		if err != nil {
			return nil, err
		}
		return sess.AdvertisedReferences()
	}
	return nil, fmt.Errorf("unknown service %q", service)
}

// Advertise writes the body of GET info/refs?service=<service> for smart HTTP.
func (s *Store) Advertise(service string, w io.Writer) error {
	ar, err := s.advRefs(service)
	if err != nil {
		return err
	}
	if service == UploadPack {
		_ = ar.Capabilities.Set(capability.Shallow)
		_ = ar.Capabilities.Set(capability.DeepenRelative)
	}
	ar.Prefix = [][]byte{[]byte("# service=" + service), pktline.Flush}
	return ar.Encode(w)
}

// Serve answers POST <service> for smart HTTP: it reads the request from r and writes the
// response to w. The response is built in memory so no repository access outlives the lock.
func (s *Store) Serve(ctx context.Context, service string, r io.Reader, w io.Writer) error {
	out, changes, err := s.serve(ctx, service, r)
	s.notify(changes...) // before the reply, so a client that sees the push succeed can already see its effects
	if err != nil {
		return err
	}
	_, err = w.Write(out)
	return err
}

func (s *Store) serve(ctx context.Context, service string, r io.Reader) ([]byte, []RefChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ep, err := s.sessionEndpoint()
	if err != nil {
		return nil, nil, err
	}
	var out bytes.Buffer
	var changes []RefChange
	switch service {
	case UploadPack:
		err = s.uploadPack(ctx, t, ep, r, &out)
	case ReceivePack:
		before := s.refHeads()
		err = s.receivePack(ctx, t, ep, r, &out)
		changes = diffRefs(before, s.refHeads())
	default:
		err = fmt.Errorf("unknown service %q", service)
	}
	return out.Bytes(), changes, err
}

func (s *Store) uploadPack(ctx context.Context, t transport.Transport, ep *transport.Endpoint, r io.Reader, w io.Writer) error {
	req := packp.NewUploadPackRequest()
	if err := req.Decode(r); err != nil {
		return err
	}
	// The haves follow the wants. Without "done" the client is still negotiating.
	done := false
	sc := pktline.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(string(sc.Bytes()))
		switch {
		case line == "done":
			done = true
		case strings.HasPrefix(line, "have "):
			req.Haves = append(req.Haves, plumbing.NewHash(strings.TrimPrefix(line, "have ")))
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if !req.Depth.IsZero() || len(req.Shallows) > 0 {
		return s.shallowUploadPack(req, done, w)
	}
	if !done && len(req.Haves) > 0 {
		return pktline.NewEncoder(w).EncodeString("NAK\n")
	}
	sess, err := t.NewUploadPackSession(ep, nil)
	if err != nil {
		return err
	}
	if _, err := sess.AdvertisedReferences(); err != nil {
		return err
	}
	resp, err := sess.UploadPack(ctx, req)
	if err != nil {
		return err
	}
	return resp.Encode(w)
}

func (s *Store) receivePack(ctx context.Context, t transport.Transport, ep *transport.Endpoint, r io.Reader, w io.Writer) error {
	req := packp.NewReferenceUpdateRequest()
	if err := req.Decode(r); err != nil {
		return err
	}
	rejected, noForce := screen(ctx, req)
	var status *packp.ReportStatus
	if len(req.Commands) > 0 { // otherwise every command was refused
		// A push that only deletes refs carries no packfile, but go-git still tries to read one.
		onlyDeletes := true
		for _, c := range req.Commands {
			onlyDeletes = onlyDeletes && c.New.IsZero()
		}
		if onlyDeletes {
			req.Packfile = nil
		}
		sess, err := t.NewReceivePackSession(ep, nil)
		if err != nil {
			return err
		}
		if _, err := sess.AdvertisedReferences(); err != nil {
			return err
		}
		var perr error
		status, perr = sess.ReceivePack(ctx, req)
		if perr != nil {
			if status != nil && req.Capabilities.Supports("report-status") {
				_ = status.Encode(w)
			}
			return perr
		}
		for ref, why := range s.undoForced(req, noForce) {
			rejected[ref] = why
			if status != nil {
				for _, cs := range status.CommandStatuses {
					if cs.ReferenceName == ref {
						cs.Status = why
					}
				}
			}
		}
	}
	if status == nil && len(rejected) > 0 {
		status = &packp.ReportStatus{UnpackStatus: "ok"}
	}
	for ref, why := range rejected {
		if !hasStatus(status, ref) {
			status.CommandStatuses = append(status.CommandStatuses, &packp.CommandStatus{ReferenceName: ref, Status: why})
		}
	}
	if status != nil && req.Capabilities.Supports("report-status") {
		return status.Encode(w)
	}
	if len(rejected) > 0 {
		return fmt.Errorf("push refused: %v", rejected)
	}
	return nil
}

func hasStatus(s *packp.ReportStatus, ref plumbing.ReferenceName) bool {
	for _, cs := range s.CommandStatuses {
		if cs.ReferenceName == ref {
			return true
		}
	}
	return false
}
