# Plan: GitLabAnak as a deployed service

Status: the owner decided Q33 to Q37 on 2026-12-23 (below). Only S1 is filed, as epic GIT-E13; the later phases are filed when S1 is done. Nothing here is built. `docs/PLAN.md` still governs the test double, and its rule applies: anything past the roadmap needs a plan like this one, not a bigger milestone.

## Why consider it

The owner decided in Q31 that a free, self-hostable GitLab-compatible alternative is the long-term goal, and `docs/PLAN.md` keeps it as a north star with no requirements. This plan is the first attempt to turn it into requirements. Today GitLabAnak is a test double: one fixed admin user, one shared token, any runner token accepted, state in memory or a data directory, no TLS, no UI. That is right for a container started inside a test run and unsafe on a network.

The market is not empty. Gitea, Forgejo and OneDev are mature, small, self-hosted forges. A GitLabAnak service has to win on something they don't offer. The candidate is **the GitLab v4 API and an unmodified `gitlab-runner`, in one small static binary**: tools and runners that speak GitLab work unchanged, with a tenth of the footprint. If that isn't worth having, the right answer is to stop at the test double.

## What Gitea and Forgejo have

Forgejo is a community fork of Gitea. Both are one Go binary that runs on a small server. This is from memory of their documentation, not checked today.

| Area | What they ship | Where we stand |
|---|---|---|
| Storage | SQLite, Postgres or MySQL, with schema migrations; repositories on disk | Files; no migrations |
| Identity | Local accounts, organizations and teams; OAuth2, OIDC, LDAP, 2FA; SSH keys and scoped access tokens | One fixed admin |
| Git | HTTP and SSH, LFS, mirrors, import from GitHub and GitLab | HTTP only |
| Collaboration | Issues, labels, milestones, pull requests with reviews, approvals and branch protection, wiki, releases, webhooks | Basic merge requests |
| UI | Full web UI | None |
| CI | Their own Actions (GitHub-Actions-compatible) and runner | `.gitlab-ci.yml` and the real `gitlab-runner` |
| API | Their own, GitHub-like | GitLab v4 subset |
| Ops | `dump` backup, health checks, documented upgrades | Health check only |

**What we borrow:** their order of work (accounts, teams and tokens, then SSH, branch protection, webhooks, PR review, UI last) and their storage choice, since both made SQLite the default for small installs. **What we don't:** their API and CI. Those are GitHub-shaped, and GitLab shape is the only reason to choose us over them.

**Licence rule.** Gitea is MIT. As I recall, Forgejo moved to a copyleft licence (GPL-3.0-or-later) in 2024, and we are Apache-2.0, so copying Forgejo code is a licence problem. Like ADR-0004 for GitLab, we work from their public documentation and observed behaviour and don't read or paste their source. The ADR for S1 should say so.

## Audience (decided, Q33)

**Decision:** A first, with B (an internal org forge with SSO) as the intended next audience. So S1 is built so B needs no rewrite: organizations and groups from the start, an audit log, and external identities that OIDC can attach to later. C stays out of scope.

| Option | Who | What it demands |
|---|---|---|
| A. Small team or homelab, single tenant | 1 to 50 people, one server | Accounts, tokens, backups, TLS behind a proxy |
| B. Internal org forge | Hundreds of users, SSO | A, plus OIDC, audit log, HA story, permissions that hold up in review |
| C. Hosted multi-tenant SaaS | Strangers sharing infrastructure | B, plus isolation, abuse handling, billing, on-call |

Recommendation: **A**. B is reachable from A. C is a different business and is out of scope.

## Non-goals

A full GitLab clone, a pixel copy of GitLab's web UI, container and package registries, security scanners, Pages, anything that needs reading GitLab's source (ADR-0004), or changing what the test double does by default.

## Gaps, in the order they block exposure

| # | Gap today | Why it blocks |
|---|---|---|
| 1 | One admin token; any runner token is accepted | Anyone who can reach the port owns every project and can run code on every runner |
| 2 | No users, groups or project roles | No notion of who may read or push what |
| 3 | No TLS, no rate or size limits, no audit log | Unsafe on a network |
| 4 | State is files under `GITLAB_DATA_DIR`, no transactions, versioning, backup or restore | A bad upgrade or a full disk loses data |
| 5 | No `/ready`, metrics or graceful drain | Can't be operated |
| 6 | No SSH, protected branches, webhooks, issues, MR review | Not yet a forge people can work in |
| 7 | No UI | Browsing a repo or a pipeline needs curl |

## Roadmap

Each phase is releasable on its own. Service behaviour is opt-in (`GITLAB_MODE=service`), so the test double's defaults, speed and deterministic commit ids don't change (Q37).

**S1: Safe to expose (gaps 1 to 3). Done (GIT-64 to GIT-77).**
- Users with local passwords, personal access tokens (stored hashed, scoped), instance admin vs member. Identities are a separate table keyed by (provider, subject), so adding OIDC later is a new login method and not a schema change.
- Groups and project membership with roles (guest, reporter, developer, maintainer, owner) enforced on every route and on git push.
- Runner registration tokens and per-runner auth tokens, replacing "any token".
- Request and artifact size limits, rate limiting, an audit log of writes. TLS is the reverse proxy's job; we document Caddy and nginx rather than build it (lean).
- Done when: an unauthenticated or under-privileged request gets GitLab's 401 or 403 on every route, covered by a table-driven test that walks the route list.

