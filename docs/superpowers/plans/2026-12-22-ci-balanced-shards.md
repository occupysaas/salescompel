# Balanced CI Shards Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Bring the database, platform and api CI jobs to about 15 minutes, with shards that grow with the suite.

**Architecture:** A checked-in timings file drives a pure assignment of Go tests to bins. Each `go-N` job runs two bins at once, each on its own database. The api client flows split into two groups. The catalog loads its fields in one query.

**Tech Stack:** TypeScript acceptance harness (`compat/clients/node`), Go selector (`internal/ciselect`), GitHub Actions, PostgreSQL 17.

**Spec:** [2026-12-22-ci-balanced-shards-design.md](../specs/2026-12-22-ci-balanced-shards-design.md)

**Changed while building:** a lane aims for 450 seconds on a fast runner, not
720, because two lanes on one CI runner take 1.3 to 2.1 times as long. An
unlisted test is hashed, with no default weight. A package without times counts
10 seconds. The times files are named `go-times-acceptance-<group>.json`. The
metadata flows stay in `oauth`. Plan 82's tests keep their own tenants, because
sharing one saved no time.

## Global Constraints

- No test, required coverage or `-race` run is dropped. Every listed test belongs to exactly one bin and must report a result.
- `gate` stays the required check. Selection by affected package still works.
- No wall-clock limit fails a test or a pull request. 15 minutes is a starting point, not a limit.
- Bin target: 720 seconds. Lanes per job: 2. Default weight of an unlisted test: 3 seconds.
- No source file over 500 lines. Commits signed off. `npm --prefix compat/clients/node run check` passes before each push.
- No full Go suite, acceptance or Playwright run on the local machine.
- The branch already contains `plan-82-territories` (#174, at `434a7adc`), by maintainer request, so its tests are timed and sharded from the start. #174 reaches `main` first, through its own review and `gate`. Merge its branch again if it moves. Don't open PR 1 before #174 has merged.
- Work in `/home/thomas/code/salescompel-ci-shards`, never the shared checkout.

## Review Focus

- A new test missing from the timings file: it runs in exactly one bin (Task 2).
- A listed test that was renamed or deleted: ignored, never `COVERAGE` (Tasks 2, 3).
- One lane fails while the other passes: the job fails and names the failed test (Task 3).
- A small change selecting one leaf package: one Go job, not all of them (Task 4).
- A field row whose name is missing from the definitions: ignored, as today (Task 7).

## Files

| File | Responsibility |
|---|---|
| `ci/go-test-times.json` | `{"shards": n, "tests": {"<package> <Test>": seconds}}`, sorted keys |
| `compat/clients/node/src/candidate-acceptance-go-shards.ts` | Pure assignment. Replaces `candidate-acceptance-platform.ts` |
| `compat/clients/node/src/candidate-acceptance-go-lanes.ts` | Lane databases and running two lanes |
| `compat/clients/node/src/candidate-acceptance-go-times.ts` | Extract times from `go test -json` and merge them into the file |
| `scripts/ci-refresh-test-times.sh` | Download a run's times and rewrite the file |

---

## PR 1: shards, api split, visibility

### Task 1: Record the times

**Files:** Create `candidate-acceptance-go-times.ts`, `scripts/ci-refresh-test-times.sh`, `compat/clients/node/test/candidate-acceptance-go-times.test.ts`. Modify `candidate-acceptance-run.ts` (the `kind === "go"` branch of `load`), `candidate-oauth-worker.ts` (`passed`), both workflows' upload step.

**Interfaces:**
- Produces: `goTestTimes(text: string): Record<string, number>` (top-level tests only, key `"<package> <Test>"`, passes only)
- Produces: `mergeTimes(parts: Record<string, number>[]): {shards: number; tests: Record<string, number>}` with `shards = max(1, ceil(total / 1440))`, seconds rounded to 0.1

- [ ] **Step 1: Failing tests.** A subtest and a failed test are left out. `mergeTimes([{"p A": 1000}, {"p B": 500.04}])` equals `{shards: 2, tests: {"p A": 1000, "p B": 500}}`. `mergeTimes([])` throws `RESULT`, so a bad download never empties the file.
- [ ] **Step 2:** Run `cd compat/clients/node && node --import tsx --test test/candidate-acceptance-go-times.test.ts`. Expected: FAIL, module not found.
- [ ] **Step 3:** Implement both. `load` writes the times to `<out without .json>-times.json` beside the report. The upload `path` lists both files.
- [ ] **Step 4:** The worker's log line becomes `OAuth passed: <step> +<seconds since the previous step>s`. Its output is printed at the end, so CI timestamps cannot show this.
- [ ] **Step 5:** The script takes a run ID, uses `gh run download` into a new temporary directory, merges every `*-times.json` and writes `ci/go-test-times.json`. It refuses a run whose conclusion is not `success`.
- [ ] **Step 6:** Tests pass. Commit `ci: record how long each Go test takes`.
- [ ] **Step 7:** Push the branch without a pull request and dispatch `platform.yml` on it once (`gh workflow run platform.yml --ref ci-balanced-shards`). When it is green, run the script and commit `ci/go-test-times.json`. Note the per-flow api times for Task 5.

### Task 2: Assign tests to bins

**Files:** Create `candidate-acceptance-go-shards.ts` and `test/candidate-acceptance-go-shards.test.ts`.

**Interfaces:**
- Produces: `type GoGate = `go-${number}``, `goGates: readonly GoGate[]` (from the file's `shards`), `isGoGate(id: string | undefined): id is GoGate`
- Produces: `interface Plan { bins: number; packageBin: Map<string, number>; testBin: Map<string, number> }`
- Produces: `planBins(times: Record<string, number>, shards: number, packages?: string[]): Plan`
- Produces: `binOf(plan: Plan, pkg: string, test: string): number`
- Produces: `binsOf(gate: GoGate): [number, number]` (`go-1` is `[0, 1]`)
- Produces: `packagesFor(plan: Plan, bin: number, all: string[]): string[]`

Algorithm: `bins = shards * 2`. A package of up to 360 seconds is one item, which avoids linking it in several jobs. A larger package gives one item per test. Sort items by weight descending, then name, and put each in the lightest bin, lowest index on a tie. An unlisted test follows its package's bin, or, in a split package, FNV-1a of `"<pkg> <test>"` modulo `bins`. An unlisted package uses FNV-1a of its name. `packagesFor` returns packages placed whole in the bin plus every split package.

- [ ] **Step 1: Failing tests.**
  - Every test of a 3,000-test sample gets exactly one bin, and the same one when the input order is shuffled.
  - The heaviest bin is within 10% of the lightest for the checked-in file.
  - An unlisted test in a whole package gets that package's bin. In a split package its bin is in range, and `packagesFor` for that bin includes the package.
  - With `packages` given, only those packages carry weight.
- [ ] **Step 2:** Run the file. Expected: FAIL.
- [ ] **Step 3:** Implement. Move `listedTests` here.
- [ ] **Step 4:** Tests pass. Commit `ci: assign Go tests to balanced bins`.

### Task 3: Run two lanes per job

**Files:** Create `candidate-acceptance-go-lanes.ts` and its test. Modify `candidate-acceptance-{ids,groups,contract,selection,database,database-coverage,run}.ts` and `compat/schemas/candidate-acceptance.schema.json`. Delete `candidate-acceptance-platform.ts` and its test. Update the tests that name `database` or `platform-N`.

**Interfaces:**
- Consumes: Task 2.
- Produces: `prepareLane(c: GateContext, lane: 0 | 1): Promise<NodeJS.ProcessEnv>`. Lane 0 returns `c.env`. Lane 1 creates `<database>_lane2`, runs `schemafixture bootstrap` with its own 24-hex run ID (role names carry that ID) and returns the four database variables for it.
- Produces: `cleanupLane(c: GateContext): Promise<void>`, which drops lane 1's database and roles
- Produces: `runGoShard(gate: GoGate, command: Command, load: Load, lanes: [NodeJS.ProcessEnv, NodeJS.ProcessEnv], selection?: Selection & {runId: string}): Promise<ParsedResult>`
- `Selection` gains `goShards?: number`, from `SC_GO_SHARDS`.

Coverage: `databaseCoverageByPackage` and `platformCoverage` merge into `goCoverageByPackage`. A gate's required tests are those whose bin belongs to it under the same `planBins` call, so the combine step derives them from the file alone. `database/vet` becomes `go/vet`, run and required in `go-1`. The allowed skips `TestSearchPerformance` and `TestReportPerformance` apply to every Go gate.

- [ ] **Step 1: Failing tests** with a fake command, as in the old platform test:
  - Two lanes run at once: the second starts before the first resolves.
  - Each lane's `-run` pattern and environment match its bin, and the arguments include `-race`, `-count=1` and `-p 1`.
  - Dropping one listed test's result gives `COVERAGE`. A name in the file that `-list` does not print gives no error.
  - A failed test in lane 1 fails the gate while lane 0 passes.
  - The union over all gates of required coverage equals `goCoverageByPackage` plus `go/vet`, with no overlap.
  - Every name in `goCoverageByPackage` is in `ci/go-test-times.json`.
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Implement. List each lane's packages with `go test -race -list . <packagesFor>`, reading names up to each `ok  <package>` line. The two listings run one after the other, because they compile. Then run both lanes with `Promise.all`. Merge with `mergeGateResults`. A lane with no tests is skipped. A gate with none returns an empty passing result only when `goPackages` narrowed the selection.
- [ ] **Step 4:** Schema: groups and gates accept `^go-[1-9][0-9]?$` in place of the old names. Budgets of 110 minutes and command timeouts of 100 minutes apply to Go gates.
- [ ] **Step 5:** `npm --prefix compat/clients/node run check` passes. Commit `ci: run Go tests in balanced shards, two lanes each`.

### Task 4: Select shards

**Files:** Modify `internal/ciselect/{rules,select}.go`, `select_test.go`, `cmd/ci-select/main.go` and `main_test.go`, both workflows, `candidate-acceptance-workflow.test.ts`.

**Interfaces:**
- `Inputs` gains `Shards int` and `Times map[string]float64`. `Selection` gains `GoShards int`.

- [ ] **Step 1: Failing Go tests.** A change to a leaf package with 100 seconds of tests selects only `go-1`, with `GoShards == 1`. A full selection gives every shard. Packages totalling 3,000 seconds give `GoShards == 3`. The count never exceeds `Shards`. A docs-only change gives none.
- [ ] **Step 2:** Run `go test ./internal/ciselect ./cmd/ci-select`. Expected: FAIL.
- [ ] **Step 3:** Implement `GoShards = clamp(ceil(seconds / 1440), 1, Shards)`. A package without times counts 60 seconds. `ci-select` reads `ci/go-test-times.json`.
- [ ] **Step 4:** Workflows: pass `SC_GO_SHARDS`, and give groups starting with `go-` the 130 minute timeout. The full workflow leaves `SC_GO_SHARDS` unset, so it uses the file's count.
- [ ] **Step 5:** Tests pass. Commit `ci: choose the number of Go shards from the change`.

### Task 5: Split api

**Files:** Modify `candidate-acceptance-{ids,groups,contract,oauth-steps,run}.ts`, `candidate-oauth.ts`, `candidate-oauth-worker.ts`, the schema, `internal/ciselect/rules.go` and `select.go` (`data` wherever `api` is selected).

**Interfaces:**
- Produces: gate and group `data`. `runOAuthGate(c: GateContext, part: "oauth" | "data"): Promise<ParsedResult>`
- Group `api` keeps `oauth`, `schema` and `restart`.

`data` requires `laterOauthSteps` without `limitSteps`. `limitSteps` stay in `oauth`, whose process restarts the server for them. If Task 1's times leave the two parts more than four minutes apart, move whole entries of `laterOauthFlows` until they are closer, keeping run order.

- [ ] **Step 1: Failing tests.** Required coverage of `oauth` plus `data` equals the old `oauth` list with no overlap. `groupOf("data") === "data"`, `needsServer("data")` is true and `includesGate("group", "data", "restart")` is false. A Go selector test expects `data` beside `api`.
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Implement. Both parts provision users and log in. In `data` those setup steps are checked but not recorded. `auditGroupEvidence` runs for both. Only `oauth` stores restart state.
- [ ] **Step 4:** Offline check passes. Commit `ci: split the api client flows into two groups`.

### Task 6: Cache Chromium, show job times, open the pull request

**Files:** Modify both workflows and the workflow test, `docs/compat/plan-15-candidate-acceptance.md`, `docs/compat/plan-49-release-pipeline.md`, `AGENTS.md` ("Plan verification in CI": how to refresh times).

- [ ] **Step 1: Failing workflow test.** The acceptance job has an `actions/cache` step (pinned by commit SHA) for `~/.cache/ms-playwright`, keyed on `web/package-lock.json`. The install step runs `playwright install chromium`, tries a headless launch, and only on failure runs `playwright install --with-deps chromium`, with the existing retry.
- [ ] **Step 2:** Implement. Add a `combine` step in `full.yml` that writes group times and the 15 slowest Go tests to `GITHUB_STEP_SUMMARY`. It has `continue-on-error: true`.
- [ ] **Step 3:** Run the offline check, `go vet ./...`, `gofmt -l .`, `sh scripts/check-file-size.sh` and `go test ./internal/ciselect ./cmd/ci-select`. Commit.
- [ ] **Step 4:** Merge `origin/main`, push and open the pull request with the `full-ci` label.
- [ ] **Step 5: Accept on evidence.** Compare with run 51124048260: every group passes, and the union of Go tests reported equals `go test -list` output. Record each job's minutes in the pull request. Rerun once. If a test fails only with two lanes, find the shared state and fix it. If that is not practical, set lanes to 1 and raise `shards`.

---

## PR 2: catalog load

### Task 7: One field query

**Files:** Modify `internal/metadata/catalog.go` (the per-object loop in `LoadSnapshot`). Test in `internal/metadata/catalog_fields_test.go`.

- [ ] **Step 1: Failing test** `TestLoadSnapshotReadsFieldsOnce`: seed a tenant, load through a `pgx.Tx` wrapper that counts `Query` calls whose SQL reads `physical_column` from `sc_catalog.fields`, and expect 1. In the same test, every field's `ID` and `Column` equal the stored row's, and an extra row whose name is in no definition changes nothing.
- [ ] **Step 2:** Run it against a new container on port 55499 (roles as in the local test database notes). Expected: FAIL, count is the number of objects.
- [ ] **Step 3:** Replace the loop's query with `SELECT object_id,id,api_name,physical_column FROM sc_catalog.fields WHERE tenant_id=$1`, matching rows through a map keyed by object ID and field name. Check the `Scan` error, which today is ignored.
- [ ] **Step 4:** The test passes, as do `go test -race ./internal/metadata` and `go test -race ./internal/platform -run 'Describe|Catalog|Layout'`. Remove the container. Commit, push and open the pull request.

---

## PR 3: open plans

### Task 8: Guidance and briefs

**Files:** Modify `AGENTS.md` (new section "Keeping tests fast"), `docs/paths/README.md` (one line pointing to it) and the brief of every open `path` issue. Recheck the list with `gh issue list --label path --state open` first.

AGENTS.md text, as guidance rather than limits:

1. Test logic without a database where the behavior does not need one, with `t.Parallel()`.
2. Use one tenant for related cases, with subtests, instead of one per case.
3. Page, batch and limit tests lower the limit through a seam instead of creating thousands of records.
4. Put new behavior in its own package. Add to `internal/platform` only what tests its HTTP or store surface.
5. Cover each client journey once in acceptance, and its variations in Go.
6. Refresh `ci/go-test-times.json` when shards drift apart. A new test needs no entry.

Each brief gains `## Keeping tests fast` before `## How to start`, two to four lines naming that plan's own risk:

| Briefs | Content |
|---|---|
| 106, 108, 109, 112 | Corpus and unit tests in `internal/apex` with no database, parallel. `internal/apex` does not import `internal/platform`. |
| 107, 110, 111, 113, 118, 120, 121 | Language cases use a fake host. Database tests cover only the boundary, sharing one tenant per file. |
| 114, 115, 116, 117, 119 | A fake clock and local listeners, never real waits. One acceptance journey each. |
| 122 | Limits are lowered through a seam. Real resource exhaustion runs only with `TIMING_TESTS=1`. |
| 123 | Workloads run in their own acceptance group, selected by `internal/apex/**`, not inside `api` or `data`. |
| 88, 89, 90, 91, 92 | Envelope and CSV parsing without a database. Batch limits lowered through a seam. Data Loader gets its own group, because it needs a JVM. |
| 93, 94, 95, 96, 97, 98 | Wait on a notification, not a sleep. Replay and retention use a fake clock. |
| 99, 100, 101, 102, 103 | Response shapes compared against one seeded tenant per file. GraphQL parsing without a database. |
| 104, 105 | Local HTTP listeners. Schema parsing without a database. |
| 85 | The cutover rehearsal reuses one loaded tenant for all its checks. |

Plan 82 is already built, so it gets a fix instead of advice. Look up its tests (`TestTerritory*`, `TestDeployTerritories`, `TestLoadTerritories`) in `ci/go-test-times.json`. Where cases each build their own tenant, share one through subtests and keep every assertion. Update the test list in `docs/superpowers/plans/2026-12-19-plan-82-territories.md` and `docs/compat/plan-82-territories.md` to match, and correct its "awaits review" note in `docs/paths/README.md` once #174 has merged.

- [ ] **Step 1:** Read each brief and write its section from the table, adjusted to its own scope.
- [ ] **Step 2:** `for f in <briefs>; do grep -c '^## Keeping tests fast' $f; done` prints 1 for each.
- [ ] **Step 3:** Commit `docs: keep tests fast in the open plans`, push and open the pull request. The Plan 82 test changes are their own commit, after `go test -race` passes for the touched packages. Issues link to the briefs, so they need no edits.
