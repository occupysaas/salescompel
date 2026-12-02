# Plan Acceptance in CI Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Run the full candidate acceptance once per finished plan in GitHub Actions. Gate groups run as parallel jobs, and a combine job produces one plan verdict.

**Architecture:**
- A group registry maps the 13 gates to 6 groups. `runAcceptance` gains a `group` scope that runs one group's gates, with `bindings` and `cleanup` around them.
- A combine module merges the group reports into one `full`-scope report under today's rules.
- `platform.yml` builds its matrix from `--json`, uploads each group report, and runs the combine job.

**Tech Stack:** TypeScript (Node 22/24, tsx, node:test), GitHub Actions, the existing harness in `compat/clients/node/src/candidate-acceptance-*.ts`.

**Spec:** `docs/superpowers/specs/2026-12-02-plan-acceptance-in-ci-design.md`

## Global Constraints

- Groups (exact names and members):
  - `database` = [database]
  - `lab` = [lab]
  - `web` = [web, preview]
  - `clients` = [jsforce, python, cli]
  - `api` = [oauth, schema, restart]
  - `browser` = [connected-browser]
- `bindings` and `cleanup` run in every group and belong to none.
- Every gate other than `bindings` and `cleanup` is in exactly one group. A gate in no group, or in two, fails a unit test and fails `--json`.
- The combined report must require exactly what one `full` run requires today: same `gateIDs`, same `requiredCoverage`, same cleanup and eligibility rules (`aggregateReport`).
- Never run the acceptance script or Playwright suites locally (AGENTS.md, "Plan verification in CI"). Implementers run unit tests, typecheck, `sh scripts/check-file-size.sh` and `sh scripts/check-dco.sh main HEAD` only. Real verification: push the finished branch `plan-acceptance-in-ci`.
- No source file over 500 lines. `candidate-acceptance-run.ts` is at 473 lines, so new logic goes in new files.
- No new dependencies.
- Workflow permissions stay `contents: read`. Keep the existing action versions (`actions/checkout@v4`, etc.).
- Every commit `git commit -s`, with the `Signed-off-by` line last in the trailer block.

## Review Focus

1. A gate missing from every group report must make the combined outcome `blocked`, never `passed`. Test in Task 2.
2. Group reports from different commits or source trees must be rejected. Test in Task 2.
3. Two reports for the same group, or a report for an unknown group, must be rejected. Test in Task 2.
4. A cancelled or failed group job leaves no artifact. The combine job must still run and report `blocked` for that group's gates. Workflow `if: always()` in Task 3, plus a Task 2 test with a missing group.
5. A `workflow_dispatch` `group` input must not inject shell. Pass it through `env:` and validate it against `--json` before use. Task 3.

---

### Task 1: Group registry and group scope

**Files:**
- Create: `compat/clients/node/src/candidate-acceptance-groups.ts`
- Modify:
  - `compat/clients/node/src/candidate-acceptance-contract.ts`: `Scope`, `scopeGates`, `aggregateReport`, the report's `group` field
  - `compat/clients/node/src/candidate-acceptance-run.ts`: skip gates outside the group
  - `compat/clients/node/src/candidate-acceptance-command.ts`: `group <name>`, `--list`, `--json`
  - `compat/schemas/candidate-acceptance.schema.json`
  - `scripts/check-candidate-acceptance.sh`
- Test: `compat/clients/node/test/candidate-acceptance-groups.test.ts`

**Interfaces:**
- Produces, all in `candidate-acceptance-groups.ts`:
  - `export const groupIDs = ["database","lab","web","clients","api","browser"] as const; export type GroupID`
  - `export const acceptanceGroups: Record<GroupID, readonly GateID[]>`
  - `export function groupOf(gate: GateID): GroupID | null`, which returns null for bindings and cleanup
  - `export function validateGroups(): void`, which throws when a gate is unassigned or duplicated
  - `export function groupGates(g: GroupID): GateID[]`, which returns `["bindings", ...members, "cleanup"]`
- `Scope` becomes `"full" | "candidate-only" | "group"`. `AcceptanceReport` gains `group?: GroupID`, required when `scope === "group"`. `scopeGates(scope, group?)` returns `groupGates(group)` for the group scope.
- `aggregateReport` for the group scope works like this:
  - `required` is the group's gates.
  - `acceptanceEligible` is always false.
  - The outcome is `passed` when every required gate passed and cleanup is verified. Otherwise it is `failed` or `blocked`, as today.
- `AcceptanceOptions` gains `group?: GroupID`.
- CLI forms:
  - `candidate-acceptance-command.ts group <name> --out <file>`
  - `--list`: prints `group: gate gate…` lines, exit 0
  - `--json`: prints `["database","lab",…]`, exit 0
  - an unknown group name exits 1
