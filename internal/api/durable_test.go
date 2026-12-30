package api

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/leejianrong/gitlabanak/internal/db"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
	"github.com/leejianrong/gitlabanak/internal/state"
)

// backend makes the state store for dir; the restart tests run against each one.
type backend func(t *testing.T, dir string) state.Store

func eachBackend(t *testing.T, run func(*testing.T, backend)) {
	t.Helper()
	for name, mk := range map[string]backend{
		"files": func(_ *testing.T, dir string) state.Store { return state.Files(filepath.Join(dir, "state")) },
		"sql": func(t *testing.T, dir string) state.Store {
			d, err := db.Open(filepath.Join(dir, "x.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = d.Close() })
			return state.NewSQL(d, filepath.Join(dir, "artifacts"))
		},
	} {
		t.Run(name, func(t *testing.T) { run(t, mk) })
	}
}

// diskServer starts a server whose repository and pipeline state live under dir, so a second
// call with the same dir is a restart.
func diskServer(t *testing.T, dir string, mk backend) (*httptest.Server, *gitstore.Store) {
	t.Helper()
	var st *gitstore.Store
	h, err := New(Config{
		Token:   token,
		Default: ProjectSpec{ID: 100, Path: "group/project", DefaultBranch: "main"},
		State:   mk(t, dir),
		NewStore: func(_ int, branch string) (*gitstore.Store, error) {
			var err error
			st, err = gitstore.Open(filepath.Join(dir, "repo"), branch)
			return st, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, st
}

func upload(t *testing.T, base string, job map[string]any, data string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "artifacts.zip")
	_, _ = fw.Write([]byte(data))
	_ = mw.Close()
	hdr := map[string]string{"JOB-TOKEN": job["token"].(string), "Content-Type": mw.FormDataContentType()}
	if resp, b := runnerCall(t, "POST", fmt.Sprintf("%s/api/v4/jobs/%v/artifacts", base, job["id"]), hdr, buf.Bytes()); resp.StatusCode != 201 {
		t.Fatalf("upload: %d %s", resp.StatusCode, b)
	}
}

func appendTrace(t *testing.T, base string, job map[string]any, rng, text string) {
	t.Helper()
	hdr := map[string]string{"JOB-TOKEN": job["token"].(string), "Content-Range": rng}
	if resp, _ := runnerCall(t, "PATCH", fmt.Sprintf("%s/api/v4/jobs/%v/trace", base, job["id"]), hdr, []byte(text)); resp.StatusCode != 202 {
		t.Fatalf("trace %s: %d", rng, resp.StatusCode)
	}
}

func TestPipelinesTracesAndArtifactsSurviveARestart(t *testing.T) {
	eachBackend(t, testPipelinesTracesAndArtifactsSurviveARestart)
}

func testPipelinesTracesAndArtifactsSurviveARestart(t *testing.T, mk backend) {
	dir := t.TempDir()
	srv, st := diskServer(t, dir, mk)
	commitFile(t, st, "main", ".gitlab-ci.yml", "stages: [a, b, c]\nbuild:\n  stage: a\n  script: [x]\nmid:\n  stage: b\n  script: [x]\nlast:\n  stage: c\n  script: [x]\n")
	pid := pipelineList(t, srv.URL, "")[0]["id"]

	build := poll(t, srv.URL, "glrt-a")
	appendTrace(t, srv.URL, build, "0-5", "hello")
	upload(t, srv.URL, build, "PK-bytes")
	report(t, srv.URL, build, "success")
	mid := poll(t, srv.URL, "glrt-a") // running when the server stops
	before := jobStatuses(t, srv.URL, pid)
	srv.Close()

	srv2, _ := diskServer(t, dir, mk)
	got := pipelineList(t, srv2.URL, "")
	if len(got) != 1 || got[0]["id"] != pid {
		t.Fatalf("pipelines after restart: %v", got)
	}
	want := map[string]string{"build": "success", "mid": "failed", "last": "skipped"}
	if before["build"] != "success" || before["mid"] != "running" || !reflect.DeepEqual(jobStatuses(t, srv2.URL, pid), want) {
		t.Fatalf("before %v, after %v, want %v", before, jobStatuses(t, srv2.URL, pid), want)
	}
	if got := pipelineStatus(t, srv2.URL, pid); got != "failed" {
		t.Errorf("pipeline after restart: %s", got)
	}
	_, _, trace := fetch(t, fmt.Sprintf("%s/api/v4/projects/100/jobs/%v/trace", srv2.URL, build["id"]))
	if string(trace) != "hello" {
		t.Errorf("trace after restart: %q", trace)
	}
	// the runner carries on appending where it left off
	appendTrace(t, srv2.URL, build, "5-11", " world")
	_, _, trace = fetch(t, fmt.Sprintf("%s/api/v4/projects/100/jobs/%v/trace", srv2.URL, build["id"]))
	if string(trace) != "hello world" {
		t.Errorf("trace after append: %q", trace)
	}
	resp, b := runnerCall(t, "GET", fmt.Sprintf("%s/api/v4/jobs/%v/artifacts", srv2.URL, build["id"]), map[string]string{"JOB-TOKEN": build["token"].(string)}, nil)
	if resp.StatusCode != 200 || string(b) != "PK-bytes" {
		t.Errorf("artifact after restart: %d %q", resp.StatusCode, b)
	}
	if code := report(t, srv2.URL, mid, "success"); code != 403 {
		t.Errorf("a job failed by the restart must refuse a late report: %d", code)
	}
}

func TestPendingJobsAreStillClaimableAndIdsKeepCountingAfterARestart(t *testing.T) {
	eachBackend(t, testPendingJobsAreStillClaimableAndIdsKeepCountingAfterARestart)
}

func testPendingJobsAreStillClaimableAndIdsKeepCountingAfterARestart(t *testing.T, mk backend) {
	dir := t.TempDir()
	srv, st := diskServer(t, dir, mk)
	commitFile(t, st, "main", ".gitlab-ci.yml", "one:\n  script: [x]\n")
	first := pipelineList(t, srv.URL, "")[0]["id"]
	srv.Close()

	srv2, st2 := diskServer(t, dir, mk)
	if job := poll(t, srv2.URL, "glrt-a"); job == nil || job["job_info"].(map[string]any)["name"] != "one" {
		t.Fatalf("pending job after restart: %v", job)
	}
	commitFile(t, st2, "main", "f", "x")
	ps := pipelineList(t, srv2.URL, "")
	if len(ps) != 2 || ps[0]["id"] == first || ps[0]["iid"] != float64(2) {
		t.Fatalf("new pipeline after restart: %v", ps)
	}
}

func TestResetRemovesStoredPipelines(t *testing.T) { eachBackend(t, testResetRemovesStoredPipelines) }

func testResetRemovesStoredPipelines(t *testing.T, mk backend) {
	dir := t.TempDir()
	srv, st := diskServer(t, dir, mk)
	commitFile(t, st, "main", ".gitlab-ci.yml", "one:\n  script: [x]\n")
	if code, _ := do(t, "POST", srv.URL+"/_admin/reset", auth, ""); code != 204 {
		t.Fatalf("reset: %d", code)
	}
	srv.Close()
	srv2, _ := diskServer(t, dir, mk)
	if got := pipelineList(t, srv2.URL, ""); len(got) != 0 {
		t.Fatalf("pipelines after reset and restart: %v", got)
	}
}

func cappedServer(t *testing.T, artifact, trace int64) (*httptest.Server, *gitstore.Store) {
	t.Helper()
	var st *gitstore.Store
	h, err := New(Config{
		Token:            token,
		Default:          ProjectSpec{ID: 100, Path: "group/project", DefaultBranch: "main"},
		MaxArtifactBytes: artifact,
		MaxTraceBytes:    trace,
		NewStore: func(_ int, branch string) (*gitstore.Store, error) {
			var err error
			st, err = gitstore.New(branch)
			return st, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, st
}

func TestATraceOverItsLimitIsCutOffWithGitLabsLineAndTheRunnerKeepsGoing(t *testing.T) {
	srv, st := cappedServer(t, 0, 10)
	commitFile(t, st, "main", ".gitlab-ci.yml", "a:\n  script: [x]\n")
	job := poll(t, srv.URL, "glrt-a")
	url := fmt.Sprintf("%s/api/v4/jobs/%v/trace", srv.URL, job["id"])
	patch := func(rng, text string) reply {
		resp, _ := runnerCall(t, "PATCH", url, map[string]string{"JOB-TOKEN": job["token"].(string), "Content-Range": rng}, []byte(text))
		return resp
	}
	if resp := patch("0-6", "123456"); resp.StatusCode != 202 || resp.Header.Get("Range") != "0-6" {
		t.Fatalf("under the limit: %d %v", resp.StatusCode, resp.Header)
	}
	if resp := patch("6-14", "78901234"); resp.StatusCode != 202 || resp.Header.Get("Range") != "0-14" {
		t.Fatalf("crossing the limit: %d %v", resp.StatusCode, resp.Header)
	}
	if resp := patch("14-20", "567890"); resp.StatusCode != 202 || resp.Header.Get("Range") != "0-20" {
		t.Fatalf("after the limit the runner's offsets must keep being acknowledged: %d %v", resp.StatusCode, resp.Header)
	}
	_, _, body := fetch(t, fmt.Sprintf("%s/api/v4/projects/100/jobs/%v/trace", srv.URL, job["id"]))
	want := "1234567890\nJob's log exceeded limit of 10 bytes.\nJob execution will continue but no more output will be collected.\n"
	if string(body) != want {
		t.Fatalf("trace %q, want %q", body, want)
	}
}

func TestAnArtifactOverItsLimitGets413AndIsNotKept(t *testing.T) {
	srv, st := cappedServer(t, 8, 0)
	commitFile(t, st, "main", ".gitlab-ci.yml", "a:\n  script: [x]\n  artifacts: {paths: [o]}\n")
	job := poll(t, srv.URL, "glrt-a")
	post := func(data string) int {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "artifacts.zip")
		_, _ = fw.Write([]byte(data))
		_ = mw.Close()
		hdr := map[string]string{"JOB-TOKEN": job["token"].(string), "Content-Type": mw.FormDataContentType()}
		resp, _ := runnerCall(t, "POST", fmt.Sprintf("%s/api/v4/jobs/%v/artifacts", srv.URL, job["id"]), hdr, buf.Bytes())
		return resp.StatusCode
	}
	if code := post("123456789"); code != 413 {
		t.Fatalf("over the limit: %d", code)
	}
	if code, _, _ := fetch(t, fmt.Sprintf("%s/api/v4/projects/100/jobs/%v/artifacts", srv.URL, job["id"])); code != 404 {
		t.Fatalf("a refused artifact must not be stored: %d", code)
	}
	if code := post("12345678"); code != 201 {
		t.Fatalf("at the limit: %d", code)
	}
}
