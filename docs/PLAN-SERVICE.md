# Plan: GitLabAnak as a deployed service

Status: draft for the owner's review. Nothing here is built, and no cards exist for it yet (see "What I need from you"). `docs/PLAN.md` still governs the test double, and its rule applies: anything past the roadmap needs a plan like this one, not a bigger milestone.

## Why consider it

The owner decided in Q31 that a free, self-hostable GitLab-compatible alternative is the long-term goal, and `docs/PLAN.md` keeps it as a north star with no requirements. This plan is the first attempt to turn it into requirements. Today GitLabAnak is a test double: one fixed admin user, one shared token, any runner token accepted, state in memory or a data directory, no TLS, no UI. That is right for a container started inside a test run and unsafe on a network.

The market is not empty. Gitea, Forgejo and OneDev are mature, small, self-hosted forges. A GitLabAnak service has to win on something they don't offer. The candidate is **the GitLab v4 API and an unmodified `gitlab-runner`, in one small static binary**: tools and runners that speak GitLab work unchanged, with a tenth of the footprint. If that isn't worth having, the right answer is to stop at the test double.

## Audience (a fork, see Q33)

| Option | Who | What it demands |
|---|---|---|
| A. Small team or homelab, single tenant | 1 to 50 people, one server | Accounts, tokens, backups, TLS behind a proxy |
| B. Internal org forge | Hundreds of users, SSO | A, plus OIDC, audit log, HA story, permissions that hold up in review |
| C. Hosted multi-tenant SaaS | Strangers sharing infrastructure | B, plus isolation, abuse handling, billing, on-call |

Recommendation: **A**. B is reachable from A. C is a different business and is out of scope.

## Non-goals

A full GitLab clone, GitLab's web UI, container and package registries, security scanners, Pages, anything that needs reading GitLab's source (ADR-0004), or changing what the test double does by default.

## Gaps, in the order they block exposure

| # | Gap today | Why it blocks |
|---|---|---|
| 1 | One admin token; any runner token is accepted | Anyone who can reach the port owns every project and can run code on every runner |
| 2 | No users, groups or project roles | No notion of who may read or push what |
| 3 | No TLS, no rate or size limits, no audit log | Unsafe on a network |
| 4 | State is files under `GITLAB_DATA_DIR`, no versioning, no backup or restore | A bad upgrade or a full disk loses data |
| 5 | No `/ready`, metrics or graceful drain | Can't be operated |
| 6 | No SSH, protected branches, webhooks, issues, MR review | Not yet a forge people can work in |
| 7 | No UI | Browsing a repo or a pipeline needs curl |

## Roadmap

Each phase is releasable on its own. Service behaviour is opt-in (`GITLAB_MODE=service`), so the test double's defaults, speed and deterministic commit ids don't change (Q37).

**S1: Safe to expose (gaps 1 to 3).**
- Users, personal access tokens (stored hashed, scoped), instance admin vs member.
- Groups and project membership with roles (guest, reporter, developer, maintainer, owner) enforced on every route and on git push.
- Runner registration tokens and per-runner auth tokens, replacing "any token".
- Request and artifact size limits, rate limiting, an audit log of writes. TLS is the reverse proxy's job; we document Caddy and nginx rather than build it (lean).
- Done when: an unauthenticated or under-privileged request gets GitLab's 401 or 403 on every route, covered by a table-driven test that walks the route list.

**S2: Durable and operable (gaps 4 and 5).**
- State format with a version number and forward migrations. Atomic writes. Backup and restore commands that produce a consistent snapshot.
- `/ready`, Prometheus metrics, structured logs, graceful shutdown that lets running requests finish.
- A compose file and a systemd unit. A documented upgrade path.
- Done when: kill -9 mid-write loses nothing committed, and a restore on a fresh host gives identical commit ids.

**S3: Work in it (gap 6).** SSH git, protected branches, webhooks, issues, labels, MR approvals and discussions, merge with real conflict handling beyond whole-file. Ordered by what users hit first; each is a normal slice.

**S4: See it (gap 7).** A read-only web UI (repository browser, commits, pipelines and traces, merge requests) served from the same binary, no JS build step. Only if Q35 says yes.

**S5: Run it for others.** Release and support policy, security disclosure process, load and soak tests, a published threat model.

## Constraints that need an ADR first

- **Dependencies.** ADR-0001 allows go-git and yaml.v3 only. SSH needs `golang.org/x/crypto/ssh`, password or token hashing needs `x/crypto`, and a database (Q36) would add a driver. Each needs a new ADR, so the first S1 slice is that ADR.
- **Compatibility promise.** We keep the v4 API shapes where they exist and answer unsupported routes with 501 as now. We do not invent endpoints that real clients wouldn't call.
- **Runner trust.** A runner executes arbitrary code with a job token. S1 must scope job tokens to one project and one job's lifetime. This is the highest-risk item in the plan.

## Risks

- Security is the product. A service built on a test double's trust model fails at the first exposed port; S1 can't be skipped or reordered.
- Scope creep toward "all of GitLab". The mitigation is the non-goals list and one question per slice: does a gitlab-runner or a GitLab API client need this?
- Maintenance by one agent and one owner. Gitea and Forgejo have communities. A service needs someone on call for security fixes.
- Fidelity: only 10 error texts are verified against a real GitLab. A service whose clients depend on exact messages needs the unverified rows closed first.

## What I need from you

Open forks are Q33 to Q37 in `docs/QUESTIONS.md`, each with a recommendation. The cheapest first step after sign-off is S1's dependency ADR plus a route-walking authorization test, which finds every route that is currently open.
