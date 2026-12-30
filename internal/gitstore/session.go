package gitstore

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
)

// ServeSession runs one git-upload-pack or git-receive-pack conversation the way git speaks it
// over SSH: the server advertises first, then the client sends its request on the same stream.
// Smart HTTP is stateless, so this adapts the stream to the same Serve a push or clone uses.
//
// Fetch negotiation is kept simple. The server does not offer multi_ack, so the client sends its
// "have" lines in batches and expects a NAK after each; we send NAK and keep them, and when the
// client says "done" we answer from everything it listed. Shallow clones are not offered.
func (s *Store) ServeSession(ctx context.Context, service string, in io.Reader, out io.Writer) error {
	ar, err := s.advRefs(service)
	if err != nil {
		return err
	}
	for _, c := range []capability.Capability{capability.MultiACK, capability.MultiACKDetailed, capability.NoDone, capability.Shallow} {
		ar.Capabilities.Delete(c)
	}
	if err := ar.Encode(out); err != nil {
		return err
	}
	if service == ReceivePack {
		return s.Serve(ctx, service, in, out)
	}
	body, err := readFetchRequest(in, out)
	if err != nil || body == nil {
		return err
	}
	return s.Serve(ctx, service, body, out)
}

// readFetchRequest reads wants, then haves, from a client and returns them as the one request
// smart HTTP would have carried. It returns nil when the client wants nothing (ls-remote).
func readFetchRequest(in io.Reader, out io.Writer) (io.Reader, error) {
	var body bytes.Buffer
	enc := pktline.NewEncoder(&body)
	sc := pktline.NewScanner(in)
	wants := 0
	for sc.Scan() { // wants, up to a flush
		if len(sc.Bytes()) == 0 {
			break
		}
		if !strings.HasPrefix(string(sc.Bytes()), "want ") {
			return nil, fmt.Errorf("unexpected %q in a fetch request", sc.Bytes())
		}
		wants++
		if err := enc.Encode(append([]byte(nil), sc.Bytes()...)); err != nil {
			return nil, err
		}
	}
	if err := sc.Err(); err != nil || wants == 0 {
		return nil, err
	}
	if err := enc.Flush(); err != nil {
		return nil, err
	}
	nak := pktline.NewEncoder(out)
	for sc.Scan() {
		line := string(sc.Bytes())
		switch {
		case len(sc.Bytes()) == 0: // the end of a batch of haves
			if err := nak.EncodeString("NAK\n"); err != nil {
				return nil, err
			}
		case strings.HasPrefix(line, "have "):
			if err := enc.EncodeString(line); err != nil {
				return nil, err
			}
		case strings.TrimSpace(line) == "done":
			if err := enc.EncodeString("done\n"); err != nil {
				return nil, err
			}
			return &body, nil
		default:
			return nil, fmt.Errorf("unexpected %q in a fetch request", sc.Bytes())
		}
	}
	return nil, sc.Err()
}
