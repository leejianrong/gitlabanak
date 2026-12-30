# ADR-0009: OIDC, SSH and webhooks: dependencies and ground rules

- Status: Accepted
- Date: 2026-12-30
- Deciders: the owner (Q33: the org audience with SSO is next; Q34: OIDC later, identities keyed by provider and subject; the proposals in Q38 to Q42 accepted on 2026-12-30); the details are Claude's, on card GIT-99, for the owner to review

## Context

S4 (`docs/PLAN-SERVICE.md`) adds three things that reach beyond the HTTP API: sign-in through an identity provider, git over SSH, and webhooks that make the server call out. Two of them need code we should not write ourselves, and all three open new ways in, so the rules are set before any of it is built. ADR-0001 and ADR-0007 limit third-party code, and ADR-0004 and ADR-0007 forbid reading GitLab, Gitea or Forgejo source.

## Decision

**OIDC (Q38).** Use `github.com/coreos/go-oidc/v3` for discovery, key fetching and ID token verification, with `golang.org/x/oauth2` for the authorization code exchange. Hand-written token verification is how authentication bypasses happen (algorithm confusion, a skipped audience check), and these two libraries are widely used and kept current. They bring `github.com/go-jose/go-jose/v4`: three modules in all, licensed Apache-2.0, BSD-3-Clause and Apache-2.0.

Rules for the flow, to be tested in GIT-104 and GIT-105:
- Authorization code flow with PKCE, and a `state` and `nonce` that are random, single use, bound to the browser by a cookie, and expire in minutes.
- An identity is the pair (issuer, `sub`). Email is never a key and never links an OIDC login to an existing local account; linking is an explicit action by a signed-in user.
- First-login user creation is off unless `GITLAB_OIDC_ALLOWED_DOMAINS` lists the email's domain, and then requires `email_verified`. A login never makes anyone an administrator. A groups claim can grant group roles up to maintainer, never owner.
- Local passwords keep working unless the operator turns them off. The client secret comes from the environment and is never logged or returned.

**SSH (Q39).** Use `golang.org/x/crypto/ssh`. The module is already a direct dependency (ADR-0007) and go-git already links this package, so nothing new enters the build. The server accepts public-key authentication only, offers no shell or exec other than `git-upload-pack` and `git-receive-pack`, keeps its host key in the data directory with mode 0600, and calls the same authorization (roles, protected branches, rate limits) as the HTTP path, through one function both use.

**Webhooks (Q40, Q41).** Standard library only (`net/http`). Project hooks for push, tag push, merge request, pipeline and issue events; no system or group hooks. The secret token is sent as `X-Gitlab-Token` and stored as given, because it must be sent back; the API never returns it. Delivery runs off the request path with an injected clock for retries. The target is resolved once and the connection is made to that address, and loopback, private, link-local and unspecified ranges are refused, so a name cannot be re-pointed after the check. `GITLAB_WEBHOOK_ALLOW_PRIVATE=true` lifts the refusal for homelabs. Redirects are not followed.

**Merge conflicts (Q42).** A three-way line merge written in `internal/gitstore`, using only go-git and the standard library, checked against `git merge-file` on generated cases. Overlapping edits and binary files conflict.

This amends ADR-0001's list with the three OIDC modules, and ADR-0007's reference-project rule is unchanged.

## Alternatives considered

| Option | Why not |
|---|---|
| Verify ID tokens by hand with the standard library | About 250 lines that are security-critical and easy to get subtly wrong; a library saves the risk, not only the lines. |
| `zitadel/oidc` | Larger, and aimed at running a provider as well as a client. |
| `go-jose` alone | Verifies signatures but leaves discovery, issuer, audience, expiry and nonce checks to us. |
| `gliderlabs/ssh` over `x/crypto/ssh` | A convenience wrapper that would be a fourth new module for a small server. |
| Shelling out to `sshd` and `git` | Needs both in a `FROM scratch` image, and moves authorization out of our code. |
| Link OIDC logins to local accounts by email | Anyone who controls an email at a provider could take over an account. |
| Webhooks through a queue service | A second process, against the single-binary goal; a table of deliveries in SQLite is enough. |

## Consequences

- Measured on a scratch module on this machine: go-oidc v3.22.0, oauth2 v0.38.0 and go-jose v4.1.8 build with `CGO_ENABLED=0`, and a stripped program that uses them is 5.9 MiB against 5.6 MiB for the same program without them, so about 0.3 MiB. They must still pass the licence and offline checks ADR-0001 requires when they are added in GIT-104, and `govulncheck` covers them.
- SSH adds a listener and so an operator decision (port, firewall). It is off unless `GITLAB_SSH_ADDR` is set.
- The "resolve once and pin the address" rule means a webhook to a hostname behind a changing address works, but one that needs a proxy does not.
- Each surface gets a threat-model entry in GIT-115. A flaw in any of the rules above is a security bug, not a feature gap.
