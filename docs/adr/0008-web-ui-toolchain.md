# ADR-0008: The web UI toolchain: Svelte, Vite and TypeScript

- Status: Accepted
- Date: 2026-12-30
- Deciders: the owner (Q35: a proper UI in Svelte, Vite and TypeScript, after S1 and S2); how it is built, embedded and kept safe is Claude's, on card GIT-86, for the owner to review

## Context

`docs/PLAN-SERVICE.md` S3 adds a web UI to service mode. That brings a JavaScript toolchain into a repository that so far builds with one `go build`, and ADR-0001 covers only Go dependencies. The things that must not get worse: `make ci` and the Go gates stay usable on a machine with no Node, the image stays one static binary on `scratch` under 50 MB, the test double (`GITLAB_MODE=double`) does not change, and an npm install is a larger supply-chain risk than anything in `go.mod`, because npm packages can run code at install time.

## Decision

**Layout.** The app lives in `web/`: `package.json`, a committed `package-lock.json`, `vite.config.ts`, `tsconfig.json`, `src/`. `npm run build` writes `web/dist/`. Node is a build-time tool only. Nothing in the binary or the image runs Node.

**Embedding behind a build tag.** `web/embed.go` has `//go:build ui` and embeds `dist` with `go:embed`. `web/embed_stub.go` (`//go:build !ui`) embeds nothing, and the server answers the UI paths with a short "this build has no UI" page. So `go build`, `go test`, `golangci-lint` and the cross-compile gate all work with no Node and no `dist/`. The release image and `make build-ui` build with `-tags ui`. The UI is served only in service mode, for paths no API route or git path claims, falling back to `index.html` for client-side routes.

**`dist/` is not committed.** A built bundle in git makes every UI change a large unreadable diff, and gives two sources of truth. The cost is that `go install` gives a binary without the UI; the README says so and the image and release binaries have it.

**How CI builds it.** A new `web` job: `npm ci --ignore-scripts`, `npm run check` (`svelte-check` and `tsc --noEmit`), `npm test` (Vitest), `npm run build`, then `npm audit --audit-level=high`. The Dockerfile gets a Node build stage (`node:<lts>` pinned to an exact tag, like the Go stage) that runs the same steps and copies `dist/` into the Go stage, which builds with `-tags ui`. The existing Go jobs do not change. `make web` runs the `web` steps locally; `make ci` stays Go-only so it keeps working without Node.

**npm supply-chain policy.**

- `package-lock.json` is committed and CI uses `npm ci`, which fails if the lock and `package.json` disagree.
- `.npmrc` sets `ignore-scripts=true`, so no dependency runs a postinstall script. If a package ever needs one, that is an ADR amendment, not a flag.
- Versions in `package.json` are exact (`save-exact=true`), not ranges.
- Direct dependencies are the minimum: `svelte`, `vite`, `@sveltejs/vite-plugin-svelte`, `typescript`, `svelte-check`, `vitest`. No UI component library, no CSS framework, no router, no state library, no runtime dependency at all (Svelte compiles away; the shipped JavaScript is our code plus Svelte's small runtime). A new direct dependency needs a line in the PR saying what it replaces and its licence, as ADR-0001 asks of Go modules.
- `npm audit --audit-level=high` fails CI. Dependabot opens weekly npm PRs, which CI checks like any other.
- `.node-version` pins the Node major used locally, to match the Docker stage.

**Security of the UI itself.** Strict `Content-Security-Policy` (`default-src 'self'`; no inline script; no remote fonts or scripts), so the bundle must not need `unsafe-inline`. The browser session is an HttpOnly, SameSite cookie, never a token in `localStorage`; the session and CSRF design is its own story in S3. The UI uses the same `/api/v4` routes as every other client and gets no private endpoints that skip the role checks.

**No borrowed design.** ADR-0004 and ADR-0007 apply: no GitLab, Gitea or Forgejo source, stylesheets, icons or images. The UI has its own design. Icons are hand-drawn SVG or from a permissively licensed set whose licence is checked first.

**Budgets.**

| What | Budget | How it is checked |
|---|---|---|
| Embedded `dist/` | 1 MiB uncompressed, 300 KiB gzipped | `make web` fails above it |
| Binary growth from the UI | under 1.5 MiB | `make imagecheck` size line |
| Image | still under 50 MB (today about 15 MiB, the stripped binary) | `make imagecheck`, as now |
| `web` CI job | under 3 minutes | watched, not enforced |
| Go gates (`make ci`) | no slower than today | they do not touch `web/` |

## Alternatives considered

| Option | Why not |
|---|---|
| Commit `dist/` | Noisy, unreviewable diffs; two sources of truth. A CI check that it is fresh would need Node in the Go job anyway. |
| Always embed, fail the Go build without `dist/` | Every Go-only change and every contributor without Node breaks. |
| Server-rendered HTML (`html/template`, htmx) | No Node at all, which is attractive, but the owner chose Svelte, Vite and TypeScript for a proper UI (Q35). Recorded so the trade is visible. |
| SvelteKit | Brings a server runtime and adapters we do not need for a static single-page app that talks to an existing API. |
| A component library or Tailwind | A large dependency tree for a handful of screens; own CSS stays small and auditable. |
| Playwright end-to-end tests now | Downloads browsers at install time and adds a big dependency tree. Vitest and `svelte-check` first; a browser test can get its own ADR when a screen needs it. |

## Consequences

- Anyone who only changes Go never needs Node. Anyone who changes `web/` needs Node 24 (the local version) or the Docker stage.
- A binary from plain `go build` has no UI and says so; this is a deliberate trade for a Go-only inner loop.
- The Dockerfile grows a second stage and CI a `web` job. The cross-compile and arm64 image jobs are unaffected, because `dist/` is platform-independent text.
- The supply-chain rules are policy, not enforcement, until the `web` job exists. S3's first story creates it and must prove each rule fails when broken (a lockfile mismatch, a dependency with an install script, a high advisory).
- The budgets were set before any UI existed. GIT-87 measured the hello-world scaffold: 29 KiB of files (11 KiB gzipped), and the `ui` binary is 0.2 MB larger than the plain one. The budgets stand, with plenty of room. `tools/webbudget.sh` enforces the two asset limits in `make web`, and `tools/webcsp.sh` fails it if the built page needs an inline script or style.
- GIT-87 built the rules: `.npmrc` (`ignore-scripts`, `save-exact`), `npm ci` and `npm audit --audit-level=high` in `make web` and the CI `web` job, a Node stage in the Dockerfile, and weekly Dependabot. Each was shown to bite: a `package.json` that disagrees with the lockfile fails `npm ci`; a dependency with a postinstall script does not run it (and does when the option is overridden); a package with a known high advisory makes the audit exit 1. TypeScript is pinned to 5.9, because `svelte-check` needs an extra package for TypeScript 7.
