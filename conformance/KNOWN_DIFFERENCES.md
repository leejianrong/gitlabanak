# Known differences from GitLab

Differences that are intended. Any other difference found against a real server is a bug in GitLabAnak (ADR-0003).

- **New projects start with a commit.** GitLabAnak creates the default branch with one empty-tree commit so the branch exists. A new empty project on real GitLab has no branch until the first file is added (ADR-0002). Run this suite against a real project that already has a default branch.
- **Unbuilt endpoints answer 501.** Anything outside the call table returns `501 {"message": "not implemented"}` and is listed in `/_admin/requests`. A real server would answer something else.
- **YAML syntax errors use the Go parser's wording**, not GitLab's, and the lint response has no `merged_yaml`. `include:remote`, `project`, `template` and `component` are skipped with a warning instead of fetched.
- **Pipelines are data only and are not persisted.** They live in memory, so a restart with `GITLAB_DATA_DIR` keeps repositories but drops pipelines. Job ids and pipeline ids come from counters, `created_at` is the commit time, and `GET ./pipelines/:id/jobs` adds a non-standard `needs` field. Job status is `pending` for first-stage jobs without `needs`, `manual` for manual jobs and `created` otherwise; nothing moves them.
- **Runner API is a stand-in.** Any non-empty runner token registers. Runner and job endpoints were checked against gitlab-runner 19.6.1 only, never against a real GitLab server. Traces, artifacts and job state are in memory; uploads over 10 MB are refused.
- **Commit statistics are not computed.** `GET ./commits/:sha` has no `stats` field, `status` or `last_pipeline`. Listing commits for an unknown `ref_name` returns an empty list (a guess, unverified). A file literally named `raw` inside a directory cannot be read through the files endpoint, because `/raw` is taken as the raw-content suffix.
- **Pushes are not size-limited by git config but by the request body limit** (10 MB).
- **Branch deletion is not implemented**, so the suite's cleanup of branches only works on a real server. GitLabAnak is reset between runs instead.

- **No token on a project route.** A real GitLab answers an anonymous request for a private project with `404 Project Not Found`; GitLabAnak answers `401 Unauthorized`. A wrong token gives 401 on both. Kept because git clients need the 401 challenge.
- **Verified against 19.7.0-pre, not 19.2.9-ee.** The only real server available was a 19.7.0-pre instance. The ten error rows and the job order matched it after the fixes in this change; re-run the suite on 19.2.9-ee if it becomes available.
- **Trace limit line is from memory of the docs, unverified.** A trace over `GITLAB_MAX_TRACE_BYTES` ends with "Job's log exceeded limit of N bytes." and a second line; a real server's exact text and whether it appears in the stored trace have not been checked.
