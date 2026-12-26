# Plan 104 — Named and External Credentials and HTTP callouts: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit.

**Goal:**
- **Credentials as metadata.** Named Credentials (current and legacy) and External Credentials deploy, retrieve and delete through the Metadata API and are managed in Setup. Remote Site Settings deploy and retrieve, stored but not enforced.
- **Secrets.** Stored with AES-256-GCM under an operator key, never retrieved, returned, logged or shown again. Legacy passwords stored in plain text before this plan are converted once.
- **Access.** A user's callout uses a named principal only when a permission set or the profile grants it.
- **Callout runtime.** One package that builds the request from a credential, adds headers and authorization, and calls out under an address rule and limits.

**Architecture:**
- **`internal/credkeys`** (new): the key list, AES-256-GCM sealing with additional data, no database.
- **`internal/credentials`** (new): the model of both types, parsing and refusals of their metadata, the tables, the secret store reached through the identity login, principal access, the conversion of stored rows and key rotation.
- **`internal/metadeploy`**: appliers for `ExternalCredential` and `NamedCredential`, modelled on `AssignmentRules` (`assignment_rules.go`); retrieve generated from the tables merged with a stripped remainder (`generate.go`); the permission set entries in `generate_permissions.go`.
- **`internal/formula`**: a `$Credential` global, a Blob type, `BLOB` and `BASE64ENCODE`.
- **`internal/callout`** (new): address policy, guarded dialer and transport, URL building, headers, authorization (Basic, legacy password, OAuth client credentials with a token cache) and limits.
- **`internal/platform`**: Setup endpoints under `candidate/`, the identity transaction helper, the privilege matrix. **Web:** one Setup page with two tabs.
- **Flow HTTP Callout:** not planned yet. It waits for the maintainer's answer on #200 (spec, "Flow HTTP Callout").

**Tech Stack:** Go (`go.mod`), PostgreSQL 17, pgx v5, Vue 3 + TypeScript (`web/`), the Node acceptance client, the Python probe. No new dependency: `crypto/aes`, `crypto/cipher`, `net`, `net/http` and `net/netip` from the standard library.

