# Plan 49 — Two-tier CI and release pipeline Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A pull request needs only the checks its change affects. The full
suite runs nightly only when `main` has moved, and must pass before any
release. A release builds and publishes the way zeroauthy does, only after the
maintainer approves the `production` environment.

**Architecture:** A Go tool, `cmd/ci-select`, turns the PR diff into a
selection: Go packages and their reverse dependents, acceptance groups,
quarantine skips, and a record of why each one was chosen. `platform.yml`
becomes the tier 1 workflow: select, then core, the selected groups, and one
required `gate` job. A new `full.yml` runs the existing full acceptance on a
schedule, on request, and as a reusable workflow that the new `release.yml`
calls. The release side copies zeroauthy's `dist.sh`, `Dockerfile`,
`release.yml` and `RELEASING.md`, adapted for the web assets and the Postgres
upgrade rules.

**Tech Stack:** Go 1.25, GitHub Actions, Node 24 (acceptance harness), Docker
buildx, GHCR. No new Go module dependency.

**Spec:** [Plan 49 design](../specs/2026-12-12-plan-49-release-pipeline-design.md).
Issue #39.

**Timing (maintainer, 2026-12-12):** no release is cut in this plan. Nothing
is tagged and nothing is published. The first `0.1.0` waits for Plan 48 (the
security review, #38) and Plan 50.

## Global Constraints

- No source file over 500 lines (`sh scripts/check-file-size.sh`).
- Every commit signed off (`git commit -s`).
- Acceptance and Playwright never run locally. Workflow changes are checked by
  YAML parsing, the unit tests of the Go tools, and CI on the PR.
- No wall-clock limits in tests.
- Pin third-party actions by commit SHA with a version comment, as
  zeroauthy's `release.yml` does. Reuse its pins.
- The release model is zeroauthy's (`occupysaas/zeroauthy`: `RELEASING.md`,
  `.github/workflows/release.yml`, `scripts/dist.sh`, `Dockerfile`). Read those
  files with `gh api repos/occupysaas/zeroauthy/contents/<path>` and adapt them;
  they are our own project, so clean-room rules don't apply.
- Platforms: linux/amd64, linux/arm64, darwin/arm64. Image:
  `ghcr.io/occupysaas/salescompel`. Tags are `vX.Y.Z`. Prereleases are `-rc.N`
  and `-beta.N`.
- Nothing publishes without the `approve` job on `environment: production`.
- Tier 1's required check is named exactly `gate`.
- Local checks per task: `go test` for the touched packages, `go vet ./...`,
  `gofmt -l .`, the file-size and DCO scripts. For workflow files, also
  `python3 -c 'import yaml,sys;[yaml.safe_load(open(f)) for f in sys.argv[1:]]' .github/workflows/*.yml`.
  Run `actionlint` too if it is installed.

## Review Focus

1. **Deleted or renamed Go files and packages.** Selection must not crash on a
   package that no longer exists. A deleted package selects the full suite.
2. **Missing history** (shallow clone, or no merge base with `origin/main`).
   Selection falls back to the full suite and says so; it never selects
   nothing.
3. **First nightly run, or the last full run was cancelled.** The full suite
   runs. Only a completed run (success or failure) on the same `main` commit
   lets it skip.
4. **Tags on the release commit:** none (dry run), one `v*` tag (release), or
   two `v*` tags, a non-semver `v*` tag, or a missing changelog section. The
   last three fail with a message naming the problem.
5. **Bad quarantine entries:** a malformed line, or a review-by date in the
   past. Selection fails and names the line, so the gate goes red rather than
   silently running or skipping the test.

---

### Task 1: Observation, compat record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-49-release-pipeline.md` (D49-NN decisions,
  G49-NN gaps; same layout as `docs/compat/plan-44-dry-run-report.md`)
- Create: `openspec/changes/plan-49-release-pipeline/{proposal.md,tasks.md,specs/ci-release/spec.md}`
  (same shape as `openspec/changes/plan-40-activities-notes/`)

