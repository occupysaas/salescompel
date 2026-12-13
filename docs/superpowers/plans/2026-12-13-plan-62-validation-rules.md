# Plan 62 — Validation rules enforced: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Active validation rules refuse bad saves on every user write path, they can be managed from a new Setup page and through deploy and retrieve, and migration loads and the dry run handle them deliberately.

**Architecture:** Rules live in `sc_catalog.validation_rules`. The new package `internal/validation` stores rules, compiles them with `internal/formula`, and evaluates every active rule of an object in one query. `internal/records` calls it just before a row is stored, from the single function both write paths share. Deploy, retrieve, the dry run, the loader, the internal API and the web app use the same package.

**Tech Stack:** Go 1.25 (`go.mod`), PostgreSQL 17, pgx v5, Vue 3 + TypeScript (`web/`), the Node acceptance client (`compat/clients/node`).

**Spec:** [docs/superpowers/specs/2026-12-13-plan-62-validation-rules-design.md](../specs/2026-12-13-plan-62-validation-rules-design.md)

## Departures from the spec (decided while planning)

- **The rule table is `sc_catalog.validation_rules`, not `sc_setup`.** The records role must read rules at save time, as it reads the rest of the catalog.
- **Whether a rule is accepted is worked out when rules are read,** by compiling against the current snapshot. It is not stored in a column. The spec already makes the snapshot compile the authority, so a column could only go stale.

## Global Constraints

- Clean room (CLEAN_ROOM.md). Behaviour comes from the reference org (sf alias `salescompel-reference-admin-fresh`, Base Edition trial, no custom objects, expires 2027-01-03) and public docs. Never read sf CLI or plugin source.
- Failure shape: HTTP 400, `errorCode` `FIELD_CUSTOM_VALIDATION_EXCEPTION`, `message` set to the rule's error message, and `fields` set to `[display field]`, or omitted for the top of the page. Task 1 can only refine this.
- Rules run on user-initiated creates and updates of business objects only. Exempt, each with a test:
  - lead convert's Lead update, and the Account, Contact and Opportunity it creates;
  - quote sync and mirror writes;
  - totals and roll-ups;
  - undelete;
  - setup objects.
