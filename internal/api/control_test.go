package api

import (
	"fmt"
	"net/http"
	"testing"
)

func jobsOf(t *testing.T, base string, pid any, query string) map[string]map[string]any {
	t.Helper()
	_, jobs := list(t, fmt.Sprintf("%s/api/v4/projects/100/pipelines/%v/jobs%s", base, pid, query))
	out := map[string]map[string]any{}
	for _, j := range jobs {
		out[j["name"].(string)] = j
	}
	return out
}

func TestCancelAPipelineCancelsWhatHasNotFinished(t *testing.T) {
	srv, st := fileServer(t)
	commitFile(t, st, "main", ".gitlab-ci.yml", threeStageCI)
	pid := pipelineList(t, srv.URL, "")[0]["id"]
	running := poll(t, srv.URL, "glrt-a") // compile runs, the rest wait

	code, out := do(t, http.MethodPost, fmt.Sprintf("%s/api/v4/projects/100/pipelines/%v/cancel", srv.URL, pid), auth, "")
	if code != 200 || out["status"] != "canceled" {
		t.Fatalf("cancel: %d %v", code, out)
	}
	for name, j := range jobsOf(t, srv.URL, pid, "") {
		if j["status"] != "canceled" {
			t.Errorf("%s is %v", name, j["status"])
		}
	}
	if code := report(t, srv.URL, running, "success"); code != 403 {
		t.Errorf("a runner reporting on a canceled job: %d", code)
	}
	if poll(t, srv.URL, "glrt-a") != nil {
		t.Error("a canceled job was handed out")
	}
	if pipelineStatus(t, srv.URL, pid) != "canceled" {
		t.Error("the pipeline came back to life")
	}
}

func TestRetryAFailedPipelineRequeuesTheFailedJobsAndWhatWaitedOnThem(t *testing.T) {
	srv, st := fileServer(t)
	commitFile(t, st, "main", ".gitlab-ci.yml", threeStageCI)
	pid := pipelineList(t, srv.URL, "")[0]["id"]
	first := poll(t, srv.URL, "glrt-a")
	report(t, srv.URL, first, "failed")
	if s := pipelineStatus(t, srv.URL, pid); s != "failed" {
		t.Fatalf("setup: %s", s)
	}
	failedID := first["id"]

	base := fmt.Sprintf("%s/api/v4/projects/100/pipelines/%v", srv.URL, pid)
	if code, _ := do(t, http.MethodPost, base+"/retry", auth, ""); code != 201 {
		t.Fatalf("retry: %d", code)
	}
	now := jobsOf(t, srv.URL, pid, "")
	if len(now) != 3 || now["compile"]["id"] == failedID || now["compile"]["status"] != "pending" || now["unit"]["status"] != "created" {
		t.Fatalf("after retry: %v", now)
	}
	if _, listed := list(t, base+"/jobs?include_retried=true"); len(listed) != 6 {
		t.Errorf("include_retried should show the replaced jobs too: %d", len(listed))
	}
	second := poll(t, srv.URL, "glrt-a")
	if second["id"] == failedID {
		t.Error("the old job was handed out again")
	}
	report(t, srv.URL, second, "success")
	if s := jobsOf(t, srv.URL, pid, "")["unit"]["status"]; s != "pending" {
		t.Errorf("unit after the retried compile passed: %v", s)
	}
	if code, _ := do(t, http.MethodPost, base+"/retry", auth, ""); code != 201 {
		t.Errorf("retrying a pipeline with nothing failed: %d", code)
	}
}

func TestCancelAndRetryASingleJob(t *testing.T) {
	srv, st := fileServer(t)
	commitFile(t, st, "main", ".gitlab-ci.yml", threeStageCI)
	pid := pipelineList(t, srv.URL, "")[0]["id"]
	jobURL := func(id any, verb string) string {
		return fmt.Sprintf("%s/api/v4/projects/100/jobs/%v/%s", srv.URL, id, verb)
	}
	compile := jobsOf(t, srv.URL, pid, "")["compile"]

	if code, _ := do(t, http.MethodPost, jobURL(compile["id"], "retry"), auth, ""); code != 403 {
		t.Errorf("retrying a pending job: %d", code)
	}
	code, c := do(t, http.MethodPost, jobURL(compile["id"], "cancel"), auth, "")
	if code != 201 || c["status"] != "canceled" {
		t.Fatalf("cancel: %d %v", code, c)
	}
	now := jobsOf(t, srv.URL, pid, "")
	if now["unit"]["status"] != "skipped" || pipelineStatus(t, srv.URL, pid) != "canceled" {
		t.Errorf("dependents of a canceled job: %v %s", now["unit"]["status"], pipelineStatus(t, srv.URL, pid))
	}
	code, again := do(t, http.MethodPost, jobURL(compile["id"], "retry"), auth, "")
	if code != 201 || again["id"] == compile["id"] || again["status"] != "pending" || again["name"] != "compile" {
		t.Fatalf("retry: %d %v", code, again)
	}
	if pipelineStatus(t, srv.URL, pid) != "pending" {
		t.Errorf("pipeline after a job retry: %s", pipelineStatus(t, srv.URL, pid))
	}
	if code, _ := do(t, http.MethodPost, jobURL(99999, "cancel"), auth, ""); code != 404 {
		t.Errorf("unknown job: %d", code)
	}
}
