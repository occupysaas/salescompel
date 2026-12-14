# Plan 49 — Two-tier CI and release pipeline

Status: draft for maintainer approval, 2026-12-12. Issue: [#39](https://github.com/occupysaas/salescompel/issues/39).

This covers Plan 49's release pipeline and the CI change it depends on: the
full suite becomes the release gate, and pull requests need only what they
affect.

## Why

Every pull request runs the full candidate acceptance: seven groups, with the
database and platform groups taking up to 130 minutes each. One flaky step in
any group blocks the merge, and the number of tests only grows. The maintainer
wants a pull request to need only the tests its change can affect, and the full
suite to be required before a release.

Evidence from Plan 40 (#84) shaped the design:

- All four real failures were in existing tests the PR did not edit: the
  describe-global OpenAPI check, the layout list, the describe golden file and
  the accessibility link-name check. Selecting tests by "test files changed in
  this PR" would have merged all four bugs. Tier 1 therefore selects tests from
  the code that changed and always runs a small set of catalog-wide tests.
- Both flaky failures were infrastructure, not tests: `packages.microsoft.com`
  returned 403 during the browser install. #103 fixes that separately.
- Every push to a `plan-*` branch with an open PR runs the whole workflow twice,
  once for `push` and once for `pull_request`. That doubles the runner time and
  the chance of a flake.

## Goals

- A PR is blocked only by the checks its change can affect, and the CI summary
  lists which tests ran and why.
- The full suite runs whenever main has changed since the last full run, and
  only then, and it must pass on the exact commit being released.
- Flaky tests get handled on purpose (quarantined, each with an issue and an
  owner), not by rerunning until a run happens to pass.

Non-goals: rewriting the acceptance harness, and timing or performance gates
(already opt-in only).

Anti-goal: a fast gate that lets catalog-wide breakage onto main without anyone
noticing.

## Approaches considered

1. **Changed test files only.** Run new or edited tests. This is the simplest,
   but it misses every Plan 40 failure. Rejected.
2. **Affected by dependency, plus an always-run core (chosen).** Select tests
   from the files the PR changed: Go packages and their reverse dependents, and
   acceptance groups by path. Then add a fixed core of catalog-wide tests.
3. **Full suite on every PR, made faster.** Shard more and cache more. This
   keeps the current safety, but every PR still pays for every flake, and the
   cost grows with the suite. Rejected as the default, but kept available as
   the `full-ci` label.

## Tier 1: pull request gate (required to merge to main)

The required check is one `gate` job, which passes when every selected job
passes or was skipped as not affected.

**Always run, on every PR (minutes, not hours):**

- build, `go vet`, `gofmt -l`, the file-size check, the DCO check, the web and
  Node type checks, and the web unit tests;
- the core Go tests: describe and describe-golden, the OpenAPI and schema
  checks, layout and catalog listings, migrations from an empty database, and the dry-run code
  map. This is a named list in `ci/core-tests.txt`. A test belongs in the core
  when it enumerates the whole catalog, so any new object can break it.

**Selected by the change** (by a new `scripts/ci-select` step that reads
`git diff --name-only origin/main...HEAD`):

| Changed paths | Runs |
|---|---|
| Go package P | `go test -race` for P and every package that imports P, worked out with `go list -deps -test -json ./...` |
| `internal/` | the `database` and `platform` acceptance groups, limited to the affected packages |
| `api/`, `internal/**/openapi*`, `compat/clients/` | `api` and `clients` |
| `web/` | `web` and `browser` |
| `internal/` paths the lab uses | `lab` |
| migrations, `go.mod`/`go.sum`, shared test helpers, `.github/`, `scripts/`, the acceptance harness (`compat/clients/node/src/candidate-acceptance*`) | everything (the full suite) |

The select step writes the chosen packages and groups, each with the changed
path that caused it, to the job summary. That is the per-PR record of "new and
affected tests". A test file the PR adds or edits is always selected, because
its package changed.

**Forcing the full suite:** add the `full-ci` label to the PR. Use it for
risky changes such as lock order, migrations that rewrite data, or anything the
author is unsure about.

**Duplicate runs:** drop the `push: plan-*` trigger and keep `pull_request` and
`workflow_dispatch`. A finished plan branch gets CI by opening its PR, which is
already the practice (my call; it halves runner time). AGENTS.md "Plan
verification in CI" changes from "push runs the acceptance" to "open the PR".

## Tier 2: full suite (required for a release)

- **Trigger:** a nightly schedule, `workflow_dispatch`, and the release
  workflow. The first job compares main's HEAD commit with the commit of the
  last completed full-suite run (looked up with
  `gh api .../actions/workflows/full.yml/runs`). If nothing was pushed to main
  since then, it exits right away, so nothing else runs and no runner time is
  spent beyond that one check (maintainer requirement).
- **Scope:** today's full candidate acceptance (every group plus `go test -race
  ./...`), unchanged.
- **On failure:** open or update a single issue labeled `ci-full-failure`, with
  the run link, the failing jobs and the commits since the last green run.
  That issue blocks release until it is closed.
- **Release rule:** the release workflow's first gate is the full suite on the
  exact commit being released. If a full-suite run already passed on that
  commit, the gate reuses its result instead of running again.

## Release pipeline

The model is zeroauthy's `RELEASING.md` and `release.yml`, at the maintainer's
request: build when a release is pushed, and publish only after the maintainer
approves.

**Flow:**

1. On `main`, move the `CHANGELOG.md` "Unreleased" entries under `## [X.Y.Z]`,
   then commit and push.
2. `git tag -a vX.Y.Z` and push the tag. This only names the commit; it starts
   nothing.
3. `git push origin vX.Y.Z^{commit}:refs/heads/release`. This fast-forwards
   `release` and starts `release.yml`.
4. The gates run. The run then pauses at **approve**, on the `production`
   environment, whose only required reviewer is the maintainer. Nothing is
   published before approval, and rejecting it ends the run.
5. After approval: image push, attestations and the GitHub release.

**Jobs in `release.yml`** (triggered by `push` to `release` and `release/**`):

- `version`: the commit carries a `v*` tag that is valid semver; `CHANGELOG.md`
  has that version's section; on `release` the commit is on `main`.
  `release/**` lines (patches for an older minor) skip the `main` check.
- `full-suite`: tier 2 on this commit, reused if it already passed here.
- `binaries`: reproducible archives for linux/amd64, linux/arm64 and
  darwin/arm64 (`-trimpath`, version via `-ldflags`, commit time as the
  timestamp), plus `SHA256SUMS`. Each archive holds the binary, the built web
  assets (`web/dist`, which `serve --assets` reads), `LICENSE`, `NOTICE`,
  `THIRD_PARTY_NOTICES.md`, `README.md` and `CHANGELOG.md`.
- `approve`: `environment: production`. Needs `version`, `full-suite` and
  `binaries`.
- `image`: a multi-arch (amd64, arm64) image at
  `ghcr.io/occupysaas/salescompel`, tagged `X.Y.Z`, and `X.Y` plus `latest`
  for non-prereleases only. It includes provenance and an SBOM.
- `publish`: verify the checksums, attest the archives, and create the GitHub
  release. The notes are the changelog section plus a "Run it with Docker"
  section. `-rc.N` and `-beta.N` are marked as prereleases and never move
  `latest`.

**Dry run:** pushing an untagged commit to `release` runs every gate and build
without publishing or asking for approval, as in zeroauthy.

**What else Plan 49 adds:**

- A `salescompel version` command that prints the version, commit and build
  time.
- `scripts/dist.sh X.Y.Z`, which builds the same archives locally, byte for
  byte, from the same commit and toolchain.
- A `Dockerfile` that runs as a non-root user, with `serve` as the default
  command and the assets path set.
- `CHANGELOG.md` (Keep a Changelog), starting at `0.1.0`.
- `RELEASING.md`, with short and long methods like zeroauthy's: one-time
  setup, release candidates, patch lines, and what to do when something goes
  wrong.
- Upgrade and rollback notes. Migrations only move forward, and the binary
  refuses a database whose schema is newer than itself. So rollback means
  restoring the backup taken before the upgrade and running the previous
  binary. `RELEASING.md` and the changelog template both say to take that
  backup.

**One-time setup** (maintainer; listed in `RELEASING.md`):

- The `production` environment, with the maintainer as required reviewer and
  deployments limited to `release` and `release/**`.
- The "Protect Release" ruleset already exists for `refs/heads/release`. It
  gains `release/**` patterns.
- After the first release, make the GHCR package public.

**Timing:** Plan 49 lists Plan 48 (security review, #38, in progress) as a
dependency, but only the first real release needs it. Everything here can be
built and dry-run now. The first `0.1.0` tag waits for Plans 48 and 50.

## How work reaches `main` after this

The roadmap (§10, item 2) leaves this to Plan 49. Proposal: code reaches `main`
only through a pull request that passes the tier 1 `gate`. The maintainer may
still push docs-only changes directly. The "work on main" rule for agents ends
when this plan merges.

## Flaky tests

- `ci/quarantine.txt` lists flaky tests, one per line. Each line gives the test
  name, its issue number and a review-by date.
- Tier 1 skips quarantined tests. Tier 2 runs them but does not fail on them,
  and reports their results in the summary.
- A test past its review-by date fails the select step. That forces a decision
  (fix it, delete it, or extend the date with a reason) instead of letting the
  list grow quietly.
- Infrastructure steps such as apt, browser installs and downloads get one
  automatic retry, because a retry is the right answer for a network blip.
  Test steps never retry.

## What changes

- `.github/workflows/platform.yml` becomes the tier 1 workflow. It gains the
  select job, a matrix built from its output, and the `gate` job.
- A new `.github/workflows/full.yml` is the tier 2 workflow, with the
  skip-if-unchanged step and the failure issue.
- New `scripts/ci-select`, written in Go so `go list` is native. It has unit
  tests for path mapping, the reverse-dependency set and quarantine expiry.
- New `ci/core-tests.txt` and `ci/quarantine.txt`.
- Branch protection: the "Protect Main" ruleset, which today requires only
  `sign-off`, adds `gate`.
- `release.yml`, `scripts/dist.sh`, `Dockerfile`, `CHANGELOG.md`,
  `RELEASING.md` and the `version` command, as described in the release
  pipeline section.
- AGENTS.md "Plan verification in CI" and CONTRIBUTING.md: the two tiers, the
  `full-ci` label, quarantine rules, and the release rule.

## Left to the builder

- The exact core test names: start from tests that loop over the catalog
  (describe, layouts, OpenAPI, the dry-run code map), and grep for loops over
  the object registry.
- How the `database` and `platform` groups receive a package subset: an
  environment variable read by the acceptance command is the likely route.
- The workflow's concurrency keys, so that a new push cancels the older tier 1
  run on the same PR.