- The script `scripts/check-candidate-acceptance.sh` forwards its args. Bare `--out x` keeps running `full`. A first argument of `--group <name>`, `--list` or `--json` maps to the forms above.

- [ ] **Step 1: Write failing tests** in `candidate-acceptance-groups.test.ts`:
  - `every gate except bindings and cleanup is in exactly one group`: walk `gateIDs` and assert `groupOf` is non-null and the gate is counted once.
  - `validateGroups rejects a duplicated gate`: build a mutated copy and assert it throws.
  - `group scope aggregates only its gates`: an `api` report with oauth, schema, restart, bindings and cleanup passed and the rest `not-run` gives outcome `passed` and acceptanceEligible false.
  - `group scope fails when a member gate is not-run`: same report with restart `not-run` gives `blocked`.
  - `command --json prints the group ids`: call `candidateAcceptanceMain(["--json"], {})` with stdout captured and assert the JSON equals `groupIDs`.
  - `command rejects an unknown group`: `candidateAcceptanceMain(["group","nope","--out","/tmp/x.json"], {})` returns 1.
- [ ] **Step 1b: Check cross-gate state.** Read each server gate (`runNativeCLI`, `runOAuthGate`, `runSchemaGate`, the restart verifiers, the browser leg) and list any state a gate needs from an earlier gate outside its own group. `restart` needing `oauth` and `schema` is known and is why `api` holds all three. If you find another dependency, stop and report NEEDS_CONTEXT with the evidence. Don't regroup on your own.
- [ ] **Step 2:** Run `npm --prefix compat/clients/node test -- test/candidate-acceptance-groups.test.ts`. Expected: FAIL, module not found.
- [ ] **Step 3: Implement.**
  - In `runAcceptance`, wrap each `step(id, …)` so it runs only when `scopeGates(scope, group)` includes `id`. The `full`/`candidate-only` paths must behave exactly as before.
  - Start the candidate server only when the group has a server gate (clients, api, browser). `prepareCandidate` and the bindings step always run.
  - Keep `run.ts` under 500 lines: put the include check and `needsServer(group)` in `candidate-acceptance-groups.ts`.
  - Update the JSON schema: add `"group"` to the scope enum and an optional `group` string enum. When the scope is `group`, the source tree must still be clean.
- [ ] **Step 4:** Run the groups test, then the full Node suite and typecheck: `npm --prefix compat/clients/node test && npm --prefix compat/clients/node run typecheck`. Expected: all pass, with no change to existing acceptance tests.
- [ ] **Step 5:** Commit `feat: run candidate acceptance one gate group at a time`.

### Task 2: Combine group reports

**Files:**
- Create: `compat/clients/node/src/candidate-acceptance-combine.ts`
- Modify:
  - `candidate-acceptance-command.ts`: the `combine --out <file> <report…>` form
  - `compat/schemas/candidate-acceptance.schema.json`: an optional `groups` array
- Test: `compat/clients/node/test/candidate-acceptance-combine.test.ts`

**Interfaces:**
- Consumes: `GroupID`, `acceptanceGroups`, `groupGates` (Task 1); `newReport`, `aggregateReport`, `validateAcceptanceReport` (contract).
- Produces: `export function combineGroupReports(reports: AcceptanceReport[]): AcceptanceReport`, which returns a `scope: "full"` report.
  - Each input must pass `validateAcceptanceReport`, have `scope === "group"`, and name a known group.
  - No group may appear twice. Otherwise throw `Error("RESULT")`.
  - All inputs must share `bindings.revision`, `bindings.source`, `bindings.clean === true` and identical `bindings.tools`. Otherwise throw `Error("SOURCE")`.
  - Each gate's result comes from the report of its owning group.
  - The gates of a missing group stay `not-run`, which makes the outcome `blocked` through `aggregateReport`.
  - `bindings` passes only when it passed in every input. The same goes for `cleanup`.
  - Combined cleanup:
    - `verified` = every input verified;
    - `processesStopped` = every input stopped;
    - `records` and `unknownIntents` = sums;
    - `retainedPrincipals` = any input retained them.
  - `binary` and `assets` must be equal across inputs. Otherwise throw `Error("SOURCE")`.
  - `evidence` is the concatenation of all inputs' evidence.
  - `groups` holds `{ group, runId, outcome }[]`.
  - The `runId` is new.
  - `startedAt` is the earliest input start and `finishedAt` the latest input finish.
  - The result goes through `aggregateReport`.

