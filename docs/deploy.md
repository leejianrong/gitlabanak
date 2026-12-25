# Deploy GitLabAnak behind TLS

> **Read this first.** Today GitLabAnak has one shared token and accepts any runner token (`docs/PLAN-SERVICE.md`, S1). Anyone who can reach the port and has the token owns every project, and anyone can register a runner. Do not put it on an untrusted network yet. Use it on a private network, a VPN, or behind a proxy that does its own authentication. The stories that remove this limit are GIT-70 to GIT-73.
>
> This guide has not been run end to end: it was written on a machine without Docker.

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

Keep `.env` out of git and out of logs: it holds the token. The compose file publishes no port for GitLabAnak itself, so only Caddy can reach it.

## With nginx

Use `examples/deploy/nginx.conf`, edit the host name and certificate paths, and run GitLabAnak with `GITLAB_EXTERNAL_URL=https://git.example.com`. `client_max_body_size 0` and `proxy_request_buffering off` matter: without them a large push or artifact upload fails or is buffered to disk.

## The one setting that matters

`GITLAB_EXTERNAL_URL` is the scheme and host your clients use, with no path (`https://git.example.com`). Without it GitLabAnak builds links and the clone URL it hands to runners as `http://` plus the `Host` header, so runners behind a TLS proxy would clone over plain HTTP.

## Data and backup

`GITLAB_DATA_DIR=/data` holds the repositories and the pipeline state. Back it up while the service is stopped, so the copy is consistent:

```sh
docker compose stop gitlabanak
docker run --rm -v gitlabanak_data:/data -v "$PWD":/backup alpine tar czf /backup/gitlabanak-$(date +%F).tgz -C /data .
docker compose start gitlabanak
```

Restore by extracting the archive into an empty volume with the service stopped. A backup that has never been restored is not a backup: try it once on another machine. Consistent online backups come with the SQLite store in S2.

## Upgrades

Pin the image tag in `.env` (`GITLABANAK_IMAGE=ghcr.io/leejianrong/gitlabanak:0.5.0`), take a backup, change the tag, `docker compose up -d`. Release notes are the only place format changes will be announced, so read them first.