- `salescompel load` skips rules unless run with `--validation-rules=run`.
- The rules page and its API need Modify All Data. Its record test counts and links only records the caller can see.
- Field delete, or a type change that breaks a rule (active or inactive), is refused with an error naming the rules.
- Deploying a CustomObject adds and updates rules but never deletes them. Destructive changes and the page delete. Retrieve returns every stored rule of the requested objects.
- Rules using globals (`$User`, `$Profile`, …), formula fields, or functions the engine lacks are refused at compile time and stay stored but not enforced.
- `ISNEW`, `ISCHANGED` and `PRIORVALUE` compile only in validation context.
- The engine never raises. A rule's runtime error refuses the save with a fixed message unless Task 1 observes otherwise, and the caller's transaction stays usable.
- No `t.Skip` in tests (except an unset DB URL), and no top-level `Test`/`Fuzz` name that already exists in another package. Check with `grep -rhoE '^func (Test|Fuzz|Example|Benchmark)[A-Za-z0-9_]*\(' --include='*_test.go' . | sort | uniq -d`.
- Every commit uses `git commit -s`. No file over 500 lines. The migration is numbered at merge: use the next free number now and rename at merge if needed. Web work follows `docs/ui-ux.md`.
- Local checks only (AGENTS.md): unit tests for touched packages, `go vet ./...`, `gofmt -l .`, web and node typecheck and build, `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh origin/main HEAD`. No acceptance script or Playwright locally.
- Test DB: container `sc-p62-pg` on port 55462 (per the local-test-database note), with `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and `TEST_IDENTITY_URL` set the same way as for Plan 60.

## Review Focus

1. **An unrelated edit to a record that already breaks a rule:** an update that only changes `Description` on an opportunity whose stored values break an active rule is refused, because rules run on the merged row. Task 4: `TestRuleRunsOnMergedRow`.
2. **A rule that reads a parent through an empty lookup:** `Account.Industry` with no AccountId evaluates as blank, without an error or a crash. Task 4: `TestRuleBlankLookup`.
3. **A rule that hits a runtime error** (division by zero): the save is refused with the fixed message and the next statement in the same transaction succeeds. Task 4: `TestRuleRuntimeErrorKeepsTx`.
4. **A rule edited while writes continue:** the first write after the change sees the new rule, and the compiled cache never serves a stale catalog revision. Task 3: `TestCacheFollowsRevision`.
5. **An error message containing markup** (`<b>Close</b> & date`): it is shown as text in the app, without HTML injection, and returned verbatim by the API. Task 9 (component test) and Task 4 (API).

---

### Task 1: Observation, record and OpenSpec change

**Files:**
- Create: `compat/probes/plan-62/` (probe scripts and README, same layout as `compat/probes/plan-60/`)
- Create: `internal/validation/testdata/observed.json`
- Create: `docs/compat/plan-62-validation-rules.md`
- Create: `openspec/changes/plan-62-validation-rules/{proposal.md,tasks.md,specs/validation-rules/spec.md}`

**Interfaces:**
- Produces: `observed.json`. Each case has `id`, `object`, `rules` (name, formula, message, display field, active), `request` (method, path, body), `status` and `body` (observed response, scrubbed), and `captured`. Later tasks assert against these by `id`.

- [ ] **Step 1:** Write probe scripts against the alias that deploy ValidationRules on Contact and Opportunity through the Metadata API, run the requests, capture the responses, and destroy the rules afterwards. Cover the spec's "What Task 1 observes" items 1–8. Case id prefixes:
  - `error-field`, `error-top` (item 1)
  - `multi-*` (item 2)
  - `isnew-*`, `ischanged-*`, `priorvalue-*` (item 3)
  - `blank-*` (item 4)
  - `runtime-*` (item 5)
  - `collections-allornone-*`, `bulk-*` (item 6)
  - `deploy-*` (item 7)
  - `noop-update` (item 8)
- [ ] **Step 2:** Run them. Export the scrubbed captures to `observed.json` with an exporter that reproduces the file byte for byte from the private captures. Org ids, usernames and hosts stay out.
- [ ] **Step 3:** Write the compatibility record:
  - sources;
  - decisions D62-01… from the observations (error order, `PRIORVALUE` on create, the runtime-error outcome, no-op updates, blank handling);
  - gaps G62-01…, including:
    - globals until Plan 64;
    - the Customize Application permission;
    - the "Require Validation for Converted Leads" setting;
    - formula fields until Plan 61.
- [ ] **Step 4:** Write the OpenSpec change: one requirement per spec goal, with scenarios. Run `openspec validate plan-62-validation-rules --strict` if the CLI is available.
- [ ] **Step 5:** Commit: `docs(plan-62): observation, record and OpenSpec change`.

### Task 2: Engine — validation context and multi-rule evaluation

**Files:**
- Modify: `internal/formula/types.go` (Options), `internal/formula/funcs.go` (registry), `internal/formula/eval.go`
- Create: `internal/formula/funcs_write.go`, `internal/formula/evalall.go`, tests `funcs_write_test.go`, `evalall_test.go`

**Interfaces:**
- Produces:
  - `Options.Context Context`, with `const (ContextField Context = iota; ContextValidation)`.
  - `type Querier interface{ Query(context.Context, string, ...any) (pgx.Rows, error) }`.
  - `func EvalAll(ctx context.Context, q Querier, snap *metadata.Snapshot, checks []*Checked, object string, env Env, rows []WriteRow) ([][]Result, error)`. The result is indexed `[row][check]`.
  - `type WriteRow struct{ New, Old map[string]any; IsNew bool }`.
  - `Eval` keeps its signature and calls `EvalAll` internally.

- [ ] **Step 1: Failing tests.**
  - `TestWriteFunctionsNeedValidationContext`: `ISNEW()` under `ContextField` gives the observed problem from `observed.json` (`isnew-in-field`), or `unknown-function` if Task 1 found none.
  - `TestWriteFunctions`, over `EvalAll`:
    - `ISNEW()` is true when `IsNew`.
    - `ISCHANGED(Num__c)` is false for equal values and true for 1→2.
    - blank→blank is false; blank→1 is true.
    - `PRIORVALUE(Text__c)` returns the old value on update, and the Task 1 rule on create.
    - Picklist `ISCHANGED` works.
    - `PRIORVALUE` follows the observed picklist rule (TEXT/ISPICKVAL).
  - `TestEvalAllOneQuery`: 3 checks over 2 rows send exactly 1 query (counting Querier), and results are ordered by row and check.
  - `TestEvalAllRecordsDatabase`: works with a pgx `Tx` with a savepoint open.
- [ ] **Step 2:** Run `go test ./internal/formula -run 'Write|EvalAll' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
  - Old values bind as a second column set: the resolver gets `PriorColumn(path, field)`.
  - Under `ContextValidation`, `Compile` accepts write functions and records `Checked.Prior []metadata.Field`.
  - `EvalAll` reuses Eval's unnest batching. Every check is one `SELECT` column; there are no per-check queries.
