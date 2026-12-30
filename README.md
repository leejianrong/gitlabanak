# GitLabAnak

A small GitLab API stand-in backed by real git repositories. Point an application's integration tests at it instead of a full GitLab, with no network and a start time measured in milliseconds.

**Status:** the latest release is 0.5.0, and `main` has more than the list below says it did then. The roadmap is in [`docs/PLAN.md`](docs/PLAN.md). This project is not affiliated with GitLab Inc.

## What works today

- A web UI at `/` in service mode (`GITLAB_MODE=service`): sign in, browse projects, files, commits, pipelines with a live trace and merge requests, manage your tokens; administrators get users, runner tokens and the audit log. Part of the binary built with `make build-ui` and of the published image. See `docs/deploy.md`.
- `GET /health` (the process is up) and `GET /ready` (the database answers; 503 if not). Neither needs a token. `GET /metrics` is Prometheus text (requests and seconds by route and status, jobs by state, 429 count); it needs the token, and in service mode an admin's.
- Projects: `GET /api/v4/projects` and `GET /api/v4/projects/:id`, where `:id` is the number or the url-encoded path. Users: `GET /api/v4/user` and `GET /api/v4/users` (one fixed admin user).
- Repository files on any branch: read, create, update and delete, through `python-gitlab` or plain HTTP.
- Branches: create from a branch, tag or commit sha, and look one up. A new branch starts as a copy of its `ref`, and a commit on one branch leaves the others alone.
- `git clone http://x:<token>@localhost:8080/group/project.git`, then commit and push, including new branches and branch deletes. Any username works, the token is the password. Each project has a clone path: `group/project` for the default one, `group/project-<id>` or the `path` given to `POST /_admin/projects` for others. Commits made through the REST API show up on the next `git fetch` with the same ids.
- Tags (list, get, create, delete, on real git tags) and merge requests (create, get, list, update, close and reopen, and `PUT .../merge`, which writes a deterministic merge commit).
- Read endpoints: `GET .../repository/commits` (`ref_name`, `page`, `per_page`), `.../commits/:sha`, `.../repository/tree` (`path`, `ref`, `recursive`) and `.../files/:path/raw`.
- Every change is a real git commit. Commit ids are deterministic: the same requests in the same order give the same ids on a fresh server.
- Test helpers under `/_admin` (same token): `POST /_admin/reset`, `POST /_admin/projects` (`{"id": 101, "default_branch": "main"}`), `GET /_admin/requests` (what clients sent, token redacted), `GET /_admin/state` (branches, commits and files).
- Any other route answers `501 not implemented` and appears in the request log, so you can see what a client needs that is missing.