**S2: Durable and operable (gaps 4 and 5). Done (GIT-78 to GIT-86).**
- State in SQLite through a pure-Go driver (Q36), with numbered forward migrations, in service mode only; the test double keeps its in-memory and file state. Backup and restore commands that produce a consistent snapshot of the database and repositories.
- `/ready`, Prometheus metrics, structured logs, graceful shutdown that lets running requests finish.
- A compose file and a systemd unit. A documented upgrade path.
- Done when: kill -9 mid-write loses nothing committed, and a restore on a fresh host gives identical commit ids.

**S3: A proper web UI (gap 7). Done (GIT-87 to GIT-96).** Filed as GIT-E15 (GIT-87 to GIT-96). Decided: Svelte, Vite and TypeScript, built after S1 and S2. A single-page app in `web/`, built by Vite and embedded in the Go binary with `go:embed`, so there is still one file to deploy. It talks to the same GitLab v4 API that clients use, plus a session login for browsers. Screens in order: sign in, projects, repository browser, commits, pipelines and traces, merge requests, then admin (users, tokens, runners). Node is a build-time tool only, never a runtime dependency. ADR-0008 decides the toolchain: `dist/` is not committed and is embedded only under the `ui` build tag, so Go-only work never needs Node; npm installs run with scripts off, from a committed lockfile, with `npm audit` in CI; budgets are 1 MiB of assets and 1.5 MiB of binary growth. ADR-0001 covers Go dependencies and doesn't touch this.

**S4: Work in it (gap 6).** Two epics, built in this order because B (the org audience, Q33) comes first. Each story gets its screens in the UI, and each asks the standing question: does a gitlab-runner or a GitLab API client need this?

- **S4a: org, identity and access (GIT-E16, GIT-99 to GIT-105).** ADR-0009 first (dependencies and the decisions in Q38 to Q42). Then project, group and member management (today projects exist only through `/_admin/projects`, which is not a GitLab route), protected branches enforced on every write path, SSH keys and git over SSH, and OIDC sign-in with auto-created users and group mapping. Done when a new user signs in through an identity provider, gets a group role, creates a project and pushes to it over SSH, and a protected branch refuses a developer's direct push.
- **S4b: collaboration (GIT-E17, GIT-106 to GIT-115).** Webhooks (push first, then merge request and pipeline events with retries, a delivery log and an SSRF guard), issues with notes, labels and milestones and their screens, merge request review (a real author, notes, a whole-MR diff, approvals), line-level three-way merge with real conflicts, and the docs and threat-model update. Done when a team can open an issue, branch, open a merge request, get it approved and merged, with a webhook firing at each step.

Risks specific to S4: SSH and OIDC are new ways in, so each ships with its threat-model entry; SSH must reuse the HTTP authorization path, not copy it; webhook delivery makes the server call out, hence the SSRF default; the three-way merge is the one piece of real algorithm, so it is checked against `git merge-file`. Not in S4: wiki, releases, packages, Pages, SAML, LDAP, 2FA (revisit in S5).

**S5: Run it for others.** Release and support policy, security disclosure process, load and soak tests, a published threat model.

## Constraints that need an ADR first

- **Dependencies.** ADR-0001 allows go-git and yaml.v3 only. SSH needs `golang.org/x/crypto/ssh`, password or token hashing needs `x/crypto`, and SQLite (Q36) needs a pure-Go driver. Each needs a new ADR. Users and tokens are the first thing S1 stores, so the storage ADR comes before it, together with the hashing one; SSH waits for S4.
- **Compatibility promise.** We keep the v4 API shapes where they exist and answer unsupported routes with 501 as now. We do not invent endpoints that real clients wouldn't call.
- **Runner trust.** A runner executes arbitrary code with a job token. S1 must scope job tokens to one project and one job's lifetime. This is the highest-risk item in the plan.

## Risks

- Security is the product. A service built on a test double's trust model fails at the first exposed port; S1 can't be skipped or reordered.
- Scope creep toward "all of GitLab". The mitigation is the non-goals list and one question per slice: does a gitlab-runner or a GitLab API client need this?
- Maintenance by one agent and one owner. Gitea and Forgejo have communities. A service needs someone on call for security fixes.
- Fidelity: only 10 error texts are verified against a real GitLab. A service whose clients depend on exact messages needs the unverified rows closed first.

## Decisions

Q33 to Q37 are decided (`docs/QUESTIONS.md`): audience A now and B next, local accounts and tokens first with OIDC later, a Svelte + Vite + TypeScript UI after S1 and S2, SQLite in service mode, and `GITLAB_MODE=service` with test-double defaults unchanged.

## First steps

The route-walking authorization test goes first: it lists every route that is open without a token today, and it is useful even if the service is never built. The storage and hashing ADRs follow, then the S1 stories in GIT-E13.
