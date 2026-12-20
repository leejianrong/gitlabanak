# Try a pipeline locally

Push a `.gitlab-ci.yml` to GitLabAnak and watch a real `gitlab-runner` run it, with no GitLab account and nothing leaving your machine. You need Docker and `git`.

## Start GitLabAnak and a runner

```sh
cd examples/compose
docker compose up -d
```

This starts GitLabAnak on port 8080 (change it with `GITLABANAK_PORT`), registers a runner with the Docker executor, and starts it. The token is `secret` unless you set `GITLAB_PRIVATE_TOKEN`. The runner reaches GitLabAnak at `http://gitlabanak:8080` and starts job containers through your Docker socket.

## Push a pipeline

```sh
git clone http://x:secret@localhost:8080/group/project.git
cd project
cat > .gitlab-ci.yml <<'YML'
stages: [build, test]

build:
  stage: build
  image: alpine:3
  script:
    - echo "hello from the build job"

test:
  stage: test
  image: alpine:3
  script:
    - echo "hello from the test job"
YML
git add .gitlab-ci.yml
git commit -m "add pipeline"
git push origin HEAD:main
```

## Watch it

```sh
curl -s -H 'PRIVATE-TOKEN: secret' localhost:8080/api/v4/projects/100/pipelines/1     # status: pending, running, then success
curl -s -H 'PRIVATE-TOKEN: secret' localhost:8080/api/v4/projects/100/pipelines/1/jobs
curl -s -H 'PRIVATE-TOKEN: secret' localhost:8080/api/v4/projects/100/jobs/2/trace      # what the test job printed
```

The first run pulls `alpine:3` and the runner helper image, so give it a minute. After that a two-job pipeline takes a few seconds.

## What runs and what does not

- `script`, `before_script`, `after_script`, `image`, `variables`, `artifacts` (passed to later stages), `needs`, `extends`, `default`, `allow_failure`, and simple `rules:if` / `only` / `except` are honoured.
- Tags: create one over REST (`POST .../repository/tags`) or push one, and a pipeline starts with `CI_COMMIT_TAG` set and the tag flag on. Annotated tags need a `message`. The tag error texts are unverified (ADR-0003).
- `variables:` at the top and in a job: the job's wins, and both reach `rules:if` and the runner. `$VAR`, `${VAR}` and `$$` expand inside values, and a name that is not set expands to empty. Predefined variables take precedence in `rules:if`.
- `workflow:rules` decide whether a push creates a pipeline at all (`when: never`, or no matching rule, means none; the API answers 400 "Pipeline filtered out by workflow rules."). A matching rule's `variables:` reach the jobs, and `workflow:name` shows as `name` on the pipeline.
- Merge requests: `PUT .../merge_requests/:iid/merge` writes a real merge commit on the target branch (same id on every fresh run) and a `state_event` of `close` or `reopen` on update changes the state. Files are merged whole, so a file changed on both sides is a 406 `Branch cannot be merged`.
- `parallel: N` makes jobs named `name 1/N` to `name N/N`; `parallel:matrix` makes one job per combination, named `name: [value, value]` in the order the variables are declared. Each gets `CI_NODE_INDEX`, `CI_NODE_TOTAL` and its matrix variables, and a `needs` or `dependencies` entry naming the job means all of its copies.
- `services:` (names, or maps with `alias`, `entrypoint` and `command`, also from `default:`) is passed to the runner, which starts them next to the job.
- `cache:` (one block or a list, also from `default:`) is passed to the runner with `key` (variables expanded), `paths`, `untracked`, `policy` and `when`; the runner keeps the cache itself, so two jobs with the same key share it on one runner. A `key:files` key is not hashed: it becomes `default` (with its `prefix`).
- Artifacts a job receives: with `dependencies:` only the named jobs (an empty list means none), otherwise the jobs in `needs:` except those marked `artifacts: false`, otherwise every earlier stage.
- `include:project` reads `file` (one or a list) at `ref` (default: that project's default branch) from another project this server holds, in lint and in pipelines. `include:remote` is skipped with a warning; `template` and `component` still are.
- Control: `POST .../pipelines/:id/cancel` cancels every job that has not finished (status `canceled`). `POST .../pipelines/:id/retry` and `POST .../jobs/:id/retry` add new jobs for the failed, canceled and skipped ones and keep the old jobs out of the pipeline's status; `?include_retried=true` lists them.
- Shallow clones work (`git clone --depth`, `--deepen`, `--unshallow`), and a job's `GIT_DEPTH` is passed to the runner as the clone depth (ADR-0006). `deepen-since` and `deepen-not` are not supported.
- `include:template: Jobs/Build.gitlab-ci.yml` reads that file from `GITLAB_TEMPLATES_DIR`. With the variable unset the include is skipped with a warning; with it set, a missing template is a lint error. Nothing is bundled (the templates are GitLab's, ADR-0004). To fill the directory, copy `lib/gitlab/ci/templates/` from a GitLab install you are licensed to use (on an Omnibus package that is under `/opt/gitlab/embedded/service/gitlab-rails/`) and mount it, for example `-v ./templates:/templates:ro -e GITLAB_TEMPLATES_DIR=/templates`.
- A failing job fails the pipeline and skips the later stages. A job with `needs` starts as soon as the jobs it needs are done.
- Not supported: `trigger`, merge request pipelines, `when: on_failure` / `always` ordering, retries, environments. Jobs marked `when: manual` stay `manual`.
- Pipelines, traces and artifacts are held in memory. Restarting GitLabAnak forgets them (the repositories survive when `GITLAB_DATA_DIR` is set).
- GitLabAnak never runs scripts. The runner does, so what a job can reach is what your runner configuration allows.

## Runner versions

CI registers the real gitlab-runner against the image (`make runnercheck`) at `latest`, v19.6.2, v18.9.0 and v17.9.3. Those are the versions we claim to support; a version that fails there is a fix or is listed here.

## Predefined variables

`rules:if` and the runner see the same set. Pipeline: `CI_PIPELINE_SOURCE` (`push` or `api`), `CI_PIPELINE_ID`, `CI_PIPELINE_IID`. Commit: `CI_COMMIT_SHA`, `CI_COMMIT_SHORT_SHA`, `CI_COMMIT_BEFORE_SHA` (always zeros), `CI_COMMIT_REF_NAME`, `CI_COMMIT_REF_SLUG`, `CI_COMMIT_BRANCH` (branches) or `CI_COMMIT_TAG` (tags), `CI_COMMIT_TITLE`, `CI_COMMIT_MESSAGE`, `CI_COMMIT_AUTHOR`, `CI_COMMIT_TIMESTAMP`. Project: `CI_PROJECT_ID`, `CI_PROJECT_PATH`, `CI_PROJECT_NAME`, `CI_PROJECT_NAMESPACE`, `CI_DEFAULT_BRANCH`. Job (runner only): `CI_JOB_ID`, `CI_JOB_NAME`, `CI_JOB_STAGE`, `CI_JOB_TOKEN`, `CI_JOB_STATUS`, `CI_REPOSITORY_URL`, `CI_SERVER_URL`, `CI_API_V4_URL`. Also `GITLAB_CI` and `CI_SERVER`. Anything else expands to empty.

To check only syntax, skip all of this and run `gitlabanak lint .gitlab-ci.yml` (see the README).

## Clean up

```sh
docker compose down -v
```
