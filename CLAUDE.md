# GitLabAnak

A small GitLab v4 API stand-in backed by real git repositories, in Go. Target: GitLab EE 19.2.9. Start with `docs/PLAN.md`; slices are in `docs/SLICES.md`, decisions in `docs/adr/`, the decision register in `docs/QUESTIONS.md`. The board is Pandan board `GIT` (use the `pandan` skill).

## Build status

0.5.0 is released: a real gitlab-runner runs pipelines, pipelines as data, lint, files, branches, commits, tree, raw, admin API, persistence, and git clone/fetch/push over HTTP. The runner API (internal/api/runners.go) accepts any runner token; see docs/spike-runner.md and docs/try-a-pipeline.md. Trust the code over the docs if they disagree, then fix the docs. The 10 error texts were verified against a real GitLab 19.7.0-pre (not 19.2.9-ee); lint and pipeline messages are not. `make conformance` prints how many rows are unverified (ADR-0003).

## Commands

Run `make` for the list. The ones you need: `make check` (fmt, vet, lint, tidy), `make test` (`-race -count=1`), `make ci` (everything CI runs), `make hooks` (install the pre-push hook; `git push --no-verify` is the escape hatch).

## Conventions

- One branch per slice off fresh `main`, PR-only. Run `make ci` before pushing.
- Dependencies: go-git and yaml.v3 only (ADR-0001). A third needs a new ADR. Only `internal/gitstore` may import go-git (ADR-0002).
- Never read or paste GitLab source code (CE or EE) into this repo (ADR-0004). Behaviour comes from public docs, `python-gitlab`, and observed responses.
- Lean code: read before adding, delete what the change supersedes, comment only a non-obvious why, and put the net line change (`git diff --shortstat origin/main...HEAD`) in the PR description.
- Inject the clock and randomness. Commit time is derived from the parent (ADR-0002), never `time.Now()`.
- Every bug becomes a test first. Prove a new guard by watching it fail.
- Never log or commit the token.