- [ ] **Step 4:** Run the whole `go test ./internal/formula -count=1`. Expected: PASS. The corpus test is unchanged.
- [ ] **Step 5:** Commit: `formula: validation context, write functions and EvalAll`.

### Task 3: Storage, compile cache and the validation package

**Files:**
- Create: `internal/migration/migrations/0026_validation_rules.sql`, test `internal/migration/validation_rules_test.go`
- Modify: `internal/migration/migrate.go` (manifest)
- Create: `internal/validation/{rule.go,store.go,compile.go,cache.go}` and tests

**Interfaces:**
- Produces:
  - `type Rule struct{ Object, Name, Description, Formula, Message, DisplayField string; Active bool; ModifiedBy string; ModifiedAt time.Time }`. `FullName()` returns `Object.Name`.
  - `func List(ctx, tx pgx.Tx, tenant, object string) ([]Rule, error)`. An empty object lists all.
  - `func Get(ctx, tx, tenant, fullName string) (Rule, error)`.
  - `func Save(ctx, tx, tenant, user string, r Rule) error`. It upserts and bumps `sc_catalog.revisions` with `metadata.BumpRevisionTx`.
  - `func Delete(ctx, tx, tenant, fullName string) error`. It also bumps the revision.
  - `func Check(snap *metadata.Snapshot, r Rule) (*formula.Checked, []formula.Problem)`. It compiles with `Options{Type: TBool, Blanks: <D62 blank rule>, Context: ContextValidation}`.
  - `func Active(ctx, tx, snap *metadata.Snapshot, object string) ([]Compiled, error)`. It returns the cached compiled active rules that compile cleanly, keyed by tenant and `snap.Revision`.
  - `type Compiled struct{ Rule Rule; Checked *formula.Checked }`.
  - `func Referencing(ctx, tx, snap, object, field string) ([]string, error)`. It returns the full names of rules, active or inactive, whose compiled reads include the field.

- [ ] **Step 1: Failing migration test** `TestValidationRulesMigration`. The table `sc_catalog.validation_rules` has:
  - `tenant_id text`, `object text`, `name text`, `active bool`, `description text`, `formula text`, `error_message text`, `error_display_field text null`, `modified_by text`, `modified_at timestamptz`;
  - primary key `(tenant_id, object, name)` with case-insensitive uniqueness on lower(object) and lower(name);
  - forced RLS on tenant, with SELECT granted to the records role and write access for setup;
  - an upgrade that moves `ValidationRule` rows out of `sc_setup.metadata_components` (XML via `xpath` with namespace `m` = `http://soap.sforce.com/2006/04/metadata`) into the table, preserving `active`, and then deletes them from components.

  The test inserts one such component before migrating and asserts both the moved row and the deleted component.
