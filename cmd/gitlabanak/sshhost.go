package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io/fs"
	"os"

	"golang.org/x/crypto/ssh"
)

// loadHostKey reads the SSH host key at path, making an ed25519 one with mode 0600 if there is
// none. The key must survive restarts or every client gets a host-key-changed warning.
func loadHostKey(path string) (ssh.Signer, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		_, priv, kerr := ed25519.GenerateKey(rand.Reader)
		if kerr != nil {
			return nil, kerr
		}
		block, kerr := ssh.MarshalPrivateKey(priv, "")
		if kerr != nil {
			return nil, kerr
		}
		raw = pem.EncodeToMemory(block)
		if kerr := os.WriteFile(path, raw, 0o600); kerr != nil {
			return nil, kerr
		}
	} else if err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(raw)
}
