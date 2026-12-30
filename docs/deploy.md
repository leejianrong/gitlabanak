# Deploy GitLabAnak behind TLS

> **Read this first.** Run it with `GITLAB_MODE=service` (the compose file does). The default mode is a test double with one shared token that accepts any runner token, and is not safe to expose. Service mode has users, personal access tokens, groups and roles on every route and on git, runner registration tokens, job tokens limited to one project, rate limits and an audit log (`docs/PLAN-SERVICE.md`, S1).
>
> Not yet verified: this guide has not been run end to end (it was written on a machine without Docker), and service mode has been tested over HTTP in the Go tests but not with a real `git` client or `gitlab-runner`. The web UI has been driven in headless Chromium against the Go binary, not on a real host behind a proxy. The pinned image `0.5.0` predates service mode, so set `GITLABANAK_IMAGE` to an image built from `main` (or the next release, once one is cut). Treat it as a pre-release.

GitLabAnak speaks plain HTTP and leaves TLS to a reverse proxy. That keeps the binary small and lets the proxy renew certificates.

## With Caddy (recommended)

Caddy gets and renews a certificate for you. Needs a host name that points at the server, and ports 80 and 443 open.

```sh
cd examples/deploy
cat > .env <<EOF2
GITLABANAK_HOST=git.example.com
GITLAB_PRIVATE_TOKEN=$(openssl rand -hex 32)
EOF2
docker compose up -d
curl https://git.example.com/health
```

`/health` says the process is up; `/ready` also checks the database, so point a load balancer or orchestrator at `/ready`. `/metrics` is for Prometheus. It needs an admin token, which Prometheus sends as `authorization: {credentials: <token>}` (an `Authorization: Bearer` header).

`docker stop` sends SIGTERM, and GitLabAnak finishes running requests (up to `GITLAB_SHUTDOWN_TIMEOUT`, 30 seconds) before it exits; give the container a `stop_grace_period` at least that long.

Keep `.env` out of git and out of logs: it holds the token. The compose file publishes no port for GitLabAnak itself, so only Caddy can reach it.

## With nginx

Use `examples/deploy/nginx.conf`, edit the host name and certificate paths, and run GitLabAnak with `GITLAB_EXTERNAL_URL=https://git.example.com`. `client_max_body_size 0` and `proxy_request_buffering off` matter: without them a large push or artifact upload fails or is buffered to disk.

## First steps in service mode

`GITLAB_PRIVATE_TOKEN` becomes the first token of the built-in `root` administrator. Use it once to set things up, then revoke it:

```sh
H='PRIVATE-TOKEN: <the token from .env>'
# a user, and a token for them (shown once, stored only as a hash)
curl -H "$H" -d '{"username":"ana","password":"a long passphrase"}' https://git.example.com/api/v4/users
curl -H "$H" -d '{"name":"laptop","scopes":["api"]}' https://git.example.com/api/v4/users/2/personal_access_tokens
# a group, a member, and a registration token for runners
curl -H "$H" -d '{"path":"acme"}' https://git.example.com/api/v4/groups
curl -H "$H" -d '{"user_id":2,"access_level":30}' https://git.example.com/api/v4/groups/1/members
curl -H "$H" -X POST https://git.example.com/api/v4/groups/1/runners/reset_registration_token
```

Give `gitlab-runner register` that registration token; it receives a token of its own. Roles are 10 guest, 20 reporter, 30 developer, 40 maintainer, 50 owner; a group's members have that role on every project whose path starts with the group's path. Browsers sign in with `POST /api/v4/session` (`{"username","password"}`), which sets an HttpOnly, SameSite=Lax cookie (Secure when `GITLAB_EXTERNAL_URL` is https) valid for 24 hours and returns a `csrf_token` that the page sends back as `X-CSRF-Token` on every write. The cookie works for `/api/v4` calls only, not for git or as an API token; `DELETE /api/v4/session` ends it. Logins are limited to 10 a minute per address and each success is in the audit log. Admins read the audit log at `/api/v4/audit_events`. Create a second admin first (`"admin": true`) and revoke the bootstrap token with `DELETE /api/v4/personal_access_tokens/<id>` when you no longer need it. The audit log, users, tokens and groups live in `gitlabanak.db` under `GITLAB_DATA_DIR`.

## The web UI

In service mode the same address serves a web UI at `/`: sign in with a username and password, browse projects, files, commits, pipelines (with a live trace), merge requests, and your access tokens; administrators also get users, runner registration tokens and the audit log under `/admin`. It is a single-page app embedded in the binary, so there is nothing else to deploy. The published image includes it; a plain `go build` does not (`make build-ui`, or `go build -tags ui`, does; ADR-0008).

