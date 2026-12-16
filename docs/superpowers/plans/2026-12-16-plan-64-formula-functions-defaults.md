# Plan 64 — Default-value formulas, globals and remaining functions: implementation plan

> **For agentic workers:** implement this plan task by task, one commit per task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Default-value formulas fill omitted fields on every create path and pre-fill the app's new-record form; formulas read `$User`, `$Profile`, `$UserRole`, `$Organization` and `$System.OriginDateTime`; `INCLUDES`, `REGEX`, `HYPERLINK`, `IMAGE`, `VLOOKUP` and `CURRENCYRATE` work in the contexts the documentation allows. The rest of the brief is logged as gaps.

**Architecture:** `internal/formula` gains a third context (`ContextDefault`), a per-function context table, globals compiled to tenant-scoped scalar subqueries keyed by bound arguments (running user, tenant), and the six functions. The catalog keeps a default formula's source on the field definition; `metadata.LiveFormulas` records why one stays stored, and the create path compiles it per tenant. `internal/records` evaluates a create's defaults with `formula.EvalAll` before validation. A new endpoint returns the caller's defaults for the app's form.

**Tech Stack:** Go (`go.mod`), PostgreSQL 17, pgx v5, Vue 3 + TypeScript (`web/`), the Node acceptance client (`compat/clients/node`).

**Spec:** [docs/superpowers/specs/2026-12-16-plan-64-formula-functions-defaults-design.md](../specs/2026-12-16-plan-64-formula-functions-defaults-design.md)

## Departures from the spec (decided while planning)

- **One property for storage and describe.** The default formula is `metadata.Field.DefaultValueFormula *string` with the JSON name `defaultValueFormula` and `omitempty`. The stored definition (`sc_catalog.fields.definition`, which `DecodeDefinition` reads strictly) and describe share it, as `calculatedFormula` does (D61-03: other fields omit the property). The spec's `defaultFormula` name is not used. A definition written before this plan has no such key and decodes unchanged, so `definitionVersion` stays 2 and no migration is needed.
  An older binary can't decode a definition that carries the key (`DisallowUnknownFields`): forward-only, noted in the record.
- **No compiled default is kept on the field.** As Plan 61 keeps only `FormulaSpec`'s source and SOQL compiles per query, a default is compiled where it is used: `formula.CompileDefault(snap, object, field)`. The create path caches the result per tenant keyed by `liveKey`. `Live` only records the stored-not-enforced reason, and that reason is part of its cached `liveResult`, so a cache hit restores it.
- **The tenant comes from the snapshot.** A default formula has no row, so `CURRENCYRATE`, `VLOOKUP` and the globals filter on a bound `snap.Tenant` (`TableResolver` holds the snapshot; SOQL uses `Catalog.Tenant`), not on a row's `tenant_id` as `rowRateSQL` does. `Resolver` gains `User() string` and `Tenant() string`; only the user is a new input.
- **The SOQL rate subquery is not shared code.** `internal/soql` imports `internal/formula`, so the formula package can't import it. `formula/funcs_more.go` writes the same `sc_setup.currency_types` subquery; a test checks that it agrees with `convertCurrency` on the same data. A single-currency tenant (`!snap.MultiCurrency`) emits the constant 1.
- **`TableResolver` takes the user through a setter,** `(*TableResolver).BindUser(id string)`, not a new positional parameter, so the Plan 62/63 callers that use no globals stay as they are. A resolver with no user fails `User()` with a configuration error: a global never reads with an empty id.
- **REGEX is bounded at save, not by a timeout.** The spec's last risk line mentions a statement timeout; its REGEX section says none covers ordinary reads. The save-time bounds are the guard. Task 3 tests them.
- **The markup component lives in `web/src/records/`,** beside `FieldValue.vue` which renders values; `web/src/components/` does not exist. Its parsing is a pure `.ts` module so `npm test` (`node --test test/*.test.ts`) covers it without a new test runner.
- **Deploy reads `defaultValue` as a formula on every type but Checkbox.** The Metadata API marks a picklist's default value with `default` on the value set, and `defaultValue` holds a formula. The schema commands keep `FieldInput.Default` (a value name for picklists, `true`/`false` for Checkbox) and gain `FieldInput.DefaultFormula`. A test keeps the value-set default of an existing deploy working.
- **Decided result handling (assumed, recorded as gaps):** a Percent default stores the number the formula yields, as a Percent field stores what a client sends; a Text result longer than the field, or an Email or URL result that `Validate` would refuse, leaves the field blank as a runtime error does (G64-08), so a create never fails on a field the caller did not send.