- [ ] **Step 1:** Record each observation below as a D49 row, each with its
  evidence (file and line, or command output):
  - What each acceptance gate reads, as path patterns: read
    `compat/clients/node/src/candidate-acceptance-*.ts`. The `database` gate
    runs every package except `internal/platform`. The `platform` gate runs
    only `./internal/platform`. Find what the `lab`, `web`/`preview`,
    `clients`, `api` and `browser` gates exercise.
  - The core test list: tests that loop over the whole catalog or object
    registry. Find them by grepping test files for loops over the
    describe/catalog registry. Include at least `TestDescribeEveryKind`,
    `TestLayoutCommands`, the OpenAPI and schema-gate tests, and
    `TestMapCoversEveryCode`. Record each as `package TestName`.
  - Which test-database environment variables the core job needs, read from
    `platform.yml` and the harness.
  - `serve`'s flags and environment (`cmd/salescompel/serve.go`).
    `CGO_ENABLED=0 go build ./cmd/salescompel` succeeds (checked
    2026-12-12).
  - Whether `npm --prefix web run build` is byte-identical across two runs
    (compare `find web/dist -type f | sort | xargs sha256sum` after each).
- [ ] **Step 2:** Record these gaps as G49 rows: G49-01 `internal/platform` is
  one package, so any change it imports reruns its whole race run (30+ min) in
  tier 1; splitting it is later work. G49-02 quarantine covers Go and
  Playwright tests only. G49-03 no installer or Docker CLI channels (roadmap
  §5). G49-04 no signed checksums beyond GitHub attestations.
- [ ] **Step 3:** Commit `docs: record Plan 49 observations and gaps`.

### Task 2: Change selection (`internal/ciselect`, `cmd/ci-select`)

**Files:**
- Create: `internal/ciselect/select.go`, `internal/ciselect/rules.go`,
  `internal/ciselect/quarantine.go`, `internal/ciselect/select_test.go`,
  `internal/ciselect/quarantine_test.go`
- Create: `cmd/ci-select/main.go`
- Create: `ci/core-tests.txt` (from Task 1's list, one `package TestName` per
  line, `#` comments allowed), `ci/quarantine.txt` (header comment only)

**Interfaces:**
- Produces:
  - `type Selection struct { Full bool; GoPackages []string; Groups []string; CoreRegex map[string]string; SkipGo string; SkipPlaywright string; Reasons []Reason }`
  - `type Reason struct { Path string; Selected string }`
  - `func Select(changed []string, graph map[string][]string, base Inputs) (Selection, error)`
    — `changed` is the repo-relative paths from the diff; `graph` maps an
    import path to the packages it imports (non-test and test imports).
  - `func ParseQuarantine(r io.Reader, today time.Time) ([]Entry, error)`
  - `cmd/ci-select --base origin/main [--label-full]` prints the Selection as
    JSON on stdout and a Markdown table of Reasons to `$GITHUB_STEP_SUMMARY`
    when that variable is set.

- [ ] **Step 1: Write the failing tests** in `select_test.go`, table-driven
  with a hand-built graph (`a` imports `b`, `b` imports `c`, plus
  `internal/platform` importing `c`):
  - `TestChangedPackageSelectsReverseDeps`: change `c/x.go` → GoPackages
    `[a b c internal/platform]`, groups include `database` and `platform`.
  - `TestTestFileSelectsItsPackage`: change `b/x_test.go` → includes `b` and
    `a`.
  - `TestWebOnly`: `web/src/x.vue` → Groups `[browser web]`, no GoPackages,
    `Full=false`.
  - `TestDocsOnly`: `docs/x.md` → no groups, no packages, `Full=false`.
  - `TestFullTriggers`: each of `internal/platform/schema.sql`, `go.mod`,
    `.github/workflows/platform.yml`, `scripts/x.sh`,
    `compat/clients/node/src/candidate-acceptance-run.ts` → `Full=true`, with
    a Reason naming that path.
  - `TestDeletedPackageIsFull`: a changed `.go` path whose directory has no
    package in `graph` → `Full=true` (Review Focus 1).
  - `TestNoBaseIsFull`: `cmd/ci-select` with an unknown `--base` exits 0 and
    prints `"Full":true`, with the Reason `no merge base` (Review Focus 2).
    Test this through a `run(args, git func) error` seam in `main.go`.
  - `TestLabelForcesFull`: `--label-full` → `Full=true`.
  - `TestEveryGroupReachable`: for each of the seven groups, some path in
    `rules.go` selects it.