- CI lint: `POST /api/v4/projects/:id/ci/lint` (body `content`, optional `ref` for `include:local`), `GET /api/v4/projects/:id/ci/lint` (the repository's own `.gitlab-ci.yml`, `content_ref`) and `POST /api/v4/ci/lint`. Checks unknown job keys, missing `script`, undefined `stage`, `needs` on a missing job, bad `extends`, and `include:local` files that do not exist. `include:project` reads from another project the server holds, and `include:template` from `GITLAB_TEMPLATES_DIR`; `include:remote` is skipped with a warning.

- Pipelines as data: a push, REST commit or new branch with a `.gitlab-ci.yml` creates a pipeline (`GET .../pipelines`, `.../pipelines/:id`, `.../pipelines/:id/jobs`, `POST .../pipeline`). Jobs come out in stage order with `extends`, `default`, `parallel`, `workflow:rules` and simple `rules:if` / `only` / `except` applied, pipelines and jobs can be canceled and retried, and a file with errors gives a failed pipeline with `yaml_errors`. Jobs are run by a runner (next item).

- Running jobs: a real `gitlab-runner` registers, receives the pending jobs of a pipeline, clones the repository from GitLabAnak, streams a trace (`GET .../jobs/:id/trace`), uploads artifacts and reports success or failure. `services`, `cache` and shallow clones (`GIT_DEPTH`) are passed through. The pipeline status follows its jobs, and a failure skips later stages. See [Try a pipeline locally](docs/try-a-pipeline.md), which uses [`examples/compose`](examples/compose/compose.yaml). See [`docs/SLICES.md`](docs/SLICES.md) for the order.

## Lint a pipeline file

No server needed:

```sh
gitlabanak lint .gitlab-ci.yml            # prints findings, exits 1 if any, prints OK and exits 0 otherwise
gitlabanak lint --json .gitlab-ci.yml     # the same findings as the REST response
gitlabanak backup backup.tgz       # service mode: snapshot GITLAB_DATA_DIR (database and repositories); "-" is stdout
gitlabanak restore backup.tgz      # unpack into an empty GITLAB_DATA_DIR; "-" is stdin
docker run --rm -v "$PWD:/w" ghcr.io/leejianrong/gitlabanak:0.5.0 lint /w/.gitlab-ci.yml
```

`include:local` paths resolve against the file's directory, or `--root`. The messages follow GitLab's wording but are not yet verified against a real server, so treat a clean result as "no obvious mistakes", not as a guarantee GitLab accepts the file.

## Run it

```sh
make build
GITLAB_PRIVATE_TOKEN=secret bin/gitlabanak        # listens on :8080
```

| Variable | Default | |
|---|---|---|
| `GITLAB_PRIVATE_TOKEN` | required | Sent by clients as `PRIVATE-TOKEN` (or `Authorization: Bearer`) |
| `GITLAB_DEFAULT_PROJECT_ID` | `100` | The one project that exists at start |
| `GITLAB_DEFAULT_PROJECT_PATH` | `group/project` | Clone path of the default project |
| `GITLAB_DEFAULT_BRANCH` | `main` | |
| `GITLAB_DATA_DIR` | unset | If set, projects are kept as bare git repositories under `<dir>/projects/`, and pipelines, jobs, traces and artifacts under `<dir>/state/`, and all are reopened at start. A job that was running at shutdown comes back failed. In service mode the project list, pipelines, merge requests and traces are rows in the SQLite database instead, and only repositories (`projects/`) and artifact bytes (`artifacts/`) are files. Unset means memory only, nothing written to disk |
| `GITLAB_MODE` | `double` | `double` is the test double. `service` keeps state in SQLite at `<GITLAB_DATA_DIR>/gitlabanak.db` and needs `GITLAB_DATA_DIR`; see docs/PLAN-SERVICE.md |
| `GITLAB_RATE_PER_TOKEN`, `GITLAB_RATE_PER_IP` | `600`, `3000` in service mode; `0` (no limit) in the double | Requests a minute for each token and each client address. Over the limit is 429 with `Retry-After`. Behind a proxy (`GITLAB_EXTERNAL_URL` set) the address is the last entry of `X-Forwarded-For` |
| `GITLAB_SSH_ADDR` | unset | Service mode only. If set (for example `:2222`), also serve git over SSH there. Clone with `ssh://git@host:2222/group/project.git`; users add their public keys under Tokens and keys. The host key is kept in `<GITLAB_DATA_DIR>/ssh_host_ed25519_key` (made on first start, mode 0600). See docs/deploy.md |
| `GITLAB_SHUTDOWN_TIMEOUT` | `30s` | On SIGTERM or SIGINT the server stops accepting, lets running requests (a push in flight) finish for up to this long, then closes the database |
| `GITLAB_TEMPLATES_DIR` | unset | A directory of CI templates for `include:template` (`Jobs/Build.gitlab-ci.yml` is read from `<dir>/Jobs/Build.gitlab-ci.yml`). Unset means `include:template` is skipped with a lint warning. GitLabAnak ships no templates; see docs/try-a-pipeline.md |
| `GITLAB_EXTERNAL_URL` | unset | The scheme and host clients reach the server on when it sits behind a TLS proxy, such as `https://git.example.com` (no path). Used in every `web_url`, pagination link and the clone URL given to runners. Unset, they use `http://` and the `Host` header. |
| `GITLAB_MAX_ARTIFACT_BYTES`, `GITLAB_MAX_TRACE_BYTES` | 104857600 | Per-job limits. An artifact over the limit gets 413. A trace over it is cut off with GitLab's "Job's log exceeded limit" line and the job carries on |
| `LISTEN_ADDR` | `:8080` | |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

```python
import gitlab
gl = gitlab.Gitlab("http://localhost:8080", private_token="secret")
project = gl.projects.get(100)
project.files.create({"file_path": "a/b.txt", "branch": "main", "content": "hi\n", "commit_message": "add"})
print(project.files.get(file_path="a/b.txt", ref="main").decode())
```

`make demo` runs a longer version of this against the built binary.

```sh
docker run --rm -p 8080:8080 -e GITLAB_PRIVATE_TOKEN=secret ghcr.io/leejianrong/gitlabanak:0.5.0
```

Then clone, change and push:

```sh
git clone http://x:secret@localhost:8080/group/project.git && cd project
git checkout -b feature && echo hi > f.txt && git add f.txt && git commit -m add
git push origin feature     # now GET /api/v4/projects/100/repository/files/f.txt?ref=feature works
```

### Using it from your own tests

Pin the image tag, not `latest`, so a new release never changes your results unannounced. Start the container before the tests and point `python-gitlab` at it (or in CI, run it as a service container). `examples/consumer/test_consumer.py` is a runnable example; `make consumer IMAGE=ghcr.io/leejianrong/gitlabanak:0.5.0` runs it against the published image. Call `POST /_admin/reset` between tests to start clean.

To run it on a server behind TLS, see [`docs/deploy.md`](docs/deploy.md) (read its warning first).

In the container (non-root, so a new volume at `/data` is writable), keep data across restarts with `-e GITLAB_DATA_DIR=/data -v gitlabanak-data:/data`.

## Develop

`make` lists the targets. `make web` builds the UI (needs Node; it also checks the page against the Content-Security-Policy and the size budget) and `make build-ui` embeds it in the binary; the plain `go build` has no UI (ADR-0008). `make ci` runs what CI runs: format, vet, lint, tidy check, tests with the race detector, and cross-compiles. Requires Go 1.26.12 or newer. See [`CLAUDE.md`](CLAUDE.md) for conventions and [`docs/adr/`](docs/adr/) for the decisions behind the design.

The 10 error responses and the pipeline job order were checked against a real GitLab (version 19.7.0-pre, since no 19.2.9-ee server was available), and the conformance suite in `conformance/` (`make conformance`) runs `python-gitlab` against the server (ADR-0003). Lint and pipeline messages are still unverified, and one difference is listed in [`KNOWN_DIFFERENCES.md`](conformance/KNOWN_DIFFERENCES.md).

## Licence

Apache-2.0. See [`LICENSE`](LICENSE). The implementation is written from public documentation and observed behaviour, with no GitLab source code (ADR-0004).