## Global Constraints

- Clean room (`CLEAN_ROOM.md`). No org (G61-01): behaviour comes from the public Help pages the spec lists, paraphrased in the record. Every compatibility claim is marked `observed`, `documented` or `assumed` with its source.
- Globals read only the running user's own rows and the tenant's organization row: every subquery filters on a bound `tenant_id` as well as row-level security. A global never reads another tenant's row (Tasks 2 and 5 test it).
- Contexts, from the spec's table: `REGEX` not in formula fields; `IMAGE` only in formula fields; `VLOOKUP` only in validation rules; the rest everywhere. `ContextDefault` refuses every field reference of the record.
- HYPERLINK and IMAGE values are text. The web app never uses `v-html`; `FormulaMarkup.vue` parses the exact shapes and builds elements itself. A link or image renders only when `new URL(href, location.origin).protocol` is `http:` or `https:` (or `mailto:` for a link); everything else renders as text. The server strips `[\x00-\x20]` from the URL before its `javascript` check.
- Defaults apply on create only, for fields the request does not name, on every create path through `records.create`. Setup objects, system writes (`systemWriteKey`) and the data load (`p.Load`) get none, each guarded explicitly in `records/defaults.go`, since `insertRecord` serves them too. An update never applies one.
- A global field or VLOOKUP's returned field must have a physical column (no formula field, no compound field); tables come from the catalog's `TableSQL()`, never hard-coded.
- Literal-argument rules (INCLUDES's value, the REGEX pattern, VLOOKUP's `$ObjectType` arguments) are checked in `check.call` on the AST, as `writeCall` is, since `fn.args` sees only types.
- No Vue test runner or other new package is added; anything under `scripts/` or `.github/` is a stop for the Director's sign-off.
- No new dependency. No `t.Skip` except for an unset database URL. No top-level `Test`/`Fuzz` name that already exists in another package: `grep -rhoE '^func (Test|Fuzz|Example|Benchmark)[A-Za-z0-9_]*\(' --include='*_test.go' . | sort | uniq -d` prints nothing.
- Every commit uses `git commit -s`. No source file over 500 lines (`sh scripts/check-file-size.sh`). Web work follows `docs/ui-ux.md`; UI text goes through `locales/messages/` in every locale.
- Local checks only (`AGENTS.md`): focused unit tests of touched packages, `go vet ./...`, `gofmt -l .`, web `npm test` and `npm run build`, Node `npm run typecheck` and `npm run format:check`, the file-size and DCO checks; before the push `npm --prefix compat/clients/node run check`. No acceptance script or Playwright locally.
- Database tests use `TEST_DATABASE_URL` on a throwaway PostgreSQL 17. A test skipped for want of it did not pass.

## Review Focus