- [ ] **Step 2: Write the failing tests** in `quarantine_test.go`:
  - `go internal/platform TestFoo #123 2027-01-15` parses.
  - `playwright "record page > logs a call" #124 2027-01-15` parses.
  - A past date fails with `quarantine.txt:3: TestFoo review-by 2026-12-01 has passed`.
  - A missing issue number or a bad kind fails, naming the line
    (Review Focus 5).
  - Two Go entries produce `SkipGo` `^(TestA|TestB)$`.
- [ ] **Step 3:** Run `go test ./internal/ciselect ./cmd/ci-select`. Expect
  FAIL (undefined).
- [ ] **Step 4:** Implement it. `rules.go` holds the path→group table from
  Task 1's D49 rows and the full-trigger patterns from the spec's tier 1
  table. `main.go` builds the graph with `go list -deps -test -json ./...` and
  gets the paths with `git diff --name-only <base>...HEAD`. `CoreRegex` maps
  each package in `ci/core-tests.txt` to `^(T1|T2)$`.
- [ ] **Step 5:** Run the tests: PASS. Run
  `go run ./cmd/ci-select --base origin/main` on this branch: prints
  `"Full":true`, because `.github` and `scripts` will change.
- [ ] **Step 6:** Commit `feat(ci): select affected tests from the diff`.

### Task 3: Harness subsets and quarantine

**Files:**
- Modify: `compat/clients/node/src/candidate-acceptance-database.ts`
- Modify: the browser gate's Playwright invocation (Task 1 records which file)
- Test: the harness's existing node tests for `runGoTests` (find them with
  `grep -rl runGoTests compat/clients/node`)

**Interfaces:**
- Consumes: environment variables set by Task 4 from the Selection:
  `SC_GO_PACKAGES` (space-separated import paths; unset means all),
  `SC_GO_SKIP` (a `go test -skip` regex), `SC_PLAYWRIGHT_SKIP` (a
  `--grep-invert` regex).

- [ ] **Step 1: Write the failing tests:**
  - With `SC_GO_PACKAGES="salescompel/internal/soql salescompel/internal/platform"`,
    the `database` gate's `go test` argv lists only `salescompel/internal/soql`.
  - With `SC_GO_PACKAGES` set to only `internal/platform`, the `database`
    gate passes with zero packages instead of throwing `COVERAGE`. The
    `COVERAGE` throw stays when the variable is unset.
  - `SC_GO_SKIP="^(TestA)$"` adds `-skip ^(TestA)$` to `databaseTestArgs`.
  - `SC_PLAYWRIGHT_SKIP` adds `--grep-invert <re>`.
- [ ] **Step 2:** Run the harness tests
  (`npm --prefix compat/clients/node test`; this runs the unit tests only, not
  the acceptance). Expect FAIL.
- [ ] **Step 3:** Implement. With none of the three variables set, behavior is
  unchanged.
- [ ] **Step 4:** Run the harness tests again: PASS. Run the Node type check.
- [ ] **Step 5:** Commit `feat(ci): let acceptance groups run a package subset`.

### Task 4: Tier 1 workflow

**Files:**
- Modify: `.github/workflows/platform.yml`
- Modify: `.github/workflows/compat.yml` (drop `push: plan-*` only)