- [ ] **Step 1: Write failing tests** in `candidate-acceptance-combine.test.ts`, using a fixture builder that makes a passing group report for a given group and revision:
  - `six passing groups combine to a passed, eligible full report`
  - `a missing group yields blocked with that group's gates not-run`
  - `a duplicated group is rejected` (RESULT)
  - `reports from different revisions are rejected` (SOURCE)
  - `a failed gate in one group makes the combined outcome failed`
  - `combined report validates against the schema`
- [ ] **Step 2:** Run the combine test. Expected: FAIL, module not found.
- [ ] **Step 3: Implement** `combineGroupReports` and the `combine` CLI form.
  - The CLI reads every JSON file given and writes the combined report through `publishAcceptanceReport`.
  - Exit codes: 0 passed, 1 failed, 2 blocked or invalid.
- [ ] **Step 4:** Run the combine test, the full Node suite and typecheck. Expected: PASS.
- [ ] **Step 5:** Commit `feat: combine group acceptance reports into one plan verdict`.

### Task 3: Plan-branch workflow with a group matrix

**Files:**
- Modify:
  - `.github/workflows/platform.yml`
  - `.github/workflows/compat.yml` (triggers only)
- Test: `compat/clients/node/test/candidate-acceptance-workflow.test.ts`, which parses the YAML with the existing `yaml` dependency.

**Interfaces:** Consumes the `--json`, `--group` and `combine` CLI forms (Tasks 1–2).

- `platform.yml` triggers:
  - `push` with `branches: ["plan-*"]`
  - `pull_request`
  - `workflow_dispatch` with input `group` (string, optional, default empty)
- `platform.yml` concurrency: `group: platform-${{ github.ref }}`, `cancel-in-progress: true`.
- `platform.yml` jobs:
  - `groups`: outputs `jobs`. If `inputs.group` is set, the output is that single group, validated against `--json` through `env: GROUP`. Otherwise it is the full `--json` list.
  - `acceptance`: `needs: groups`, a matrix over `fromJSON(needs.groups.outputs.jobs)`, `fail-fast: false`, a postgres service, and the existing setup steps. Run `scripts/check-candidate-acceptance.sh --group "$GROUP" --out "$RUNNER_TEMP/acceptance-$GROUP.json"` and upload artifact `acceptance-<group>` with `if: always()`. Timeout 20 minutes.
  - `combine`: `needs: acceptance`, `if: always() && inputs.group == ''`. Download all `acceptance-*` artifacts, run `combine --out "$RUNNER_TEMP/candidate-acceptance.json" …`, upload `candidate-acceptance-summary`, and fail the job when the outcome isn't `passed`.
- `compat.yml` triggers: replace the bare `push:` with `push: branches: ["plan-*"]`. Keep `pull_request` and the existing `workflow_dispatch` inputs.
- `file-size.yml` and `dco.yml` stay unchanged.

- [ ] **Step 1: Write failing tests** in `candidate-acceptance-workflow.test.ts`:
  - `platform workflow runs only on plan branches, pull requests and dispatch`
  - `platform matrix comes from the groups job`
  - `dispatch group input reaches the shell only through env`: no `${{ inputs.group }}` inside any `run:` string
  - `combine job runs even when a group fails` (`if` contains `always()`)
  - `compat workflow no longer runs on every push`
- [ ] **Step 2:** Run it. Expected: FAIL.
- [ ] **Step 3:** Edit both workflows as specified.
- [ ] **Step 4:** Run the workflow test and the full Node suite. Expected: PASS.
- [ ] **Step 5:** Commit `ci: run plan acceptance as parallel group jobs on plan branches`.

### Task 4: Documentation

**Files:**
- Modify: `CONTRIBUTING.md` (the testing or workflow section)
- Modify: `docs/compat/README.md`, or the page that documents `check-candidate-acceptance.sh` (grep for it)

- [ ] **Step 1:** Document:
  - the six groups;
  - `--list`, `--json` and `--group`;
  - that acceptance runs in CI on `plan-*` pushes, pull requests and manual dispatch, with an optional single group;
  - that the combine job gives the plan verdict;
  - that contributors' pull requests run it automatically.

  Don't edit AGENTS.md: its "Plan verification in CI" section already covers agents.
- [ ] **Step 2:** Run `sh scripts/check-file-size.sh`. Expected: ok.
- [ ] **Step 3:** Commit `docs: describe group acceptance runs in CI`.

### Verification (controller, after the final review)

Push the finished branch as `plan-acceptance-in-ci`. Then wait on the `Platform candidate` run with one blocking `gh run watch` (no polling). Pass means all six group jobs and the combine job are green, and the combined summary's `outcome` is `passed`.
