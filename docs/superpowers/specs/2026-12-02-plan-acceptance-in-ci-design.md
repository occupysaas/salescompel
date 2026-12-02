# Plan acceptance in CI — short design

Status: draft for maintainer approval (2026-12-02).

## Intent

Validate each plan once, when it's finished, and not on every commit. The
full candidate acceptance runs only in GitHub Actions, so work on the next
plan can start while it runs. The model is zeroauthy's `plan-branch.yml`
together with its per-suite CI matrix.

## Goals

- Acceptance runs on a finished plan's `plan-*` branch push, on pull
  requests, and on a manual trigger. It no longer runs on every push to
  every branch.
- Inside one run, the gates run as parallel jobs. One failing area doesn't
  hide the results of the others.
- A final job combines the job results into one pass/fail for the plan,
  tied to one commit.
- A manual run can target one group, so a fix can be rechecked without
  rerunning everything.
- Agents and Codex never run acceptance locally and never poll (AGENTS.md,
  "Plan verification in CI" and "Long-running test suites", added
  2026-12-02).

## Non-goals and anti-goals

- No per-commit certification. Pushes to `main` don't rerun acceptance.
- Not a rewrite of the harness into separate per-area scripts with
  duplicated setup (zeroauthy's `run-m*.sh` style). The single harness keeps
  its setup and gains a group selector.
- No gate may lose required coverage. The combined verdict must demand
  exactly what one `full` run demands today.

## Current state

- `.github/workflows/platform.yml` runs `scripts/check-candidate-acceptance.sh`
  (all 13 gates back to back) in one 30-minute job on every push and pull
  request.
- `compat.yml` (compatibility laboratory) also runs on every push.
- `file-size.yml` runs on every push. `dco.yml` runs on pull requests and on
  pushes to main.
- The gates already exist in `compat/clients/node/src/candidate-acceptance-run.ts`:
  - offline gates: `database`, `lab`, `web`, `preview`;
  - server gates (built server, seeded tenants): `jsforce`, `python`, `cli`,
    `oauth`, `schema`, `restart`, `connected-browser`;
  - `bindings` (preflight) and `cleanup`.

## Design

1. **Groups.** The command accepts `--group <name>`, and
   `scripts/check-candidate-acceptance.sh --list` / `--json` print the
   groups. As in zeroauthy's `test-group.sh`, the CI matrix is generated
   from `--json`, so a new gate can't go unrun. Proposed groups (my call):
   - `database`
   - `lab`
   - `web` (web unit tests and build, plus the mocked `preview` browser specs)
   - `clients` (`jsforce`, `python`, `cli`)
   - `api` (`oauth`, `schema`, `restart`). These stay together because
     `restart` checks OAuth and schema state that the two earlier gates
     created on the same server.
   - `browser` (`connected-browser`)

   Every group runs `bindings` first and `cleanup` last. A gate belongs to
   exactly one group; a gate in no group, or in two, is an error.
2. **One job per group.** Each job has its own PostgreSQL service, builds
   its own server when its gates need one, and uploads its sanitized group
   report as an artifact.
3. **Combine job.** It needs every group job (`if: always()`), downloads
   the reports, checks they all name the same source commit and run, and
   merges them. It then applies today's full-scope rules: every gate
   present, required coverage met, cleanup verified. It publishes one
   `candidate-acceptance.json` with the plan's single outcome.
4. **Triggers** (`platform.yml` and `compat.yml`):
   - `push` to `plan-*` branches;
   - `pull_request`, since a contributor's pull request is their finished
     plan;
   - `workflow_dispatch` with an optional `group` input.

   `concurrency` cancels a superseded run on the same branch. `file-size`
   and `dco` stay as they are, because they're cheap.
5. **Local use.** `--group` also works locally for debugging a single
   failure when the maintainer asks. AGENTS.md's default stays CI only.

## Left to the builder

- How group reports carry enough identity (run ID, source digest) for the
  combine step to reject mixed runs.
- Whether `scope: "candidate-only"` stays as is or becomes a set of groups.
- Timeouts per job (target: under 15 minutes each).