**Interfaces:**
- Consumes: `cmd/ci-select` JSON (Task 2) and the harness variables (Task 3).

- [ ] **Step 1:** Change `platform.yml`:
  - Triggers: `pull_request` (types `opened`, `synchronize`, `reopened`,
    `labeled`) and `workflow_dispatch`. Remove `push`. Concurrency key
    `platform-${{ github.event.pull_request.number || github.ref }}`, with
    `cancel-in-progress: true`.
  - `select` job: checkout with `fetch-depth: 0`, setup-go, then
    `go run ./cmd/ci-select --base origin/${{ github.base_ref || 'main' }}`.
    Add `--label-full` when the PR has the `full-ci` label. Write the JSON to
    an output.
  - `core` job: Postgres service as today. Runs
    `go test -p 1 -race -count=1 -skip "$SKIP" -run "<regex>" <pkg>` for each
    `CoreRegex` entry, plus build, vet, gofmt, file-size, web and Node type
    checks, and `npm --prefix web test`.
  - `acceptance` job: matrix over `Groups` (all groups when `Full`), skipped
    when empty, with `SC_GO_PACKAGES` (unset when `Full`), `SC_GO_SKIP` and
    `SC_PLAYWRIGHT_SKIP` from the Selection. Keep the Microsoft-source removal
    from #103, and wrap the apt and browser install in one retry
    (`for i in 1 2; do <cmd> && break; sleep 30; done`). Test steps get no
    retry.
  - Remove the `combine` job. It belongs to the full suite (Task 5).
  - `gate` job: `if: always()`, `needs: [select, core, acceptance]`. It fails
    when any needed job's result is `failure` or `cancelled`. `skipped`
    counts as passing.
- [ ] **Step 2:** Remove the `push:` block from `compat.yml`.
- [ ] **Step 3:** Run the YAML parse check (and `actionlint` if installed).
- [ ] **Step 4:** Commit `ci: run only affected checks on pull requests`.

### Task 5: Tier 2 full suite

**Files:**
- Create: `.github/workflows/full.yml`
- Create: `scripts/ci-full-should-run.sh`

**Interfaces:**
- Produces: a reusable workflow with `workflow_call` input `sha` (string,
  required). Its jobs succeed or are skipped as a whole. Task 7's `release.yml`
  calls it.

- [ ] **Step 1:** Write `scripts/ci-full-should-run.sh MODE SHA`, which prints
  `run=true` or `run=false`, using `gh run list --workflow full.yml`:
  - `MODE=schedule`: `false` only when the newest run with conclusion
    `success` or `failure` has `headSha == SHA`. No runs, or cancelled runs
    only, means `true` (Review Focus 3).
  - `MODE=release`: `false` only when some run with conclusion `success` has
    `headSha == SHA`.
  - `MODE=dispatch`: always `true`.

  Keep it under 40 lines. Test it by running it against the live repo with
  each mode and a made-up SHA: every mode should print `run=true`.
- [ ] **Step 2:** Write `full.yml`:
  - Triggers: `schedule` (`17 7 * * *`), `workflow_dispatch`, and
    `workflow_call` (input `sha`).
  - `check` job: runs the script. The SHA is `inputs.sha` for a call, or
    `main`'s HEAD otherwise.
  - `groups`, `acceptance` and `combine`: today's `platform.yml` jobs, gated
    on `needs.check.outputs.run == 'true'`, checking out that SHA. Use the same
    install retry as Task 4.
  - `report` job: on failure of a scheduled run only, open or update the one
    open issue labeled `ci-full-failure`. Include the run link, the failed jobs
    and `git log --oneline <last green>..<sha>`. On a scheduled success, close
    that issue with a comment. Permissions: `issues: write` on this job only.
- [ ] **Step 3:** YAML parse check. Commit `ci: run the full suite nightly when main moves`.

### Task 6: `salescompel version`

