# Deploy GitLabAnak behind TLS

> **Read this first.** Run it with `GITLAB_MODE=service` (the compose file does). The default mode is a test double with one shared token that accepts any runner token, and is not safe to expose. Service mode has users, personal access tokens, groups and roles on every route and on git, runner registration tokens, job tokens limited to one project, rate limits and an audit log (`docs/PLAN-SERVICE.md`, S1).
>
> Not yet verified: this guide has not been run end to end (it was written on a machine without Docker), and service mode has been tested over HTTP in the Go tests but not with a real `git` client or `gitlab-runner`. There is no web UI yet. The pinned image `0.5.0` predates service mode, so set `GITLABANAK_IMAGE` to an image built from `main` (or the next release, once one is cut). Treat it as a pre-release.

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

Give `gitlab-runner register` that registration token; it receives a token of its own. Roles are 10 guest, 20 reporter, 30 developer, 40 maintainer, 50 owner; a group's members have that role on every project whose path starts with the group's path. Admins read the audit log at `/api/v4/audit_events`. Create a second admin first (`"admin": true`) and revoke the bootstrap token with `DELETE /api/v4/personal_access_tokens/<id>` when you no longer need it. The audit log, users, tokens and groups live in `gitlabanak.db` under `GITLAB_DATA_DIR`.

## The one setting that matters

`GITLAB_EXTERNAL_URL` is the scheme and host your clients use, with no path (`https://git.example.com`). Without it GitLabAnak builds links and the clone URL it hands to runners as `http://` plus the `Host` header, so runners behind a TLS proxy would clone over plain HTTP.

## Data and backup

`GITLAB_DATA_DIR=/data` holds the repositories, the pipeline state and, in service mode, the SQLite database. Back it up with the built-in command, which can run while the service is up: it takes a consistent snapshot of the database (`VACUUM INTO`) and copies the rest of the directory.

```sh
docker compose exec -T gitlabanak /gitlabanak backup - > gitlabanak-$(date +%F).tgz
```

Restore into an empty data directory, with the service stopped. `restore` refuses a directory that holds anything:

```sh
docker compose stop gitlabanak
docker run --rm -i -e GITLAB_DATA_DIR=/data -v gitlabanak_newdata:/data ghcr.io/leejianrong/gitlabanak:0.5.0 restore - < gitlabanak-2026-12-30.tgz
```

(`0.5.0` predates these commands; use an image that has them.) A backup that has never been restored is not a backup: restore it once into a scratch volume and start the service on it. Keep the archive off the machine, and treat it like the database: it holds password hashes and token hashes.

## Upgrades

Pin the image tag in `.env` (`GITLABANAK_IMAGE=ghcr.io/leejianrong/gitlabanak:0.5.0`), take a backup, change the tag, `docker compose up -d`. Release notes are the only place format changes will be announced, so read them first.
