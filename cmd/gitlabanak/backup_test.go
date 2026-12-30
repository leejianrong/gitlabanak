package main

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A restore on a fresh directory gives the same users and the same commit ids, even though the
// backup was taken while the server was running.
func TestBackupAndRestoreGiveTheSameUsersAndCommits(t *testing.T) {
	src := t.TempDir()
	base, _ := serverProcess(t, src)
	api := base + "/api/v4"
	for _, c := range [][3]string{
		{"POST", "/users", `{"username":"ana","password":"a long passphrase"}`},
		{"POST", "/projects/100/repository/files/a.txt", `{"branch":"main","commit_message":"add a","content":"hello"}`},
	} {
		if code, out := call(t, c[0], api+c[1], c[2]); code != 201 {
			t.Fatalf("%s %s = %d %s", c[0], c[1], code, out)
		}
	}
	_, commit := call(t, "GET", api+"/projects/100/repository/commits/main", "")
	var want struct{ ID string }
	if err := json.Unmarshal([]byte(commit), &want); err != nil || want.ID == "" {
		t.Fatalf("no commit id in %q", commit)
	}

	file := filepath.Join(t.TempDir(), "b.tgz")
	if err := archive("backup", src, file); err != nil { // the server is still running
		t.Fatal(err)
	}
	if err := archive("backup", src, file); err == nil {
		t.Error("a backup overwrote an existing file")
	}

	dst := filepath.Join(t.TempDir(), "restored")
	if err := archive("restore", dst, file); err != nil {
		t.Fatal(err)
	}
	if err := archive("restore", dst, file); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("restore into a non-empty directory: %v", err)
	}
	base, _ = serverProcess(t, dst)
	api = base + "/api/v4"
	if _, out := call(t, "GET", api+"/users?username=ana", ""); !strings.Contains(out, `"ana"`) {
		t.Errorf("the user is missing after a restore: %s", out)
	}
	if _, out := call(t, "GET", api+"/projects/100/repository/commits/main", ""); !strings.Contains(out, want.ID) {
		t.Errorf("commit %s is missing after a restore: %s", want.ID, out)
	}
}

func TestRestoreRefusesPathsOutsideTheDataDirectory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "evil.tgz")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "../escaped", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("x"))
	for _, c := range []io.Closer{tw, gz, f} {
		_ = c.Close()
	}
	parent := t.TempDir()
	if err := archive("restore", filepath.Join(parent, "data"), file); err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("restore: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "escaped")); err == nil {
		t.Fatal("a file was written outside the data directory")
	}
}
