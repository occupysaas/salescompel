# Plan 15 — Candidate acceptance tooling and decision

The consolidated acceptance harness is implemented. The original Plan 15 invocations below failed the native CLI's required nonempty query. [Plan 16](plan-16-cli-query-column-metadata.md) subsequently resolved the bounded metadata contract and a restart result/fixture filename collision; two fresh sequential full runs now pass every gate. The tested candidate walking slice is accepted locally. Reference parity and the full M1/M2 milestone gates remain open.

The entry point is `scripts/check-candidate-acceptance.sh --out /absolute/new-summary.json`. It runs fresh database and platform tests, repository-wide Go vet, the complete offline lab check, web units/build, owned HTTPS service and real clients, restart, connected browser, isolated preview, and cleanup/publication. Required identities, terminal events, exit status and digest-bound results all participate in the result. Later gates remain `not-run` after a failure. Reports distinguish `full`, legacy `candidate-only` and `group`; only a full passing report can be eligible.

## Group acceptance in CI

Candidate acceptance runs in GitHub Actions in two tiers.

Tier 1 is the [Platform candidate workflow](../../.github/workflows/platform.yml).
It runs on pull requests and on `workflow_dispatch`, with an optional `group`
input. It does not run on pushes. Its jobs are `select` (chooses the work from
the changed files), `core`, `acceptance` (a matrix of the selected groups) and
`gate`, the required check. Changes to `.github/`, `scripts/` or `ci/`, the
`full-ci` label and dispatch select every group.

Tier 2 is [full.yml](../../.github/workflows/full.yml). It runs nightly when
`main` has moved, on dispatch, and as the full-suite gate of a release. It
runs all seven groups, then `combine` and a summary. Release runs require a
passing run on the exact release commit. A nightly failure opens or updates a
`ci-full-failure` issue.

The matrix is generated from the harness registry, with these seven groups:

| Group      | Gates                                                      |
| ---------- | ---------------------------------------------------------- |
| `database` | `database`                                                 |
| `platform` | `platform`                                                 |
| `lab`      | `lab`                                                      |
| `web`      | `web` (unit tests/build), `preview` (mocked browser specs) |
| `clients`  | `jsforce`, `python`, `cli`                                 |
| `api`      | `oauth`, `schema`, `restart`                               |
| `browser`  | `connected-browser`                                        |

Every group runs `bindings` first and `cleanup` last. The API gates share a
server so restart can verify state created by OAuth and schema. Each matrix
job has its own PostgreSQL 17 service and retains a sanitized JSON report in
an `acceptance-<group>` artifact. Acceptance jobs pin Node 24.22.3 and
Python 3.12.16 so tool bindings match across runners. The group job timeout
is 130 minutes for database and platform and 45 minutes for other groups.

In full.yml, `combine` runs even if a group fails, unless the workflow is
cancelled. It downloads the reports from that workflow run and checks their
source and run bindings. It requires the full set of gates, required coverage
and verified cleanup before publishing a passing plan verdict. Missing group
results block acceptance. The `candidate-acceptance-summary` artifact contains
the merged `candidate-acceptance.json` report; a passing verdict has
`outcome: "passed"` and `acceptanceEligible: true`. Candidate acceptance does
not certify Salesforce parity.

A tier 1 run on a subset of groups, or a dispatch with one `group`, uploads
its group reports and never combines them, so it is not full-plan acceptance.
Unknown group names fail selection.

The harness options are:

- `scripts/check-candidate-acceptance.sh --list`: print `group: gate gate…`
  lines without running gates; `bindings` and `cleanup` are implicit.
- `scripts/check-candidate-acceptance.sh --json`: print the JSON array of
  group names without running gates; CI uses this to build the matrix.
- `scripts/check-candidate-acceptance.sh --group api --out /absolute/new-summary.json`:
  run that group's gates, with bindings and cleanup, and publish a
  `scope: "group"` report. Put `--group` first when using the shell wrapper.
  The Go tests are split over the groups `go-1` to `go-N`. Each runs two
  sets of tests at once, each on its own database. `ci/go-test-times.json`
  holds the tests' times, which balance the groups, and N. A new test needs
  no entry there, and a listed test that reports no result fails its group.
  Each group prints its slowest tests. The api client flows are split over
  `api` and `data`.
- `scripts/check-candidate-acceptance.sh --combine --out /absolute/new-summary.json <report…>`:
  combine group reports into one full-scope report without rerunning gates.

During development, use focused unit tests and typechecks. Agents never run
acceptance or Playwright suites locally by default. Local `--group` debugging
is available only when the maintainer explicitly asks; the setup below is
for that authorized use and documents the harness prerequisites. The
historical results below remain evidence for their recorded revisions.

## Setup and invocation

Use a dedicated disposable PostgreSQL 17 database, Go matching `go.mod` (1.26.12 or later), Node >=22.12, Python >=3.12 and OpenSSL. Install dependencies/browser separately; acceptance does not install them:

