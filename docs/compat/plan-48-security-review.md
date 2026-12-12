# Plan 48 — Security review and hardening: sources, findings and decisions

Status: 2026-12-12, Task 1 (sources, record skeleton, OpenSpec change).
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
| C5 | A request over a throttle answers `429` with `Retry-After` in whole seconds | documented (status and header); the thresholds are the candidate's (D48-08) | s1, s2 |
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
- [ ] Injection (SQL assembly, `os/exec`, paths from request or archive data)
- [ ] Cost of one request (body, zip L7, XML, CSV L8, SOQL and SOSL, Composite and Graph fan-out, reports, loops bounded by input)
- [ ] Output and the web app (error text L4, headers L3, CSP, redirects, browser storage, logs L6)
- [ ] Operation (file modes, roles and grants, several processes L9)
- [ ] Dependencies (`govulncheck`, `npm audit`)
- [ ] Plans merged after the review (Task 17)

Area lines (Task 2, 2026-12-12, read at `acb33b9`; read-only, no test run):

- **Authentication.** Read the OAuth, session, SOAP session and token code of `internal/platform`. Tokens, codes and request ids carry 256 random bits and are stored as SHA-256 hashes; client secrets compare in constant time; passwords use argon2id with a 16-byte salt; PKCE (S256 only) is required for public clients; redirect URIs match exactly; codes are single use with family revocation on replay; JWT bearer is RS256 with at least 2048-bit keys, a validity of at most 5 minutes and `aud` equal to the public URL; the session routes require the public origin and a custom header, with `SameSite=Strict` cookies; every login failure gives the same answer. Leads: L1 is F48-03, L2 is F48-04, L5 is F48-01. No critical or high finding.
- **Tenant isolation.** Read every transaction start and pool statement outside tests, the workers (Bulk, metadata deploy, bin purge, search backfill), the caches and the RLS, grant and function DDL. Every transaction on tenant data sets the tenant locally before its first tenant statement; a missing setting fails closed (no row visible, inserts refused). Caches are keyed by tenant. The tables without RLS (`public.tenants`, `platform_catalog`, `schema_migrations`, the identity and OAuth tables) are global by design, unreachable by the records login except `tenants(id)`, and looked up by secret hash or with the tenant in the SQL. No critical or high finding.
- **Authorization parity.** Traced object, field and sharing checks on REST, SOQL and `queryMore`, SOSL, Composite, Graph, Batch, Tree, Collections, Bulk ingest and query (access resolved again on each worker run), SOAP partner, list views, reports, dashboards, recently viewed, files, the recycle bin and the lead conversion route. Reads go through the SOQL binder or `Tx.Read`, writes through `writeAccess` and the sharing checks; no HTTP path writes records outside `internal/records`. Dashboard component redaction and the sharing clause itself were not re-audited. No critical or high finding.
- **System permissions.** Metadata deploy and retrieve need Modify All Data and API Enabled; setup writes need Manage Users or Modify All Data; profiles and the organization are read-only over the API; org-wide defaults, sharing rules, layouts, connected apps, user administration, export and purge are CLI only. A Manage Users holder can grant themselves Modify All Data through a permission set (F48-10, as on Salesforce). L11 confirmed: `uiSessionKey` is set only in a test, so every web request needs API Enabled; this fails closed (F48-11). No critical or high finding.

## Findings register