- [ ] **Step 2: Failing package tests.**
  - `TestSaveListDelete`.
  - `TestSaveBumpsRevision`.
  - `TestCheckRefusesGlobals`: `$User.Id <> null` is refused.
  - `TestCheckRefusesUnknownField`, using the observed message.
  - `TestCacheFollowsRevision` (Review Focus 4): save a rule, call `Active`, change it, then call `Active` with the new snapshot and see the new formula.
  - `TestReferencing`.
- [ ] **Step 3:** Run, and expect FAIL. Implement.
- [ ] **Step 4:** Run `go test ./internal/validation ./internal/migration -count=1 -p 1`. Expected: PASS.
- [ ] **Step 5:** Commit: `validation: rule storage, compile and cache`.

### Task 4: Enforcement on the record write path

**Files:**
- Create: `internal/validation/enforce.go`, `internal/records/validation_rules.go`, and tests `internal/records/validation_rules_test.go` and `internal/platform/validation_rules_http_test.go`
- Modify:
  - `internal/records/hooks.go` (`hookedWrite`: call the check on both the plain and the hooked path, just before `insertRecord`/`updateRecord`);
  - `lead_convert.go`, `quote_sync.go`, `quote_mirror.go` (mark system writes);
  - `internal/policy/context.go` (`Principal.LoadValidationRules bool`).

**Interfaces:**
- Consumes: `validation.Active`, `formula.EvalAll`.
- Produces:
  - `func validation.Enforce(ctx, q formula.Querier, p policy.Principal, object string, rows []formula.WriteRow) ([]error, error)`. It returns one error per row: nil, or an `*contract.APIError` with the code from Global Constraints, with each failing rule in `Additional` in observed order.
  - `func records.withoutRules(ctx) context.Context`, used by system writes.
  - On create, the row passed is caller values plus defaults plus hook-added values.
  - On update, it is the current row read with the update's lock, overlaid with those values.

- [ ] **Step 1: Failing tests,** with rules saved through `validation.Save` on the probe tenant:
  - `TestRuleRefusesCreate` and `TestRuleRefusesUpdate`: body equal to `observed.json` `error-field` and `error-top`.
  - `TestRuleRunsOnMergedRow` (Review Focus 1).
  - `TestRuleBlankLookup` (Review Focus 2).
  - `TestRuleRuntimeErrorKeepsTx` (Review Focus 3).
  - `TestMultipleRulesOrder`, per `multi-*`.
  - `TestInactiveAndRefusedRulesIgnored`.
  - `TestPlainPathObjectEnforced`: an object with no hook, such as Account.
  - `TestSystemWritesExempt`, a table over lead convert (all four objects), quote sync, opportunity total recompute and undelete. Each succeeds while a rule would refuse.
  - `TestLoadSkipsRulesUnlessAsked`.
  - `TestNoopUpdate`, per `noop-update`.
  - HTTP:
    - `TestCollectionsAllOrNone`, per `collections-allornone-*`;
    - `TestBulkRowFailure`, with `sf__Error` text per `bulk-*`;
    - `TestMessageVerbatim`, with the message `<b>Close</b> & date` returned verbatim.
- [ ] **Step 2:** Run `go test ./internal/records ./internal/platform -run 'Rule|SystemWrites|Collections|Bulk|Message|Noop' -count=1 -p 1`. Expected: FAIL.
- [ ] **Step 3:** Implement. Bulk and Collections pass their batch rows to one `Enforce` call wherever the write path already batches. Otherwise there is one call per row; there is no per-rule query.
- [ ] **Step 4:** Run the same command again. Expected: PASS. Then run `go test ./internal/records ./internal/load -count=1 -p 1` to confirm nothing else breaks.
- [ ] **Step 5:** Commit: `records: enforce validation rules before a row is stored`.

