# ADR-0007: SQLite and argon2id for service mode

- Status: Accepted
- Date: 2026-12-24
- Deciders: the owner (Q36: SQLite for service mode, Q37: service mode behind a flag); the driver and the hashing choices are Claude's, on card GIT-65, for the owner to review

## Context

`docs/PLAN-SERVICE.md` turns GitLabAnak into a service behind `GITLAB_MODE=service`. Service mode has to store users, personal access tokens, groups, memberships, runner tokens and an audit log, and change several of them together (create a user and an identity, revoke a token and log it). The test double keeps its in-memory and file state and does not change (Q37). ADR-0001 allows go-git and yaml.v3 only, and the image must stay under 50 MB, built with `CGO_ENABLED=0` for a `scratch` base (the `xbuild` gate cross-compiles with it).

## Decision

**Storage.** Service mode keeps its state in SQLite through `modernc.org/sqlite` (pure Go, BSD-3-Clause, no cgo), with numbered forward-only migrations applied at start. Repositories stay on disk as bare git repositories (ADR-0002). Only service mode opens the database.

**Passwords.** `golang.org/x/crypto/argon2` (argon2id). Parameters start at or above OWASP's minimum (19 MiB memory, 2 iterations, 1 lane) and are stored in the hash string, so they can be raised without invalidating old hashes.

**Tokens.** Personal access tokens, runner tokens and job tokens are 160 bits or more of `crypto/rand`, and only their SHA-256 (standard library) is stored. A fast hash is right here because the input is random, not chosen by a person. Comparison is constant-time.

**Reference projects.** The rule from ADR-0004 extends to Gitea and Forgejo: work from their public documentation and observed behaviour, never read or paste their source. Gitea is MIT. As I recall Forgejo is copyleft (GPL-3.0-or-later) since 2024, which Apache-2.0 cannot absorb, so this is a licence rule and not only a habit. Nobody should paste either project's code into an issue or pull request.

This amends ADR-0001's list of third-party code with `modernc.org/sqlite` and its runtime dependencies, and with a direct use of `golang.org/x/crypto`, which go-git already brings into the module graph.

## Alternatives considered

| Option | Why not |
|---|---|
| `mattn/go-sqlite3` | Needs cgo, which breaks the `scratch` image and the cross-compile gate. |
| `ncruces/go-sqlite3` | Pure Go through a WebAssembly runtime (wazero), which adds a second large dependency for no gain over `modernc`. |
| More files under `GITLAB_DATA_DIR` | Several users, tokens and roles change together, so we would hand-write transactions, indexes and migrations: a small database, badly. |
| bbolt (key-value) | Transactions, but no queries, so every role and audit lookup becomes hand-built indexes. |
| Postgres | A second process to run and back up, against the single-binary goal. It can be a later option behind the same store interface. |
| bcrypt for passwords | 72-byte input limit and less memory-hard than argon2id. |
| argon2id for tokens | Slow on every request for no benefit, since random tokens can't be guessed offline. |

## Consequences

- Measured on a scratch module on this machine: `modernc.org/sqlite` v1.64.0 builds with `CGO_ENABLED=0`, and a stripped hello-world binary that uses it is 6.2 MiB. Our binary is 10.3 MiB today, so the image grows by a few MiB, well inside the 50 MB limit. GIT-66 measures the real figure with `make imagecheck`.
- The driver pulls in a few modules at run time (`modernc.org/libc`, `mathutil`, `memory`, and some helpers), and `modernc` releases follow SQLite closely, so `govulncheck` and Dependabot-style upgrades matter more. Every one of them has to pass the licence and offline check ADR-0001 requires.
- SQLite allows one writer at a time. That is enough for the audience in Q33 and is the first thing to measure if it isn't.
- Backups must copy the database and the repositories consistently. That is a story in S2, not solved here.
- The test double's defaults, start time and deterministic commit ids stay the same, since it never opens the database.
