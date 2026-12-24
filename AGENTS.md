# Agent instructions for SalesCompel

Read [CONTRIBUTING.md](CONTRIBUTING.md) and [CLEAN_ROOM.md](CLEAN_ROOM.md)
before changing anything. Several people work on this project at once. Who is
doing what is tracked in [docs/paths/README.md](docs/paths/README.md).

The maintainer is the GitHub user `thomasmeadows`. Only the maintainer
confirms claims (adds `claimed`) and works on `maintainer-only` items. The
person is the maintainer when the authenticated `gh` user
(`gh api user --jq .login`) is `thomasmeadows`.

## Session protocol

### 1. At session start

If the person has already named a task, do that task and skip this step.

Otherwise, list the roadmap items and ask which one to work on:

```bash
gh issue list -R occupysaas/salescompel --label path --state open --limit 50 \
  --json number,title,labels,assignees,comments
```

Show every item with one status, using the rules in
[docs/paths/README.md](docs/paths/README.md#free-items):

- **free:** it can be claimed now
- **claimed by @user:** it has the `claimed` label
- **claim requested by @user:** it has no `claimed` label, and its latest
  comment starting with `claiming`, `released` or `declined` (any case) is a
  `claiming` comment from someone other than the maintainer. If several such
  `claiming` comments follow the last `released`/`declined`, the first one
  wins. This counts as taken for the item and its track. A `released` or
  `declined` comment cancels the claims before it. `claiming` comments on
  `maintainer-only` items are ignored.
- **blocked by #N, #M:** a plan it needs is still open, or another item in its
  track is claimed or claim requested. List every direct blocker by issue
  number. The README's table maps plan numbers to issues.
- **maintainer-only:** it has that label. Add what it still needs, e.g.
  "maintainer-only (needs #23)". Offer it only when the person is the
  maintainer.

Independent items ignore the track rule and don't count toward it: Plans 31,
51 and 56 (`track:w`), every `track:c`, `track:h`, `track:i` and `track:o` item, Plans 61,
62 and 63 (`track:f`), Plans 66, 71, 86 and 87 (`track:g`), Plans 90 and 91
(`track:l`), Plans 94–98 (`track:v`), Plans 107 and 112–123 (`track:x`), and Plan 47 (which is labeled `track:d`,
like 44–46).

Then ask which item to work on. List the free items first.

If the command fails for any reason (no `gh`, not logged in, no network), list the briefs in `docs/paths/`
(`plan-*.md`), say that claim status is unknown, and ask the person to check
the issues before starting.

### 2. On the chosen item

1. Claim it: comment `claiming` on its issue. If the person is the
   maintainer, also add the `claimed` label and assign them. Otherwise, don't
   add labels even if you can. Say that the claim stays "claim requested"
   until the maintainer confirms it, and that they should post the issue link
   in Discord `#contributing-coordination`
   (<https://discord.com/invite/jZYA3r27tG>), because that is how the
   maintainer notices claims.
2. Read its brief and the roadmap section it restates.
3. Work through brainstorming → spec → plan → implementation as usual. The
   brief's "How to start" section gives the file paths and branch name.

### 3. When the work merges or stops

- **If it merged:** the pull request's `Closes #<issue>` closes the issue.
- **If it stopped:** comment on the issue with where it stands. If the person
  is not coming back to it, comment `released` (and, as the maintainer, remove
  `claimed` and the assignee).

Then ask what is next, showing the free items again.

## Plan verification in CI

Code reaches `main` only through a pull request that passes `gate`. The
maintainer may push docs-only changes directly. Opening a pull request starts
tier 1. It has no push trigger. Updates to an open pull request run it again.
The `select` job chooses affected acceptance groups. The `core` job runs
the shared checks, including the Go tests in `ci/core-tests.txt`. The
`gate` job checks the results of `select`, `core` and `acceptance`.
Add the `full-ci` label for risky changes to select all groups. A manual
dispatch also selects all groups unless you choose a single group.

The Go tests run in the groups `go-1` to `go-N`, balanced by the times in
`ci/go-test-times.json`. A new test needs no entry. When the groups drift
apart, or the suite has grown enough to need another group, rewrite the file
from a green run of all groups with
`scripts/ci-refresh-test-times.sh <run-id>` and commit it. A full run's
summary lists the time of each group.

Tier 2 runs the full suite nightly at 07:17 UTC when `main` has moved
since the last completed full run. You can also dispatch it from Actions.
Every release requires a full pass on its commit. The release workflow can
reuse a green run on that exact commit. A tier 2 failure opens or updates
one `ci-full-failure` issue.

Give each flaky test its own issue. Add one line to `ci/quarantine.txt`
using the Go package import path or the quoted Playwright test title:

```text
go <package> <TestName> #<issue> YYYY-MM-DD
playwright "<test title>" #<issue> YYYY-MM-DD
```

The date is the review deadline. Tier 1 skips quarantined tests and fails
selection once the deadline has passed. Fix the test and remove its entry,
or explain any extension in the issue. Tier 2 still runs quarantined tests.
A failure there can block a release.

Run focused unit tests, `go vet`, `gofmt -l .`, relevant web and Node type
checks and builds, the file-size check and the DCO check locally. Before
pushing a branch, also run the offline lab check,
`npm --prefix compat/clients/node run check` (a few minutes, no database or
browser): it covers the `lab` and `offline` jobs, which test workflows,
OpenAPI documents, catalogs and fixtures. Leave full acceptance and
Playwright to Actions. Finish the plan, its local checks and
final review before pushing its branch and opening the PR. Merge requires
green CI and maintainer approval. Report failed jobs with their errors and
the run URL.

## Long-running test suites

These rules apply to any command expected to take more than a few minutes,
including a CI run you are waiting on:

- Start the command once, write its output to a log, and keep its
  process/session handle and exit status.
- Prefer completion notifications or a blocking process wait over
  model-driven polling. If you must poll, check no more often than every 15
  minutes while the command runs.
- Assign one agent to monitor the run. Controllers and other agents must not
  poll the same process, scan its logs, or ask the monitoring agent for
  routine updates between checks.
- Report completion, a stage transition, or an actionable failure promptly
  when notified. An explicit status request from the user is also fine;
  minute-by-minute updates are not required.
- Don't rerun a suite only because it has been quiet or slow. Investigate
  only after a recorded failure, a timeout, or evidence that the process has
  stopped.
- Keep the commands, logs, snapshot identity, actual exit codes, failures and
  skips for the final report. Don't fill waiting time with extra review
  agents or audits unless the user asks for them.

These rules apply to delegated agents (Codex, subagents) as well as the
controller. They change how often you check, not the test coverage required
or the accuracy of what you report.

## Timing in tests

No test may fail because the machine ran slowly (maintainer, 2026-12-07).
CI runners vary in size, so a wall-clock limit there is a random failure, not
a measurement. Performance belongs on dedicated servers.

- A check that compares elapsed time against a limit runs only when
  `TIMING_TESTS=1` is set. Without it, the test keeps its correctness checks
  and drops the limit (or skips, if timing is all it does).
- Timing tests are never required acceptance coverage and never run in CI.
- Waits for something to happen use a generous deadline (seconds, not
  milliseconds) that only a hang would reach.
- A check that a slow machine can only make pass, never fail, is fine.

## Keeping tests fast

The suite grows with every plan. These are habits, not limits: never drop a
test or a case to save time.

- Test logic without a database when the behavior doesn't need one, with
  `t.Parallel()`. Such a test takes milliseconds, and one that sends requests
  to a database takes seconds under the race detector.
- When a database is needed, write related cases as subtests on one tenant and
  send few requests. Most of the time goes on the requests, not the tenant.
- To test paging, batches and limits, lower the limit through a seam instead
  of creating thousands of records.
- Pass in a clock, and wait on a notification. Don't sleep or wait for a real
  timeout, schedule or retry.
- Put new behavior and its tests in its own package. Keep `internal/platform`
  for its HTTP and store surface, because most changes rerun its tests.
- Cover a client journey once in acceptance, and its variations in Go. A new
  kind of client, or a slow set of journeys, gets its own acceptance group.

A roadmap brief's "Keeping tests fast" section applies these to its plan.

## Other rules

- Every commit is signed off (`git commit -s`), see CONTRIBUTING.md.
- New migrations take their number at merge time, see CONTRIBUTING.md,
  "Migration numbers".
- No source file over 500 lines (`sh scripts/check-file-size.sh`).
- Web app work follows [docs/ui-ux.md](docs/ui-ux.md) (modals, closing rules,
  structure, accessibility).