### Task 5: Field changes that would break a rule

**Files:**
- Modify: `internal/metadata/admin_tx.go` (`DeleteFieldTx`, and the type-change path), `internal/metadeploy/destructive.go` (CustomField deletion), `internal/metadeploy/fields.go` (type change on deploy)
- Test: `internal/metadeploy/validation_guard_test.go`, `internal/metadata/validation_guard_test.go`

**Interfaces:**
- Consumes: `validation.Referencing`.
- Produces: the error `FIELD_INTEGRITY_EXCEPTION` (or the code Task 1 observed for deleting a referenced field, case `deploy-delete-referenced`). Its message names each rule as `Object.Rule`.

- [ ] **Step 1: Failing tests.**
  - `TestDeleteReferencedFieldRefused`, through the admin API and through destructive deploy.
  - `TestTypeChangeBreakingRuleRefused`: Number → Text under `Num__c > 0`.
  - `TestTypeChangeKeepingRuleAllowed`: Number scale change.
  - `TestDeleteUnreferencedFieldAllowed`.
- [ ] **Step 2:** Run, and expect FAIL. Implement: recompile the referencing rules against the proposed snapshot, and refuse if any rule that compiled before now fails.
- [ ] **Step 3:** Run `go test ./internal/metadata ./internal/metadeploy -count=1 -p 1`. Expected: PASS.
- [ ] **Step 4:** Commit: `metadata: refuse field changes that break validation rules`.

### Task 6: Deploy and retrieve

**Files:**
- Modify:
  - `internal/metadeploy/children.go` (`ValidationRule` children leave `indexChildren` and go to `validation.Save`);
  - `internal/metadeploy/objects.go`;
  - `internal/metadeploy/destructive.go` (`ValidationRule` members);
  - `internal/metadeploy/retrieve.go` (regenerate `<validationRules>` from the table, in the order Task 1 observed on retrieve);
  - `internal/metadeploy/list.go` (listMetadata type `ValidationRule`).
- Test: `internal/metadeploy/validation_rules_test.go`

**Interfaces:**
- Consumes: `validation.Save`, `List`, `Delete` and `Check`.
- Produces: deploy messages. A rule the engine refuses deploys as stored, with a message that carries the engine problem and the `Info` problem type. A rule with a syntax error fails the component with the observed `deploy-*` message, exactly as Salesforce does, and is not stored.

- [ ] **Step 1: Failing tests.**
  - `TestDeployCreatesRules`.
  - `TestDeployIsAdditive`: a rule missing from the second deploy survives.
  - `TestDestructiveDeletesRule`.
  - `TestRetrieveReturnsPageRules`: a rule saved through `validation.Save` on Contact (no stored XML) appears in retrieve.
  - `TestRoundTrip`: deploy, retrieve, then deploy again, with no change. Extend the existing round-trip test.
  - `TestDeploySyntaxErrorObserved`.
  - `TestDeployUnsupportedStored`, using `$User`.
- [ ] **Step 2:** Run, and expect FAIL. Implement.
- [ ] **Step 3:** Run `go test ./internal/metadeploy -count=1 -p 1`. Expected: PASS.
- [ ] **Step 4:** Commit: `metadeploy: deploy and retrieve validation rules through the rule table`.

### Task 7: Dry run and the loader flag

