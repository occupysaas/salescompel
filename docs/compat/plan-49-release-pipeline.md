# Plan 49 — CI selection and release observations

Observed on 2026-12-12 at `2908480`. Paths below are repository-relative.
Runner filenames in the evidence column are under `compat/clients/node/src/`.
The [design](../superpowers/specs/2026-12-12-plan-49-release-pipeline-design.md) defines the proposed selection policy.

Update, 2026-12-22: the groups `database` and `platform-*` in D49-01, D49-02
and the tables below became the balanced groups `go-1` to `go-N`, and `api`
became `api` and `data`
([design](../superpowers/specs/2026-12-22-ci-balanced-shards-design.md)).

## Decisions

| ID | Subject | Observation and evidence |
| --- | --- | --- |
| D49-01 | database | Race-tests every package from `go list ./...` except `salescompel/internal/platform`, then vets ./... (candidate-acceptance-database.ts:49 and candidate-acceptance-run.ts:277). |
| D49-02 | platform | Race-tests only `./internal/platform` (candidate-acceptance-database.ts:54). |
| D49-03 | lab | Runs the Node lab's typecheck, formatting check, Node tests and fixture validation (candidate-acceptance-run.ts:287, compat/clients/node/package.json:17). The tests read the Go describe golden and sharing source (candidate-openapi-field-types.test.ts:41 and candidate-search.test.ts:82–88 under compat/clients/node/test). |
| D49-04 | web | Discovers web/test/*.test.ts and builds web/dist. Preview runs record-page.spec.ts, form.spec.ts and a11y.spec.ts with a mocked browser environment (candidate-acceptance-run.ts:298–329,397–418). The build reads locales/languages.json and locales/messages/*.json (web/src/i18n.ts:3–6). |
| D49-05 | clients | Runs JSforce Node tests with RUN_CANDIDATE=1, scripts/candidate-python.py and native CLI journeys against the running candidate (candidate-acceptance-run.ts:339–368). |
| D49-06 | api | Exercises OAuth, schema provisioning and real-client checks, then restarts the server and verifies records, OAuth and schema persistence (candidate-acceptance-run.ts:369–379, candidate-schema-client-checks.ts:93). |
| D49-07 | browser | Provisions schema fixtures and runs the connected web Playwright suite against the server (candidate-acceptance-group-setup.ts:17–20, candidate-acceptance-run.ts:380–395). Each of the seven groups also builds assets for bindings and runs cleanup (candidate-acceptance-group-setup.ts:32–50, candidate-acceptance-groups.ts:36–39). |
| D49-08 | Tier 1 path selection | Use the table below. Combine matching rows. Full selection overrides subsets. |
| D49-09 | Always-run core | Verified Go declarations are listed below. Node has separate schema and describe checks. |
| D49-10 | Core database | Use postgres:17 with the disposable job environment below (.github/workflows/platform.yml:53–65). Go migration tests read TEST_DATABASE_URL and create a fresh database (internal/migration/migrate_test.go:28). Acceptance preflight requires CANDIDATE_DISPOSABLE=yes and DATABASE_URL, rejects conflicting URLs and passes the same URL under both names (candidate-acceptance-preflight.ts:173–178,199–203). |
| D49-11 | Binary and server | `CGO_ENABLED=0 go build ./cmd/salescompel` succeeds (Task 1 brief, checked 2026-12-12). Runtime opens records via DATABASE_URL and identity via AUTH_DATABASE_URL (cmd/salescompel/main.go:57). Workers use DATABASE_URL in a separate pool. See defaults below (cmd/salescompel/serve.go:25–43,55–75,86–92). |
| D49-12 | Web build determinism | Two consecutive successful `npm --prefix web run build` runs on Node v26.8.1 yielded identical paths and bytes. After each build, `find web/dist -type f \| sort \| xargs sha256sum` produced 10 entries. Both manifests hashed to `71f55a1a7965230d9760b5ddfcd2b8412bb6f022d8720aee31d58a7e0c48707e` and cmp exited 0. Both web and compat/clients/node locked dependencies were installed. |

### D49-08 selector inputs

Each code span is one glob. `**` spans zero or more directories. For a changed
Go package, include its transitive reverse dependents (test imports included)
using `go list -deps -test -json ./...`. Feed affected packages into their
D49-01/02 groups. Missing merge base, a deleted package or the full-ci label
selects all seven groups. These rules implement the design's Tier 1 table and
the examples in implementation plan Task 2.

| Changed path | Groups |
| --- | --- |
| `**/*.go`, plus any non-`.go` file under a Go package directory (including `testdata/**`, `schema.sql` and other embedded files) | Mark that package changed. Database for affected packages other than salescompel/internal/platform, platform if that package is affected. Reverse dependents and D49-01/02 groups follow. |
| `api/**` `internal/**/openapi*` `internal/**/*openapi*.go` `compat/clients/**` | api, clients |
| `compat/clients/node/**` (web/test specs import its `src/*.ts` and `package.json`) | clients, lab, web, browser |
| `web/**` `locales/languages.json` `locales/messages/*.json` | web, browser |
| `compat/schemas/**` `compat/fixtures/**` `docs/compat/**/*.yaml` `api/candidate-openapi.yaml` | lab |
| `internal/metadata/seed_sharing.go` `internal/platform/sharing_admin.go` `internal/platform/testdata/describe-field-types.json` | lab (also marks the package changed, per the first row) |
| `internal/migration/**` `internal/platform/schema.sql` `go.mod` `go.sum` `.github/**` `scripts/**` `ci/**` `compat/clients/node/src/candidate-acceptance*` | full |
| `internal/policy/policytest/**` `**/*helpers_test.go` `**/testutil_test.go` `**/dbtest_test.go` `**/*fixture_test.go` | full (shared test helpers) |
| Any path matching no row above, except docs-only paths | full (catch-all) |

A changed Go package that `salescompel/cmd/salescompel` depends on, directly or
transitively (the package itself included), also selects `api`, `clients` and
`browser`, because those groups run the built server. A package outside the
binary's dependencies does not.

Docs-only paths select nothing and are the only exemption from the catch-all:
`docs/**` excluding `docs/compat/**/*.yaml`, `openspec/**`, and top-level `*.md`. A change set
that is entirely docs-only selects no groups; any other unmatched path selects
full, so selection never returns nothing for a change that can affect tests.

Cross-import evidence (`grep -rn "compat/clients" web --exclude-dir=node_modules`):
web/test/{quotes,leads,record-types,campaigns,activities,reports}.spec.ts,
oauth-login.spec.ts (src and package.json), connected-browser-config.test.ts
and helpers/candidate-fixtures.ts import `compat/clients/node/src/*`. Web also
reads `locales/messages/en_US.json` and `locales/languages.json` (covered by the
web row); `web/compat/imported-ui` is under `web/**`.

### D49-09 core tests

~~~text
salescompel/internal/platform TestDescribeEveryKind
salescompel/cmd/salescompel TestLayoutCommands
salescompel/api TestCandidateOpenAPIMatchesSource
salescompel/api TestCandidateLayoutsOpenAPI
salescompel/api TestCandidateSystemPermissionsMatchCatalog
salescompel/internal/platform TestHTTPServedOpenAPI
salescompel/internal/metadata TestSchemaInputRules
salescompel/internal/metadata TestSearchableFlag
salescompel/internal/records TestSearchableDescribe
salescompel/internal/platform TestAccessMatrixNoUnexpectedGrants
salescompel/internal/migration TestFreshMigration
salescompel/internal/dryrun TestEveryCodeHasMessageAndDoc
salescompel/internal/demand TestMapCoversEveryCode
~~~

Declaration evidence, in list order (exact-name grep):

- `internal/platform/field_types_read_test.go:50`
- `cmd/salescompel/layout_test.go:14`
- `api/candidate_contract_test.go:11`
- `api/candidate_contract_test.go:35`
- `api/candidate_contract_test.go:52`
- `internal/platform/http_openapi_test.go:20`
- `internal/metadata/catalog_test.go:42`
- `internal/metadata/seed_searchable_test.go:10`
- `internal/records/searchable_describe_test.go:11`
- `internal/platform/access_matrix_test.go:38`
- `internal/migration/migrate_test.go:55`
- `internal/dryrun/rules_test.go:196`
- `internal/demand/demand_test.go:13` (landed with #101 after the observation commit)

TestDescribeEveryKind compares describe output with the golden JSON.
TestMapCoversEveryCode checks that every dry-run code maps to a roadmap item.
TestEveryCodeHasMessageAndDoc iterates the Codes registry and checks every
message and documentation heading (internal/dryrun/rules_test.go:196).

For the always-run schema gate, run the Node tests in
`compat/clients/node/test/candidate-schema.test.ts` (lines 9 and 22 check
omissions, skips and every required proof), and the OpenAPI tests in
`compat/clients/node/test/candidate-openapi*.test.ts`, including the field-type
golden check and operation inventory. A Go -run expression cannot select these
tests. Node typechecking alone does not execute them.

### D49-10 disposable job environment

~~~text
DATABASE_URL=postgres://postgres:local-test-only@127.0.0.1:5432/salescompel?sslmode=disable
TEST_DATABASE_URL=postgres://postgres:local-test-only@127.0.0.1:5432/salescompel?sslmode=disable
CANDIDATE_DISPOSABLE=yes
~~~

### D49-11 serve defaults

| Flag | Default | Behavior |
| --- | --- | --- |
| --addr | 127.0.0.1:8080 | Non-loopback listeners require TLS. |
| --public-url | empty | Derive a loopback origin from the listener, otherwise supply the public origin. |
| --assets | web/dist | Empty disables the UI. |
| --access-token-ttl | 2h | Must be positive. |
| --tls-cert | empty | Supply with --tls-key. |
| --tls-key | empty | Supply with --tls-cert. |
| --bulk-workers | 2 | Zero disables workers. Negative values fail. Enabled workers budget two connections per worker plus two. |

## Gaps

| ID | Gap | What would settle it |
| --- | --- | --- |
| G49-01 | internal/platform is one package, so any change it imports reruns its whole race run (30+ min) in tier 1 | Split the package in later work. |
| G49-02 | Quarantine covers Go and Playwright tests only. | Extend quarantine if another runner needs it. |
| G49-03 | No installer or Docker CLI channels (roadmap §5). | Later distribution-channel work. |
| G49-04 | No signed checksums beyond GitHub attestations. | A separate checksum signing and verification process. |
| G49-05 | Quarantined tests still run in tier 2 and can fail it. | Change the harness to report these failures without blocking the run. |
| G49-06 | `gh run list --limit 20` can miss the last green run after more than 20 skipped nights. The release check fails safe and runs the suite again. | Page through older runs to find the last full pass. |
| G49-07 | Only CI checks Node 24 web-build determinism, by running `dist.sh` twice and comparing archive checksums. | Record a separate Node 24 comparison of the web assets. |
