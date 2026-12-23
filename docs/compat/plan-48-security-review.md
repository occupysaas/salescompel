# Plan 48 — Security review and hardening: sources, findings and decisions

Status: 2026-12-13, Task 17 (operator guide, policy, records); the final review and the pull request are next.
This record belongs to [Plan 48](../superpowers/plans/2026-12-11-plan-48-security-review.md)
([#38](https://github.com/occupysaas/salescompel/issues/38)). It builds on the
[Plan 30 record](plan-30-record-lifecycle.md) (D30-04, D30-26, D30-27;
G30-18, G30-38, G30-39), the [Plan 32 record](plan-32-bulk-api.md) (D32-27,
D32-45, G32-04), the [Plan 26 record](plan-26-oauth-login.md) (the password
lockout) and [`SECURITY.md`](../../SECURITY.md).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). No Salesforce org was
contacted: none is authorized for this plan, and using up an org's daily
allowance to see the refusal would stop that org's other clients for the
rest of the day (D48-17). Nothing is copied from a Salesforce page or from a
review checklist; every statement here is in the project's own words.

- `documented`: a public page, read for this plan, states the fact.
- `assumed`: a candidate choice, or a point no page read for this plan
  states. Each such row is covered by a gap.

## Sources

| Id | Source | Used for | Read |
| --- | --- | --- | --- |
| s1 | [RFC 6585](https://www.rfc-editor.org/rfc/rfc6585.html) §4, §7.2 | 429 status: meaning, an explanation in the body, `Retry-After` optional, not cached | yes, 2026-12-12, automated reader |
| s2 | [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) §10.2.3 | `Retry-After` as an HTTP-date or whole seconds | yes, 2026-12-12, automated reader (section reached through a summary) |
| s3 | [RFC 6749](https://www.rfc-editor.org/rfc/rfc6749.html) §5.2, §4.1.2.1 | Token endpoint error codes; `temporarily_unavailable` is defined only for the authorization endpoint | yes, 2026-12-12, automated reader (sections reached through a summary) |
| s4 | [RFC 9700](https://www.rfc-editor.org/rfc/rfc9700.html) §2, §4 | Review questions: PKCE, exact redirect matching, refresh tokens of public clients (rotation or sender-constraining, expiry after inactivity) | yes, 2026-12-12, automated reader |
| f1 | [REST API Developer Guide, Status Codes and Error Responses](https://developer.salesforce.com/docs/platform/api-rest/guide/errorcodes.html) | Status and `errorCode` when the org's API requests are used up | yes, 2026-12-12, browser |
| f2 | [Limits Quick Reference, API Request Limits and Allocations](https://developer.salesforce.com/docs/platform/salesforce-app-limits-cheatsheet/guide/salesforce-app-limits-platform-api.html) | Window of the daily allowance, what counts, concurrent long-running requests | yes, 2026-12-12, browser |
| f3 | [Limits Quick Reference, Bulk API and Bulk API 2.0 Limits and Allocations](https://developer.salesforce.com/docs/platform/salesforce-app-limits-cheatsheet/guide/salesforce-app-limits-platform-bulkapi.html) | Batch and query job allowances and their window | yes, 2026-12-12, browser |
| f4 | [SOAP API Developer Guide, Core Data Types Used in API Calls](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-calls-concepts-core-data-objects.html) (`ExceptionCode`) | `REQUEST_LIMIT_EXCEEDED` as a SOAP exception code | yes, 2026-12-12, browser |
| r1 | Salesforce release notes since Plan 47 (2026-12-08) | API limits, session security, OAuth, connected apps | no: the page rendered only a loading shell to the automated reader, 2026-12-12 (G48-01) |

f1 to f4 refused the automated reader with HTTP 403. At the Director's
request they were then read in a browser session (Claude in Chrome) on
2026-12-12; the rows below summarize them in the project's own words.

## Contract

| # | Claim | Status | Source |
| --- | --- | --- | --- |
| C1 | A REST request over the tenant's daily API allowance answers `403` with `errorCode` `REQUEST_LIMIT_EXCEEDED` | documented (f1 ties that code under 403 to exceeding the org's API request limits); that the refusal carries `Sforce-Limit-Info` is assumed | f1 |
| C2 | The allowance is per org, not per user, and counts the calls of a rolling 24-hour period. The candidate keeps its UTC day (D30-26, D48-18) | documented (rolling window, per org); the UTC day is the candidate's (G48-05) | f2 |
| C2a | A paid org may pass its allowance by a bounded amount before refusals start; trial, Developer Edition and sandbox orgs may not. The candidate refuses at the maximum, as for a Developer Edition | documented (that paid orgs may pass); the candidate's choice (G48-05) | f2 |
| C2b | Calls of certain Salesforce connected apps (the mobile app is the example) do not count toward the allowance | documented; basis of D48-06 | f2 |
| C3 | Batches are allowed per rolling 24 hours, shared by Bulk API and Bulk API 2.0, and in 2.0 only ingest jobs use them; query jobs have their own allowance per rolling 24 hours, reported as `DailyBulkV2QueryJobs` | documented | f3 |
| C3a | Creating a Bulk job over either allowance answers `403` `REQUEST_LIMIT_EXCEEDED`; jobs already accepted finish | assumed: f3 does not say what job creation answers (G48-01) | f3 |
| C4 | A SOAP call over the org's request limit gets the exception code `REQUEST_LIMIT_EXCEEDED`, which f4 ties to the concurrent request limit or the request rate limit | documented | f4 |
| C4a | Above a number of concurrent requests that each run 20 seconds or longer, new requests get `REQUEST_LIMIT_EXCEEDED` until fewer run | documented; not implemented (G48-04) | f2 |
| C5 | A request over a throttle answers `429` with `Retry-After` in whole seconds; a SOAP call keeps the status of a SOAP fault (500) and carries `Retry-After` | documented (status and header); the thresholds are the candidate's (D48-08) | s1, s2 |
| C6 | On the token, revoke and introspect endpoints a throttle refusal carries `error` `temporarily_unavailable` | assumed: §5.2 defines no code for it, the name comes from §4.1.2.1 (D48-07) | s3 |
| C7 | A 429 answer is not stored by caches | documented | s1 |

## Threat model

In scope: an unauthenticated network client; a user of another tenant; a
user of the same tenant with fewer rights; a connected app limited by its
scope. Out of scope, as in `SECURITY.md`: the operator, the host and a
database superuser.

## Severity scale

- **Critical:** reading or writing another tenant's data, or acting without
  valid credentials.
- **High:** a user gains rights in their own tenant that profile, permission
  set or sharing deny, or code or SQL chosen by the caller runs.
- **Medium:** one cheap request costs far more than it should, or the answer
  discloses internals that help an attack.
- **Low:** hardening without a shown attack.

Exit (roadmap §4): no open critical or high finding; each medium one fixed or
accepted by the maintainer as a numbered gap. A finding is *confirmed* when a
test or a recorded request shows it, else *suspected*. A critical or high
finding enters this record in the same commit as its fix (D48-02).

## Review areas

Each area ends with a line: what was read, what was tried, findings or "none
found". Leads L1 to L11 of the plan are settled here.

- [x] Authentication (token grants, authorize, revoke, introspect, JWT bearer, refresh L1, legacy tokens L2, SOAP session, web session and CSRF, lockout L5, hashing, token entropy and storage, failure answers)
- [x] Tenant isolation (tenant setting before the first statement, identity tables without RLS, `runtimeTablesSafe`, workers, caches)
- [x] Authorization parity (object, field and sharing checks on every read and write path)
- [x] System permissions (every action gated by one)
- [x] Injection (SQL assembly, `os/exec`, paths from request or archive data)
- [x] Cost of one request (body, zip L7, XML, CSV L8, SOQL and SOSL, Composite and Graph fan-out, reports, loops bounded by input)
- [x] Output and the web app (error text L4, headers L3, CSP, redirects, browser storage, logs L6)
- [x] Operation (file modes, roles and grants, several processes L9)
- [ ] Dependencies (`govulncheck` done; `npm audit --omit=dev` run 2026-12-12; the `web/` upgrade waits for a stable `vue` 3.6, G48-06)
- [x] Plans merged after the review (Task 17): Plan 40, merged into the branch with `upstream/main` `8a87e0f`, reviewed against the same areas (F48-29 to F48-36); Plan 49 ([#104](https://github.com/occupysaas/salescompel/pull/104), `b1f5f1b`), [#105](https://github.com/occupysaas/salescompel/pull/105) (`25263ec`) and [#106](https://github.com/occupysaas/salescompel/pull/106) (`1612e2b`), merged into the branch with `upstream/main` `25263ec`, reviewed against the same areas (F48-37 to F48-41)

Area lines (Task 2, 2026-12-12, read at `acb33b9`; read-only, no test run):

- **Authentication.** Read the OAuth, session, SOAP session and token code of `internal/platform`. Tokens, codes and request ids carry 256 random bits and are stored as SHA-256 hashes; client secrets compare in constant time; passwords use argon2id with a 16-byte salt; PKCE (S256 only) is required for public clients; redirect URIs match exactly; codes are single use with family revocation on replay; JWT bearer is RS256 with at least 2048-bit keys, a validity of at most 5 minutes and `aud` equal to the public URL; the session routes require the public origin and a custom header, with `SameSite=Strict` cookies; every login failure gives the same answer. Leads: L1 is F48-03, L2 is F48-04, L5 is F48-01. No critical or high finding.
- **Tenant isolation.** Read every transaction start and pool statement outside tests, the workers (Bulk, metadata deploy, bin purge, search backfill), the caches and the RLS, grant and function DDL. Every transaction on tenant data sets the tenant locally before its first tenant statement; a missing setting fails closed (no row visible, inserts refused). Caches are keyed by tenant. The tables without RLS (`public.tenants`, `platform_catalog`, `schema_migrations`, the identity and OAuth tables) are global by design, unreachable by the records login except `tenants(id)`, and looked up by secret hash or with the tenant in the SQL. No critical or high finding.
- **Authorization parity.** Traced object, field and sharing checks on REST, SOQL and `queryMore`, SOSL, Composite, Graph, Batch, Tree, Collections, Bulk ingest and query (access resolved again on each worker run), SOAP partner, list views, reports, dashboards, recently viewed, files, the recycle bin and the lead conversion route. Reads go through the SOQL binder or `Tx.Read`, writes through `writeAccess` and the sharing checks; no HTTP path writes records outside `internal/records`. Dashboard component redaction and the sharing clause itself were not re-audited. No critical or high finding at that time; the late review of Plan 40 then found two high ones in that clause and its use, F48-29 and F48-30, which also cover the attachments read here.
- **System permissions.** Metadata deploy and retrieve need Modify All Data and API Enabled; setup writes need Manage Users or Modify All Data; profiles and the organization are read-only over the API; org-wide defaults, sharing rules, layouts, connected apps, user administration, export and purge are CLI only. A Manage Users holder can grant themselves Modify All Data through a permission set (F48-10, as on Salesforce). L11 confirmed: `uiSessionKey` is set only in a test, so every web request needs API Enabled; this fails closed (F48-11). No critical or high finding.

Area lines (Task 3, 2026-12-12, read at `a919924`; read-only except the probe named under Cost):

- **Injection.** Read the SQL assembly of `internal/soql`, the DDL of `internal/metadata`, `internal/listviews`, `internal/reports`, `internal/search`, `internal/records`, `internal/load` and every other formatted statement outside tests. Values are bound as parameters; identifiers are generated (`o_<hex>`, `f_<hex>`, checked again by pattern) or pass `pgx.Identifier`; SOQL `LIKE` binds its pattern with an explicit escape; list-view and report filters build SOQL text that is parsed and bound under the caller's access, with every value typed, pattern-checked or quoted; the search query is a bound `tsquery` of quoted lexemes. The server starts no process. Two command-line tools do, without a shell: `cmd/salescompel/extract.go` passes the operator's `--sf-org`, `cmd/demand-tally` (merged later) the operator's `--repo`. The Metadata deploy zip over HTTP is read in memory and rejects unsafe names; no request field becomes a file path. None found.
- **Cost of one request.** Read the body limits (1 MiB on `/services/` and OAuth before authentication, larger only for deploy and Bulk upload), the server timeouts (header 5 s, read 20 s, write 30 s, 64 KiB headers), the 15 s request context, the zip limits (L7: only `mdapi.ReadZip` is reachable over HTTP; the other readers are CLI only), the XML guard (no directives, depth 64, element caps), the SOQL, SOSL, Composite, Graph, Tree, Collections, report and dashboard limits. The SOQL limits are checked after parsing, and the parser has no depth limit: a probe test calling `soql.Parse` with 1,000,000 nested `(` ended the test process with `fatal error: stack overflow` at the default 1 GB stack limit (F48-15). There is no `statement_timeout`; the request context bounds a statement. Findings F48-15 to F48-18.
- **Output and the web app.** Read `writeError` (any error that is not an `APIError` answers "Request failed"), the store error mappers, every response header, the CSP against `web/dist/index.html` (no inline code), every redirect (session return routes are pattern-checked, OAuth redirect URIs match exactly), `web/src` storage (preferences only in `localStorage`; the refresh token is in an `HttpOnly`, `Secure`, `SameSite=Strict` cookie; no `v-html` or `innerHTML`) and every log call (three, none with a credential). Leads: L4 is F48-19 and F48-20, L3 is F48-21, L6 is F48-23. Findings F48-19 to F48-23.
- **Operation.** Read the CLI's file writes (bundle, extract and reconcile files are 0600 in 0700 folders, bundle files are opened exclusively), the roles, grants and `SECURITY DEFINER` functions of the migrations (pinned `search_path`, `EXECUTE` revoked from `PUBLIC`, startup refuses a superuser, `BYPASSRLS` or owner login) and per-process state. Secrets come from the environment, never from flags. L8 is F48-26 (output side; input side under Cost, F48-16), L9 is F48-25. Findings F48-24 to F48-26.
- **Dependencies.** `govulncheck` v1.11.0 (it needs Go 1.26 and ran on go1.26.12): 2 called vulnerabilities, both in `golang.org/x/text` v0.29.0 (GO-2026-6629, GO-2026-5970), with example traces from two compatibility tools only. The server runs the same packages, but not with the published triggers: GO-2026-5970 needs invalid UTF-8, which `canonicalExternalID` (`internal/records/externalid.go:13`, `internal/platform/externalid.go:13`) refuses before it normalizes, and GO-2026-6629 is in the `Nickname` profile, while `pgx` applies `OpaqueString` to the operator's database password. No finding; v0.41.0 fixes both; 20 more in required modules, not called. `govulncheck` v1.1.4 on the project's Go version at the time, 1.25.0 (`go.mod`, from which CI installs it; 1.26.12 since the fix of F48-27): 56 called vulnerabilities, 54 of them in the standard library of go1.25, 35 of those with an example trace through `internal/platform` or `serve`, all fixed by go1.26.12 (F48-27); 6 more in imported packages and 26 in required modules, not called. `npm audit --omit=dev` in `web/` and `compat/clients/node/` was not run (G48-06).

Area lines (Task 17 step 4, 2026-12-13, read at `bdf6bbf`; read-only, no test run):

- **#105 (Contact delete and undelete lock order).** Read the whole diff (`contact_delete_locks.go`, `undelete_invariants.go`, `undelete_move.go`, `campaign_people.go`, two platform tests) and the same files at the branch head, which are #105's. Traced the new order (Account before Opportunity before Contact) against Account and Opportunity delete, Opportunity and Contact moves, task upsert (F48-33) and activity restore. Every statement filters the tenant, identifiers pass `pgx.Identifier` or the catalog's table names, values are bound; the new locks take only ids stored in the Contact, the bin rows or the restore links, so they tell nothing about hidden records; each lock is one statement ordered by id. F48-35 is unchanged. #105 closes G40-19 and G40-20 of Plan 40; F48-37 narrows what remains of G40-19.
- **Plan 49 (two-tier CI and release).** Read the workflows, `scripts/ci-full-green.sh`, `ci-full-should-run.sh`, `dist.sh`, the `Dockerfile`, `cmd/ci-select`, `internal/ciselect`, `cmd/release-check`, `internal/release`, `internal/buildinfo`, `ci/*.txt` and the acceptance selection. No `pull_request_target` or `workflow_run`; every `${{ }}` reaches a script through `env:`, quoted; permissions per job, `issues: write` only in the scheduled report; no secret in pull request jobs; caches off for the full and release runs; quarantine and core test names are quoted as patterns and passed as single arguments; a past quarantine date fails selection; `gate` fails on failure or cancel. A release reuses only a green full run on `main` at the same commit; the archives are built twice and compared, checksummed and attested; the image runs distroless `nonroot`, pinned by digest. Not checked: the repository's environment, branch and tag rules, and which checks are required. Findings F48-38 to F48-41.
- **#106 (loading spinner).** Read the diff of `web/src` and `locales`, and what the merge `bdf6bbf` kept of this branch's error handling: all 11 conflicted files still show errors through `RequestError` and the throttle messages (D48-26). No `v-html`, `innerHTML`, inline style or script (the spinner's style is in the bundle, as the CSP needs), no new storage, redirect or remote resource; the removed key `search.loading` is used nowhere. No finding.

## Findings register

| Id | Area | Place | What an attacker gains | Severity | Shown by | Status | Fix |
| --- | --- | --- | --- | --- | --- | --- | --- |
| F48-01 | Authentication | `internal/platform/oauth_store.go:238-258` | Anyone who knows a username can keep that account locked: ten wrong passwords through the authorize page of the public CLI client lock it for 15 minutes, again and again, and nothing limits attempts per source (L5) | medium | reading; `TestLoginLockout` (ten failures lock the account) with the address burst of 100 of D48-08 | open: for the maintainer to accept as G48-16 | No code change. The address throttle of Task 7 (`feat(platform): throttle credential checks by client address`) limits the attempts per source, but its burst of 100 still holds ten wrong passwords, and many addresses pass it. The 10-attempt, 15-minute lockout per account is a Plan 26 default; a change to it (counting failures per account and address, or a lockout the right password from another address passes) changes that contract, which Task 4 puts to the maintainer |
| F48-02 | Authentication | `internal/platform/store.go:54`, `oauth_store.go:53-60` | Four process-wide password-hash slots: a flood of wrong logins makes real logins wait up to the request time bound | low | reading | suspected | |
| F48-03 | Authentication | `internal/platform/schema.sql` (`oauth_refresh_tokens`), `oauth_tokens.go:296-332` | Refresh tokens of public clients never expire, rotate or idle out; a stolen one works until revoked (L1; RFC 9700 §2.2.2) | low | reading | suspected | |
| F48-04 | Authentication | `internal/platform/oauth_tokens.go:91`, `store.go:63-105` | Provisioned `principals` tokens never expire, have no delete command, ignore token scope and survive deactivation of a user with the same id (L2) | low | reading | suspected | |
| F48-05 | Authentication | `internal/platform/oauth_store.go:212-239`, `oauth_tokens.go:368` | A user deactivated over REST can still be issued tokens, and introspect reports them active; every use is refused | low | reading | suspected | |
| F48-06 | Authentication | `internal/platform/oauth_store.go:223-266` | Login time differs between a known and an unknown username | low | reading | suspected | |
| F48-07 | Cost | `internal/platform/oauth_tokens.go:156-161`, `oauth_page.go:45-48` | Every token issue deletes expired access tokens and JWT ids across all tenants with no index on `expires_at`; every authorize `GET` stores a row with a `state` up to the header limit, without authentication | medium | `TestTokenExpiryIndexes` (deletes; red without the indexes), `TestAuthorizeBoundsWhatItStores` (row size; red without the limit) | fixed | `fix(migration)` of Task 4: indexes on `expires_at` of the access token, JWT id and request tables. `feat(platform)` of Task 7 limits the rate of stored rows per address (about 3,100 rows held at its defaults). `fix(oauth)` of Task 4 limits their size: `state` to 2,048 characters, and a repeated scope is stored once (D48-21) |
| F48-08 | Tenant isolation | `internal/platform/runtime.go:46`, `runtime_privileges.go:139` | The startup checks of ownership, schema `CREATE` and executable functions omit the schemas added after Plan 30 (`sc_sharing`, `sc_search`, `sc_ui`, `sc_bin`, `sc_bulk`, `sc_load`, `sc_files`), so a misconfigured database would not be refused | low | reading | suspected | |
| F48-09 | Authorization | `internal/bulk/validate.go:70`, `internal/platform/bulk_runtime.go:136` | Hard delete checks Modify All Data only when the job is created; a user who loses it before the worker runs still purges past the recycle bin | low | reading | suspected | |
| F48-10 | System permissions | `internal/records/setup_write.go:21` | A Manage Users holder can give themselves Modify All Data through a permission set (Salesforce treats Manage Users as administrator-level; D33-08, D33-21) | low | reading | suspected | |
| F48-11 | System permissions | `internal/platform/api_enabled.go` | The web-app exemption from API Enabled is never set outside a test, so a user without API Enabled cannot use the web app; its test covers a path production never runs (L11) | low | reading | suspected | |
| F48-12 | Authorization | `internal/records/blob_read.go:28`, `internal/platform/blob_routes.go:51` | An attachment download sends `ContentType` as the response type without checking field read access | low | reading | suspected | |
| F48-13 | Authorization | `internal/platform/http.go:355-371` | `/candidate/sobjects/{obj}/storedFields` lists every stored field's name, label and type without field access | low | reading | suspected | |
| F48-14 | Authorization | `internal/records/upsert.go:245`, `internal/platform/collections.go:76` | External-id upsert locks matching rows the caller cannot see, and `DUPLICATE_VALUE` against a create tells whether such a key exists | medium | `TestUpsertIgnoresLocksOnHiddenMatches`, `TestLockExternalKeysNeedsAccess` (both red before the fix) | open: locks fixed, the answer left | `fix(records)` of Task 4: only matches the caller can read are locked or waited for; Collections takes the key locks only for a caller who can write the object and read the key field; an upsert by the `Id` of a hidden record answers 404 like an unknown one. The `DUPLICATE_VALUE` answer is D34-29 and stays as G48-07, for the maintainer to accept |
| F48-15 | Cost | `internal/soql/expr.go:167-195`, `parser.go:31-33`; reached through `internal/bulk/validate.go:111` (1 MiB body, `http_bulk.go:94`) | Any API user can end the server process for every tenant: the parser recurses once per `(` or `NOT` with no depth limit, and the query length limit is checked only after parsing. A Go stack overflow cannot be recovered | medium | `TestParseNestingBound` (red before the fix: fatal stack overflow) | fixed | `fix(soql)` of Task 4: length checked before lexing; parentheses and `NOT` in conditions together nest at most 4,000 deep (new for `HAVING`, which has no length limit). A Bulk query job over 100,000 characters is now refused at creation with 400 `INVALIDJOB`. Review of #127: the parser also refuses a query whose child or semi-join subqueries nest more than five levels below the root (`maxSubqueryLevels`; a bound no smaller than the five levels of parent-to-child nesting documented in the SOQL and SOSL Reference, "Relationship Queries"; whether those five count the root is assumed not to matter), checked on entry to each nested query, with `MALFORMED_QUERY` "subqueries are nested too deeply" (`TestParseSubqueryDepthLimit`, `TestParseSubqueryDepthHuge`, red before the fix); the binder still accepts one level and refuses deeper ones as before |
| F48-16 | Cost | `internal/bulk/csv.go:149-200`, `ingest.go:225-257` | A Bulk ingest upload (100 MiB) has no limit per field, row or column, and the upsert pre-scan keeps every distinct key in memory; one upload can make the in-process worker hold several hundred MB or more | medium | `TestUploadReaderStopsAtLimit`, `TestUploadRowLimits`, `TestOversizedRowFailsJob` (red without the limits); a measurement with 21 million short keys | fixed | `fix(bulk)` of Task 4: an upload with a row over the limits of D48-19 fails before any row runs, and the reader stops there; the pre-scan keeps a hash for each distinct key instead of its text (about 170 MB instead of 960 MB for 21 million short keys, roughly what a 100 MiB upload can hold; G32-26) |
| F48-17 | Cost | `internal/metadeploy/jobs.go:29`, `internal/mdapi/archive.go:21` | A user with Modify All Data can queue any number of deploys of up to 39 MiB each, and each may inflate to 400 MiB in the worker | low | reading | suspected | |
| F48-18 | Cost | `internal/platform/blob_routes.go:55` | A blob download clears the write deadline, so a reader that reads slowly holds a connection and a database stream as long as it likes | low | reading | suspected | |
| F48-19 | Output | `internal/platform/http_leads.go:39`, `layout_admin.go:85`, `internal/mdapi/archive.go:41,105,110` | Decoder and zip reader text goes to the client and names Go types and struct fields (L4) | low | reading | suspected | |
| F48-20 | Output | `internal/metadeploy/engine.go:107,124,153`, `check.go:43`, `retrieve.go:64` | A deploy or retrieve that fails on a database error puts the raw error text into the status a Modify All Data user reads | low | reading | suspected | |
| F48-21 | Output | `internal/platform/http.go:100-104`, `cmd/salescompel/serve.go` | `serve` terminates TLS but sends no `Strict-Transport-Security`, so a browser's first `http://` visit is not held to HTTPS (L3) | low | reading | suspected | |
| F48-22 | Output | `internal/platform/blob_routes.go:51-63` | A blob is served same-origin with the type its uploader chose and no `Content-Disposition` or sandbox; an HTML or SVG upload renders as a page. Reading one needs a bearer token, so no script in another user's session was shown | low | reading | suspected | |
| F48-23 | Output | `internal/platform` (no access log) | There is no access log and no log of sign-in failures or lockouts, so an operator cannot see F48-01 happen (L6) | low | reading | suspected | |
| F48-24 | Operation | `cmd/salescompel/import.go:109,153`, `internal/platform/load.go:124,146`, `internal/load/report_write.go:54` | Dry-run reports are made world-readable (0644) and the report folders 0755 | low | reading | suspected | |
| F48-25 | Operation | `internal/platform/http.go:92-95`, `session_http.go:125-136` | The session request key is random per process: behind a balancer without sticky routing a sign-in that returns to another process fails (closed) (L9) | low | reading | suspected | |
| F48-26 | Operation | `internal/load/report_write.go:131`, `internal/reconcile/report_write.go:55` | The CSV reports write the bundle's `SourceId` without a guard against spreadsheet formulas; the other columns are numbers, codes, fixed text and API names (L8) | low | reading | suspected | |
| F48-27 | Dependencies | `go.mod` (`go 1.25.0`) | The server is built with go1.25.0, whose standard library has 54 vulnerabilities the code reaches, among them HTTP/1 and HTTP/2 server crashes and memory exhaustion from a client request; all are fixed by go1.26.12 | medium | `govulncheck` v1.1.4 | fixed | `go.mod` names go1.26.12, which CI installs from it. `govulncheck` v1.11.0 on go1.26.12 afterwards: none in the standard library; the two in `golang.org/x/text` named under Dependencies remain |
| F48-28 | Cost | `internal/platform/http_bulk_upload.go` (`createWithUpload`) | One multipart create with many `job` parts makes a job for each and leaves all but the last open, so a single request, counted once against the API allowance, stores as many jobs as fit in its body (up to 101 MiB) | medium | `TestBulkHTTPMultipartOneJob` (red before the fix) | fixed | `fix(bulk)` after Task 11: a second `job` part answers 400 `API_ERROR` and the first job is aborted. The first job is aborted also when the client has gone (`TestBulkHTTPMultipartClientGone`). The answer is the candidate's own (assumed, G48-14). Review of #127: the abort deletes the stored upload in the same transaction and its own failure is the answer (`AbortCreate`; `TestBulkHTTPMultipartOneJob` checks the stored bytes), and a `job` part over 1 MiB is refused instead of its first 1 MiB being decoded (`TestBulkHTTPMultipartJobPartLimit`) |
| F48-29 | Authorization | `internal/soql/sharing_files.go` (`anyParent`) | A user with only Read on an object could edit and delete other users' tasks, events, notes and attachments on its records when the parent has no owner (a product) or is Public Read/Write (Plan 40, Plan 45) | high | `TestParentEditNeedsObjectEdit` (red before the fix) | fixed | `fix(records)` of Task 17: above Read, the parent's object Edit is required as well (D48-28) |
| F48-30 | Authorization | `internal/records/sharing_write.go` (`checkUpdate`) | A user with Edit on the parent could make themselves the owner of another user's task, event, note or attachment, and hide an event or note from that user with `IsPrivate` | high | `TestParentEditCannotTransfer` (red before the fix), `TestManagerTransfersActivity`, `TestFollowerTransferNoOwner` | fixed | `fix(records)` of Task 17: the transfer rule of owned records (D34-09) holds for them (D48-29) |
| F48-31 | Cost | `internal/soql/poly.go` | `SELECT Parent.Name FROM Note LIMIT 1` read every record of every possible parent object in the tenant, because the join condition could not reach the branches of the union | medium | `TestPolyParentUsesKey` (red before the fix) | fixed | `fix(records)` of Task 17: the join is lateral, so each branch looks the parent up by its key, and only the branch of the id's prefix runs |
| F48-32 | Authorization | `internal/records/activity.go` (`activityBefore`) | Linking a task or event to an opportunity, quote or contact the caller cannot see waited for that record's lock, which tells that it exists (as F48-14) | low | `TestActivityHiddenParentNotLocked` (red before the fix) | fixed | `fix(records)` of Task 17: access is checked before the lock, and again after it. Review of #127: a polymorphic parent (`WhoId`, `WhatId`, `ParentId`, `LinkedEntityId`, `FirstPublishLocationId`) whose object the caller has no Read on now answers like a hidden or missing record, before any parent lock or derived field, as the SOQL parent check does (`TestParentNeedsObjectRead`, red before the fix) |
| F48-33 | Cost | `internal/records/upsert.go` (`matchKey`) | An upsert of a task or event that names its parent locked the activity before the parent and could deadlock with a move of that parent; one of the two requests answered 500 | low | `TestTaskUpsertConcurrentOpportunityMove` (red before the fix), `TestTaskUpsertParentChanged`, `TestLockUpsertParentLateMatch` | fixed | `fix(records)` of Task 17: the parent is locked first; a match that changed in between answers 409 `UNABLE_TO_LOCK_ROW`. Review of #127: an upsert whose parent lookup is refused now ends with the update's own refusal before the activity row is locked, so access granted in between cannot bring back the parent-after-activity order of #102 (`TestUpsertActivityRefusalNoDeadlock`, red before the fix: 40P01) |
| F48-34 | Authorization | `internal/records/activity.go` (`deriveAccountID`) | `AccountId` of a task or event is copied from its opportunity, quote or contact. A user who may read it there but for whom field security hides `AccountId` on the parent learns the parent's account id from the activity (D40-07); hiding `AccountId` on the activity as well closes it | low | reading | suspected | |
| F48-35 | Cost | `internal/records/contact_delete_locks.go` (`lockContactOpportunities`), `activity_sync.go` (`lockRestoreActivityParents`, `restoredActivities`) | Deleting a contact, or restoring deleted tasks and events, makes one or two database round trips for each linked opportunity or parent, without a cap and with the locks already held; the 15 s request context bounds it | low | reading | suspected | |
| F48-36 | Output | `internal/demand/render.go` | The maintainer's `demand-tally` tool printed names from public issue bodies as they are, so an issue could add table rows, links or terminal control codes to its output | low | `TestMarkdownKeepsHostileNamesPlain` (red before the fix) | fixed | `fix(demand)` of Task 17: only the characters of codes and API names are printed, at most 100 |
| F48-37 | Cost | `internal/records/campaign_people.go` (Contact `PrepareDelete`), `contact_delete_locks.go` (`lockContactAccounts`) | A Contact delete locks the Accounts of its rows once, before the Contact lock; Opportunities are locked again after it, Accounts are not. A row pointing at the Contact and at another Account, committed while the delete waits for the Contact, has that Account's key rechecked after the Opportunity and Contact locks, and can deadlock with a delete of that Account; one of three overlapping requests answers 500 (#105, what remains of G40-19) | low | reading | suspected | |
| F48-38 | Operation | `internal/ciselect/rules.go`, `.github/workflows/platform.yml` (`select`) | A pull request that changes `cmd/ci-select` or `internal/ciselect` is selected by its own changed code, because neither path selects the full run; a change that selects too little skips acceptance and `gate` still passes. Maintainer review is the barrier, as for a change to the workflow itself (Plan 49) | low | reading | suspected | |
| F48-39 | Operation | `internal/ciselect/select.go` (`Select`), `ci/quarantine.txt` | A quarantined Go test is skipped in every package that has a test of that name, as the package of the entry is dropped; a quarantined Playwright title skips every title that contains it. More tests than the entry names go unrun in tier 1 (Plan 49) | low | reading | suspected | |
| F48-40 | Dependencies | `Dockerfile` (build stage) | The image was built with `golang:1.25-bookworm` while the archives use `go.mod`'s Go, which this branch raises to 1.26.12 for F48-27: the image would either stop at `go mod download` (with the image's `GOTOOLCHAIN=local`, assumed) or ship an older toolchain than the archives (Plan 49) | low | reading; the image is built by the release workflow only, not here (no network) | fixed | `build(docker)` of Task 17 and of the review of #127: the build stage uses `golang:1.26.12-bookworm`, pinned by digest like the distroless stage (the maintainer's review confirmed that the 1.25 image stops with `go.mod requires go >= 1.26.12` under `GOTOOLCHAIN=local`). `compat/clients/node/go.mod` stays at `go 1.25.0`: it holds no Go code and only keeps Go tooling out of vendored npm packages |
| F48-41 | Dependencies | `Dockerfile` (`web` and build stages) | The `node` and `golang` build images are not pinned by digest, and `npm ci` runs the packages' install scripts, which the archives and CI turn off with `--ignore-scripts`; a changed image or package could change the shipped bundle (Plan 49) | low | reading | suspected | |


## Decisions

The maintainer confirmed the claim on #38 on 2026-12-12 and asked the
contributor to work from the plan. The rows below are the plan's recommended
options; the maintainer's confirmation of each is asked for in the pull
request.

| Id | Decision | Plan item |
| --- | --- | --- |
| D48-01 | A contributor implements the whole plan; the maintainer reviews the verdicts of Tasks 2 to 4 | Decision 1 |
| D48-02 | Low and medium findings are recorded when found; critical and high only with their fix, or in a private advisory if the maintainer moves one there | Decision 2 |
| D48-03 | The severity scale above | Decision 3 |
| D48-04 | A request whose count fails answers `503 SERVER_UNAVAILABLE` | Decision 4 |
| D48-05 | The request counter has 16 rows per tenant and day, one picked at random, summed on read. D30-27 becomes "never decreases for requests sent one after another". The total is exact, but requests that overlap may not see each other, so once the allowance is enforced as many as overlap at the maximum can pass it together | Decision 5 |
| D48-06 | Requests made with the web app client's token are neither counted nor refused by the daily allowance; scripting with such a token is held by the per-user throttle only (G48-02) | Decision 6 |
| D48-07 | Throttle answers: 429 with `Retry-After`; `REQUEST_LIMIT_EXCEEDED` under `/services/`; `temporarily_unavailable` on the OAuth endpoints; the existing error page or object on authorize and the session routes; on SOAP a fault with `REQUEST_LIMIT_EXCEEDED` and `Retry-After`, with the status SOAP faults have (500), not 429 | Decision 7 |
| D48-08 | Throttle scope and defaults: by client address on the unauthenticated routes that check a credential or store a row, 300 per minute with a burst of 100; by user after authentication, 50 per second with a burst of 100; both on by default, `0` turns one off | Decision 8 |
| D48-09 | The client address is the connection's, unless it lies in a `--trusted-proxy` range; then the rightmost untrusted `X-Forwarded-For` entry, with or without a port (`198.51.100.1:5678`, `[2001:db8::1]:443`; review of #127). IPv6 is keyed by its /64 | Decision 9 |
| D48-10 | Throttles are per process; daily allowances are shared through the database (G48-03) | Decision 10 |
| D48-11 | `DailyBulkApiBatches` and `DailyBulkV2QueryJobs` are enforced at job creation; both maxima become tenant settings | Decision 11 |
| D48-12 | No cap on concurrent requests per tenant and no throttle on failed bearer-token or SOAP session lookups, unless the review shows a cheap request with a high cost (G48-04) | Decision 12 |
| D48-13 | Dependency checks in CI are the maintainer's to add; Task 3 runs them once by hand and records the output | Decision 13 |
| D48-14 | "Oldest schema" means the oldest layouts the code still accepts, each built with plain SQL; column order is not compared | Decision 14 |
| D48-15 | Size: 17 tasks | Decision 15 |
| D48-16 | `Principal.Client` marks the web app and is used for counting only; whether API Enabled uses it is lead L11 | Decision 16 |
| D48-17 | No org observation: none is authorized, and exhausting an org's allowance would stop its other clients | Task 1 |
| D48-18 | The daily allowance keeps its UTC day (D30-26) instead of the documented rolling 24 hours, and has no overshoot by design, only that of overlapping requests (D48-05): a rolling window needs per-request history, which the counter of D48-05 does not keep | Task 1 (C2, C2a) |
| D48-19 | A Bulk ingest row may have 131,072 characters in a field, 400,000 characters and 5,000 fields in all, and the header 32,000 characters. The numbers are documented (f3 and the Bulk API guide's page on preparing CSV files, both through a search summary on 2026-12-12; the pages were not opened again for this). That a larger row fails the whole job before any row runs, and the message, are assumed (G48-08) | Task 4 (F48-16) |
| D48-20 | The address throttle holds every pre-auth route except discovery, `authorize.css` and session start, so a new one is throttled unless someone decides otherwise. The session callback is held too, unlike Decision 8 of the plan first said: session start signs a cookie for anyone, and with it each callback costs a lookup. A trusted range must hold proxies only, and `/0` is refused. An `X-Forwarded-For` entry has to be an address, with or without a port (D48-09): anything else counts as malformed and the proxy's own address is used. Refusals log at most a burst of ten lines and then one per second, without address or user | Task 7 |
| D48-21 | `GET` authorize refuses a `state` over 2,048 characters with a redirect carrying `error=invalid_request` and the caller's `state`. The number is the candidate's own; what Salesforce accepts was not looked up (assumed, G48-09). A scope named twice is stored, and returned with the token, once | Task 4 (F48-07) |
| D48-22 | The user throttle asks right after authentication, before the scope check and not after it as the plan first said, so a token without the needed scope is held as well. A Composite Batch takes one token. One user has one bucket for REST, SOAP and `/id/`, whatever the client; the web app's own requests count (D48-06 exempts them from the daily allowance only) | Task 8 |
| D48-23 | A request counts on arrival, and a refused one stays counted, so `used` goes on past `max`. The count comes after authentication, the user throttle, the scope check and the API Enabled check, on REST and on both SOAP endpoints, so a user without API access is refused uncounted and can't use up the tenant's allowance (review of #127; `TestAPIDisabledNotCharged`). The refusal carries `Sforce-Limit-Info` (assumed); the text is the candidate's own. A web app request is not counted and carries no `Sforce-Limit-Info`; its `/limits` shows the tenant's count. SOAP answers with a fault: `REQUEST_LIMIT_EXCEEDED`, or `SERVER_UNAVAILABLE` when the count fails (assumed). A Composite Batch that cannot count its subrequests is refused as well, which settles lead L10 | Task 10 |
| D48-24 | The requests that `salescompel export` makes in-process are neither counted nor refused: the operator's way out must not depend on an allowance that the tenant's clients can use up, nor use up theirs | Task 10 |
| D48-25 | A valid Bulk job is refused with `403 REQUEST_LIMIT_EXCEEDED` when the 24 hours before now already hold the tenant's maximum: of query jobs for a query job, of batches for an ingest job. An invalid job keeps its own error, and a refused one is not counted. The status and code are assumed (C3a), the texts are the candidate's own. Jobs accepted before finish. Every client is held, the web app's too: D48-06 exempts it from the API allowance only. A create whose usage cannot be read answers `503 SERVER_UNAVAILABLE`, and so does `/limits`. `DailyBulkV2QueryFileStorageMB` is reported and not enforced | Task 11 |
| D48-26 | The web app shows a 429 as a localized message with the stated wait, and `REQUEST_LIMIT_EXCEEDED` without one as used-up daily allowance; neither signs the user out or shows a code. A throttled session token call waits as stated and is sent once more, unless the wait is over 60 seconds or the current token is still valid (then the renewal is tried later). Describe and layout reads also wait, up to 10 seconds, and are sent once more; no other call is repeated | Task 15 |
| D48-27 | The acceptance run checks the throttles twice. Two steps share one restarted `serve` with buckets of 3 and 1 requests, far fewer than the steps send, so only a hang could let every request through; the address step sends its requests through a trusted proxy and shows that a second address is still served. Every other `serve` process of the run starts with the run's own sign-in budget, `--auth-burst=10000`: all its clients sign in from 127.0.0.1, so the default burst of 100 could refuse them on a fast runner (review of #127); the rate and the user throttle keep their defaults. At the end, the output of every other `serve` process of the run must hold no `throttle:` line; that check belongs to the cleanup gate, because the browser gate uses the server last, and it fails when a run started its server but has no such process | Decision 8; the user throttle and the proxy flag are in addition to the plan |
| D48-28 | Editing, deleting or restoring a task, event, note or attachment through its parent needs object Edit on the parent, not only record access. The owner of a task or event keeps access without it. The owner of a non-private note or an attachment does not: on a parent they can only read, they can add one and not change it afterwards (assumed, G48-15) | Task 17 (F48-29) |
| D48-29 | A task, event, note or attachment changes owner only by its owner, a user above the owner, or Modify All, as D34-09 says for owned records, and only while that user can edit it. No official page that settles it for activities was found (assumed, G48-15) | Task 17 (F48-30) |

## Gaps

| Id | Gap | Next |
| --- | --- | --- |
| G48-01 | The release notes r1 were not read, and no page read says what Bulk job creation answers over the allowance (C3a) | Read them in a browser session or observe on an authorized org |
| G48-02 | Any user can obtain a web client token without the app, and requests with it escape the daily allowance (D48-06) | A marker the app alone can present |
| G48-03 | Throttles are per `serve` process; several processes multiply the rates (D48-10) | A shared throttle store |
| G48-04 | No concurrent-request cap per tenant (C4a) and no throttle on failed bearer-token or SOAP session lookups (D48-12) | Revisit if the review shows a high cost |
| G48-05 | The daily API allowance is a UTC day without a deliberate overshoot (requests that overlap at the maximum can pass it, D48-05); Salesforce documents a rolling 24 hours and a bounded overshoot for paid orgs (D48-18) | A windowed counter, if a client depends on the difference |
| G48-06 | `npm audit --omit=dev`, run 2026-12-12 outside the review environment: `web/` has 4 high advisories, all in `vue-i18n` 11.1.12 and its `@intlify` parts (GHSA-8rc2-428q-7ww3, GHSA-83rm-6c8r-g728, GHSA-786j-gfwp-vhm5, GHSA-9qc3-h48f-7h96); `web/src` uses no `escapeParameter`, `v-html` or `innerHTML`, so none is reachable as far as seen. `npm audit` names 11.4.29 as the fix, but every `vue-i18n` after 11.1.12 (checked 2026-12-13: 11.2.8 to 11.4.29) declares its types against `GenericComponentInstance`, which `vue` adds in 3.6; no `vue` 3.5 has it (to 3.5.47), and 3.6 was a release candidate, so `npm run build` fails and the web app stays on 11.1.12. `compat/clients/node/` has 49 (2 critical, 7 high, 40 moderate), nearly all below the pinned `@salesforce/cli` 2.156.0; that package is test tooling, and its pins stay, because they are the client versions the compatibility claims are tested against | Upgrade `vue` to a stable 3.6 and `vue-i18n` with it, in a change of its own; audit both in CI (D48-13). Rechecked 2026-12-15: the fixed releases 11.4.22 to 11.5.1 still need 3.6, and Vue 3.5.47 is the latest stable; the maintainer chose to wait for a stable 3.6 rather than turn on `skipLibCheck`. Rechecked 2026-12-22: Vue 3.6 is at 3.6.0-rc.20 and `vue-i18n` 11.5.3 still fails the type check on Vue 3.5.48, so the pin stays; `web/src` calls no `mergeLocaleMessage` either (GHSA-mp7h-j8pr-w35w). `vite` went to 7.3.8 (GHSA-p4f5-76q4-ffq7), and the lab's own copies of `cross-spawn`, `fast-uri`, `undici` and `websocket-driver` to fixed releases; the copies inside `@salesforce/cli` come from its shrinkwrap and stay with its pin |
| G48-07 | An upsert whose external ID matches only records the caller cannot read answers `DUPLICATE_VALUE` (D34-29, G34-10), so the caller learns that the key exists. For a unique field a plain create tells the same. Ambiguity is decided from the matches the caller can read (review of #127): one readable match is updated and two or more answer multiple-match with the readable IDs only, so a hidden match beside a readable one does not change the answer (assumed; `TestUpsertUpdatesReadableMatchBesideHidden`) | The reference behaviour is not documented: observe it on an authorized org |
| G48-08 | What Salesforce answers to a Bulk API 2.0 row over the limits of D48-19 was not observed: a failed row or a failed job, and the text | Upload one to an authorized org |
| G48-09 | The longest `state` Salesforce accepts was not looked up or observed, so a client with a longer one than D48-21 allows is refused here | Look it up, or observe it in an authorized org |
| G48-10 | Narrowed in Task 15: the first use of global search describes at most eight objects at once, and a throttled describe is sent once more (D48-26). Several tabs opened together can still pass the user burst of 100 and show the message | A higher `--user-rate`, if it happens |
| G48-11 | Nothing deletes the request counts of past days, and a tenant now gets up to 16 small rows a day instead of one (D48-05) | Delete old days, if the table ever matters |
| G48-12 | The batch allowance can be passed: a job uses its batches as its rows are processed, so one job accepted just under the maximum, or several open or running at once, can use far more than is left; and a closed job that waits or runs for more than 24 hours leaves the window, because only a change of state renews its time (D32-45). For both allowances the check and the insert take no lock, so creates that overlap at the maximum can all be accepted | Reserve batches at create, or a lock per tenant, if the overshoot matters |
| G48-13 | A deleted Bulk job stops counting (D32-45), so a client that deletes its finished or aborted jobs gets that part of the daily Bulk allowance back. Each create, abort and delete uses the API allowance, except with a web client token (G48-02), where only the user throttle holds it | Count from `sc_bulk.job_events`, if the allowance has to hold against a tenant's own users |
| G48-14 | What Salesforce answers to a multipart Bulk create with a second `job` part was not observed (F48-28) | Send one to an authorized org |
| G48-15 | Who may edit, delete or reassign an activity, note or attachment of another user, and whether the owner of a note needs Edit on its parent, was not observed (D48-28, D48-29) | Observe it in an authorized org |
| G48-16 | Anyone who knows a username can still keep that account locked (F48-01): ten wrong passwords lock it for 15 minutes, and the address throttle (D48-08) lets ten through from one address. An operator cannot see it happen (F48-23) | The maintainer accepts it, or decides a lockout that one source cannot hold (a Plan 26 contract change) |
| G48-17 | The address throttle keys IPv6 by its /64 (D48-09). A client that holds a /48 has 65,536 such keys, each with the full address budget, so the throttle slows that client far less than an IPv4 one. The user throttle and the account lockout hold as before (review of #127) | A second, coarser key (per /48) needs its own budget, which is a new default to decide: a later plan |

## Oldest layouts

Migration 1 (`adopt` in `internal/migration/v1.go`, with `legacy.Install`,
`EnsureCatalog` and `ValidateIdentity`) takes over a database without row
security that holds these tables and no others. The layouts of the known
catalog versions are:

| Part | Layouts |
| --- | --- |
| Base tables (all five) | No catalog row, with `accounts` and `contacts` empty; catalog version 1 (custom text columns of 255 characters, no canonical key); version 2 (80 characters); version 3 (80 characters and the canonical key) |
| Identity tables | None of the eight; all eight with `users` lacking `auth_version`; all eight complete |

`TestOldestSchemaUpgradeMatchesFresh` builds each of the 12 combinations with
plain SQL, puts rows of two tenants into it, runs every migration and compares
the schema and the catalog row with a fresh install. Result on 2026-12-12: no
difference, so the list of allowed differences is empty; every old value is
kept, except the catalog row, which migration 1 replaces. Values it cannot
carry over (over 80 characters, blank or colliding keys, records without a
catalog row) stop the upgrade without a change
(`TestOldestSchemaUpgradeRefusals`).

Migration 1 checks tables, columns and constraint definitions. It does not
check indexes, most constraint names, or extra views, functions and triggers,
so a database changed by hand in one of these can be accepted and stay unlike
a fresh install.

`TestOldestTenantMatchesNewTenant` compares a tenant of catalog version 1
without identity tables, taken through every migration and completed as
`serve` does at startup, with a tenant provisioned afterwards: every row that
either has in any table with a `tenant_id`, then the global describe and the
answer to a describe of every catalog object. Left out are tenant ids, each
row's own id, timestamps, the rows of the two seeded records and the legacy
token; ids that refer to other rows are compared by name. Result on
2026-12-12: no difference. The three share objects answer 404 in both, because
the default access is public. The old tenant has no users, so what migration 7
makes of old users is not part of this test. With a legacy administrator token
added, the old tenant's account and contact are read and a record is created,
updated and deleted.

## Acceptance steps

They run in GitHub Actions only, with the full acceptance of the finished
plan. Not run there yet.

| Step | What it shows |
| --- | --- |
| `limits/daily-allowance-jsforce` | A tenant with an allowance of 5 is refused with `REQUEST_LIMIT_EXCEEDED` through an unmodified JSforce connection, `limitInfo` shows the count, and another tenant is still served |
| `limits/auth-throttle` | Token requests of one client address get 429 with `Retry-After` once the burst is served; another address behind the same trusted proxy is served |
| `limits/user-throttle` | Requests one user sends at once get 429 with `Retry-After` and without `Sforce-Limit-Info`; another user of the tenant and a user of another tenant are served (`TestUserThrottle` shows that a refused request is not counted) |
| `limits/defaults-do-not-trip` | No client of the run was refused by a throttle with its default values; the address burst is the run's own (D48-27) |

## Operator guide

**Throttles (per `serve` process, D48-08, D48-10).** Five `serve` flags:

| Flag | Default | Meaning |
| --- | --- | --- |
| `--auth-rate` | `300` | Sign-in and token requests per minute from one client address; `0` turns the address throttle off |
| `--auth-burst` | `100` | Such requests one address may send at once |
| `--user-rate` | `50` | API requests per second of one user; `0` turns the user throttle off |
| `--user-burst` | `100` | API requests one user may send at once |
| `--trusted-proxy` | none | CIDR of a reverse proxy in front of `serve` (repeatable); its `X-Forwarded-For` then names the client (D48-09). The range must hold no clients |

A negative rate or burst, or a malformed CIDR, stops `serve` with an error.
The address throttle holds the routes that check a credential or store a row
before sign-in (D48-20); the user throttle holds every authenticated API
request, before the scope check (D48-22).

**Shared addresses.** Clients behind one NAT, or one office address, share an
address bucket; IPv6 clients share one per /64, and a client that holds a
larger IPv6 range has one bucket for each /64 in it (G48-17). Behind a reverse proxy
without `--trusted-proxy`, every client has the proxy's address and shares a
single bucket, which a few junk requests per second keep empty: sign-ins and
token refreshes of every tenant then answer 429. `serve` prints a warning at
start when it listens on loopback for a public URL without `--trusted-proxy`.
It can't see a proxy in front of another listen address (the image's
`--addr :8443`), so it also logs one line, once per process, when an address
outside `--trusted-proxy` sends `X-Forwarded-For` (review of #127); a client
may send that header too, so the line is a hint, and the header is never
believed. Raise `--auth-rate` and `--auth-burst` where many users sign in from
one address.

**Daily allowances (per tenant, shared through the database).** `salescompel org
set` reads `SALESCOMPEL_TENANT` and any of:

| Variable | Default | Counts |
| --- | --- | --- |
| `SALESCOMPEL_DAILY_API_REQUESTS` | 15,000 | API requests of a UTC day (D48-18, D48-23); not those of the web app (D48-06) or of `salescompel export` (D48-24) |
| `SALESCOMPEL_DAILY_BULK_BATCHES` | 15,000 | Bulk ingest batches of the 24 hours before a job is created (D48-25) |
| `SALESCOMPEL_DAILY_BULK_QUERY_JOBS` | 10,000 | Bulk query jobs of the 24 hours before a job is created (D48-25) |
| `SALESCOMPEL_DAILY_SINGLE_EMAILS` | 5,000 | Addresses (To, Cc and Bcc) of `emailSimple` sends of a UTC day (Plan 52); takes `default` too |

Each must be a positive integer below 2,147,483,648; a variable left unset
keeps the tenant's current value. The two Bulk variables also take `default`,
which removes the tenant's own value so that the default above holds again
(review of #127). The allowance is the tenant's, not a
user's: one user or integration that uses it up stops every other API client
of that tenant until the UTC day ends, as the limit it mirrors does. Raising
the value with `org set` lets the next request through.

**Upgrading.** The migration "token expiry indexes" builds three indexes on
the OAuth token tables inside its transaction. Sign-ins and token requests
wait while it runs: a moment on a small installation, longer where these
tables are large, so run `migrate up` in a quiet hour there (review of #127).

**What a refused client sees.** A throttle answers `429` with `Retry-After`
in whole seconds; the body is `REQUEST_LIMIT_EXCEEDED` under `/services/`,
`temporarily_unavailable` on the OAuth endpoints, the existing error page or
object on authorize and the session routes. A SOAP call gets a fault with
`REQUEST_LIMIT_EXCEEDED` and `Retry-After` under the status SOAP faults have,
500, not 429 (D48-07).
A used-up daily allowance answers `403` `REQUEST_LIMIT_EXCEEDED` (C1, D48-23);
a Bulk job over its allowance as well (D48-25). The web app shows either as a
message and keeps the user signed in (D48-26). The server log says
`throttle: auth` or `throttle: user`, without the address or the user.

**Several processes (D48-10, G48-03).** Each `serve` process has its own
buckets, so N processes behind a balancer let through N times the rates.
Divide the rates by the number of processes if the total matters. The daily
allowances are counted in the database and hold across processes.

**Rerunning the dependency checks (D48-13).** `govulncheck ./...` (v1.11.0 or
later, on the Go version `go.mod` names) in the repository root, and
`npm audit --omit=dev` in `web/` and `compat/clients/node/`. Compare the
result with the Dependencies area and F48-27 above.