- It calls the same `/api/v4` API as every other client, and what a user may see or do is decided by the server, never by the page. The page hides buttons a role cannot use (retry, cancel and merge need developer, admin screens need an administrator), but a request made another way gets the same 403.
- The sign-in cookie is HttpOnly and SameSite=Lax, and every write carries a CSRF token. The page is served with `Content-Security-Policy: default-src 'self'`, so it loads nothing from other sites and has no inline script or style; `tools/webcsp.sh` fails the build if that stops being true.
- A new token or registration token is shown once, in the page, and is not stored there. Reload and it is gone.
- File contents, traces, titles and descriptions are rendered as text, never as HTML.
- Projects and groups: anyone can create a project in their own namespace (`username/name`, and they own it) or a group; creating a project in a group needs maintainer on it (`POST /api/v4/projects`, `namespace_id`). Group owners and project maintainers manage members under Groups and a project's Members page. A username and a group path share one namespace, so a group cannot be named like a user or the other way round (roles are inherited by path prefix, so a clash would hand a group's members someone's projects).
- SSH keys: users add public keys under Tokens and keys (or `POST /api/v4/user/keys`); an administrator can add one for a user (`POST /api/v4/users/:id/keys`). A key belongs to one user for the whole instance, RSA keys under 2048 bits and DSA keys are refused, and the key is shown with its SHA-256 fingerprint.
- Git over SSH is off until you set `GITLAB_SSH_ADDR` (service mode). Publish that port yourself, because Caddy and nginx here carry HTTP only (the compose file has the lines to uncomment); use an unprivileged port such as 2222, since the systemd unit and the container run without the right to bind a low one. Clients connect as the user `git` with a registered key: `git clone ssh://git@git.example.com:2222/group/project.git`. The host key is created at first start in the data directory and must be kept (and backed up with it), or every client sees a host-key-changed warning; its fingerprint is in the start-up log. Who may clone, push or push to a protected branch is the same decision as for HTTP, and each SSH command is in the audit log (method `SSH`). Limits: no shell (any other command is refused), no shallow clones (`--depth` over SSH fails; HTTP serves them), no protocol v2 (git falls back by itself), a client that sends nothing for two minutes is dropped, and connections are limited to 120 a minute per address. The project page still shows only the HTTPS clone command and the API has no `ssh_url_to_repo` yet.
- Protected branches: a project created through the API starts with its default branch protected (maintainers push, developers and maintainers merge, nobody force-pushes). Rules can be exact names or patterns such as `release/*`, are changed by maintainers on the project's Protected branches page or under `/api/v4/projects/:id/protected_branches`, and are enforced on `git push` (including deleting and force-pushing), the Files API, creating a branch and merging a merge request. Upgrading does not protect existing projects, including the bootstrap project (`GITLAB_DEFAULT_PROJECT_ID`); add a rule for each. The refusal texts are modelled on GitLab's and have not been checked against a real one.
- Not there yet: transferring or deleting projects, forks, editing files, comments and review on merge requests, a diff for a merge request as a whole (open its commits), search. Use the API for those.
- Keyboard: Tab reaches everything, the first stop is a "Skip to content" link, and every control has a visible focus ring.

## The one setting that matters

`GITLAB_EXTERNAL_URL` is the scheme and host your clients use, with no path (`https://git.example.com`). Without it GitLabAnak builds links and the clone URL it hands to runners as `http://` plus the `Host` header, so runners behind a TLS proxy would clone over plain HTTP.

## Data and backup

`GITLAB_DATA_DIR=/data` holds the repositories and, in service mode, the SQLite database (users, tokens, the project list, pipelines, merge requests, traces) and the artifact files. Back it up with the built-in command, which can run while the service is up: it takes a consistent snapshot of the database (`VACUUM INTO`) and copies the rest of the directory.

```sh
docker compose exec -T gitlabanak /gitlabanak backup - > gitlabanak-$(date +%F).tgz
```

Restore into an empty data directory, with the service stopped. `restore` refuses a directory that holds anything:

```sh
docker compose stop gitlabanak
docker run --rm -i -e GITLAB_DATA_DIR=/data -v gitlabanak_newdata:/data ghcr.io/leejianrong/gitlabanak:0.5.0 restore - < gitlabanak-2026-12-30.tgz
```

(`0.5.0` predates these commands; use an image that has them.) A backup that has never been restored is not a backup: restore it once into a scratch volume and start the service on it. Keep the archive off the machine, and treat it like the database: it holds password hashes and token hashes.

## Without containers: systemd

`examples/deploy/gitlabanak.service` runs the binary as its own user with the usual hardening (no new privileges, read-only system, private `/tmp`, a syscall allow list, only IP and Unix sockets). The state lives in `/var/lib/gitlabanak`, the token in `/etc/gitlabanak/env`, which only root can read. The comments at the top of the file give the install steps. The unit passes `systemd-analyze verify` (`make unitcheck`), and the binary ran under the same restrictions in a transient unit; the full unit itself has not been started on a real host.

Put the TLS proxy in front exactly as above, pointing at `127.0.0.1:8080`. `systemctl stop` sends SIGTERM and waits up to 40 seconds, longer than the 30-second shutdown grace.

## Upgrades

Take a backup first (`gitlabanak backup`, above), then replace the image tag or the binary and restart. Migrations run at start, each in one transaction, so a failed upgrade leaves the database as it was; the service refuses to start rather than guess.

**There is no downgrade.** Migrations only go forward, and an older build refuses a database from a newer one. To go back, stop the service, restore the backup taken before the upgrade into an empty directory, and start the old version on it. Anything written after the backup is lost, so on a busy server upgrade in a quiet moment.

For containers, pin the image tag in `.env` (`GITLABANAK_IMAGE=ghcr.io/leejianrong/gitlabanak:0.5.0`), change the tag and run `docker compose up -d`. Release notes are the only place format changes will be announced, so read them first.
