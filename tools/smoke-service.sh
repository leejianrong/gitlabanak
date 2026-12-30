#!/bin/sh
# Runs bin/gitlabanak in service mode on a free port and drives it with real git and curl,
# following the "First steps in service mode" section of docs/deploy.md.
# Usage: tools/smoke-service.sh   (run `make build` first)
set -eu
port=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')
data=$(mktemp -d)
log=$(mktemp)
GITLAB_MODE=service GITLAB_DATA_DIR="$data" GITLAB_PRIVATE_TOKEN=boot LISTEN_ADDR="127.0.0.1:$port" bin/gitlabanak >"$log" 2>&1 &
pid=$!
trap 'kill $pid 2>/dev/null; rm -rf "$data" "$log"' EXIT
fail() { echo "FAIL: $1"; cat "$log"; exit 1; }

i=0
until curl -sf "127.0.0.1:$port/health" >/dev/null; do
	i=$((i + 1)); [ $i -lt 250 ] || fail "server did not come up"
	sleep 0.02
done

api="127.0.0.1:$port/api/v4"
code() { curl -s -o /dev/null -w '%{http_code}' "$@"; }
jget() { python3 -c 'import json,sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }
post() { tok=$1; path=$2; body=$3; curl -s -H "PRIVATE-TOKEN: $tok" -H 'Content-Type: application/json' -d "$body" "$api$path"; }

[ "$(code "$api/projects/100")" = 401 ] || fail "anonymous request was not refused"
dev=$(post boot /users '{"username":"ana","password":"a long passphrase"}' | jget id)
guest=$(post boot /users '{"username":"bob","password":"another long passphrase"}' | jget id)
devtok=$(post boot "/users/$dev/personal_access_tokens" '{"name":"laptop","scopes":["api"]}' | jget token)
guesttok=$(post boot "/users/$guest/personal_access_tokens" '{"name":"laptop","scopes":["api"]}' | jget token)
group=$(post boot /groups '{"path":"group"}' | jget id)
post boot "/groups/$group/members" "{\"user_id\":$dev,\"access_level\":30}" >/dev/null
post boot "/groups/$group/members" "{\"user_id\":$guest,\"access_level\":10}" >/dev/null

d=$(mktemp -d)
trap 'kill $pid 2>/dev/null; rm -rf "$data" "$log" "$d"' EXIT
url() { echo "http://$1:$2@127.0.0.1:$port/group/project.git"; }
g() { git -c user.name=t -c user.email=t@example.com "$@"; }

git clone -q "$(url ana "$devtok")" "$d/dev" 2>/dev/null || fail "developer could not clone"
echo hi >"$d/dev/f.txt"
g -C "$d/dev" add f.txt
g -C "$d/dev" commit -qm smoke
g -C "$d/dev" push -q origin HEAD:refs/heads/smoke || fail "developer could not push"
[ "$(code -H "PRIVATE-TOKEN: $devtok" "$api/projects/100/repository/files/f.txt?ref=smoke")" = 200 ] || fail "pushed file not readable over REST"

# a guest is below reporter, so it cannot even clone
git clone -q "$(url bob "$guesttok")" "$d/guest" 2>/dev/null && fail "guest could clone"
# raise bob to reporter: reads work, pushes do not
post boot "/groups/$group/members" "{\"user_id\":$guest,\"access_level\":20}" >/dev/null
git clone -q "$(url bob "$guesttok")" "$d/rep" 2>/dev/null || fail "reporter could not clone"
git -C "$d/rep" fetch -q origin || fail "reporter could not fetch"
echo no >"$d/rep/g.txt"
g -C "$d/rep" add g.txt
g -C "$d/rep" commit -qm nope
g -C "$d/rep" push -q origin HEAD:refs/heads/nope 2>/dev/null && fail "reporter could push"
git clone -q "$(url ana wrong)" "$d/bad" 2>/dev/null && fail "a wrong token could clone"

# the audit log saw the writes, and revoking a token stops git too
curl -s -H 'PRIVATE-TOKEN: boot' "$api/audit_events" | python3 -c 'import json,sys; assert json.load(sys.stdin)' || fail "audit log is empty"
tid=$(curl -s -H "PRIVATE-TOKEN: $devtok" "$api/personal_access_tokens" | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["id"])')
[ "$(code -X DELETE -H "PRIVATE-TOKEN: $devtok" "$api/personal_access_tokens/$tid")" = 204 ] || fail "revoke failed"
git clone -q "$(url ana "$devtok")" "$d/revoked" 2>/dev/null && fail "revoked token could clone"
echo "service smoke ok"
