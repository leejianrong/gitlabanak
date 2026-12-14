# ADR-0006: Serve shallow clones from gitstore, not from go-git's server

- Status: Accepted
- Date: 2026-12-14
- Deciders: Claude, on card GIT-59 (the project owner has not reviewed it)

## Context

gitlab-runner clones with a depth when `GIT_DEPTH` is set, and GitLab projects default to one. go-git's upload-pack server cannot answer that: it returns "shallow not supported" for any request that lists a shallow commit and does not advertise the `shallow` capability, so `git clone --depth 1` failed with "Server does not support shallow clients" and the job payload hardcoded `depth: 0`.

## Decision

`internal/gitstore/shallow.go` answers upload-pack requests that carry `deepen <n>` or a client `shallow` line itself, and go-git's server still handles every other request. It advertises `shallow` and `deepen-relative`, walks the wanted commits to the depth, replies with the shallow-update section (new `shallow` boundaries, `unshallow` for commits that are no longer boundaries), a NAK, and a pack of those commits with their trees and blobs. The pack may repeat objects the client has, which git accepts.

Supported: `--depth`, `--deepen`, `--unshallow`, and plain fetches from a shallow clone. Not supported: `deepen-since`, `deepen-not`, partial-clone filters, side-band (go-git's server does not advertise it either).

## Alternatives considered

| Option | Why not |
|--------|---------|
| Keep `depth: 0` and tell users to unset `GIT_DEPTH` | Clones of a large repository stay full, and a job that sets `GIT_DEPTH` fails at clone. |
| Shell out to `git upload-pack` | Needs git in the scratch image (ADR-0001's size budget) and an on-disk repository. |
| Patch or fork go-git | Carries a fork for one feature. |

## Consequences

- The code walks history in memory per request, so very deep histories cost time on a shallow request.
- Our own packs are not delta-compressed beyond what go-git's encoder does with a window of 10.
- A real gitlab-runner with `GIT_DEPTH` set has not been exercised, since this machine has no docker for `make runnercheck`; the tests use the real `git` client.