```sh
go mod download
npm ci --prefix compat/clients/node --ignore-scripts
npm ci --prefix web --ignore-scripts
python3 -m venv compat/clients/python/.venv
compat/clients/python/.venv/bin/pip install -r compat/clients/python/requirements.lock
npm --prefix web exec -- playwright install --with-deps chromium

# Supply DATABASE_URL privately for the dedicated disposable database.
export TEST_DATABASE_URL="$DATABASE_URL"
CANDIDATE_DISPOSABLE=yes scripts/check-candidate-acceptance.sh \
  --out /absolute/new-summary.json
```

Conflicting database URLs, dirty full-run source, missing tools/browser, occupied service/preview ports, unsafe or existing output paths block acceptance. `CANDIDATE_PORT` (default 58443), `CANDIDATE_PYTHON`, and `CHROMIUM_PATH` can select local prerequisites. The server destination and credentials are generated by the runner. Keep the database URL out of shared logs.

Exits are 0 passed, 1 failed, 2 blocked. Output must be a new `.json` file outside the repository with a real, existing parent directory. `scripts/check-candidate.sh [--out /absolute/new-summary.json]` remains the smaller candidate-only command and allocates/prints a private summary path when omitted. Both commands print the private diagnostic directory after context creation. The 20-minute command deadline is separate from CI's 20-minute group job limit, which also covers dependency setup.

## Historical Plan 15 result

Tested clean code revision: `90a7fa3f6b4f07d596de04a48dbae09be12d9154` (catalog version 2, API 65.0). Documentation-only commits cite this revision without claiming to retest newer runtime code.

| Full attempt | UTC interval                                        | Outcome / exit         | Run ID                     | Summary SHA-256                                                    |
| ------------ | --------------------------------------------------- | ---------------------- | -------------------------- | ------------------------------------------------------------------ |
| A            | 2026-10-21T00:41:18.544Z → 2026-10-21T00:43:08.566Z | failed / 1; ineligible | `a3de0dbcf9602ad2a7ce7d14` | `c36f76b7a074aa5b87daddb3640c5ce9b1587c2e314cd95b6a0b8b80c9bcfcf8` |
| B            | 2026-10-21T00:43:14.286Z → 2026-10-21T00:46:24.216Z | failed / 1; ineligible | `891b4b2d1a72df91acbd66b3` | `e56e95c3f24edbffd794de4040f1be944d4fe630b85daa9a500176b732e03074` |

Both reports validate against the strict report contract/schema. Source remained clean and unchanged through both invocations; the saved executables and final web assets match their reported digests. Run A completed exact fixture/process cleanup before Run B began. Both reports have zero unknown create intents, verified record absence and stopped owned processes. Their `records` count is 11 journaled operations, including two upserts targeting the same Account; it is not a count of distinct rows.

| Gate              | Both full attempts | Coverage / skips                |
| ----------------- | ------------------ | ------------------------------- |
| bindings          | passed             | 3 passed, 0 failed, 0 skipped   |
| database          | passed             | 199 passed, 0 failed, 0 skipped |
| lab               | passed             | 259 passed, 0 failed, 3 skipped |
| web               | passed             | 6 passed, 0 failed, 0 skipped   |
| jsforce           | passed             | 3 passed, 0 failed, 0 skipped   |
| python            | passed             | 4 passed, 0 failed, 0 skipped   |
| cli               | failed             | 6 passed, 1 failed, 0 skipped   |
| restart           | not-run            | Unexecuted after CLI failure    |
| connected-browser | not-run            | Unexecuted after CLI failure    |
| preview           | not-run            | Unexecuted after CLI failure    |
| cleanup           | passed             | 2 passed, 0 failed, 0 skipped   |

The three offline lab skips are exactly `candidate/jsforce/core`, `candidate/jsforce/policy`, and `candidate/jsforce/isolation`; all three execute without skips in the separate JSforce gate. The database count includes applicable platform tests and Go subtests, with zero skips. Web coverage is five unit tests plus the build step. Twenty-five focused harness tests passed after the last correction, along with typecheck/format checks; each full run also completed the entire lab check and validation.

Actual local versions: jsforce `3.11.0`, @salesforce/cli `2.156.0`, @salesforce/plugin-data `5.1.16`, @salesforce/plugin-deploy-retrieve `4.2.15`, simple-salesforce `1.12.9`, go `1.27.1`, node `26.8.1`, python `3.14.8`, openssl `3.6.5`, chromium `154.0.8037`, postgres `17`. Vue/Playwright pins remain unchanged in the lockfiles.

