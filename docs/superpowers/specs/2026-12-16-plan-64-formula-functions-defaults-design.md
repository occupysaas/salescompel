# Plan 64 — Default-value formulas, globals and remaining functions: design

Brief: [plan-64-formula-functions-defaults.md](../../paths/plan-64-formula-functions-defaults.md).
Decisions and gaps: [compatibility record](../../compat/plan-64-formula-functions-defaults.md).
Builds on Plan 60 ([record](../../compat/plan-60-formula-engine.md)) and
Plan 61 ([record](../../compat/plan-61-formula-fields.md)).

## Intent

Real orgs use default-value formulas, the `$User`-style globals and
functions that Plan 60 refuses. Each one keeps a formula stored, not
enforced. This plan makes them live where the public documentation says
they apply, and records the rest as gaps.

## Scope

In:

- Default-value formulas on create, on every API create path and in the app.
- Globals `$User`, `$Profile`, `$UserRole`, `$Organization` and
  `$System.OriginDateTime`.
- Functions `INCLUDES`, `REGEX`, `HYPERLINK`, `IMAGE`, `VLOOKUP` and
  `CURRENCYRATE`, each in the contexts the documentation allows.

Out, logged as gaps (Director, 2026-12-16: "Core, rest as gaps"):

- `GEOLOCATION` and `DISTANCE`: Geolocation fields are stored, not enforced.
- `TIMEVALUE` and Time defaults: the engine has no Time type.
- `$Setup` and `$Label`: custom settings and custom labels are kept only as
  stored XML.
- `$Permission`, `$Api`, `$ObjectType` outside `VLOOKUP`, and relationship
  paths below a global (`$User.Manager.Name`).
- Flow-only formula behavior (Plan 67).

Plan 61 already serves formula fields in list views and reports (D61-01), so
the brief's last item needs nothing here.

## Sources (Task 1)

No org: the reference trial is not available to this contributor (G61-01).
Salesforce Help pages were read on 2026-12-16 in a browser and are
paraphrased in the record: VLOOKUP, REGEX, INCLUDES, HYPERLINK, IMAGE,
CURRENCYRATE, DISTANCE, "Default Field Values", "Default Field Value
Considerations" and "Global Variables".

## Approaches

1. **Extend the engine with contexts and bound globals (chosen).** A global
   compiles to a scalar subquery keyed by one bound argument, the running
   user's id; the statement's resolver supplies it like `Now()` and
   `Zone()`. A default formula compiles in a new context that refuses
   field references and is evaluated with `EvalAll` before the write.
   Formula fields keep Plan 61's one-query design, so a `$User` formula field
   shows each reader their own value, as Salesforce documents for `$User`.
2. **Resolve globals in Go before compiling.** Substitutes literals into the
   source. Breaks Plan 61's per-tenant compile cache (D61-17), since the
   source would differ per user. Rejected.
3. **Defaults as database column defaults.** Can't read `$User` or
   `TODAY()` in the user's zone, and can't be skipped for the data load.
   Rejected.

## Design

### Contexts

`formula.Context` gains `ContextDefault`. A table per function lists the
contexts that accept it; a call outside them fails with
`CodeUnsupportedFunction` and a message that names the context, for example
"REGEX is not available in formula fields". From the documentation:

| Function | Formula field | Validation rule | Default value |
|---|---|---|---|
| INCLUDES | yes | yes | yes (no field to read; see below) |
| REGEX | no | yes | yes |
| HYPERLINK | yes | yes | yes |
| IMAGE | yes | no | no |
| VLOOKUP | no | yes | no |
| CURRENCYRATE | yes | yes | yes |

Documented: VLOOKUP only in validation rules, REGEX everywhere except
formula fields, IMAGE only in formula fields (and email templates). The other
cells are assumed from "available in all formula contexts" being the
default, and are listed in the record as unconfirmed (G64-11).