**Files:**
- Modify:
  - `internal/dryrun/rules.go` and `codes.go`: replace `validation-rule-inactive` with `validation-rule-unsupported` (blocker) and `validation-rule-rejects-rows` (warning);
  - `internal/platform/dry_run.go`: evaluate accepted rules over exported rows in a read-only transaction, in batches of 500 rows, capturing up to 5 ids per rule;
  - `internal/load/loader.go` (`Options.ValidationRules bool`, which sets `Principal.LoadValidationRules`);
  - `cmd/salescompel/import_load.go` (flag `--validation-rules` with value `skip` (default) or `run`; anything else is a usage error);
  - `docs/compat/plan-45-data-load.md` (load guide paragraph).
- Test: `internal/dryrun/validation_test.go`, `internal/platform/dry_run_rules_test.go`, `cmd/salescompel/import_load_test.go`

**Interfaces:**
- Consumes: `validation.Check`, `formula.EvalAll` (`IsNew` true; `Old` nil).
- Produces:
  - Dry-run items. `rejects-rows` carries the count and ids.
  - For a rule using `ISCHANGED` or `PRIORVALUE`: a `supported` item with the note "can't be tested against the export".

- [ ] **Step 1: Failing tests.**
  - `TestDryRunUnsupportedRule`: `$Profile` gives a blocker that names the reason.
  - `TestDryRunRejectsRows`: 3 of 10 exported Opportunity rows fail, so the count is 3 and there are 3 ids.
  - `TestDryRunCleanRuleSupported`.
  - `TestDryRunChangeFunctionsUntestable`.
  - `TestDryRunWritesNothing`: the table row counts are unchanged.
  - `TestLoadFlag`: `skip`, `run` and `bogus` (usage error).
- [ ] **Step 2:** Run, and expect FAIL. Implement.
- [ ] **Step 3:** Run `go test ./internal/dryrun ./internal/platform ./internal/load ./cmd/salescompel -run 'DryRun|Load' -count=1 -p 1`. Expected: PASS.
- [ ] **Step 4:** Commit: `dryrun, load: validation rules in the dry run and an opt-in for loads`.

### Task 8: Internal API for the rules page

**Files:**
- Create: `internal/platform/http_validation_rules.go` and test `internal/platform/http_validation_rules_test.go`
- Modify: the `internal/platform/http.go` route table, and `api/candidate-openapi.yaml`

**Interfaces:**
- Produces, under `/services/data/v65.0/candidate/validationRules`. Every route needs `Perms.ModifyAllData` and returns 403 `INSUFFICIENT_ACCESS` without it.
  - `GET ?object=X` returns `[{fullName, object, name, active, description, formula, errorMessage, errorDisplayField, accepted, problem, modifiedBy, modifiedAt}]`.
  - `GET /{fullName}` returns one rule.
  - `POST` (create) and `PATCH /{fullName}` take the same fields. Invalid syntax returns 400 with `problems:[{message, line, col}]`, and nothing is saved.
  - `DELETE /{fullName}` returns 204.
  - `POST /check` takes `{object, formula}` and returns `{ok, problems:[{message,line,col}]}`. It doesn't save.
  - `POST /test` takes `{object, formula}` and returns `{total, failing, records:[{id, name}]}`, with at most 20 records. Only records the caller can see are counted, using the list-view sharing filter. It returns 400 for formulas using `ISCHANGED` or `PRIORVALUE`. It runs read-only, in pages of 500, with a 30 s statement timeout, and returns 503 `REQUEST_RUNNING_TOO_LONG` on timeout.

- [ ] **Step 1: Failing tests.**
  - `TestRulesAPIRequiresModifyAllData`.
  - `TestRulesAPICRUD`.
  - `TestRulesAPISyntaxProblems`.
  - `TestRulesAPICheck`.
  - `TestRulesAPITestCountsVisibleOnly`: a user with Modify All Data sees everything, so use a second profile with a custom Modify All Data permission set over private sharing. Hidden failing records are neither counted nor linked.
  - `TestRulesAPITestRefusesChangeFunctions`.
  - `TestOpenAPIDescribesRules` (the existing traffic validation).