1. **A `$User` formula field read by two users** shows each reader their own value, and the compile cache is shared (one `liveKey`). Task 5: `TestGlobalFieldPerReader`.
2. **A global never crosses tenants:** a user of tenant B reading a formula `$Organization.Name` gets B's name; a forged user id of tenant A bound in B reads blank. Task 5: `TestGlobalTenantIsolation`.
3. **A request that sends the field as null keeps null;** one that omits it gets the default; an update gets none. Task 7: `TestDefaultOnlyWhenOmitted`.
4. **A default on a field the caller can't edit or read** is still set, and the caller's response does not leak it. Task 7: `TestDefaultHiddenField`.
5. **A `HYPERLINK` to `JaVaScRiPt:alert(1)`, `java\tscript:`, ` javascript:` or `&#106;avascript:`** renders as text in the app; the server gives a runtime error for each that decodes to a `javascript` scheme. Task 3 (engine), Task 10 (`formula-markup.test.ts`).
6. **A pathological REGEX** (`(a+)+$`, 1,001 characters, depth 21, `a{1000}{1000}`, a mid-pattern flag) fails at save with a message, not at read. Task 3: `TestRegexBounds`.
7. **A user who clears a pre-filled default** saves null, and the server does not apply the default again. Task 10 (`form-state` test) and Task 7 (`TestDefaultOnlyWhenOmitted`).

---

### Task 1: Record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-64-formula-functions-defaults.md`
- Create: `openspec/changes/plan-64-formula-functions-defaults/{proposal.md,tasks.md,specs/formula-functions-defaults/spec.md}`