`ContextDefault` refuses every field reference of the record ("Default
values can't reference fields of the record"), since the record does not
exist yet. Globals and functions without fields remain.

### Globals

- The lexer already yields `$`; the parser reads `$Name.Field` (and
  `$ObjectType.Object.Fields.Field` inside `VLOOKUP` only).
- `$User.F`, `$Profile.F`, `$UserRole.F` and `$Organization.F` resolve
  against the catalog's `User`, `Profile`, `UserRole` and `Organization`
  objects. Any field of those objects the catalog serves is allowed; a
  relationship path below the global is refused (out of scope).
- SQL: a scalar subquery keyed by the bound running user id. `$User` reads
  `sc_setup.users`; `$Profile` joins through `users.profile_id`;
  `$UserRole` through `users.user_role_id` to `sc_setup.user_roles`
  (migration 0008); `$Organization` reads the tenant's organization row.
  Every subquery filters on `tenant_id` explicitly as well as through row-level
  security, which these `sc_setup` tables already have (0007, 0008). The read ignores field permissions and sharing, as
  Salesforce documents globals: they describe the running user and the org.
- A user with no role reads blank for every `$UserRole` field.
- `$System.OriginDateTime` is the literal DateTime 1900-01-01 00:00:00 UTC.
- `Resolver` gains `User() string`; `formula.Env` gains `User string`. Every
  implementer changes: `sizeResolver` (a worst-case placeholder, as for
  `Now()`), the SOQL resolver, the Eval resolver, and any other the plan's
  first task finds with `go vet`. Callers bind the principal's user id: SOQL
  reads (formula fields), validation rules, default values and the worker
  (the job's user). Compile-only checks (deploy, dry run, Setup syntax
  check) never evaluate, so they read no user.
- Plan 61's compile cache keys on the catalog content: the user is a bound
  argument, not part of the source. The key (`liveKey`) and the early return
  in `Live` (formula/fields.go) are extended to cover default formulas, which
  are compiled in the same pass (next section).

### Functions

- **INCLUDES(multiselect, "literal")**: true when the semicolon-separated
  value holds the literal exactly. The second argument must be a non-empty
  text literal (documented); the first a multi-select picklist field or
  `PRIORVALUE` of one in a validation rule.
- **REGEX(text, regex)**: true when the whole text matches (documented:
  the whole string, not a substring). The pattern must be a text literal so
  it can be checked at save time. It is parsed with Go's `regexp/syntax`
  (Perl flags), and constructs whose meaning differs between Java and
  PostgreSQL regular expressions are refused with a message; the rest is
  emitted as `text ~ '^(?:pattern)$'` in PostgreSQL's default
  (not newline-sensitive) mode, so `^` and `$` anchor the whole text. A blank text
  gives false. Capture groups have no effect (documented). Bounds: a pattern
  of at most 1,000 characters, nesting depth 20 and no nested unbounded
  repetition (`(a+)+`), refused at save, because no statement timeout covers
  ordinary reads.
- **HYPERLINK(url, name[, target])**: returns Text. The wire value is
  `<a href="URL" target="TARGET">NAME</a>`, with URL and NAME HTML-escaped
  and TARGET `_blank` when omitted (the format is assumed, G64-03). A URL
  with a `javascript:` scheme is a runtime error (documented: no
  JavaScript). The web app parses this exact shape and renders a link with
  `rel="noopener"` for `http`, `https`, `mailto` and relative URLs, and
  plain text otherwise.
- **IMAGE(url, alt[, height, width])**: returns Text, formula fields only.
  Wire value `<img src="URL" alt="ALT" height="H" width="W" border="0"/>`,
  height and width omitted when not given (format assumed, G64-03). The
  web app renders it as an image for `http`, `https` and relative URLs.
- **VLOOKUP(field_to_return, field_on_lookup_object, lookup_value)**:
  validation rules only. Both fields are written
  `$ObjectType.Obj__c.Fields.F__c`. The lookup object must be a custom
  object, the lookup field its `Name`, the lookup value the same type as
  `Name`, and the returned field one of the documented types. The first
  matching record by `Id` is used (the documentation says "the first
  record"; the order is assumed, G64-05). Read without sharing, like a
  cross-object formula.
- **CURRENCYRATE("ISO")**: the conversion rate of that currency to the
  corporate currency, reusing Plan 54's subquery on
  `sc_setup.currency_types` (soql/currency.go) with the code bound as an
  argument, so SOQL and Eval share it. An unknown code gives 1.0
  (documented); an inactive code keeps its stored rate (assumed, G64-09). In
  a single-currency org every code gives 1.0.

### Default values

- **Types**: Checkbox (unchanged: `true`/`false` only, documented),
  Currency, Date, DateTime, Email, Number, Percent, Phone, Picklist, Text,
  TextArea and URL. Time is out (no Time type).
- **Storage**: the field definition JSON in `sc_catalog` gains an optional
  `defaultFormula` property; `metadata.Field` gains `DefaultFormula string`.
  An absent property means no default, so existing definitions read as
  before: no migration and no definition version change. A test loads a
  definition written before this plan. Deploys and the schema commands set
  it; retrieve returns it as `defaultValue`; `fieldspec.go` stops refusing a
  default on those types.
- **Check**: compiled in `ContextDefault` with the field's return type (a
  picklist default compiles as Text), in the same catalog pass as formula
  fields (the `metadata.LiveFormulas` hook), which stores the compiled
  default on the field or a stored-not-enforced reason. A syntax or type error fails the
  deploy component; a refusal for an out-of-scope feature stores the field
  with the default kept as stored, not enforced (an Info message, as D61-10).
- **Existing defaults**: `applyDefaults` and `CreateDefault`
  (records/values.go) keep Checkbox and picklist value-list defaults. A
  picklist with a default formula uses the formula's result when it is an
  active value, else the value-list default (documented). `CreateDefault`
  stays the static part; `reconcile` (expect.go) keeps using it and treats a
  formula default as not predictable (G64-10).
- **When**: on create only, when the request does not name the field. A
  request that sends the field, null included, keeps what it sent
  (assumed, G64-06). An update never applies a default.
- **Where**: `records.create` (a new `records/defaults.go`), so REST,
  Collections, Composite, Bulk and the app all get it. Setup objects
  (`setupWrite`) get none. The data load (`p.Load`) does not apply defaults:
  the source org's records already carry their values (assumed, follows the
  documented "Lead conversion does not execute default values").