| Binding                                   | SHA-256 in both reports                                            |
| ----------------------------------------- | ------------------------------------------------------------------ |
| source                                    | `aa97f49dbcee89c162b873b227c75b90d0a0b47f607e5732f4a30955448c0e3f` |
| binary                                    | `2c5419d8d9b63040622ba93f5eafd3c38efb3762e128c417dd3ca68fed0b675b` |
| assets                                    | `826598e273f8ae6c98fc83498a3549d2885774c5dc862daf7581d4007e90f360` |
| `go.mod`                                  | `21febed5445c488750c478d48a4071e6f585ad23229e69ba34771d989ee0dd79` |
| `go.sum`                                  | `a5e7a8db07eba28dbde48bf9a54c4e9084a5a95ded581c0ff44c08b74e3dfe69` |
| `web/package-lock.json`                   | `5ebbc26f2edc88604d838d4b208a1b10e9344d3c512f0159fd24a4d1c32e8ad1` |
| `compat/clients/node/package-lock.json`   | `28dbb3a1056e02fcc64db82ac3719d96a185ad8aa2a1448170bf9639ac277a00` |
| `compat/clients/python/requirements.lock` | `1f8a4ab240070fd51587800067da66ef45a035ea2f5a3e34880a4649ac274327` |
| `internal/platform/catalog.go`            | `d91624bc8ba2d5912a49732926636cc7b6e814a238d3e8e9b5ba2a546ab6d01b` |
| `internal/platform/metadata.go`           | `a5b3c3aacc9788c225d52354be2c4572060528e1457f22b75afb137ae08f5fa6` |
| `internal/platform/catalog_migration.go`  | `0b601b25731031eb1280b6edb48cb1eda71b4d0212bfa6b78d49531f7076eb01` |
| `internal/platform/catalog_v1.json`       | `c4d7424d2ee74f09842ff0bdbc8028c021f5c2acf4d4b909ede5c532d71682ad` |
| `internal/platform/schema.sql`            | `77afadf3c34eecf3b83a5c07e19d70d2e5961bbc1f4e4c4315d6bcec87b9318c` |

The report's `locks` map includes dependency lockfiles and the explicit catalog/schema inputs above. Together with the full source digest, these bind the catalog definitions and v1→v2 migration logic. Public summaries are retained locally at `/tmp/salescompel-plan15-run-a.json` and `/tmp/salescompel-plan15-run-b.json`; their digests identify the exact bytes. Private logs/auth/journals are excluded.

Final-code downstream diagnostics: all three real JSforce tests, Python relationship/update/denial/cleanup steps, actual process restart with exact custom values and relationship, eight connected browser tests, and eleven separate preview tests passed. Exact fixture cleanup and owned-process shutdown also passed. These diagnostics deliberately continued after the known failed CLI step; they are not full acceptance reports. Browser locale coverage includes English, French, German, Brazilian Portuguese and Hebrew/RTL. The original failed-refresh protections remain exercised.

The native CLI completes login, create, get, update, delete and independent absence checks. Its nonempty query requests `columns=true` and expects `columnMetadata`; the current candidate returns ordinary query data without that metadata. Pinned plugin-data 5.1.16 fails with `UnexpectedValueTypeError: Value is not a JsonArray`. Empty-query results bypass that client path and cannot replace the required owned-record query. Defining and implementing the missing response contract needs a separate scoped follow-up; no reference behavior was inferred here.

Both full attempts stop at this failure, so they do not prove successful execution of restart/connected/preview in one accepted run. Separate diagnostic execution on the final code exercised those downstream behaviors; it is explicitly diagnostic evidence, not an override of the failed full reports.

## Safety, review and remaining work

A fresh whole-change review found four Important issues. Corrections enforce `go test -race -count=1 -json ./...`, retain process-group ownership after a leader exits and escalate surviving descendants, own signals before preflight through cleanup/publication, and journal repeated upserts/expected-denied creates before sending requests. Unexpected returned IDs are retained before assertions; lost responses leave unresolved intents and prevent verified cleanup. Minor corrections reject invalid destinations before publication, verify initial restart custom values/IDs/relationship, and print diagnostic locations. Behavioral regressions were observed failing before fixes and passing afterward. Private CLI/restart step files are also bound to run/source and digested.

Only exact run-owned Account/Contact IDs with matching allowed names are deleted, children first, followed by independent absence reads. Provisioned tenant/principal token digests intentionally remain in the disposable database. The local database was an agent-owned PostgreSQL 17 container shared across sequential attempts; its teardown is recorded below. The harness never drops an operator-supplied database. Raw logs, CLI auth state, fixture journals and browser artifacts remain private; only the allowlisted summary is eligible for CI upload. Linux shutdown treats killed orphan zombies waiting for the host reaper as stopped; live descendants must be absent.

At the time of Plan 15, platform CI installed locked prerequisites and called acceptance once, preserving its exit status and uploading only the sanitized summary with `always()`. No actual GitHub Actions execution was observed in that session. The current group matrix and combine behavior are described above.

The original acceptance condition required resolving the CLI contract and two fresh sequential full runs with every gate executed. Plan 16 now records both passes and their source/report bindings. This package does not establish Salesforce parity, close M1/full M2, execute Plan 10/14 reference collection, choose external-ID normalization semantics, or close Plan 13's interactive visual gate. No reference credentials or private reference evidence were read.

Local teardown: the owned `salescompel-plan15-db` container was stopped and removed after all checks. No operator-supplied database or unrelated container was modified. Raw failed-run diagnostics remain private for local inspection.
