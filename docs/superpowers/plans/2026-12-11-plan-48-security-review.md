# Plan 48 — Security review and hardening Implementation Plan

> **Status: proposal.** Plan 48 is `maintainer-only` (issue #38). A
> contributor wrote this plan from the brief as an offer; nothing in it is
> implemented or claimed. The maintainer decides whether to use it, who
> implements it, and every item under "Decisions needed". Work task by task;
> steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The four parts of the roadmap's Plan 48: a whole-repository
security review with its findings fixed, general rate limiting, a current
`SECURITY.md`, and an upgrade test from the oldest schema. At the end the
release exit criterion "the security review has no open critical or high
findings" (roadmap §4) can be checked against one record.

**Architecture:** The review is two read-only passes that fill a findings
register in the compatibility record; each confirmed finding is then fixed
in its own commit with a test that fails without the fix. Rate limiting has
two layers. Short-window throttles are in-process token buckets (new package
`internal/ratelimit`, standard library only, injected clock): one keyed by
client address in front of the
unauthenticated endpoints that check a credential or store a row, one keyed by tenant and user after authentication. Daily allowances
(`DailyApiRequests`, the Bulk counters) stay in PostgreSQL, where Plans 30
and 32 already count them, and become enforced. The upgrade test builds the
version 1 "legacy baseline" with data in it, migrates to head, and compares
schema and tenant configuration with a fresh install.

**Tech Stack:** Go 1.25, PostgreSQL 17 with forced RLS, pgx v5; Vue 3 /
TypeScript; Node TypeScript acceptance harness (JSforce). No new dependency:
`golang.org/x/time` is not in `go.mod` and is not added.

**Brief:** `docs/paths/plan-48-security-review.md`. **Roadmap:** §3 Stage E
and §4 exit criteria in
`docs/superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md`.
The brief calls the plan Short, so there is no separate design spec; the
decisions a spec would carry are listed under "Decisions needed".

**Builds on:** `docs/compat/plan-30-record-lifecycle.md` (D30-04, D30-26,
D30-27; G30-18, G30-38, G30-39), `docs/compat/plan-32-bulk-api.md` (D32-27,
D32-45, G32-04), `docs/compat/plan-26-oauth-login.md` (the password lockout;
its spec defers general rate limiting to Plan 48), and the existing
`SECURITY.md`.

**Needs:** every plan from 30 to 47 merged (brief). On 2026-12-11 Plan 40
(#30) is still open. Tasks 2 and 3 review the tree as it is when they run; a
plan that merges later is reviewed in Task 17 before the push.

## Where the code stands (read 2026-12-11 at `938ca22`)

- **No request is ever refused for volume.** There is no 429 and no
  `REQUEST_LIMIT_EXCEEDED` anywhere in non-test Go. `countRequests`
  (`internal/platform/api_usage.go`) upserts one row per tenant and UTC day
  and returns `used` and `max`; `countAndAnnounce` sets `Sforce-Limit-Info`
  and logs, then ignores, a counting failure. Nothing compares `used` with
  `max`.
- **One handler, no middleware chain.** `NewHandlerWithOptions`
  (`internal/platform/http.go`, 481 lines) sets the security headers,
  dispatches the unauthenticated routes (`/candidate/session/*`,
  `/services/oauth2/authorize`, `token`, `revoke`, `introspect`, discovery)
  with a 1 MiB body limit and the request time bound, then `/healthz`,
  static assets, the two SOAP prefixes, and last the bearer-token routes.
- **Limits that exist:** body size per route (`http.MaxBytesReader`), the
  request time bound (`timeBound`), server timeouts and `MaxHeaderBytes` in
  `cmd/salescompel/serve.go`, and a password lockout per account (10
  failures, 15 minutes, `internal/platform/oauth_store.go`). Nothing is
  keyed by client address.
- **State is in PostgreSQL only.** No Redis, no in-process cache. Several
  `serve` processes can share one database.
- **The web app's token is recognisable by its client id only.** It is
  issued to the built-in public client `WebClientID`
  (`internal/platform/oauth_web_client.go`); any user can obtain such a token
  without the app (Decision 6). `AuthenticateAt` does not put the client
  into the `Principal`.
- **`SECURITY.md` already exists** (81 lines: supported versions, private
  reporting, response targets, scope). This plan revises it.
- **Migrations:** version 1 is the "legacy baseline" (`adopt` in
  `internal/migration/v1.go`: an empty database, or exactly the 5 base
  tables with 0 or 8 identity tables), then `0002` to `0023`. Every
  migration has its own upgrade test, and three platform tests compare an
  upgraded tenant with a new one for one feature each
  (`internal/platform/quote_upgrade_test.go` is the pattern). No test takes
  the baseline with data through every migration and compares the whole
  result with a fresh install.
- **No dependency or static security check runs in CI** (`.github/workflows`
  holds `compat.yml`, `dco.yml`, `file-size.yml`, `platform.yml`).
  `docs/compat/dependency-audit.md` (2026-10-15) covers only the laboratory's
  Salesforce CLI toolchain.

## Global Constraints

- `CLEAN_ROOM.md`: behaviour comes from public documentation, standards or
  an authorized observation. What Salesforce answers when a limit is passed
  is taken from a public page read in Task 1 or stays `assumed`; a page that
  cannot be read is a logged gap, never worked around. No Salesforce prose is
  copied; refusal messages are the candidate's own text unless a client
  depends on the exact text and a public source gives it.
- Review checklists (for example OWASP ASVS) are used as lists of questions
  only. No checklist text is copied into the repository.
- A finding rated critical or high is written into the public record in the
  same commit as its fix, not before (Decision 2).
- No check, permission, RLS policy, guard or test assertion is loosened to
  make a task pass. A throttle that trips an existing test is a finding
  about the default or about the test's client, never a reason to exempt
  the test.
- Timing in tests (`AGENTS.md`): no test may fail because the machine is
  slow. The limiter takes its clock as a parameter and every limiter test
  advances a fake clock; no test sleeps to wait for a refill. An acceptance step asserts a throttle refusal only
  where nothing short of a hang lets the bucket refill first (Task 16 gives
  the numbers).
- Every write still goes through `internal/records`; this plan adds no
  write path. The same refusal holds on REST, SOQL, Composite, Collections,
  Bulk and SOAP wherever the request is counted today.
- The new migration takes its number at merge time (`CONTRIBUTING.md`). It
  is forward-only and has an upgrade test.
- No source file over 500 lines. `http.go` is at 481: Task 6 moves code out
  before anything is added there.
- UI text goes through `locales/messages/` in all five catalogs.
- The acceptance script and the Playwright suites run in CI only.

## Decisions needed (maintainer)

The plan below builds the recommended option of each. Another answer changes
the named task and nothing else.

1. **Who does it.** The item is reserved for the maintainer. Recommended: the
   maintainer keeps the review verdicts (Tasks 2 to 4) and may hand the
   mechanical parts (Tasks 5 to 16) to a contributor.
2. **Where findings are written.** Recommended: low and medium findings go
   into the record when found; critical and high ones appear only with their
   fix, and the maintainer may move one to a private GitHub advisory
   instead. There is no release yet, so no deployed version waits for a fix.
3. **Severity scale** (Task 1 writes it into the record). Recommended:
   *critical* = read or write across tenants, or acting without valid
   credentials; *high* = a user gains rights inside their tenant that
   profile, permission set or sharing deny, or code or SQL runs that the
   caller chose; *medium* = a single cheap request that costs far more than
   it should, or disclosure of internals that helps an attack; *low* =
   hardening without a shown attack. Exit: no open critical or high; each
   medium fixed or accepted by the maintainer as a numbered gap.
4. **A request that cannot be counted.** Today it is served and the failure
   logged. Recommended once the limit is enforced: answer `503
   SERVER_UNAVAILABLE` (the counter lives in the database the request needs
   anyway). Task 10.
5. **Counter contention (G30-39).** Recommended: 16 rows per tenant and day
   (a `shard` column), one picked at random per request, summed on read.
   Totals stay exact and no single row is hot. Cost: one migration, and
   D30-27 changes: when requests overlap, a response's `used` can be lower
   than that of a response sent just before it, so "never decreases" becomes
   "never decreases for requests sent one after another". Alternative: keep
   the single row, D30-27 as it is and G30-39 open. Tasks 9 and 10.
6. **Web app traffic (G30-38).** The web client is recognisable by its client
   id only, and any user can get a token of that client without the app: the
   authorize flow accepts its client id, and `/candidate/session/token`
   returns the token to any caller that sends the session cookie and the two
   headers the app sends. Options: (a) requests with that client's token are
   not counted and never refused by the daily allowance; a user who scripts
   with such a token is held only by the per-user throttle, recorded as a
   gap. (b) Count them against a separate, larger allowance; one user can
   then use it up and lock the tenant out of the app. (c) Keep counting them
   against `DailyApiRequests`; G30-38 stays open and heavy app use can stop
   integrations. Recommended: (a), because (b) and (c) let one user take the
   app away from a whole tenant. Task 10.
7. **Throttle answers.** Recommended: `429 Too Many Requests` with
   `Retry-After` in whole seconds (RFC 6585 §4, RFC 9110 §10.2.3). Under
   `/services/data` the body is the usual error array with `errorCode`
   `REQUEST_LIMIT_EXCEEDED`. On the OAuth endpoints it is the endpoint's
   error object with `error` `temporarily_unavailable`; RFC 6749 §5.2 defines
   no code for this case, so the name is borrowed from §4.1.2.1. The
   authorize page answers 429 with its existing error page, and the web
   session routes with their `{"error": …}` object. A SOAP call
   keeps the HTTP status SOAP faults have today and carries a fault with
   that code and the `Retry-After` header. All of this is the candidate's
   own behaviour, recorded as `assumed`. Tasks 7 and 8.
8. **Throttle scope and defaults** (flags of `serve`, `0` turns a throttle
   off). The address throttle counts every unauthenticated request that
   checks a credential or stores a row: `GET` and `POST` to authorize (the
   `GET` stores an authorization request per call), the token, revoke and
   introspect endpoints, and `/candidate/session/token` and `logout` (their
   cookie is the refresh token itself, looked up on every call). Not
   counted: discovery, `authorize.css` and session start. The session
   callback was exempt in the first version of this plan; it is counted,
   because session start signs a cookie for anyone (D48-20). `--auth-rate` 300
   per minute per client address with a burst of 100; `--user-rate` 50 per
   second per user with a burst of 100. The address rate is set for an
   office behind one address signing in at the same time, not for guessing:
   tokens are too long to guess and passwords have the account lockout.
   Users behind one shared address still share a bucket, so one of them can
   delay sign-in for the others; the operator guide says so. Recommended:
   ship with both on. The acceptance suite runs from one address and is the
   first test of these defaults: a step that trips one is evidence for a
   different default.
9. **Client address behind a proxy.** Recommended: the connection's remote
   address, unless it lies in a `--trusted-proxy` CIDR (repeatable flag);
   then the rightmost `X-Forwarded-For` entry that is not itself trusted. IPv6
   addresses are keyed by their /64. Without the flag a reverse proxy on
   loopback would put every client into one bucket. Task 7.
10. **Several `serve` processes.** Recommended: throttles are per process and
    the operator guide says so; daily allowances are shared through the
    database. A shared throttle store is a gap, not part of this plan.
11. **Bulk daily limits (G32-04).** Recommended: enforce
    `DailyBulkApiBatches` and `DailyBulkV2QueryJobs` when a job is created,
    and make both maxima tenant settings like `DailyApiRequests`, so a test
    can lower them. Alternative: leave G32-04 open, since the brief names
    only "general rate limiting". Task 11.
12. **Not in this plan, recorded as gaps in Task 1.** A cap on concurrent
    requests per tenant (the connection pool bounds database work), and a
    throttle on failed bearer-token and SOAP session lookups, which cost up
    to two indexed queries each before the request is refused. Recommended:
    leave both out unless Task 3 shows a cheap request with a high cost.
13. **Dependency checks in CI.** Recommended: yes, a workflow that runs
    `govulncheck ./...` and `npm audit --omit=dev --audit-level=high` in
    `web/` on pull requests. It changes `.github/`, so it is the maintainer's
    to add; Task 3 runs both once by hand and records the output either way.
14. **What "oldest schema" means.** `adopt` installs the legacy baseline on
    an empty database too, so a fresh install and a baseline database run the
    same statements. They can differ only where a database is older than the
    baseline's own files or held data when the migrations ran. Recommended:
    the oldest layouts the code still accepts, each built with plain SQL (the
    list is in Task 12). Column order is not compared, because a column added
    by an upgrade sits at the end; everything else is. When Plan 49 publishes
    `0.1.0`, the maintainer may raise the floor to that release. Task 12.
15. **Size.** The brief says Short. With Decisions 5 and 11 this plan has 17
    tasks; without them, 15.
16. **One marker for "this is the web app".** `uiSessionKey`
    (`internal/platform/api_enabled.go`) answers the same question for API
    Enabled (D33-07), and nothing in production sets it. Recommended: Task 10
    adds `Principal.Client` and uses it for counting only. Whether API
    Enabled should use it too has the escape of Decision 6 and is lead L11
    for the review, not a change of this plan.

## Leads for the review (unconfirmed)

A survey on 2026-12-11 produced these. Each is a place to look, not a
finding: Tasks 2 and 3 confirm or dismiss every one in the register.

- L1: `oauth_refresh_tokens` has `issued_at` and no expiry
  (`internal/platform/schema.sql`).
- L2: the legacy `principals` bearer tokens are static and have no expiry
  (`AuthenticateAt`, `internal/platform/oauth_tokens.go`).
- L3: no `Strict-Transport-Security` header although `serve` terminates TLS
  itself (`internal/platform/http.go`, `cmd/salescompel/serve.go`).
- L4: decoder error text is returned to the client in
  `internal/platform/http_leads.go` and `internal/platform/layout_admin.go`;
  `internal/mdapi/archive.go` returns zip reader text and entry names.
- L5: anyone who knows a username can keep that account locked (10 wrong
  passwords, 15 minutes).
- L6: there is no access log and no log of authentication events.
- L7: the zip readers outside `internal/mdapi/archive.go`
  (`internal/bundle`, `internal/dryrun`, `internal/extract`,
  `internal/metadeploy`) were not checked for size and count limits.
- L8: CSV reports are written without a guard against spreadsheet formulas
  (`internal/load/report_write.go`, `internal/reconcile/report_write.go`);
  CSV input has no per-field limit.
- L9: `Options.sessionRequestKey` is random per process, so a session start
  on one `serve` process and its callback on another may not match.
- L10: a failed extra count of a Composite Batch (`countMoreAndAnnounce`) is
  logged and the Batch runs uncounted.
- L11: `uiSessionKey` is never set in production, so the web app's requests
  are held by the API Enabled gate like any API client's (Decision 16).

## Review Focus

- Changes to `internal/policy`, `internal/migration`, and the HTTP, OAuth
  and session files of `internal/platform` get a full-diff read and an
  independent review before their commit.
- The throttle must not become the attack: bounded memory (Task 5), a throttle refusal does no database work, and no lock is held while a
  request runs.
- A refusal never leaks whether a username or a tenant exists.
- The full acceptance passes with the default throttles on (Decision 8).
- Every allow-list entry of the upgrade comparison (Task 12) names its
  reason; an entry that no longer matches anything fails the test.

## File map

| Path | Task | What |
|---|---|---|
| `docs/compat/plan-48-security-review.md` | 1, 2, 3, 17 | record: sources, scale, findings F48-nn, decisions D48-nn, gaps G48-nn, operator guide |
| `openspec/changes/plan-48-security-review/` | 1 | `proposal.md`, `tasks.md`, `specs/security-hardening/spec.md` |
| `internal/ratelimit/limiter.go`, `limiter_test.go` | 5 | token buckets |
| `internal/platform/http_preauth.go` | 6, 7 | moved pre-auth dispatch, then the address throttle |
| `internal/platform/client_addr.go`, `client_addr_test.go` | 7 | client address |
| `internal/platform/throttle.go`, `throttle_test.go` | 7, 8 | the two throttles and their answers |
| `cmd/salescompel/serve.go` | 7, 8 | flags |
| `internal/migration/migrations/00NN_usage_limits.sql`, `migrate.go`, `usage_limits_test.go` | 9 | shard column, Bulk maxima |
| `internal/policy` (`Principal`), `internal/platform/oauth_tokens.go` | 10 | client id in the principal |
| `internal/platform/api_usage.go`, `api_usage_enforce_test.go` | 9, 10 | sharded count, enforcement |
| `internal/platform/http_bulk*.go`, `internal/bulk` | 11 | Bulk allowances |
| `internal/migration/oldest_upgrade_test.go`, `schema_fingerprint_test.go` | 12 | schema comparison |
| `internal/platform/oldest_upgrade_test.go` | 13 | tenant comparison |
| `api/candidate-openapi.yaml` | 14 | 403 and 429 answers with `x-source` |
| `web/src`, `locales/messages/*.json` | 15 | messages for both refusals |
| `compat/clients/node/src/candidate-limits.ts` and its contract test | 16 | acceptance steps |
| `SECURITY.md`, roadmap, `docs/paths/README.md` | 17 | documents |

The record's findings decide which further files Task 4 touches.

---

### Task 1: Observation, record, OpenSpec change

**Files:** create `docs/compat/plan-48-security-review.md` and
`openspec/changes/plan-48-security-review/` (same three files as
`openspec/changes/plan-51-composite-graph-batch/`).

- [ ] **Step 1: Changelog review.** Salesforce release notes since Plan 47
  for API limits, session security and OAuth changes. Record what was read.
- [ ] **Step 2: Sources.** Read, where the page loads, the public pages on:
  REST status codes and error responses (what a client receives when the
  org's daily API allowance is used up: status, `errorCode`, message); API
  request limits and allocations; Bulk API 2.0 limits (what job creation
  answers over the allowance); the SOAP fault for the same condition. Read
  RFC 6585 §4, RFC 9110 §10.2.3, RFC 6749 §5.2 and RFC 9700 (OAuth security
  best current practice). Each contract row gets `observed`, `documented`
  (with the URL of a page that was read) or `assumed`. Nothing is observed
  on an org: none is authorized, and using up an org's daily allowance to
  see the refusal would stop that org's other clients for the day. The
  record says so as a decision.
- [ ] **Step 3: Record skeleton.** Sections: sources; threat model (who the
  attackers are: an unauthenticated network client, a user of another
  tenant, a low-privilege user of the same tenant, a connected app with a
  narrow scope; the operator and a database superuser are out of scope, as
  in `SECURITY.md`); severity scale (Decision 3); review areas with a
  checkbox each (Tasks 2 and 3); findings register (id, area, `file:line`,
  what an attacker gains, severity, how it was shown, status, fixing
  commit); decisions D48-01 onward (the maintainer's answers to "Decisions
  needed"); gaps G48-01 onward (Decisions 6, 10 and 12 at least); operator
  guide (filled in Task 17).
- [ ] **Step 4: OpenSpec change** with one requirement per behaviour of
  Tasks 7 to 13 and a scenario each.
- [ ] **Step 5: Commit** `docs(plan-48): observation, record and OpenSpec change`.

### Task 2: Review, part 1 — identity, tenants, authorization

Read-only. Every area ends with a line in the record: what was read, what
was tried, findings or "none found". A finding is *confirmed* when a test
or a recorded request shows it, otherwise *suspected*; a suspected critical
or high finding is settled before Task 4 ends.

- [ ] **Step 1: Authentication.** Every grant of the token endpoint, the
  authorize page, revoke, introspect, the JWT bearer checks, refresh
  (L1), the legacy tokens (L2), the SOAP session header, the web session cookie and
  its CSRF rule, the lockout (L5), password hashing parameters, token
  entropy and storage, what each failure tells the caller.
- [ ] **Step 2: Tenant isolation.** Every transaction start: does each set
  `salescompel.tenant_id` before its first statement
  (`grep -rn "set_config('salescompel.tenant_id'"` against every `Begin` and
  `begin(`); the identity tables that carry no RLS and which pool can read
  them; `runtimeTablesSafe` against the list of schemas at head; the bulk
  and metadata workers; anything cached across requests.
- [ ] **Step 3: Authorization parity.** For object permissions, field
  permissions and sharing, one table in the record: rows are the read and
  write paths (REST record, SOQL, SOSL, Composite, Graph, Batch, Tree,
  Collections, Bulk ingest and query, SOAP partner, Metadata deploy and
  retrieve, list views, reports, dashboards, search, files, the `candidate`
  app endpoints), columns are the three checks, each cell names the function
  that applies the check and the test that proves a refusal, or is a
  finding.
- [ ] **Step 4: System permissions.** Every action gated by a system
  permission instead of an object permission (metadata deploy and retrieve,
  layout, sharing and user administration, permission-set and profile
  changes, export with View All or Modify All, emptying the recycle bin,
  `org set`-like settings reachable over HTTP): the gate, the test that a
  user without the permission is refused, or a finding.
- [ ] **Step 5: Commit** `docs(plan-48): review of identity, isolation and authorization`
  (low and medium findings and the area lines; Decision 2 for the rest).

### Task 3: Review, part 2 — input, output, dependencies

- [ ] **Step 1: Injection.** Every place SQL text is assembled
  (`internal/soql`, `internal/metadata` DDL, `internal/listviews`,
  `internal/reports`, `internal/search`): identifiers only through
  `pgx.Identifier` from validated or generated names, values only as
  parameters, `LIKE` patterns escaped. The one `os/exec` call
  (`cmd/salescompel/extract.go`). Paths built from request or archive data.
- [ ] **Step 2: Cost of one request.** Body, zip (L7), XML and CSV (L8)
  limits; SOQL and SOSL depth, `IN` list and result sizes; Composite and
  Graph fan-out; report and dashboard queries; any loop bounded only by
  request content.
- [ ] **Step 3: Output and the web app.** Error text (L4), response headers
  (L3), CSP against the built assets, open redirects, what `web/src` keeps
  and where, logs (L6: no token, password or authorization header in any
  log line).
- [ ] **Step 4: Operation.** Files the CLI writes and their modes; roles
  and grants the migrations create; multi-process behaviour (L9).
- [ ] **Step 5: Dependencies.** Run once and paste the tool versions and
  result counts into the record: `govulncheck ./...` (run with
  `go run golang.org/x/vuln/cmd/govulncheck@latest`, which adds nothing to
  `go.mod`), `npm audit --omit=dev` in `web/` and in `compat/clients/node/`.
  A vulnerable dependency that the server or the built app reaches is a
  finding.
- [ ] **Step 6: Commit** `docs(plan-48): review of input handling, output and dependencies`.

### Task 4: Fix the findings

One commit per finding, critical and high first. This task repeats until
the register shows no open critical or high finding and every medium one is
fixed or accepted as a gap.

- [ ] **Step 1:** Write the test that shows the finding. Run it. Expected:
  FAIL for the reason the register gives.
- [ ] **Step 2:** The smallest fix. Run the test (PASS) and the package's
  tests.
- [ ] **Step 3:** Checks; full-diff read; independent review where "Review
  Focus" asks for it.
- [ ] **Step 4:** Commit `fix(<area>): <what> (F48-nn)` and set the
  finding's status and commit in the record in the same commit.

A fix that needs a new table, a new endpoint or a changed contract is put
to the maintainer as a decision first. This task stays open until Tasks 12
and 13 pass: a difference they show is a finding fixed here. A fix that needs room in a file near
500 lines gets a pure-move commit before it.

### Task 5: Token-bucket limiter

**Files:** create `internal/ratelimit/limiter.go`, `limiter_test.go`.

**Interface:**
`func New(perSecond float64, burst, maxKeys int, now func() time.Time) *Limiter`
and `func (l *Limiter) Allow(key string) (ok bool, retryAfter time.Duration)`.
A bucket starts full. `retryAfter` is the time until one token exists,
rounded up to a whole second. At most `maxKeys` buckets are kept; when a new
key arrives at the cap, the least recently used bucket is dropped. One mutex
guards the map; nothing blocks while it is held. A nil `*Limiter` allows
everything.

- [ ] **Step 1: Failing tests,** all on a fake clock `t0`:
  - rate 1 per second, burst 3: three calls at `t0` are allowed; the fourth
    is refused with `retryAfter == 1s`.
  - then at `t0+1s`: one allowed, the next refused.
  - then at `t0+11s`: three allowed (the bucket caps at the burst), the
    fourth refused.
  - rate 0.5 per second, burst 1: second call at `t0` refused with
    `retryAfter == 2s`.
  - `maxKeys` 2: keys `a` (drained), `b`, then `c` at `t0`: `a` is dropped,
    and a call for `a` is allowed again (documented trade of the cap); the
    map never holds more than 2 buckets.
  - a clock that goes backwards neither panics nor adds tokens.
  - 8 goroutines, 1000 calls each on one key, burst 100, clock fixed: exactly
    100 allowed (run with `-race`).
- [ ] **Step 2:** Run `go test -p 2 ./internal/ratelimit -count=1`.
  Expected: FAIL (package missing).
- [ ] **Step 3:** Implement. **Step 4:** Run with `-race`. Expected: PASS.
- [ ] **Step 5:** Checks. Commit `feat(ratelimit): token-bucket limiter with a bounded key set`.

### Task 6: Move the pre-auth dispatch out of `http.go` (pure move)

**Files:** create `internal/platform/http_preauth.go`; modify
`internal/platform/http.go` (the `if o.PublicURL != ""` block that selects
`handleSession`, `handleDiscovery`, `handleAuthorize`, `handleAuthorizeCSS`,
`handleToken`, `handleRevoke`, `handleIntrospect`).

- [ ] **Step 1:** Move the block into
  `func servePreAuth(s *Store, o Options, w http.ResponseWriter, r *http.Request, requestPath string) bool`
  (true when it answered). No other change; review with
  `git diff --color-moved=zebra`.
- [ ] **Step 2:** Run the OAuth, session and handler tests of
  `./internal/platform`. Expected: PASS, no test edited.
- [ ] **Step 3:** Checks. Commit `refactor(platform): move the pre-auth route dispatch out of http.go`.

### Task 7: Throttle credential checks by client address

**Files:** create `client_addr.go`, `client_addr_test.go`, `throttle.go`,
`throttle_test.go` in `internal/platform`; modify `http_preauth.go`,
`Options` (`oauth_http.go`), `cmd/salescompel/serve.go`.

**Behaviour:** `Options` gains `AuthLimiter *ratelimit.Limiter` and
`TrustedProxies []netip.Prefix`. Before the handlers of
`/services/oauth2/authorize` (`GET` and `POST`), `/services/oauth2/token`,
`/services/oauth2/revoke`, `/services/oauth2/introspect`,
`/candidate/session/token` and `/candidate/session/logout` run,
`AuthLimiter.Allow(clientAddr(r))` is asked (Decision 8). A refusal answers
429 with `Retry-After` and the body of Decision 7, does no database work,
and writes the log line `throttle: auth` with no address and no user.
`clientAddr` is the remote address, unmapped first (`::ffff:a.b.c.d` is
`a.b.c.d`). If that address is trusted, all `X-Forwarded-For` lines are
joined and walked from the right; trusted entries are skipped and the first
other entry wins. A malformed entry met on the way, or no entry at all,
gives the remote address. An IPv6 address is keyed by its /64. `serve`
builds the limiter from `--auth-rate` (per minute, default 300, `0` = nil
limiter), `--auth-burst` (default 100) and `--trusted-proxy`; the key cap is
100,000.

- [ ] **Step 1: Failing tests for `clientAddr`:**
  - remote `203.0.113.7:5000`, nothing trusted, header `198.51.100.1` →
    `203.0.113.7` (header ignored);
  - remote `[::ffff:203.0.113.7]:5000` → `203.0.113.7`;
  - remote `127.0.0.1`, trusted `127.0.0.0/8`, header
    `198.51.100.1, 127.0.0.1` → `198.51.100.1`;
  - the same with header `198.51.100.9, 198.51.100.1` → `198.51.100.1`;
  - the same with two header lines `198.51.100.9` and
    `198.51.100.1, 127.0.0.1` → `198.51.100.1`;
  - the same with header `198.51.100.1, nonsense` → `127.0.0.1`;
  - trusted remote and no header → `127.0.0.1`;
  - remote `[2001:db8:1:2:aaaa::1]:443` → `2001:db8:1:2::/64`.
- [ ] **Step 2: Failing handler tests** (fake clock; burst 2, rate 1 per
  minute): two `POST /services/oauth2/token` requests with the client id
  of the built-in CLI client (`PlatformCLIClientID`) and an unknown refresh
  token are answered `invalid_grant` as today, the third answers 429 with
  `Retry-After: 60` and the Decision 7 body; a request from a second address
  is answered as today; after the clock moves 60 s the first address is
  answered as today again; a refused `POST` to authorize is byte-identical
  for an existing and a missing username; with the bucket empty, `GET` authorize and
  `/candidate/session/token` from that address are refused the same way and
  no `oauth_requests` row is written; discovery, `authorize.css` and
  session start are never refused, and the session callback is (D48-20); with a
  nil limiter nothing changes (the existing tests).
- [ ] **Step 3:** Implement. **Step 4:** Run both test files and the
  existing OAuth and session tests. Expected: PASS.
- [ ] **Step 5:** Flag tests in `cmd/salescompel`: a negative rate or burst
  and a malformed CIDR are refused with a clear error.
- [ ] **Step 6:** Checks, full-diff read, independent review. Commit
  `feat(platform): throttle credential checks by client address`.

### Task 8: Throttle by user after authentication

**Files:** modify `throttle.go`, `throttle_test.go`, `http.go` (one call
before `scopeAllows`, D48-22), `http_soap_partner.go`, `http_soap_metadata.go` (one
call after the session is authenticated), `Options`, `serve.go`.

**Behaviour:** `Options.UserLimiter`, key tenant and user with a NUL
between them, key cap 100,000, asked once per authenticated request under `/services/` and
`/id/`. A refusal answers 429 with `Retry-After` and
`[{"message": <candidate text>, "errorCode": "REQUEST_LIMIT_EXCEEDED"}]`,
writes the log line `throttle: user`, and is not counted toward
`DailyApiRequests`. A SOAP call is refused with the fault of Decision 7.
Flags `--user-rate` (per second, default 50) and `--user-burst` (default
100).

- [ ] **Step 1: Failing tests** (burst 2, rate 1 per second, fake clock):
  the third request of one user answers 429 with `Retry-After: 1`; another
  user of the same tenant and a user of another tenant are served; the
  refused request leaves `sc_setup.api_usage` unchanged; a request with an
  unknown token consumes no user token; the third SOAP call of a session
  gets the fault.
- [ ] **Step 2:** Implement; run. Expected: PASS, existing handler tests
  unchanged.
- [ ] **Step 3:** Checks, full-diff read, independent review. Commit
  `feat(platform): throttle authenticated requests per user`.

### Task 9: Migration — sharded usage counter and Bulk maxima

**Files:** create `internal/migration/migrations/00NN_usage_limits.sql`
(number at merge time), `internal/migration/usage_limits_test.go`; modify
`manifest()` in `migrate.go`, `internal/platform/api_usage.go`, `runtimeTablesSafe`
(`internal/platform/runtime_privileges.go`) only if the new columns change
what it checks (today it lists tables and their privileges),
`internal/metadata/org.go` and `cmd/salescompel/admin.go` (`org set` reads
`SALESCOMPEL_DAILY_BULK_BATCHES` and `SALESCOMPEL_DAILY_BULK_QUERY_JOBS`,
with the rules of `SALESCOMPEL_DAILY_API_REQUESTS`).

**Behaviour:** `sc_setup.api_usage` gains `shard smallint NOT NULL DEFAULT 0`
with the primary key `(tenant_id, day, shard)`; existing rows keep shard 0,
RLS and the policy stay. `sc_catalog.settings` gains
`daily_bulk_batches int` and `daily_bulk_query_jobs int`, both NULL meaning
the default of `limits_defaults.go`. `countRequests` writes to a random
shard from 0 to 15 and returns the sum over the day's shards (its own row
from `RETURNING`, the others from a subquery). `/limits` and the header keep their meaning, except for the change to
D30-27 that Decision 5 names.

- [ ] **Step 1: Failing upgrade test:** build to the previous head with a
  tenant that has a usage row of 7 for today; migrate; the row is shard 0
  with 7; RLS is on and forced; a fresh install has the same columns,
  constraints and grants (compare catalog queries, as
  `record_lifecycle_test.go` does).
- [ ] **Step 2: Failing counter tests:** 200 concurrent counts of 1 for one
  tenant end with a sum of exactly 200 and more than one shard used; a count
  for tenant A never changes tenant B's sum; `countRequests(…, 5)` adds 5.
- [ ] **Step 3:** Implement; run the migration tests and
  `./internal/platform -run 'Usage|Limits'`. Expected: PASS. Run
  `scripts/check-migrations.sh main HEAD`.
- [ ] **Step 4:** Checks, full-diff read, independent review. Commit
  `feat(limits): sharded request counter and tenant Bulk maxima`.

### Task 10: Enforce the daily API allowance

**Files:** modify `internal/policy` (`Principal.Client string`),
`internal/platform/oauth_tokens.go` (`AuthenticateAt` selects
`t.client_id`), `api_usage.go`, `http.go` (the counting block), the
Composite Batch call of `countMoreAndAnnounce`, the SOAP counting sites;
create `internal/platform/api_usage_enforce_test.go`.

**Behaviour:** For every request counted today: when `p.Client` is
`WebClientID` it is neither counted nor refused (Decision 6). Otherwise it
is counted on arrival; when `used > max` the answer is the status, code and
message Task 1 recorded (expected `403` with `errorCode`
`REQUEST_LIMIT_EXCEEDED`), with `Sforce-Limit-Info`, before any handler
runs. A request whose count fails answers `503 SERVER_UNAVAILABLE`
(Decision 4). A Composite Batch counts all its subrequests before any of
them runs and is refused whole when that passes the maximum (L10). Routes
not counted today (`/id/`, userinfo, OAuth, a request refused for scope)
stay uncounted. Counting stays where it is, before `requireAPIEnabled`, so
for a user without API Enabled in a tenant over its allowance the limit
refusal is the answer.

- [ ] **Step 1: Failing tests** with `daily_api_requests = 3`: requests 1 to
  3 answer 200 with `api-usage=1/3`, `2/3`, `3/3`; request 4 answers the
  refusal with `api-usage=4/3` and the handler did not run (no record
  created by a refused POST); `/limits` is refused the same way; another
  tenant is unaffected; with the web client's token ten requests answer 200
  and the count stays; a Batch of 3 subrequests at `used = 1` is refused and
  none ran; a SOAP call over the limit gets the fault; raising the setting
  with `org set` lets the next request through.
- [ ] **Step 2:** Implement; run the new file, the Plan 30 limits tests and
  the Composite tests. Expected: PASS; an existing test that asserted an
  unrefused request over the maximum is listed in the commit message with
  its new expectation.
- [ ] **Step 3:** Checks, full-diff read, independent review. Commit
  `feat(limits): enforce DailyApiRequests`. The record closes G30-38 and G30-39,
  replaces D30-04, and revises D30-26 ("not enforced") and D30-27 (Decision
  5); the escape of Decision 6 becomes a numbered gap.

### Task 11: Enforce the Bulk daily allowances

**Files:** the job-creation handlers in `internal/platform/http_bulk*.go`,
`limitsBody` (`http_limits.go`), `internal/bulk/usage.go` if a helper is
needed; tests beside them.

**Behaviour:** `bulk.UsageFor` counts over the 24 hours before now (D32-45),
not the calendar day; enforcement uses the same window. Creating a query
job when the window already holds the maximum of query jobs, or an ingest
job when the window's batch count has reached its maximum, is refused with
the answer Task 1 recorded (else `403 REQUEST_LIMIT_EXCEEDED`, `assumed`).
Jobs already accepted finish. The maxima are the tenant settings of Task 9,
else the defaults of `limits_defaults.go`, and `limitsBody` reports the same
maxima. If the usage query fails, creation answers `503 SERVER_UNAVAILABLE`.
Two known overshoots are recorded as gaps, not closed here: an ingest job
counts batches only after it leaves `Open`, so jobs open at the same time
can pass the maximum together, and the check and the insert are separate
statements.

- [ ] **Step 1: Failing tests:** `daily_bulk_query_jobs = 2`: two query jobs
  accepted, the third refused, `/limits` shows `Max: 2`, `Remaining: 0`; the
  same for batches with a maximum of 1 after one closed job with an upload;
  with the fake clock moved 24 hours and a second the next job is accepted;
  another tenant is unaffected; the standalone worker still completes an
  accepted job.
- [ ] **Step 2:** Implement; run the Bulk tests. Expected: PASS.
- [ ] **Step 3:** Checks, full-diff read. Commit
  `feat(bulk): enforce the daily Bulk allowances`. The record narrows
  G32-04 to the two overshoots.

### Task 12: Oldest-schema upgrade test — schema

**Files:** create `internal/migration/schema_fingerprint_test.go`,
`internal/migration/oldest_upgrade_test.go`.

**Behaviour:** `schemaFingerprint(ctx, pool) string` returns sorted text of
every non-system schema: tables with their RLS and FORCE flags; columns by
name (type, nullability, default, generation; not their position, Decision
14); constraints (`pg_get_constraintdef`); indexes (`pg_get_indexdef`);
policies (command, roles, `USING`, `WITH CHECK`); table and column grants;
functions (`pg_get_functiondef`); triggers; sequences; enum types; and the
rows of `sc_control.schema_migrations` without `applied_at`.
`TestOldestSchemaUpgradeMatchesFresh` builds each old layout with plain SQL
(not through `legacy.Install` alone, which is what a fresh install runs
too), puts two tenants with rows into it, runs `Up`, and requires the
fingerprint to equal that of a database that only ran `Up`. Differences are
allowed only through a list in the test, one line and one reason each; an
entry that matches nothing fails the test. The rows put in before the
upgrade are still there afterwards.

- [ ] **Step 1: List the old layouts.** Read `adopt` (`v1.go`),
  `legacy.Install`, `EnsureCatalog` and `ValidateIdentity`, and write into
  the record every layout they accept. Expected at least: (a) the 5 base
  tables without the 8 identity tables; (b) `platform_catalog` at catalog
  version 1 with the `accounts` layout of that version, as `seedLegacy`
  (`internal/platform/catalog_migration_test.go`) builds it; (c) `users`
  without `auth_version` (`TestLegacyOptionalAuthVersion`); (d) the full
  baseline with a user, an app, a code and tokens (`TestLegacyAdoption`).
- [ ] **Step 2:** Write the helper and one subtest per layout. Run with
  `TEST_DATABASE_URL` set. Expected: PASS, or a difference. A difference is
  a finding for Task 4 (the upgrade leaves an old database unlike a new
  one), not a line for the allow-list, unless the record explains why both
  states are correct.
- [ ] **Step 3: Show the test can fail:** in a scratch change, drop one
  index after `Up` in the upgraded database and see the test name it; do
  not commit the scratch change.
- [ ] **Step 4:** Checks. Commit `test(migration): the oldest layouts upgrade to the fresh schema`.

### Task 13: Oldest-schema upgrade test — tenants

**Files:** create `internal/platform/oldest_upgrade_test.go`.

**Behaviour:** `TestOldestTenantMatchesNewTenant` runs `seedLegacy`, opens
the store (all migrations), provisions a new tenant, and compares the old
tenant `first` with it for **every** object of the catalog, not a named
few: the global describe, each object's describe JSON, layouts, built-in
list views, object and field grants per profile, sharing defaults, record
types, and the settings row. It follows `quote_upgrade_test.go` with the
object list read from the catalog. Values that differ by construction are
removed before comparing, and the test lists them: row ids and parent ids,
`tenant_id`, timestamps, and the generated physical names of custom
objects. Then it shows the old tenant works. `seedLegacy` creates no user,
and `principals(t, store)` only makes new tenants. So after the comparison
the test adds an administrator principal for `first` with `store.Provision`
(the tenant exists, so only the legacy token is added); the check then runs
through the legacy token path (L2). With it the seeded account and contact
come back from a SOQL query through the handler, and a create, an update
and a delete succeed.

- [ ] **Step 1:** Write the test; run it. Expected: PASS or a difference,
  handled as in Task 12.
- [ ] **Step 2:** Checks. Commit `test(platform): a baseline tenant ends equal to a new tenant`.

### Task 14: API description and traffic validation

**Files:** `api/candidate-openapi.yaml` and its guards.

- [ ] **Step 1:** Add the daily-limit refusal and the 429 answer (with the
  `Retry-After` header) as shared responses, reference them from the
  operations under `/services/data` and from the OAuth and session
  endpoints, each with `x-source` naming the record row and its status.
  `errorCode` is a plain string in the description, so the code is
  named in the response descriptions and examples.
- [ ] **Step 2:** Run the OpenAPI label guard and the traffic validation
  tests with refused exchanges from Tasks 7, 8 and 10 added to their
  samples. Expected: PASS.
- [ ] **Step 3:** Commit `docs(api): describe the limit refusals`.

### Task 15: Web app

**Files:** the error mapping in `web/src` (where `errorCode` is read in
`api.ts`), `locales/messages/{en_US,de,fr,pt_BR,iw}.json`, web tests.

**Behaviour:** A 429 from any call shows a localized "too many requests,
try again in N seconds" message from `Retry-After` and does not sign the
user out; the session token call retries once after the stated wait. The
daily-limit refusal cannot reach the app's own calls (Decision 6); if it
does, the app shows a localized message and not a raw code. Follows
`docs/ui-ux.md`.

- [ ] **Step 1:** Failing web tests for both messages and the single retry
  (fake timers). **Step 2:** Implement; `npm test` and `npm run build` in
  `web/`. Expected: PASS, the catalog-complete test included.
- [ ] **Step 3:** Commit `feat(web): messages for throttled and over-limit requests`.

### Task 16: Acceptance steps

**Files:** create `compat/clients/node/src/candidate-limits.ts`; modify
`compat/clients/node/src/candidate-acceptance-service.ts` (`startCandidate`
takes extra `serve` flags; today it takes only the bulk-worker count) and
`candidate-acceptance-process.ts` (the run keeps the output file of every
candidate process it started; today the path is known only when a process
ends); add
the step ids to the group they run in and to
`compat/clients/node/test/candidate-acceptance-contract.test.ts`.

- [ ] **Step 1: `limits/daily-allowance-jsforce`:** a tenant of its own with
  `SALESCOMPEL_DAILY_API_REQUESTS=5` set through `org set`; an unmodified
  JSforce `Connection` queries until it is refused; the error it raises
  carries `REQUEST_LIMIT_EXCEEDED`; `conn.limitInfo` shows the count; a
  second tenant still works.
- [ ] **Step 2: `limits/auth-throttle`:** the candidate restarted (the
  `withoutBulkWorkers` pattern) with `--auth-rate 1 --auth-burst 3`; up to
  50 token requests with the CLI client's id and an unknown refresh token; at least one answers 429
  with a `Retry-After` of at least 1. The step can miss only if the
  requests take a minute each, which is a hang. Then the candidate is
  restarted with its normal flags.
- [ ] **Step 3: `limits/defaults-do-not-trip`:** checked once at the end of
  the run, after the last candidate process has stopped: it fails when the
  output file of any candidate process holds a `throttle:` line, except the
  file of the process that Step 2 started with the small burst. Unit test:
  a set of output files with such a line fails, one without passes, and the
  Step 2 process's file is ignored.
- [ ] **Step 4:** `npm run typecheck`, `npm run format:check` and the
  focused unit tests in `compat/clients/node/`. The steps themselves run in
  CI. If a step needs a new name in `scripts/` or `.github/`, that change is
  its own commit and is pointed out in the pull request.
- [ ] **Step 5:** Commit `test(acceptance): limit and throttle steps`.

### Task 17: Documents, final review, push

- [ ] **Step 1: `SECURITY.md`.** Keep reporting and response targets.
  Revise the scope: volume is throttled, so "denial of service by sheer
  traffic volume" names what remains out of scope (traffic below the
  throttles from many addresses); say that throttles are per process, and that
  any user or integration can use up its tenant's daily allowance, which
  stops that tenant's other API clients until the day ends (as the limit
  it mirrors does). Link
  the record as the last review and its date.
- [ ] **Step 2: Record.** Operator guide: the five flags and their defaults,
  shared addresses (Decision 8), the tenant-wide effect of a used-up
  allowance and how `org set` raises it, `--trusted-proxy` behind a reverse proxy, the three `org set`
  variables, what a refused client sees, several processes (Decision 10),
  how to rerun the dependency checks. Final register: every finding closed,
  accepted as a gap, or (low) listed. Every contract row with its status.
- [ ] **Step 3:** Roadmap implementation record under Stage E;
  `docs/paths/README.md`; the Plan 30 and Plan 32 records point to the rows
  that closed their gaps.
- [ ] **Step 4: Late merges.** For every plan merged after Tasks 2 and 3
  ran, review its diff against the same areas and add the area lines.
- [ ] **Step 5: Final review** of the whole branch diff by a strong model
  other than the one that wrote the code; fix what it finds.
- [ ] **Step 6:** `gofmt -l .`, `go vet ./...`, the race run of the touched
  packages, web and Node checks, `sh scripts/check-file-size.sh`,
  `scripts/check-dco.sh main HEAD`,
  `scripts/check-migrations.sh main HEAD`. Commit
  `docs(plan-48): security policy, operator guide and records`, push the
  branch, open the pull request (`Closes #38`) with the commands and their
  results, the CI run, and how the change follows `CLEAN_ROOM.md`.

## Done when

- The register has no open critical or high finding, and each medium one is
  fixed or accepted by the maintainer.
- A tenant over its daily allowance is refused on every counted path, an
  address or user over its rate gets 429, and the web app is not counted.
- Both oldest-schema tests pass with an allow-list the record explains.
- `SECURITY.md`, the record, the API description and the five catalogs
  match the code, and the full acceptance passes in CI with the default
  throttles on.