- **Order**: `create` works one record at a time; each record's defaults
  are evaluated in one `EvalAll` call before validation rules, roll-ups and
  history. `Env.Now` is the request's instant, carried in the context, so
  every record of one request sees the same `NOW()`. Field-level security doesn't stop a default
  (documented: hidden fields stay available to the default formula; the
  target field is set even when the user can't edit it, assumed G64-07).
- **Result**: a runtime error leaves the field blank (assumed, G64-08). A
  picklist result that is not an active value's API name falls back to the
  value list's default, else blank (documented).
- **Describe**: `defaultValueFormula` holds the formula text and
  `defaultedOnCreate` is true (documented in the SOAP describe page, S1 of
  Plan 61; confirm in Task 1 of the plan).
- **App**: the new-record modal pre-fills defaults from a new endpoint,
  `GET candidate/sobjects/{object}/defaultValues`, which evaluates them for
  the caller now (documented: the edit page shows the default before the
  user saves). The user can change or clear the value; the server applies a
  default only for fields the request does not name.
- **Dry run**: a default the engine accepts is supported; one refused for an
  out-of-scope feature is `formula-not-live` (a blocker, as D61-12).

## Permissions and isolation

- Globals read only the running user's own rows and the tenant's
  organization row, inside the tenant scope. Tests: a second tenant's user
  and org are never read; a user of tenant A sees A's `$Organization.Name`.
- `defaultValues` needs create permission on the object and returns only
  fields the caller can read. A default may show a `$User`, `$Profile` or
  `$Organization` value of the caller's own: that is their own data.
- The endpoint goes into `api/candidate-openapi.yaml` with `x-source`; new
  problem messages and the modal's text go through `locales/messages/` in
  every locale.
- VLOOKUP reads within the tenant only.

## Tests

- `internal/formula`: parser and checker for each global and function,
  context refusals, REGEX subset refusals, HYPERLINK/IMAGE escaping, golden
  SQL, Eval cases with blanks and errors.
- `internal/records`: defaults on create (absent, explicit null, picklist
  fallback, runtime error, `$User`, `TODAY()` in the user's zone), not on
  update, not in the load; tenant isolation of globals.
- `internal/platform`: describe properties, REST/Collections/Composite/Bulk
  creates, `defaultValues` endpoint and OpenAPI contract with `x-source`.
- `internal/metadeploy`: deploy and retrieve of default formulas, errors,
  stored-not-enforced Info.
- Web: the modal pre-fills; HYPERLINK and IMAGE render safely; a
  `javascript:` link renders as text.
- Clients: jsforce and simple-salesforce create without the field and read
  the default; a REGEX validation rule refuses a write; Playwright for the
  pre-fill (CI only).

## Files

New code goes into new files to stay under 500 lines: `formula/globals.go`,
`formula/funcs_more.go` (INCLUDES, REGEX, HYPERLINK, IMAGE, CURRENCYRATE),
`formula/vlookup.go`, `records/defaults.go`, a platform handler file for
`defaultValues`, and a web component for the link and image cell
(`web/src/components/FormulaMarkup.vue`).

## Risks

- HYPERLINK/IMAGE output is HTML in a Text value. The app never uses
  `v-html` (none today); `FormulaMarkup.vue` parses only the exact shapes
  above with a regular expression and builds the element itself. Schemes are
  checked after trimming, lowercasing and decoding HTML entities; `data:`,
  `javascript:`, `vbscript:` and protocol-relative `//` URLs render as text.
- REGEX patterns run in PostgreSQL; a pathological pattern is bounded by
  the statement timeout already in force.
