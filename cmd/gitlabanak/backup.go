package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const dbFile = "gitlabanak.db"

// backup writes the data directory to out as a .tgz: a VACUUM INTO copy of the database (a consistent
// snapshot even while the server is writing) and every other file as it is. The database is opened
// read-only, so a backup never migrates the live file. A push in flight can leave a half-copied
// object that no ref points to; that is harmless, and git ignores it.
func backup(dataDir string, out io.Writer) (err error) {
	tmp, err := os.MkdirTemp(dataDir, dbFile+".snap") // inside the data dir: the image has no /tmp
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	snap := filepath.Join(tmp, dbFile)
	src, err := sql.Open("sqlite", "file:"+filepath.Join(dataDir, dbFile)+"?mode=ro")
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	if _, err := src.ExecContext(context.Background(), "VACUUM INTO ?", snap); err != nil {
		return fmt.Errorf("snapshotting the database: %w", err)
	}

	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	defer func() { err = errors.Join(err, tw.Close(), gz.Close()) }()
	add := func(name, from string, info fs.FileInfo) error {
		h, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		h.Name = name
		if err := tw.WriteHeader(h); err != nil || !info.Mode().IsRegular() {
			return err
		}
		f, err := os.Open(from)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		_, err = io.Copy(tw, f)
		return err
	}
	err = filepath.WalkDir(dataDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dataDir, p)
		if rel == "." || strings.HasPrefix(rel, dbFile) { // the live database, its -wal and -shm
			return nil
		}
		info, err := d.Info()
		if err != nil || (!info.Mode().IsRegular() && !info.IsDir()) {
			return err // symlinks and devices are not part of a data directory
		}
		return add(filepath.ToSlash(rel), p, info)
	})
	if err != nil {
		return err
	}
	info, err := os.Stat(snap)
	if err != nil {
		return err
	}
	return add(dbFile, snap, info)
}

// restore unpacks a backup into an empty data directory. It refuses one that holds anything, so a
// restore can never mix two histories.
func restore(dataDir string, in io.Reader) error {
	if entries, err := os.ReadDir(dataDir); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s is not empty; restore into a new directory", dataDir)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	gz, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if !fs.ValidPath(h.Name) || path.IsAbs(h.Name) {
			return fmt.Errorf("unsafe path %q in the backup", h.Name)
		}
		dst := filepath.Join(dataDir, filepath.FromSlash(h.Name))
		switch h.Typeflag {
		case tar.TypeDir:
			err = os.MkdirAll(dst, 0o755)
		case tar.TypeReg:
			if err = os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
				err = writeFrom(dst, tr, h.FileInfo().Mode().Perm())
			}
		default:
			err = fmt.Errorf("%q in the backup is not a file or directory", h.Name)
		}
		if err != nil {
			return err
		}
	}
}

func writeFrom(dst string, r io.Reader, mode fs.FileMode) error {
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Close())
}

// archive runs backup or restore on the data directory with file, where "-" is stdout or stdin
// (so `docker compose exec -T gitlabanak /gitlabanak backup - > b.tgz` needs no volume).
func archive(op, dataDir, file string) (err error) {
	if dataDir == "" {
		return errors.New("GITLAB_DATA_DIR is required")
	}
	if op == "restore" {
		in := io.Reader(os.Stdin)
		if file != "-" {
			f, err := os.Open(file)
			if err != nil {
				return err
			}
			defer func() { _ = f.Close() }()
			in = f
		}
		return restore(dataDir, in)
	}
	out := io.Writer(os.Stdout)
	if file != "-" {
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, f.Close()) }()
		out = f
	}
	return backup(dataDir, out)
}