**Spec:** [2026-12-24-plan-104-named-credentials-callouts-design.md](../specs/2026-12-24-plan-104-named-credentials-callouts-design.md) (it wins where this plan is less precise) ·
**Record:** `docs/compat/plan-104-named-credentials-callouts.md` (Task 1) ·
**Brief:** [plan-104-named-credentials-callouts.md](../../paths/plan-104-named-credentials-callouts.md) ·
**Issue:** [#200](https://github.com/occupysaas/salescompel/issues/200) · **Builds on:** Plan 35 (metadata subset), Plan 33 (permission sets), Plan 26 (identity login), Plan 60/64 (formula engine), Plan 76 (table-backed metadata type).

## Sources (no authorized org)

Nothing here is `observed`. The spec's "Sources" names the pages, read on 2026-12-24 (API 69.0 preview). Task 1 writes each fact into the record with URL, date and mark. Where the spec marks a choice *(assumed)*, it stays `assumed` in the record and is listed under "What an observation should check".

## What the code does today

| Area | Where | Today |
|---|---|---|
| Deploy of the three types | `metadeploy/validate.go:90-94`, `stored.go:32-39` | `StoredApplier`: raw bytes in `sc_setup.metadata_components`. The generic remainder (`validate.go:150-155`) needs a registered applier, so today it holds none; registering one (Task 7) would write the raw file there unless excluded |
| Retrieve | `generate.go:39`, `retrieve.go:79` | stored bytes, byte for byte, so a legacy `<password>` comes back |
| Export | `platform/export.go:65` → `extract/metadata.go:67` | through retrieve, so the same bytes |
| Retrieve zips | `sc_setup.metadata_jobs.zip`, written `retrieve.go:72` | kept after the job; deploy zips are cleared (`worker.go:161,170,198`) |
| Delete | `destructive.go:28` switch, fallback `:170-182` | deletes the component row |
| Deploy order | `engine.go:128` `ranks` | the three types are unranked (18) |
| Dry run | `dryrun/rules.go:187` | `NamedCredential`, `RemoteSiteSetting`: `integration-not-run`; `ExternalCredential`: fallback `type-not-reviewed` |
| Permission set entries | `mdapi/tree.go:55` `permissionIdentities` | `externalCredentialPrincipalAccesses` unknown: kept in the remainder, merged by `fullName` or position |
| Runtime access | `policy/load.go:35-48`, `loadSets :89` | assignments, object and field permissions and system permission columns; no setup-entity grants |
| Privileges | `platform/runtime_privileges.go:12` | identity gets `sc_setup.users` columns only in `sc_setup`; records reads no secret |
| Processes | `platform/runtime.go:77` (`OpenRuntime`, logins differ `:93`); `scheduler_worker.go:17` (records login only); `cmd/salescompel/metadata.go:12` (owner); `import load` deploys in process through `platform/load.go:112-114` (`RunOnceDeploy`, owner), beside a possibly running worker; `import.go:80` is the read-only dry run | `metadeploy.Engine` is built with only `Pool` at `metadata_worker.go:9`, `load.go:112`, `export.go:121`, `dry_run.go:127` |
| Formula | `formula/types.go:10-20`, `globals.go`, `funcs.go:19`, `eval.go:33` | no Blob type, no `$Credential`; evaluation compiles to SQL and binds values in PostgreSQL (no Go evaluator) |
| Outbound HTTP | `internal/oidc/http.go` | `http.DefaultTransport`, no address check: not reused |

## Decisions made while planning

The spec's decisions hold (secrets, addresses, credential kinds: the Director, 2026-12-24). These settle what it leaves to the builder; the record holds each as a D104 row.

- **D104-01 Packages.** `internal/credkeys` (keys, sealing), `internal/credentials` (model, tables, secrets, access, conversion, rotation), `internal/callout` (runtime). `internal/platform` only wires endpoints and pools.
- **D104-02 Tables** (all `sc_setup`, PK `(tenant_id, id)`, ids as the other setup tables make them):
  - `named_credentials`: `name` (unique per tenant, case-insensitive), `label`, `description`, `kind` (`SecuredEndpoint`|`Legacy`), `callout_status`, `generate_authorization_header`, `allow_merge_fields_in_header`, `allow_merge_fields_in_body`, `url`, `external_credential_id` (FK, `ON DELETE RESTRICT`), legacy `principal_type`, `protocol`, `username`; `namespaces` jsonb (the two stored-only parameters); `revision bigint`.
  - `named_credential_headers`: `(tenant_id, credential_id, name)`, `value` (formula text), `sequence_number`. FK cascade.
  - `external_credentials`: `name`, `label`, `description`, `protocol`, `revision`.
  - `external_credential_parameters`: `credential_id`, `type` (`AuthHeader`|`AuthParameter`|`AuthProtocolVariant`|`AuthProviderUrl`|`AdditionalRefreshStatusCode`), `name`, `value`, `sequence_number`. FK cascade.
  - `external_credential_principals`: `id`, `credential_id`, `name`, `sequence_number`, `permission_set_name` (text, resolved when checked). FK cascade. Unique `(tenant_id, credential_id, lower(name))`.
  - `external_credential_principal_access`: `(tenant_id, principal_id, permission_set_id)`; FK cascade to the principal and to `permission_sets`. A profile's grant is stored on the profile's own permission set, as object permissions are.
  - `credential_secrets`: `id`, `named_credential_id` or `principal_id` (CHECK exactly one; composite FKs `(tenant_id, …)`, `ON DELETE CASCADE`), `name`, `key_id`, `nonce bytea` (12), `ciphertext bytea`, `changed_by`, `changed_at`. Unique per owner and lower(`name`).
- **D104-03 Revision.** Each credential row has `revision`, bumped by every change to it, its parameters, principals or secrets. The token cache key includes it and the `(id, changed_at)` of every secret row read in the identity transaction, so a token fetched between a Setup save's two transactions is never reused after the secret changes. Setup and deploy writes also bump `sc_setup.revisions` (`internal/records/setup_write.go:136` shows how).
- **D104-04 Additional data** for a secret: `"salescompel-credential-v1\x00" + tenant_id + "\x00" + owner kind (`nc`|`pr`) + "\x00" + owner row id + "\x00" + name with A-Z lower-cased`; ASCII only, as the indexes on `lower(name COLLATE "C")`, so two names they keep apart never share additional data. Sealed format in the row: key id column, 12-byte nonce, ciphertext with tag.
- **D104-05 Key variables.** `SALESCOMPEL_CREDENTIAL_KEYS`, or `SALESCOMPEL_CREDENTIAL_KEYS_FILE`; both set is a start-up error. Parsing as in the spec ("Secrets", Key). Absent: no ring; every seal and open returns `ErrNoKey`, whose message names the variable. `credkeys.FromEnv()` is called once at the start of `serve`, `metadata`, `import load` (`cmd/salescompel/import_load.go:84` `loadEntry`, passed on through `platform.LoadOptions`) and the rotation command; a malformed list stops the command. `export` only retrieves, never seals or opens, and doesn't read it. The ring is a field of `metadeploy.Engine` (`Keys`, nil means `ErrNoKey`), set by the worker and `import load`, and of `platform.Store`. Validation parses and checks without the ring; only the apply step seals, so a dry run (`dry_run.go:127`, `Keys` nil) classifies a legacy bundle with `<password>` the same as a deploy would.
- **D104-06 Callout variables.** `SALESCOMPEL_CALLOUT_ALLOW` (hosts and CIDRs, comma-separated; a bad entry stops `serve`). Limits are constants of `internal/callout` with the spec's values; tests lower them through a `Limits` field. A callout beyond the 20 running in a tenant fails at once with `limit`; it does not wait.
- **D104-07 Identity helper.** `(*Store).identityWithin(ctx, tenant, fn func(pgx.Tx) error)` uses `s.auth` only (never `authPool()`, which falls back to the records pool) and returns an error when it is nil; it sets `salescompel.tenant_id` as `Engine.scoped` does (`metadeploy/worker.go:50`); every query in `credentials/secrets.go` also filters on `tenant_id`. Owner processes (metadata worker, import, rotation) use the same functions on their own scoped transaction.
- **D104-08 Principal access entries.** `permissionIdentities["externalCredentialPrincipalAccesses"] = "externalCredentialPrincipal"`. On deploy an entry with `enabled` true writes an access row; `enabled` false deletes it. An entry whose External Credential exists here but whose principal doesn't, once the bundle's credentials are applied, fails its permission set or profile component (credentials rank first, so one bundle can hold both). An entry whose External Credential is absent here (refused, or never deployed, e.g. `PerUser` or `AwsSv4` from a real org) is dropped with a warning message on the component and a dry-run item `credential-part-unsupported`; the rest of the component applies. Entries are never kept in the remainder. Task 10 converts permission set **and** profile remainders: matching entries become rows, others are dropped with one log warning per tenant naming the permission set and entry. Retrieve generates entries for principals in scope from the table and prunes them from the remainder, as `generate_permissions.go:85+` does for object permissions.
- **D104-09 Deploy-time refusals** are component failures with problem text that names the element (`Unsupported namedCredentialType: PrivateEndpoint`). A refused component writes nothing.
- **D104-10 Errors from the runtime** are `callout.Error{Credential, Method, Status, Kind}`; `Kind` is one of a closed set (`address`, `timeout`, `size`, `limit`, `access`, `config`, `token`, `transport`). `Error()` never holds a query, header, body, address literal of a refused target beyond its category, or token response.
- **D104-11 Dry run.** A `NamedCredential` or `ExternalCredential` with a part this plan refuses: `Unsupported`, `Blocker`, new code `credential-part-unsupported`. An accepted one that has a principal or a protocol whose secrets must be entered in Setup (`Basic`, `Custom` with principal parameters, `Oauth`; a legacy `Password` credential deployed without `<password>`): `Supported`, `Warning`, new code `credential-secrets-needed`. Any other accepted one gets the plain applied item. `dryrun/metadata.go:206-211` gives every applied component the generic `Supported`/`Info` item before rules are read, so `classify` special-cases these two types, as it does `EmailTemplate`. `RemoteSiteSetting`: `StoredNotEnforced`, `Warning`, `config-stored`. Both new codes go into `dryrun/codes.go` `Codes`.
- **D104-12 Header formulas** run in a pure-Go evaluator, never in SQL, so a decrypted value is never a bind parameter. It knows text literals, `&`, `$Credential` merge fields, `BLOB` and `BASE64ENCODE`; anything else in a header formula is refused on deploy and in Setup (gap). `BLOB` and `BASE64ENCODE` live only in this evaluator, not in the shared table of `funcs.go`, so field, validation and flow formulas still refuse them. A header value is literal text with `{!…}` merge formulas in it, each holding one such expression; text without `{!` is literal *(assumed: the documented examples use this form)*. The legacy `{!$Credential.Username}` and `{!$Credential.Password}` substitutions use the same lexer (`params.go` `mergeToken`).
- **D104-13 Protocol change in Setup** clears the principals' secrets, as a deploy does; the editor asks for confirmation first.

## Decisions needed

- **The flow HTTP Callout action** (asked on #200, comment 8045017128, 2026-12-24). No answer yet on 2026-12-25, so the branch goes to review without it (G104-15); its tasks are written after the answer, for a later pull request.

## Gaps (details in the record)

Each item of the spec's "Not in this plan", plus: Salesforce's message for a missing principal; the system permissions "Customize Application", "Manage Named Credentials" and "View Setup and Configuration"; `UserExternalCredential`; the Setup editor for Remote Site Settings; and the callout unit (with the flow part).

## Global Constraints

- Clean room (`CLEAN_ROOM.md`): public documentation only, in our own words. No claim is `observed`.
- **No secret anywhere but `credential_secrets`**, sealed. The one exception is the zip of a queued or running deploy, which holds what the admin sent until the job ends and clears it (`worker.go:161,170,198`). Not in a component, remainder, digest, job result or message, retrieve or export zip, API answer, describe, SOQL, history, log line, error or test output (tests compare against a known marker string and print only whether it was found).
- Credential tables are written in the tenant's transaction with RLS in force: by the metadata worker (owner, scoped), by Setup (records login, inside `s.within`, ModifyAllData checked), and the secrets only through the identity login or an owner's scoped transaction.
- The records login never gets a grant on `credential_secrets`; the identity login gets exactly SELECT, INSERT, UPDATE, DELETE on it and nothing else new.
- No source file over 500 lines (`sh scripts/check-file-size.sh`). Sizes on 2026-12-24: `internal/migration/migrate.go` 497 (Task 2 moves first), `internal/platform/http.go` 491 (must not grow; routes go into `http_setup_routes.go`, 29), `compat/clients/node/test/candidate-openapi-inventory.ts` 498 (entries go into a new `candidate-openapi-inventory-plan104.ts`, imported by `-setup.ts`). A task that would take a file past 480 lines makes a move-only commit first.
- No test compares elapsed time to a limit (`AGENTS.md`, "Timing in tests"). The callout runtime takes its clock, resolver, dialer and roots as fields; timeouts in tests are reached by an injected deadline or a listener that never answers, with the test's own deadline in seconds.
- New endpoints go into `api/candidate-openapi.yaml` with `x-source: docs/compat/plan-104-named-credentials-callouts.md`. UI text goes into `locales/messages/{en_US,de,fr,iw,pt_BR}.json`. Web work follows `docs/ui-ux.md`.
- Database tests need `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and `TEST_IDENTITY_URL` on a throwaway PostgreSQL 17. A test skipped for want of them did not pass.
- **Checks before every commit** ("the checks" below):
  - Go: `gofmt -l .` prints nothing, `go vet ./...`, the task's tests with `-count=1`, `sh scripts/check-file-size.sh`.
  - `web/`: `npm test`, `npm run build`. `compat/clients/node/`: `npm run typecheck`, `npm run format:check`, the task's tests.
  - After each commit `scripts/check-dco.sh upstream/main HEAD`; from Task 3 on also `scripts/check-migrations.sh upstream/main HEAD`.
  - Before the push `npm --prefix compat/clients/node run check`. Full acceptance and Playwright run in Actions.
- Tasks 3 to 14 get an independent review of the final diff before the commit: they touch the migration, the privilege matrix, permissions, metadata deploy, secrets or the way out to the network.
- Every commit is made with `git commit -s`.

## Security analysis and Review Focus

A reviewer tries each attack and names the test that stops it. The spec's "Security review" table is the list of threats; these are the tests.

1. **SSRF through the target.** `TestAddressPolicy` (every IANA special-purpose range, v4 and v6, IPv4-mapped, 6to4, Teredo, NAT64, IPv4-compatible; Azure's host address 168.63.129.16, D104-45), `TestDialerChecksDialedAddress` (a resolver whose second answer is 127.0.0.1; a name with a public and a private address), `TestPortsAndSchemes`, `TestAllowlistExact` (`a.example.com` does not open `b.a.example.com`, a trailing dot, case), `TestNoRedirects`, `TestProxyIgnored` (`HTTP_PROXY` and `HTTPS_PROXY` set, a proxy listener that records any hit).
2. **SSRF through the token endpoint.** `TestTokenURLPrivateRefused`, `TestTokenResponseCapped`.
3. **Moving the call to another host.** `TestCalloutURL`: `callout:X@evil`, `callout:X//evil`, `callout:X/../`, `%2F`, `%40`, a backslash, a userinfo in the result, a port change.
4. **A secret leaks.** `TestSecretNeverStored` (deploy with a marker password, then search `metadata_components`, `metadata_remainders`, `metadata_jobs` result and zip, the retrieve zip, an export, every new endpoint, describe and SOQL of every object, captured logs), `TestRetrieveStripsStoredPassword`, `TestErrorsHideSecrets`.
5. **A database copy.** `TestSecretsTableHoldsNoPlaintext`, `TestWrongKeyFails`.
6. **A moved ciphertext.** `TestSealBindsOwner`: swapped rows, another tenant, a credential recreated under the same name.
7. **Rotation loses a write.** `TestRotateKeepsConcurrentWrite`.
8. **Another organization's credential or token.** `TestCredentialIsolation` (every new table, records and identity logins), `TestTokenCacheKeyedByTenant` (two tenants, same names, different secrets).
9. **A user without access.** `TestPrincipalAccess`: permission set named by the principal assigned or not; access entry on a permission set, on the profile, `enabled` false; deleted permission set; lowest sequence first.
10. **Header injection.** `TestHeaderRefusals` and `TestFormulaHeaderRefusals`: CR, LF, NUL in names and values from formulas, from callers and from `$Credential` values; `Host`, `Content-Length`, `Transfer-Encoding`, `Connection`, `TE`, `Upgrade`, `Proxy-Authorization`; a second `Authorization` while generation is on.
11. **A slow or large endpoint.** `TestCalloutDeadline` (a listener that trickles one byte per read), `TestResponseTooLarge` (also gzip that expands past the cap), `TestHeaderTooLarge`, `TestCountAndTotalBudget`, `TestConcurrencyPerTenant`.
12. **Privileges.** `TestCredentialSecretPrivileges`: the records login can't select `credential_secrets`; the identity login can and sees only its tenant; `runtimeTablesSafe` refuses an extra grant on it to either group, an identity grant on any other new table, and `credential_secrets` with RLS off, FORCE off or a changed policy.
13. **A revoked secret keeps working.** `TestTokenCacheAfterSecretChange`: a seam between the Setup save's two transactions runs a callout; after the secret write the next callout fetches a new token.
14. **Two converters.** `TestConvertCredentialsConcurrent`: the worker and `import load` convert one tenant at once; a per-tenant `pg_advisory_xact_lock` in the conversion transaction makes the result equal to one run.

---

### Task 1: Record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-104-named-credentials-callouts.md`, `openspec/changes/plan-104-named-credentials-callouts/{proposal.md,tasks.md,specs/named-credentials/spec.md,specs/callouts/spec.md}`

- [ ] **Step 1:** Write each fact from the public sources into the record: URL, date read, mark (`documented` or `assumed`). Start from the spec's "Sources".
- [ ] **Step 2:** Check the release notes since API 66.0 for Named Credential, External Credential, callout limit and Remote Site Setting changes; note what changes a decision.
- [ ] **Step 3:** Record D104-01…13 and the spec's decisions as rows with marks, the gaps as G104 rows, and "What an observation should check" (element names of principal access, which legacy fields a retrieve returns, the missing-principal message, redirect handling, `AuthProtocolVariant` values in metadata).
- [ ] **Step 4:** The OpenSpec change in the shape of Plan 80's. Check that every `D104-` and `G104-` number used in the plan, the change and the record exists in the record. The checks. Commit `docs(plan-104): record, decisions and OpenSpec change`.

### Task 2: Make room in migrate.go (move only)

**Files:** Create `internal/migration/migrate_run.go`; Modify `internal/migration/migrate.go`.

`manifest()` stays in `migrate.go`, where `CONTRIBUTING.md:231` and `scripts/check-migrations.sh:36` point.

- [ ] **Step 1:** Move the code after `manifest()` (`history`, `up`, `sqlChange`, `Quote` and the rest, `migrate.go:335-497`) into `migrate_run.go` without change. `git diff --color-moved` shows only moved lines.
- [ ] **Step 2:** `go test -p 2 ./internal/migration -count=1`; the checks. Commit `migration: move the runner helpers out of migrate.go`.

### Task 3: Tables, privileges and the identity helper

**Files:**
- Create: `internal/migration/migrations/00NN_credentials.sql` (`NN`: next free number now, renumbered at merge), `internal/migration/credentials_test.go`, `internal/platform/credential_privileges_test.go`, `internal/platform/identity_tx.go`
- Modify: `internal/migration/migrate.go` (manifest entry), `internal/platform/runtime_privileges.go`, `internal/platform/roles_test.go`, `internal/migration/users_permissions_test.go:280` (`TestSetupTablesForceRLS` lists the setup tables), `compat/schemafixture/main.go` (new tables in `tenant-counts`)

**Behaviour:** D104-02, D104-07. RLS, owner and grants as `0048_territories.sql:133-137`. The six non-secret tables go into `setupTables` (records: SELECT, INSERT, UPDATE, DELETE). `credential_secrets`: no records grant; identity SELECT, INSERT, UPDATE, DELETE. One new branch in `runtimeTablesSafe` for that table, which requires RLS, force and the `tenant_isolation` policy; no other identity grant in `sc_setup` beyond today's `users` columns.

- [ ] **Step 1:** Failing tests:
  - `TestCredentialsUpgrade`: an existing tenant gains the tables and ends equal to a new one (no rows in either).
  - `TestCredentialIsolation`: for each new table tenant B reads 0 rows of tenant A, and an insert for A in B's scope fails with `42501`; for `credential_secrets` on the identity login.
  - `TestCredentialSecretPrivileges` (Review Focus 12), including a records-role delete of a principal that removes its secret through the cascade while the records role still can't select the table.
  - `TestSecretOwnerCheck`: neither or both owner columns fail with `23514`; an owner of another tenant fails with `23503`.
  - `TestIdentityWithinScopes`: the helper sets the tenant and a query without it sees nothing; on a store from `OpenSchedulerWorker` (no identity pool) it returns an error.
- [ ] **Step 2:** Run them. Expected: FAIL. **Step 3:** Implement. **Step 4:** Run `internal/migration` and the `internal/platform` tests `-run 'Credential|Roles|Runtime|Identity'`. The FK cascade from a records-role delete runs as the table owner (RI triggers), so the records role needs no grant on `credential_secrets`; `TestCredentialSecretPrivileges` shows it. The checks; `risk-reviewer` on the staged diff (migration, `runtime_privileges.go`). Commit `migration: credential tables and the secrets table for the identity login`.

### Task 4: Keys and sealing

**Files:** Create `internal/credkeys/{keys.go,seal.go,keys_test.go,seal_test.go}`.

**Behaviour:** D104-04, D104-05; spec "Secrets", Key and Encryption.

- [ ] **Step 1:** Failing tests, no database, `t.Parallel()`:
  - `TestParseKeys`: one and several keys; first encrypts; bad id characters, id of 33, duplicate id, key of 31 and 33 bytes, URL-safe base64, empty entries, both variables set, file and variable; each error names the variable and never holds the value (checked with a marker key).
  - `TestSealRoundTrip`, `TestWrongKeyFails`, `TestSealBindsOwner` (Review Focus 6, pure part), `TestFreshNonce` (two seals of one value differ), `TestOpenOldKey` (sealed with the second key of the list).
  - `TestNoKey`: seal and open return `ErrNoKey`.
  - `TestFromEnv`: both variables set, an unreadable file, a malformed list: errors name the variable and hold no key text.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** The checks; `risk-reviewer`. Commit `credkeys: operator keys and AES-256-GCM sealing`.

### Task 5: Formula additions for headers

**Files:** Create `internal/formula/{credential.go,header_eval.go,credential_test.go}`; Modify `types.go` (a `TBlob`), `globals.go` (root `credential`, refused outside header formulas), `check.go:152-159`. `funcs.go` is not changed (D104-12).

**Behaviour:** spec "Callout runtime" 3; D104-12. `CheckHeader(expr)` parses with the existing parser and accepts only text literals, `&`, `$Credential.<ExternalCredential>.<Name>`, `BLOB(text)` and `BASE64ENCODE(blob)`; the result must be text. `EvalHeader(checked, values map[string]string) (string, error)` evaluates in Go and takes no `Querier`, transaction or pool. A Blob can't be stored, compared or returned from a field formula; `$Credential` is refused outside header formulas.

- [ ] **Step 1:** Failing tests, no database: `BASE64ENCODE(BLOB($Credential.X.User & ':' & $Credential.X.Pass))`; a missing name gives an empty text; `$Credential` in a field formula is refused; a Blob field formula is refused; `IF`, `HMAC` and an unknown function in a header formula are refused with the unsupported-function error; a field formula with `BASE64ENCODE` still gives the unsupported-function error; the header forms `{!$Credential.X.Token}`, `Bearer {!$Credential.X.Token}`, plain text, and an unclosed `{!` (refused); legacy `{!$Credential.Username}`; `EvalHeader`'s signature has no database parameter (compile-time).
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** All `internal/formula` tests (`env -u TZ`, with the database, to show field formulas are unchanged); the checks. Commit `formula: $Credential, Blob, BLOB and BASE64ENCODE for credential headers`.

### Task 6: Parse and refuse credential metadata

**Files:** Create `internal/credentials/{model.go,parse.go,parse_test.go}`.

**Behaviour:** spec "Metadata", NamedCredential and ExternalCredential; D104-09. `Parse(node)` returns the model, the secrets found (legacy `password` only) and the stripped node, or refusals. The stripped node is what may be stored as remainder: the known elements are removed, unknown ones kept, `password` never.

- [ ] **Step 1:** Failing tests, no database, a table of bundles: every accepted form of each type; each refused type, protocol, parameter type, `PerUser`, `oauth*`/`jwt*`/`aws*`/certificate fields, a `Url` with a query, two `Url`s, `Oauth` without variant or token URL, `AuthHeader` outside `Custom`, a header formula refused by `CheckHeader`; the stripped node never holds `password`; defaults of `calloutStatus` and the three flags.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** The checks; independent review. Commit `credentials: parse Named and External Credential metadata`.

### Task 7: Deploy and delete the two types

**Files:**
- Create: `internal/credentials/{store.go,secrets.go,store_test.go}`, `internal/metadeploy/{credentials.go,credentials_test.go}`
- Modify: `internal/metadeploy/engine.go` (`init` registration; `Keys` field; the credential applier's step takes `pg_advisory_xact_lock(35104, hashtext(tenant))`, the conversion's lock (Task 10); `ranks`: after `Layout`, `ExternalCredential` then `NamedCredential`, both before `PermissionSet`, with no other type's relative order changed), `validate.go:150-155` (both types excluded from the generic remainder), `validate.go:163-175` (in a destructive manifest `NamedCredential` deletes come before `ExternalCredential` deletes, as `WorkflowRule` is sorted), `destructive.go:28` (own delete), `apply.go` only if the applier needs a hook; `internal/platform/{metadata_worker.go,load.go}` (pass the ring), `internal/load` (`Options` gains the ring), `cmd/salescompel/{metadata.go,import_load.go}` (`credkeys.FromEnv()` at start)

**Behaviour:** spec "Each type has its own tables and appliers", "Redeploy", "Deploy order"; D104-02, D104-03. The worker seals a legacy password with the ring from `SALESCOMPEL_CREDENTIAL_KEYS`; without a ring a bundle carrying a password is refused with the variable's name. A redeploy without `password` keeps the secret. A dropped principal loses its secrets and access; a changed protocol clears secrets and adds a warning message. Deleting an External Credential named by a Named Credential is refused, unless that Named Credential is deleted in the same manifest.

- [ ] **Step 1:** Failing tests, few requests on one tenant: a bundle with all three types and a permission set deploys in one go; the existing order tests unchanged; each redeploy rule; delete of each type, the refused delete and a manifest deleting both; a refused part writes nothing; a dry run with no key classifies a legacy bundle with `<password>` as a deploy with a key would; an access entry for an absent External Credential is dropped with a warning while the rest of the permission set applies; `TestSecretNeverStored` for components, remainders and the job (the retrieve part joins in Task 8), including a check that no `metadata_remainders` row of these types holds `<password>`; each command refuses to start with a malformed key list, without echoing it.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** `internal/metadeploy` and `internal/credentials` tests; the checks; `risk-reviewer`. Commit `metadeploy: deploy and delete Named and External Credentials into their tables`.

### Task 8: Retrieve, export and dry run

**Files:** Create `internal/metadeploy/credentials_retrieve.go`, `credentials_retrieve_test.go`; Modify `generate.go:39`, `internal/dryrun/rules.go:187`, `internal/dryrun/metadata.go:206-211` (`classify`), `internal/dryrun/codes.go`, `internal/dryrun/rules_test.go:81`, `internal/demand/map.json` only if its test asks.

**Behaviour:** retrieve of both types is generated from the tables merged with the stripped remainder; `RemoteSiteSetting` stays on stored bytes. Stored bytes of either type that are not yet converted are returned with `password` removed. Dry run: D104-11.

- [ ] **Step 1:** Failing tests: deploy → retrieve gives an equal document without secrets; a Setup-style table change shows up; unknown elements survive; export holds no secret; the dry-run codes for a refused part, a `Basic` credential (secrets needed), a `NoAuthentication` one (plain applied item) and a `RemoteSiteSetting`.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** The checks; independent review. Commit `metadeploy: generate credential retrieves without secrets`.

### Task 9: Principal access

**Files:** Create `internal/credentials/access.go`, `access_test.go`, `internal/metadeploy/credential_access_test.go`; Modify `internal/mdapi/tree.go:55`, `internal/metadeploy/profiles.go`, `generate_permissions.go`, `destructive_setup.go`.

**Behaviour:** D104-08; spec "Principal access". `credentials.Principal(ctx, tx, user, externalCredential)` returns the user's principal with the lowest sequence, or none.

- [ ] **Step 1:** Failing tests: `TestPrincipalAccess` (Review Focus 9); entries merge by identity on redeploy; retrieve of a permission set in scope with and without the credential; an entry naming a missing principal fails its component; nothing of the entry is in the remainder; delete of a permission set removes its access rows.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** `internal/mdapi`, `internal/metadeploy`, `internal/credentials`, `internal/policy` tests; the checks; `risk-reviewer` (permissions). Commit `credentials: principal access through permission sets and profiles`.

### Task 10: Convert rows stored before this plan

**Files:** Create `internal/metadeploy/credentials_convert.go`, `credentials_convert_access.go`, `credentials_convert_zips.go` and their tests, `internal/credentials/redact.go`, `pending.go`; Modify `internal/platform/metadata_worker.go` (before `Engine.Run` claims jobs), `internal/platform/load.go` (before `StartDeploy`), `internal/migration/credentials_test.go` (the upgrade test runs the conversion). The conversion lives in `internal/metadeploy`, not `internal/credentials/convert.go`, because it reuses the deploy's helpers (`finishCredential`, `dropStoredCredential`), and `internal/credentials` can't import `internal/metadeploy`.

**Behaviour:** spec "Rows stored before this plan". Per tenant, one transaction that takes the locks `metadata.OwnerTx` takes, in its order (`739102`, then the revision row), and then `pg_advisory_xact_lock(35104, hashtext(tenant))` (the two-key form, class 35104, apart from the worker's `35005`), the same lock a deploy takes after those (Task 7, `lockCredentials`); no lock that a deploy takes after 35104 comes before these, so the two never wait on each other in reverse order; idempotent; without a key the tables fill, passwords stay, one warning per tenant names the credentials. A finished retrieve job's zip is cleared (`zip = NULL`) when it can't be read, or a file of either type in it can't be read or is not in the form a retrieve since this plan writes (D104-30), so zips retrieved since stay. Profile and permission set remainders: D104-08. Until converted, Setup refuses a name a stored component uses (Task 14 calls `credentials.Pending`).

- [ ] **Step 1:** Failing tests: stored legacy credential with a password → tables, sealed secret, stripped bytes; second run changes nothing; permission set and profile remainder entries become access rows, unmatched ones (also those of an External Credential still stored) are dropped with a warning, and a later deploy of that External Credential gives them no access row; `TestConvertConcurrent`; without a key: warning without the value, credential unusable, second run with a key completes; retrieve zips holding a secret cleared, those in the form a retrieve since this plan writes and deploy zips untouched.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** The checks; `risk-reviewer`. Commit `credentials: convert stored credentials and passwords once`.

### Task 11: Key rotation

**Files:** Create `internal/credentials/rotate.go`, `rotate_test.go`, `cmd/salescompel/rotate_keys.go`, `rotate_keys_test.go`; Modify `cmd/salescompel/main.go` (`dispatch` case `admin rotate-credential-keys` and usage).

- [ ] **Step 1:** Failing tests: rows under two old ids end under the first; counts per key id over every tenant; `TestRotateKeepsConcurrentWrite`, which writes the row through a hook the rotation calls between its read and its update (no timing); batches of a lowered size; no key: refused.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** The checks; independent review. Commit `cmd: rotate credential keys`.

### Task 12: Callout network layer

**Files:** Create `internal/callout/{policy.go,dial.go,client.go,limits.go,policy_test.go,dial_test.go,client_test.go}`.

**Behaviour:** spec "Callout runtime" 5 to 8; D104-06, D104-10. `Client` with fields `Resolver`, `Policy`, `Dialer` (the plain `net.Dialer` below the guard), `Now`, `Roots`, `Limits`; `NewClient(env)` sets production values and reads `SALESCOMPEL_CALLOUT_ALLOW` only. The guard is not a field: the client always wraps whatever dialer it has, and the policy check always runs in its `Control`. A host-name allowlist entry is decided before resolution from the host of the dial address, and passed to `Control` for that dial; CIDR entries and the global-unicast rule are checked in `Control` on the IP. Tests use TLS listeners on 127.0.0.1 opened through an allowlist given to the policy value, never by changing the refusal tables. `TestConcurrencyPerTenant` uses a listener that blocks until the test releases it, so the 21st call fails at once with `limit`.

- [ ] **Step 1:** Failing tests: Review Focus 1, 2 (network part), 11; TLS below 1.2 refused; a bad certificate refused; `NewClient` ignores proxy variables.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** The checks; `risk-reviewer`. Commit `callout: guarded client with address rule and limits`.

### Task 13: Callout requests through a credential

**Files:** Create `internal/callout/{request.go,headers.go,auth.go,token.go,source.go,request_test.go,headers_test.go,token_test.go}`, `internal/platform/callout_source.go`, `internal/platform/callout_test.go`.

**Behaviour:** spec "Callout runtime" 1 to 4. `Do(ctx, Call{Tenant, User, Credential, Method, Path, Header, Body, Budget})`. `callout.Source` (interface in `source.go`) loads the credential, the user's principal and its secrets; `platform.calloutSource` (`callout_source.go`) implements it with one records transaction (`s.within`) and one identity transaction (`identityWithin`), both ended before the network call. Tests of `internal/callout` use a fake source. Token cache per process, keyed as D104-03 says (tenant, credential id, principal id, revision, and the `(id, changed_at)` of the secret rows read); dropped on revision change.

- [ ] **Step 1:** Failing tests: Review Focus 3, 8 (cache), 10, 13; header order and override; `Basic`, legacy `Password`, `Custom` with `$Credential`, `Oauth` both variants with the token endpoint as a listener; 401 and an additional status refresh once; `calloutStatus` Disabled; no principal; legacy merge fields HTML-encoded in a body and refused without the flag.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** The checks; `risk-reviewer`. Commit `callout: requests, headers and authorization from credentials`.

### Task 14: Setup endpoints

**Files:** Create `internal/platform/{http_credentials.go,credentials_write.go,http_credentials_test.go}`, `compat/clients/node/test/candidate-openapi-inventory-plan104.ts`; Modify `http_setup_routes.go`, `api/candidate-openapi.yaml`, `compat/clients/node/test/candidate-openapi-inventory-setup.ts`.

**Behaviour:** spec "Setup" and "Secrets and roles" (two transactions; secrets answer `set: true|false` only); D104-13. ModifyAllData for every call. Names unique per tenant; `credentials.Pending` blocks a name before conversion. A principal parameter whose name an `AuthParameter` already uses is refused. `serve` calls `credkeys.FromEnv()` and parses `SALESCOMPEL_CALLOUT_ALLOW` at start.

- [ ] **Step 1:** Failing tests: CRUD of both types and principals; replace and clear a secret; a secret write that fails leaves "Not set"; 403 without ModifyAllData; no response holds a marker secret; revision bumps; a principal parameter named like an `AuthParameter` refused; a protocol change clears secrets; `serve` refuses a malformed key list or allowlist; contract and traffic validation of the new paths.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** The checks; `risk-reviewer` (secret endpoints). Commit `platform: Setup endpoints for credentials`.

### Task 15: Setup page

**Files:** Create `web/src/setup/{NamedCredentials.vue,NamedCredentialEditor.vue,ExternalCredentialEditor.vue,CredentialSecretsModal.vue,credentials-api.ts}` and tests; Modify `web/src/app/routes.ts`, `web/src/setup/SetupHome.vue`, `locales/messages/*.json`.

- [ ] **Step 1:** Failing tests: tabs, list, modals that close only from X, Escape or a footer action; a confirmation before a protocol change; write-only inputs never filled from an answer; "Set"/"Not set"; locale keys in every catalog; keyboard and labels.
- [ ] **Step 2:** `npm test`: FAIL. **Step 3:** Implement. **Step 4:** `npm test`, `npm run build`; the checks. Commit `web: Setup for Named and External Credentials`.

### Task 16: Client and browser coverage

**Files:** Modify `compat/clients/node/src/candidate-metadata.ts` (or a new `candidate-credentials-steps.ts` if it would pass 480 lines), its tests, `candidate-acceptance-contract.ts`, `compat/clients/python/probe.py`; Create `web/test/named-credentials.spec.ts`.

- [ ] **Step 1:** JSforce deploys the three types with a legacy password, retrieves them, and checks the marker is absent; the dry run codes. Python reads nothing secret through SOQL or describe. Playwright, `en_US` and `iw`: create an External Credential with a principal, set a secret, see "Set".
- [ ] **Step 2:** `npm run typecheck`, `npm run format:check`, the new tests with the contract test. Commit `compat: credential deploy, retrieve and Setup coverage`.

### Flow HTTP Callout tasks

Not in this branch's pull request. Written after the maintainer's answer on #200, as a revision of this plan reviewed like the first. They cover the suspend-and-resume design, the identity pool in the scheduler worker (`OpenSchedulerWorker`, the shared logins-differ check), the running user, the limit unit, and one callout journey in acceptance.

### Last task: Documentation and final review

**Files:** `docs/compat/plan-104-named-credentials-callouts.md` (final decisions, changes met while building, the list of tests), `docs/compatibility.md` (what now works, the gaps), `docs/deployment.md` (keys, the file variant, rotation order, key backup, old backups with plain passwords, the allowlist), `docs/paths/README.md`, `openspec/changes/plan-104-named-credentials-callouts/tasks.md`.

- [ ] **Step 1:** Update the docs.
- [ ] **Step 2:** Whole-branch review by area (migration, privileges and secrets; metadeploy and access; callout runtime; web, clients and docs), each reviewer with "Security analysis and Review Focus". Fix what must be fixed.
- [ ] **Step 3:** All checks, then `npm --prefix compat/clients/node run check`. Commit `docs(plan-104): record, deployment and compatibility pages`. The pull request names #200 but does not close it: the flow action is still open there. Actions runs the acceptance.