**Files:**
- Create: `internal/buildinfo/buildinfo.go`, `internal/buildinfo/buildinfo_test.go`
- Modify: `cmd/salescompel/main.go` (add the `version` case)

**Interfaces:**
- Produces: `var Version, Commit, Date string`, set with `-ldflags -X
  salescompel/internal/buildinfo.Version=…` (and `.Commit`, `.Date`).
  `func String() string` returns `salescompel <Version> (<Commit>, <Date>)`.
  When the variables are empty it uses `dev`, the commit from
  `debug.ReadBuildInfo` (`vcs.revision`, first 12 characters), and `unknown`.

- [ ] **Step 1:** Test that `String()` prints
  `salescompel 0.1.0 (abc123def456, 2026-12-12T00:00:00Z)` with the variables
  set, and starts with `salescompel dev (` with them unset. Then a
  `cmd/salescompel` test that `version` prints the same line and exits 0.
- [ ] **Step 2:** FAIL. Implement. PASS. Commit `feat: add the version command`.

### Task 7: Builds and the release workflow

**Files:**
- Create: `scripts/dist.sh`, `Dockerfile`, `.dockerignore`
- Create: `internal/release/check.go`, `internal/release/check_test.go`,
  `cmd/release-check/main.go`
- Create: `.github/workflows/release.yml`, `.github/release-docker.md`

**Interfaces:**
- Consumes: `internal/buildinfo` (Task 6) and `full.yml` `workflow_call`
  (Task 5).
- Produces: `func Check(tags []string, changelog []byte, onMain bool, branch string) (version string, err error)`.
  `version == ""` with a nil error means a dry run.

- [ ] **Step 1: Write the failing tests** for `Check` (Review Focus 4):
  - no `v*` tags → `""`, nil (dry run);
  - `v0.1.0` and a changelog with `## [0.1.0]` → `0.1.0`;
  - `v0.1.0-rc.1` → `0.1.0-rc.1`;
  - two `v*` tags → error `commit has 2 release tags: v0.1.0, v0.1.1`;
  - `vfoo` → error `tag vfoo is not semver`;
  - no changelog section → error `CHANGELOG.md has no ## [0.1.0] section`;
  - branch `release` with `onMain=false` → error
    `release commit is not on main`; branch `release/0.1` skips that check.
- [ ] **Step 2:** FAIL. Implement `Check`. `cmd/release-check` reads the tags
  with `git tag --points-at HEAD`, the on-main state with
  `git merge-base --is-ancestor HEAD origin/main`, and the branch from
  `GITHUB_REF_NAME`. It prints `version=<v>` for `$GITHUB_OUTPUT`. PASS.
- [ ] **Step 3:** Write `scripts/dist.sh`, adapted from zeroauthy's:
  - Build the web app once (`npm ci --prefix web && npm --prefix web run build`).
  - Binary `salescompel`, ldflags set the three `buildinfo` variables
    (`Date` is the commit time in RFC 3339).
  - Archive contents: `salescompel`, `web/dist/`, `LICENSE`, `NOTICE`,
    `THIRD_PARTY_NOTICES.md`, `README.md`, `CHANGELOG.md`.
  - If Task 1 found the web build not byte-identical, record the difference as
    a G49 row, and still make the archive steps deterministic.
  - Run it twice locally with version `0.0.0-dev`. The two `SHA256SUMS` files
    must be identical.
- [ ] **Step 4:** Write the `Dockerfile`, adapted from zeroauthy's:
  - `--platform=$BUILDPLATFORM` stages: a Node stage builds `web/dist`, a Go
    stage cross-compiles.
  - Runtime `gcr.io/distroless/static-debian12:nonroot`, holding the binary
    and `/usr/share/salescompel/web`.
  - `ENTRYPOINT ["/salescompel"]`,
    `CMD ["serve","--addr",":8080","--assets","/usr/share/salescompel/web"]`.
  - OCI labels as in zeroauthy, license from `LICENSE`.
  - Run `docker build --build-arg VERSION=0.0.0-dev -t sc-dev .` and
    `docker run --rm sc-dev version`. It prints `salescompel 0.0.0-dev (`.