- [ ] **Step 2:** Run, and expect FAIL. Implement.
- [ ] **Step 3:** Run `go test ./internal/platform -run 'RulesAPI|OpenAPI' -count=1 -p 1`. Expected: PASS.
- [ ] **Step 4:** Commit: `platform: internal API for validation rules`.

### Task 9: Setup area and the rules page

**Files:**
- Create: `web/src/setup/` (`SetupHome.vue`, `ValidationRules.vue`, `ValidationRuleEditor.vue`, `rules-api.ts`, `rule-state.ts`) and tests `web/test/validation-rules.test.ts`
- Modify: `web/src/app/routes.ts`, `web/src/app/navigation.ts` (a Setup entry, shown only when the session has Modify All Data), and the i18n messages

**Interfaces:**
- Consumes: Task 8's endpoints.
- Produces these routes:
  - `/setup` (object picker);
  - `/setup/objects/:object/validation-rules` (list);
  - `/setup/objects/:object/validation-rules/new` and `…/:name/edit` (editor, full-form modal per `docs/ui-ux.md`).

- [ ] **Step 1: Failing component tests.**
  - The list shows the name, active state, error location and modified date.
  - The editor runs the check 400 ms after typing stops, and shows "Syntax OK" or the problem at line and column.
  - The display-field picker lists the object's fields, with "Top of page".
  - "Test against records" shows "Would reject N of M" with up to 20 links, and is disabled with an explanation for `ISCHANGED`/`PRIORVALUE` formulas.
  - Save errors show inline.
  - A message with markup renders as text (Review Focus 5).
  - The Setup nav entry is hidden without Modify All Data.
  - The leave-guard prompts on unsaved edits.
- [ ] **Step 2:** Run `npm --prefix web test`. Expected: FAIL.
- [ ] **Step 3:** Implement. The layout follows the spec's sketch. Text uses `{{ }}` only, never `v-html`.
- [ ] **Step 4:** Run `npm --prefix web test && npm --prefix web run build`. Expected: PASS.
- [ ] **Step 5:** Commit: `web: Setup area and validation rules page`.

### Task 10: Acceptance step, record and finish

**Files:**
- Create: `compat/clients/node/src/candidate-validation-rules-steps.ts` and its unit test, registered in the api group's required coverage
- Modify: `docs/compat/plan-62-validation-rules.md` (final decisions, gaps and counts), `openspec/changes/plan-62-validation-rules/tasks.md` (tick every task), and `docs/paths/plan-62-validation-rules.md` only if the brief's "How to start" needs it

**Interfaces:**
- Consumes everything above.

- [ ] **Step 1:** Write the acceptance step `validation-rules/enforced`:
  - deploy a rule on Contact;
  - REST create refused with the observed body;
  - Collections all-or-none refused;
  - Bulk ingest row refused;
  - retrieve returns the rule;
  - destructive deploy removes it.

  Unit-test its response checks in `compat/clients/node/test/`. Run `npm --prefix compat/clients/node run typecheck` and the step's unit test.
- [ ] **Step 2:** Finish the record: decisions, gaps, unobserved assumptions, deviations from this plan and the spec, and corpus counts.
- [ ] **Step 3:** Run all of these:
  - `go vet ./...`
  - `gofmt -l .`
  - `sh scripts/check-file-size.sh`
  - `sh scripts/check-dco.sh origin/main HEAD`
  - the duplicate test-name grep from Global Constraints
  - `go test -p 1 ./internal/formula ./internal/validation ./internal/records ./internal/metadeploy ./internal/metadata ./internal/dryrun ./internal/load ./internal/migration ./cmd/salescompel -count=1`
  - the platform tests touched above
  - web test and build

  Expected: all pass, and the grep prints nothing.
- [ ] **Step 4:** Commit: `docs(plan-62): record, acceptance step and OpenSpec tasks`. Run the final whole-branch review, push `plan-62-validation-rules`, and open the PR with `Closes #110`.
