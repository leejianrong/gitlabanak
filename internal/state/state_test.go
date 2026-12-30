package state

import (
	"path/filepath"
	"testing"

	"github.com/leejianrong/gitlabanak/internal/db"
)

// Both stores keep to the same contract; the API's restart tests rely on it.
func TestStoresKeepTheSameContract(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	sq := NewSQL(d, filepath.Join(t.TempDir(), "artifacts"))
	for name, s := range map[string]Store{"files": Files(filepath.Join(t.TempDir(), "state")), "sql": sq} {
		t.Run(name, func(t *testing.T) {
			if b, err := s.LoadSnapshot("pipelines", 1); b != nil || err != nil {
				t.Fatalf("nothing saved yet: %q %v", b, err)
			}
			for _, v := range []string{"one", "two"} {
				if err := s.SaveSnapshot("pipelines", 1, []byte(v)); err != nil {
					t.Fatal(err)
				}
			}
			if b, _ := s.LoadSnapshot("pipelines", 1); string(b) != "two" {
				t.Errorf("a snapshot is replaced whole: %q", b)
			}
			if b, _ := s.LoadSnapshot("merge_requests", 1); b != nil {
				t.Errorf("kinds are separate: %q", b)
			}
			for _, v := range []string{"he", "llo"} {
				if err := s.AppendTrace(5, []byte(v)); err != nil {
					t.Fatal(err)
				}
			}
			if b, _ := s.Trace(5); string(b) != "hello" {
				t.Errorf("trace: %q", b)
			}
			if b, _ := s.Artifact(5); b != nil {
				t.Errorf("an artifact never saved: %q", b)
			}
			if err := s.SaveArtifact(5, []byte("PK")); err != nil {
				t.Fatal(err)
			}
			if b, _ := s.Artifact(5); string(b) != "PK" {
				t.Errorf("artifact: %q", b)
			}
			if err := s.Wipe(); err != nil {
				t.Fatal(err)
			}
			for what, b := range map[string][]byte{"snapshot": must(s.LoadSnapshot("pipelines", 1)), "trace": must(s.Trace(5)), "artifact": must(s.Artifact(5))} {
				if b != nil {
					t.Errorf("%s survived a wipe: %q", what, b)
				}
			}
		})
	}
}

func TestWipeForgetsTheProjectRegistry(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	s := NewSQL(d, t.TempDir())
	if err := s.SaveProject(7, "acme/tools"); err != nil {
		t.Fatal(err)
	}
	if p, ok := s.ProjectPath(7); !ok || p != "acme/tools" {
		t.Fatalf("saved path: %q %v", p, ok)
	}
	if err := s.Wipe(); err != nil {
		t.Fatal(err)
	}
	if p, ok := s.ProjectPath(7); ok {
		t.Fatalf("path survived a wipe: %q", p)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