- [ ] **Step 5:** Write `release.yml`, adapted from zeroauthy's:
  - Trigger: `push` to `release` and `release/**`.
  - Jobs: `version` (runs `cmd/release-check`), `full-suite`
    (`uses: ./.github/workflows/full.yml` with `sha: ${{ github.sha }}`),
    `binaries` (`dist.sh`, uploads the artifacts), `approve`
    (`environment: production`; needs version, full-suite and binaries; skipped
    when the version is empty), `image` (buildx for amd64 and arm64; tags
    `X.Y.Z`, plus `X.Y` and `latest` for non-prereleases only; provenance and
    SBOM), `publish` (`sha256sum -c`, attest the archives,
    `gh release create` with the changelog section and
    `.github/release-docker.md` as notes, `--prerelease` for `-rc`/`-beta`).
  - Permissions: `contents: read` by default. `image` gets `packages: write`,
    `id-token: write` and `attestations: write`. `publish` gets
    `contents: write`, `id-token: write` and `attestations: write`.
- [ ] **Step 6:** `go test ./internal/release`, then the YAML parse check.
  Commit `feat: build and publish releases after maintainer approval`.

### Task 8: Docs and rules

**Files:**
- Create: `CHANGELOG.md` (Keep a Changelog). `## [Unreleased]` summarizes
  Plans 25–56 by milestone, a short user-facing list with links to the compat
  records, plus an "Upgrading" note: take a backup first; rollback is restore
  plus the previous binary.
- Create: `RELEASING.md`, adapted from zeroauthy's:
  - Short and long methods, one-time setup, release candidates, patch lines,
    the dry run, and what to do when something goes wrong.
  - Building locally.
  - An "Upgrade and rollback" section: migrations only move forward, and the
    binary refuses a newer schema (`database migration version is newer than binary`).
  - A line saying the first release waits for Plans 48 and 50.
- Modify: `AGENTS.md`:
  - Rewrite "Plan verification in CI": open a PR to start CI. Tier 1 is the
    merge gate; `full-ci` forces the full suite; the full suite runs nightly
    and before releases.
  - Add quarantine rules.
  - Replace "work stays on `main`" with: code reaches `main` only through a PR
    that passes `gate`; the maintainer may push docs-only changes directly.
- Modify: `CONTRIBUTING.md`: the same rules, written for contributors.
- Modify: `docs/paths/README.md` and the roadmap's §10 item 2: record the
  replacement rule and Plan 49's status.
- Modify: `openspec/changes/plan-49-release-pipeline/tasks.md`: check off the
  tasks.

- [ ] **Step 1:** Write them. Run the file-size check and the DCO check.
- [ ] **Step 2:** Commit `docs: release process and the two-tier CI rules`.

### Task 9: Finish (controller, after the PR merges)

- [ ] Open the PR (`Closes #39`). `pull_request` runs the PR's own workflow
  files, so this PR is the first tier 1 run. Because it changes `.github`, it
  selects the full suite.
- [ ] After green CI and merge:
  - Add `gate` to the "Protect Main" ruleset's required checks, keeping
    `sign-off`.
  - Add `refs/heads/release/**` to "Protect Release".
  - Create the `production` environment: required reviewer `thomasmeadows`,
    deployment branches `release` and `release/**`.
  - Create the `ci-full-failure` and `full-ci` labels.
- [ ] Start `full.yml` by hand once, and confirm its `check` job and the
  failure report work.
- [ ] Do not push to `release` and do not tag. The first release waits for
  Plans 48 and 50 (maintainer, 2026-12-12).
- [ ] Update the memory note "work on main until the release branch": code now
  goes through PRs gated by `gate`.