- [ ] **Step 1:** Write the record in the shape of `docs/compat/plan-61-formula-fields.md`: sources S1–S10 (the Help pages the spec names, read 2026-12-16, with their help ids), decisions D64-01… (one per spec section: contexts, each global, each function, default types, storage, when, where, order, result, describe, app, dry run), gaps G64-01… The spec already names G64-03 (markup format), G64-05 (VLOOKUP order), G64-06 (explicit null), G64-07 (non-editable target), G64-08 (runtime error blank), G64-09 (inactive currency rate), G64-10 (reconcile), G64-11 (unconfirmed context cells); add the out-of-scope items (GEOLOCATION/DISTANCE, TIMEVALUE/Time defaults, `$Setup`, `$Label`, `$Permission`, `$Api`, relationship paths below a global) as gaps with their reason. Mark each claim `documented` or `assumed`.
- [ ] **Step 2:** Confirm from the SOAP describe page (S1 of Plan 61) that `defaultValueFormula` and `defaultedOnCreate` are the describe properties; record the result as D64 with its source.
- [ ] **Step 3:** OpenSpec change: proposal (why, what, out), tasks (this plan's 12 tasks), and a spec of requirements with scenarios that mirror the Review Focus items.
- [ ] **Step 4:** Commit: `docs(plan-64): record and OpenSpec change`.

### Task 2: Engine — globals, default context, function contexts

**Files:**
- Create: `internal/formula/globals.go`, `internal/formula/globals_test.go`, `internal/formula/contexts.go`, `internal/formula/contexts_test.go`
- Modify: `internal/formula/types.go` (`ContextDefault`), `parser.go` (`$Name.Field` instead of the refusal at `:41`), `ast.go` (a `Global` node), `check.go` (field references refused in `ContextDefault`; context table lookup in `call`), `resolver.go` (`User()`, `Tenant()` on `Resolver` and `sizeResolver`), `table.go` (`BindUser`, `User`, `Tenant` from `snap.Tenant`), `eval.go` (`Env.User`), `evalall.go` (bind it), `check.go` (`Checked.ReadsUser`, set for any global or VLOOKUP, as `Volatile` is), `internal/dryrun/validation.go` (`exportTestable` skips a rule with `ReadsUser`, so a `$User` rule in a bundle never reaches `EvalAll` unbound)

**Interfaces:**
- `Resolver` gains `User() string` and `Tenant() string` (SQL of a bound text argument). `sizeResolver` returns its worst-case placeholder. `TableResolver.Tenant()` binds `snap.Tenant`; `User()` binds the id given to `BindUser` or records a configuration error.
- `Env{Now, Zone, User}`.
- `funcContexts map[string][]Context` in `contexts.go`; a function absent from it is allowed everywhere (Plan 60's set). The message: `"<NAME> is not available in <formula fields|validation rules|default values>"`, code `CodeUnsupportedFunction`.

- [ ] **Step 1:** Write failing tests: parse `$User.Id`, `$Organization.Name`, `$System.OriginDateTime`; refuse `$User.Manager.Name`, `$Setup.X__c.Y__c`, `$Label.X`, `$Permission.X`, `$Api.X`, `$Foo.Bar` with `CodeUnsupportedFunction` and a message naming the global; refuse a field reference in `ContextDefault`; type of `$User.IsActive` is `TBool`, of `$Organization.Name` is `TText`.
- [ ] **Step 2:** Implement. A global field is any field the snapshot's `User`, `Profile`, `UserRole` or `Organization` object serves, its type from the field kind as for an ordinary reference; a field without a physical column (formula, compound) is refused. SQL, with tables from the catalog's `TableSQL()` and columns from `metadata.Field.Column`, sanitized with `pgx.Identifier`:
  - `$User.F`: `(SELECT u.<col> FROM <User table> u WHERE u.tenant_id=<Tenant()> AND u.id=<User()>)`
  - `$Profile.F`: through the user's `profile_id`; `$UserRole.F`: through `user_role_id` (NULL role reads blank); `$Organization.F`: the organization row of `<Tenant()>`. Every join repeats the tenant filter.
  - `$System.OriginDateTime`: literal `'1900-01-01 00:00:00+00'::timestamptz`.
- [ ] **Step 3:** Fix every `Resolver` implementer `go vet ./...` reports (at least `formula.sizeResolver`, `formula.TableResolver`, `soql.formulaResolver`, `platform.storedRuleResolver` through embedding). In `soql.formulaResolver` bind from the compiler's formula options (Task 5 sets them; here return a configuration error when unset).
- [ ] **Step 4:** Database tests (`globals_test.go`): each global against seeded rows; a user with no role; a second tenant's user id bound in the first tenant reads NULL. A dry-run test: a bundle rule `$User.IsActive` is skipped by `exportTestable`, not failed.
- [ ] **Step 5:** `go test -p 2 ./internal/formula`, `go vet ./...`, `gofmt -l .`; commit `feat(formula): globals and a default-value context`.

### Task 3: Engine — INCLUDES, REGEX, HYPERLINK, IMAGE, CURRENCYRATE

**Files:**
- Create: `internal/formula/funcs_more.go`, `funcs_more_test.go`, `regex_check.go`, `regex_check_test.go`
- Modify: `internal/formula/funcs.go` (register; shrink `unsupported` to `GEOLOCATION`, `DISTANCE`, `TIMEVALUE`, `GETSESSIONID`), `contexts.go`, `check.go` (literal checks on the AST in `call`), `bind.go` (a multi-select picklist binds only as INCLUDES's first argument, or inside `PRIORVALUE` there, the way `ISPICKVAL` binds a picklist; no new `Type`, so `emit.go`'s per-type arrays stay)

- [ ] **Step 1:** Failing tests, Eval and golden SQL, for each function:
  - `INCLUDES(ms, "A")` on `A;B`, `AB;C`, blank; second argument not a literal or empty refused; first argument not a multi-select picklist refused.
  - `REGEX(t, "[0-9]{3}")`: whole-text match (`123` true, `1234` false), blank false, a text with a newline; non-literal pattern refused; refused with a message: any flag group (`(?i)`, `a(?s)b`), named groups, `\Q…\E`, `\z`, `\A`, `\b`, Unicode classes `\p{..}`/`\pN`, `.` (newline semantics differ; `[^\n]` is the documented way); `TestRegexBounds`: length 1,001, depth 21, `(a+)+`, `(a*)*`, a counted repetition over 1,000, nested counted repetition.
  - `HYPERLINK(url, name[, target])`: exact wire string with `html.EscapeString` on URL and NAME, target `_blank` by default; a URL that starts with `javascript:` after removing `[\x00-\x20]` and lower-casing gives a runtime error (`java\tscript:`, ` JAVASCRIPT:` included).
  - `IMAGE(url, alt[, h, w])`: exact wire string, attributes omitted when not given; refused outside formula fields.
  - `CURRENCYRATE("EUR")`: stored rate; unknown code 1.0; single-currency tenant the constant 1; non-literal argument allowed (it is bound).
- [ ] **Step 2:** Implement in `funcs_more.go`. REGEX: check the literal on the raw text for refused syntax, parse it with `regexp/syntax.Parse(p, syntax.Perl)`, and accept only an allowlist of `syntax.Op`s (literal, char class, concat, alternate, capture, star, plus, quest, bounded repeat, begin/end text refused inside) within the bounds; emit `(<text> ~ ('^(?:' || <pattern SQL> || ')$'))` with blank → false. CURRENCYRATE: `coalesce((SELECT c.conversion_rate FROM sc_setup.currency_types c WHERE c.tenant_id=<Tenant()> AND c.iso_code=<arg>),1)`, or `1` when `!snap.MultiCurrency`.
- [ ] **Step 3:** A test compares `CURRENCYRATE` with `soql` `convertCurrency` on one seeded tenant.
- [ ] **Step 4:** Checks as Task 2; commit `feat(formula): INCLUDES, REGEX, HYPERLINK, IMAGE and CURRENCYRATE`.

### Task 4: Engine — VLOOKUP

**Files:**
- Create: `internal/formula/vlookup.go`, `vlookup_test.go`
- Modify: `parser.go` (`$ObjectType.Obj.Fields.F` only as a VLOOKUP argument), `contexts.go`

- [ ] **Step 1:** Failing tests: returns the field of the first record by `Id` whose `Name` equals the value; no match blank; refused when the object is standard, the lookup field is not `Name`, the value type differs from `Name`'s, the two `$ObjectType` arguments name different objects, the returned type is not one the record lists, or outside validation rules. A second tenant's matching record is never read.
- [ ] **Step 2:** Implement: `(SELECT v.<ret> FROM <TableSQL()> v WHERE v.tenant_id=<Tenant()> AND v.<name>=<value> ORDER BY v.id LIMIT 1)`, without sharing, as a cross-object formula reads; the returned field needs a physical column; mark `ReadsUser` (it needs a bound evaluation).
- [ ] **Step 3:** Checks; commit `feat(formula): VLOOKUP in validation rules`.

### Task 5: Callers bind the running user and tenant

**Files:**
- Modify: `internal/soql/source_formula.go` and the formula options the compiler carries (user and tenant from the principal), `internal/validation/enforce.go`, `internal/platform/validation_rule_preview.go`, `internal/dryrun/validation.go` (compile only; bind nothing, refuse evaluation of a formula with globals there), the worker's principal path if `go vet` or tests show one
- Create: `internal/platform/formula_globals_test.go`

- [ ] **Step 1:** Failing tests: `TestGlobalFieldPerReader` (a formula field `$User.Username` read by two users over REST and SOQL, one compile), `TestGlobalTenantIsolation`, a validation rule `$Profile.Name = "Standard User"` refusing a write for that profile only, a REGEX rule refusing a write on REST, Collections and Composite.
- [ ] **Step 2:** Bind `p.User` (`BindUser`, `Env.User`, the SOQL formula options) everywhere a formula is evaluated; the tenant comes from the snapshot, and a test asserts `p.Tenant == snap.Tenant` where both exist. Compile-only paths (deploy, dry run, Setup syntax check) stay unbound.
- [ ] **Step 3:** `go test -p 2 ./internal/formula ./internal/soql ./internal/validation`, focused platform tests (`-run 'Global|Regex'`, `-timeout 60m`); commit `feat(formula): bind the running user in reads and rules`.

### Task 6: Catalog, deploy, retrieve and describe

**Files:**
- Modify: `internal/metadata/model.go` (`DefaultValueFormula *string`; a `DefaultReason` beside it, `json:"-"`), `definition.go` (`DefaultedOnCreate` true when set), `fieldspec.go` (`FieldInput.DefaultFormula` for Currency, Date, DateTime, Email, Number, Percent, Phone, Picklist, Text, TextArea, Url; `Default` unchanged), `cmd/salescompel/schema.go` (a flag for the default formula), `internal/metadeploy/fields.go` (create and `updateField`: `defaultValue` on every type but Checkbox becomes `DefaultFormula`; a redeploy adds, changes or removes it), `internal/metadeploy/generate.go` (retrieve emits `defaultValue`), `internal/formula/fields.go` (`liveKey` hashes each default formula; `Live`'s early return also checks for them; the default reasons are part of `liveResult` and restored on a cache hit)
- Create: `internal/formula/defaults.go` (`CompileDefault`, in `ContextDefault` with the field's return type, a picklist as Text; `Live` stores only the stored-not-enforced reason), `defaults_test.go`, `internal/metadeploy/default_formulas_test.go`, `internal/metadata/definition_default_test.go`

- [ ] **Step 1:** Failing tests: a definition JSON from before this plan decodes unchanged; one with `defaultValueFormula` round-trips; deploy of `TODAY()+7` on a Date field, `$User.Email` on Email, `"New"` on a picklist; a picklist with a value-set `default` and no `defaultValue` keeps its value default; a redeploy that changes or drops `defaultValue` changes or drops it; a syntax error fails the component with the engine's message; `GEOLOCATION(...)` stores with an Info message, and the reason survives a second catalog load (cache hit); retrieve returns `defaultValue`; the schema command sets it; describe shows `defaultValueFormula` and `defaultedOnCreate` true, and omits `defaultValueFormula` elsewhere.
- [ ] **Step 2:** Implement.
- [ ] **Step 3:** `go test -p 2 ./internal/metadata ./internal/formula ./internal/metadeploy`; commit `feat(metadata): default-value formulas in the catalog`.

### Task 7: Defaults on create

**Files:**
- Create: `internal/records/defaults.go`, `defaults_test.go`
- Modify: `internal/records/write.go` (one call in `insertRecord`, logic in `defaults.go`; `write.go` is at 450 lines), `values.go` (`defaultsFor` takes the caller's `given` set from before any default is merged, so a formula default on an unreadable field goes to `hidden`, not to `Validate`; picklist fallback), the request-time setter `records.WithRequestTime(ctx, t)` called once per request where the platform opens the request's transaction (`internal/platform/runtime.go`); without it, one `time.Now()` per create

- [ ] **Step 1:** Failing tests: `TestDefaultOnlyWhenOmitted` (absent → default, explicit null → null, update → none); picklist formula result active → used, inactive or unknown → value-list default, else blank; runtime error → blank; a Text result longer than the field, an invalid Email or URL result → blank; Percent stores the formula's number; `$User.Email`; `TODAY()` in the user's zone near midnight; one `NOW()` for every record of one Collections request; `TestDefaultHiddenField`; data load, setup objects and system writes get none.
- [ ] **Step 2:** Implement `formulaDefaults(ctx, db, p, o, data)`: return at once for `p.Load`, a setup object or a system write; collect the fields with an accepted default that `data` does not name; compile them through the per-tenant cache; evaluate them in one `formula.EvalAll` call with `Env{Now: requestTime(ctx), Zone: p.Location, User: p.User}`; round to the field scale; blank any value `Validate` would refuse; hand them to `defaultsFor` with the original `given`.
- [ ] **Step 3:** `go test -p 2 ./internal/records -run Default`; commit `feat(records): apply default-value formulas on create`.

### Task 8: API — defaultValues endpoint and create paths

**Files:**
- Create: `internal/platform/http_default_values.go`, `default_values_test.go`
- Modify: the route table, `api/candidate-openapi.yaml` (path with `x-source`), `locales/messages/*` for any new problem message

- [ ] **Step 1:** Failing tests: `GET candidate/sobjects/{object}/defaultValues` returns the caller's evaluated defaults for readable fields only; 403 without create permission; 404 for an unknown object; REST, Collections, Composite and Bulk creates without the field read the default back; the Node contract test finds the path with `x-source`.
- [ ] **Step 2:** Implement through `records` (a read-only `EvalDefaults` that shares Task 7's code), never a second evaluator.
- [ ] **Step 3:** Focused platform tests (`-run 'DefaultValues|CreateDefault'`, `-timeout 60m`), Node contract test; commit `feat(platform): defaultValues endpoint`.

### Task 9: Dry run

**Files:**
- Create: `internal/dryrun/default_formulas.go` (compiles each CustomField `defaultValue` of the bundle against the target catalog with `formula.CompileDefault`, as `validation.go` compiles rules; a default refused for an out-of-scope feature is `formula-not-live`, Blocker; an accepted one adds nothing), `internal/dryrun/default_formulas_test.go`; `rules.go`'s static matchers stay; fixtures under `compat/fixtures/plan-44/` if a case needs one

- [ ] **Step 1:** Failing tests for both cases; **Step 2:** implement; **Step 3:** `go test -p 2 ./internal/dryrun`; commit `feat(dryrun): default-value formulas`.

### Task 10: Web app

**Files:**
- Create: `web/src/records/formula-markup.ts` (pure parser and URL check), `web/src/records/FormulaMarkup.vue`, `web/test/formula-markup.test.ts`, `web/test/form-state-defaults.test.ts`
- Modify: `web/src/records/form-state.ts` (`open` pre-fills from `defaultValues` on create only; save sends null for a cleared field that has a `defaultValueFormula`, instead of omitting it as an empty `defaultedOnCreate` field), `web/src/records/FieldValue.vue` (renders Text formula values through `FormulaMarkup`), `locales/messages/*`

- [ ] **Step 1:** Failing `node --test` tests: the form state pre-fills; a cleared value sends null; edit never calls `defaultValues`; `formula-markup.ts` yields a link for `http`, `https`, `mailto` and relative URLs and an image for `http`, `https` and relative; text for `javascript:`, `JaVaScRiPt:`, `java\tscript:`, ` javascript:`, `&#106;avascript:`, `vbscript:`, `data:`, `//host`, and any string that is not exactly one of the two shapes. A Playwright test for the pre-fill runs in CI only.
- [ ] **Step 2:** Implement without `v-html`: decode the five HTML entities the server writes, then accept only by `new URL(href, location.origin).protocol`; links get `rel="noopener"`.
- [ ] **Step 3:** `npm test`, `npm run build` in `web/`; commit `feat(web): default values in the form and formula links and images`.

### Task 11: Acceptance step and client checks

**Files:**
- Create: `compat/clients/node/src/candidate-formula-defaults.ts` and its registration, the Python client step beside the existing ones if the record's client list asks for it
- Modify: the Node client's api-group coverage registration, as Plan 62's step does. If registering it needs a change under `scripts/` or `.github/`, stop and ask the Director first.

- [ ] **Step 1:** jsforce and simple-salesforce create without the field and read the default; a REGEX rule refuses a write; a Playwright test for the pre-fill (CI only).
- [ ] **Step 2:** `npm run typecheck`, `npm run format:check` and the focused tests in `compat/clients/node`; commit `test(compat): Plan 64 acceptance step`.

### Task 12: Records, compatibility page, final review

**Files:**
- Modify: `docs/compat/plan-64-formula-functions-defaults.md` (final), `docs/compatibility.md` (formulas row: what is now enforced, what stays stored), `docs/paths/README.md` (Plan 64 note), `openspec/changes/plan-64-formula-functions-defaults/tasks.md` (ticked)

- [ ] **Step 1:** Update the docs; **Step 2:** whole-branch review by a strong model, findings folded in; **Step 3:** `sh scripts/check-file-size.sh`, `scripts/check-dco.sh upstream/main HEAD`, `npm --prefix compat/clients/node run check`; commit `docs(plan-64): records and compatibility page`.