| Id | Area | Place | What an attacker gains | Severity | Shown by | Status | Fix |
| --- | --- | --- | --- | --- | --- | --- | --- |
| F48-01 | Authentication | `internal/platform/oauth_store.go:238-258` | Anyone who knows a username can keep that account locked: ten wrong passwords through the authorize page of the public CLI client lock it for 15 minutes, again and again, and nothing limits attempts per source (L5) | medium | reading | suspected | |
| F48-02 | Authentication | `internal/platform/store.go:54`, `oauth_store.go:53-60` | Four process-wide password-hash slots: a flood of wrong logins makes real logins wait up to the request time bound | low | reading | suspected | |
| F48-03 | Authentication | `internal/platform/schema.sql` (`oauth_refresh_tokens`), `oauth_tokens.go:296-332` | Refresh tokens of public clients never expire, rotate or idle out; a stolen one works until revoked (L1; RFC 9700 §2.2.2) | low | reading | suspected | |
| F48-04 | Authentication | `internal/platform/oauth_tokens.go:91`, `store.go:63-105` | Provisioned `principals` tokens never expire, have no delete command, ignore token scope and survive deactivation of a user with the same id (L2) | low | reading | suspected | |
| F48-05 | Authentication | `internal/platform/oauth_store.go:212-239`, `oauth_tokens.go:368` | A user deactivated over REST can still be issued tokens, and introspect reports them active; every use is refused | low | reading | suspected | |
| F48-06 | Authentication | `internal/platform/oauth_store.go:223-266` | Login time differs between a known and an unknown username | low | reading | suspected | |
| F48-07 | Cost | `internal/platform/oauth_tokens.go:156-161`, `oauth_page.go:45-48` | Every token issue deletes expired access tokens and JWT ids across all tenants with no index on `expires_at`; every authorize `GET` stores a row with a `state` up to the header limit, without authentication | medium | reading | suspected | |
| F48-08 | Tenant isolation | `internal/platform/runtime.go:46`, `runtime_privileges.go:139` | The startup checks of ownership, schema `CREATE` and executable functions omit the schemas added after Plan 30 (`sc_sharing`, `sc_search`, `sc_ui`, `sc_bin`, `sc_bulk`, `sc_load`, `sc_files`), so a misconfigured database would not be refused | low | reading | suspected | |
| F48-09 | Authorization | `internal/bulk/validate.go:70`, `internal/platform/bulk_runtime.go:136` | Hard delete checks Modify All Data only when the job is created; a user who loses it before the worker runs still purges past the recycle bin | low | reading | suspected | |
| F48-10 | System permissions | `internal/records/setup_write.go:21` | A Manage Users holder can give themselves Modify All Data through a permission set (Salesforce treats Manage Users as administrator-level; D33-08, D33-21) | low | reading | suspected | |
| F48-11 | System permissions | `internal/platform/api_enabled.go` | The web-app exemption from API Enabled is never set outside a test, so a user without API Enabled cannot use the web app; its test covers a path production never runs (L11) | low | reading | suspected | |
| F48-12 | Authorization | `internal/records/blob_read.go:28`, `internal/platform/blob_routes.go:51` | An attachment download sends `ContentType` as the response type without checking field read access | low | reading | suspected | |
| F48-13 | Authorization | `internal/platform/http.go:355-371` | `/candidate/sobjects/{obj}/storedFields` lists every stored field's name, label and type without field access | low | reading | suspected | |
| F48-14 | Authorization | `internal/records/upsert.go:245`, `internal/platform/collections.go:76` | External-id upsert locks matching rows the caller cannot see, and `DUPLICATE_VALUE` against a create tells whether such a key exists | medium | reading | suspected | |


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
| D48-05 | The request counter has 16 rows per tenant and day, one picked at random, summed on read. D30-27 becomes "never decreases for requests sent one after another" | Decision 5 |
| D48-06 | Requests made with the web app client's token are neither counted nor refused by the daily allowance; scripting with such a token is held by the per-user throttle only (G48-02) | Decision 6 |
| D48-07 | Throttle answers: 429 with `Retry-After`; `REQUEST_LIMIT_EXCEEDED` under `/services/`; `temporarily_unavailable` on the OAuth endpoints; the existing error page or object on authorize and the session routes; a SOAP fault on SOAP | Decision 7 |
| D48-08 | Throttle scope and defaults: by client address on the unauthenticated routes that check a credential or store a row, 300 per minute with a burst of 100; by user after authentication, 50 per second with a burst of 100; both on by default, `0` turns one off | Decision 8 |
| D48-09 | The client address is the connection's, unless it lies in a `--trusted-proxy` range; then the rightmost untrusted `X-Forwarded-For` entry. IPv6 is keyed by its /64 | Decision 9 |
| D48-10 | Throttles are per process; daily allowances are shared through the database (G48-03) | Decision 10 |
| D48-11 | `DailyBulkApiBatches` and `DailyBulkV2QueryJobs` are enforced at job creation; both maxima become tenant settings | Decision 11 |
| D48-12 | No cap on concurrent requests per tenant and no throttle on failed bearer-token or SOAP session lookups, unless the review shows a cheap request with a high cost (G48-04) | Decision 12 |
| D48-13 | Dependency checks in CI are the maintainer's to add; Task 3 runs them once by hand and records the output | Decision 13 |
| D48-14 | "Oldest schema" means the oldest layouts the code still accepts, each built with plain SQL; column order is not compared | Decision 14 |
| D48-15 | Size: 17 tasks | Decision 15 |
| D48-16 | `Principal.Client` marks the web app and is used for counting only; whether API Enabled uses it is lead L11 | Decision 16 |
| D48-17 | No org observation: none is authorized, and exhausting an org's allowance would stop its other clients | Task 1 |
| D48-18 | The daily allowance keeps its UTC day (D30-26) instead of the documented rolling 24 hours, and has no overshoot: a rolling window needs per-request history, which the counter of D48-05 does not keep | Task 1 (C2, C2a) |

## Gaps

| Id | Gap | Next |
| --- | --- | --- |
| G48-01 | The release notes r1 were not read, and no page read says what Bulk job creation answers over the allowance (C3a) | Read them in a browser session or observe on an authorized org |
| G48-02 | Any user can obtain a web client token without the app, and requests with it escape the daily allowance (D48-06) | A marker the app alone can present |
| G48-03 | Throttles are per `serve` process; several processes multiply the rates (D48-10) | A shared throttle store |
| G48-04 | No concurrent-request cap per tenant (C4a) and no throttle on failed bearer-token or SOAP session lookups (D48-12) | Revisit if the review shows a high cost |
| G48-05 | The daily API allowance is a UTC day without overshoot; Salesforce documents a rolling 24 hours and a bounded overshoot for paid orgs (D48-18) | A windowed counter, if a client depends on the difference |

## Operator guide

Filled in Task 17.
