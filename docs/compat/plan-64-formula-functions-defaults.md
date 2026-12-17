# Plan 64 — Default-value formulas, globals and remaining functions: compatibility record

Status: 2026-12-17, final. All 12 tasks of the plan are done. Task 1 wrote
S1–S11, D64-01…20 and G64-01…18; Tasks 2–11 built the feature; Task 12 added
G64-19, the deviations, the operator guide and the evidence. Design in the
[spec](../superpowers/specs/2026-12-16-plan-64-formula-functions-defaults-design.md), tasks
in the [plan](../superpowers/plans/2026-12-16-plan-64-formula-functions-defaults.md).
Builds on Plan 60 ([record](plan-60-formula-engine.md)) and Plan 61 ([record](plan-61-formula-fields.md)).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). Public Salesforce Help pages were read in a
browser on 2026-12-16 and are paraphrased. No Salesforce org was used: the contributor has
no access to the reference org (G61-01).

- `documented`: a public Salesforce page, read on 2026-12-16, states it.
- `assumed`: a candidate choice. A gap says what would settle it.

## Reference review

| Source | What it states |
|---|---|
| S1, Help, VLOOKUP | Returns a field of the first record on a custom object whose Name matches a value. Available only in validation rules. The fields are written with `$ObjectType`; the lookup field must be the object's Name field, and the value must match its type. The returned field may be an auto number, roll-up summary, lookup, master-detail, checkbox, date, date/time, email, number, percent, phone, text, text area or URL field. When several records match, the first one's value is returned. A field or object the function names can't be deleted. |
| S2, Help, REGEX | Compares a text field with a regular expression and is true when the whole text matches. Uses Java's syntax. Not available in formula fields; capture groups have no effect. |
| S3, Help, INCLUDES | True when a multi-select picklist's value includes the given text. The text must be a literal and can't be empty. |
| S4, Help, HYPERLINK | Builds a link from a URL, a friendly name and an optional target window. JavaScript is not allowed in the URL. |
| S5, Help, IMAGE | Shows an image from a URL with alternate text and an optional height and width. Available in formula fields (and email templates) only. |
| S6, Help, CURRENCYRATE | Returns the conversion rate of a currency code to the corporate currency. An unknown code gives 1.0. |
| S7, Help, DISTANCE (with GEOLOCATION) | Distance between two locations in miles or kilometres. Read for scope only: out of this plan (G64-12). |
| S8, Help, "Default Field Values" | A default is a value or formula applied when a record is created, shown on the edit page before the user saves, and the user can change it. Defaults can't reference other fields of the record. |
| S9, Help, "Default Field Value Considerations" | Defaults apply on create only. A Checkbox default is checked or unchecked. A picklist default formula falls back to the value list's default when its result is not a valid value. Fields hidden by field-level security stay available to the default formula. Lead conversion does not execute default values. |
| S10, Help, "Global Variables" | Lists `$User`, `$Profile`, `$UserRole`, `$Organization`, `$System.OriginDateTime`, `$Setup`, `$Label`, `$Permission`, `$Api` and `$ObjectType`, and the contexts where each is available. `$User` describes the running user. |
| S11, SOAP API Developer Guide, DescribeSObjectResult, Field | `defaultedOnCreate` (boolean) says whether the field is defaulted when created: the platform assigns a value when the `create()` call does not pass one. `defaultValueFormula` (string) holds the default specified for the field; when none is specified, the property is not returned. |

## Decisions

| ID | Question | Decision | Basis |
|---|---|---|---|
| D64-01 | Contexts | A third context for default values beside formula fields and validation rules. REGEX: not in formula fields. IMAGE: formula fields only. VLOOKUP: validation rules only. INCLUDES, HYPERLINK and CURRENCYRATE: everywhere. A call elsewhere fails with `function-context` and a message naming the context, and the save is refused. A formula field read by another formula is checked as a formula field, the context it was saved in. | documented for REGEX, IMAGE, VLOOKUP (S1, S2, S5); the other cells assumed (G64-11) |
| D64-02 | Field references in a default | Refused: "Default values can't reference fields of the record". | documented (S8) |
| D64-03 | `$User`, `$Profile`, `$UserRole`, `$Organization` | Any stored field of the catalog's User, Profile, UserRole or Organization object, read for the running user and the tenant without field permissions or sharing. A user without a role reads blank `$UserRole` fields. A relationship path below a global is refused. | documented (S10) for the globals; the blank role and the refusal assumed (G64-13) |
| D64-04 | `$System.OriginDateTime` | The DateTime 1900-01-01 00:00:00 UTC. | documented (S10) |
| D64-05 | A formula field that reads `$User` | Each reader sees their own value. | documented (S10: `$User` is the running user) |
| D64-06 | INCLUDES | True when the semicolon-separated value holds the literal exactly; the first argument a multi-select picklist (or its PRIORVALUE in a validation rule). | documented (S3) |
| D64-07 | REGEX | Whole-text match; blank text false; the pattern a literal, checked at save. Constructs whose meaning differs between Java and PostgreSQL are refused with a message, and patterns are bounded in length, nesting and repetition. | documented (S2) for the match; the subset and bounds assumed (G64-02) |
| D64-08 | HYPERLINK | Returns text `<a href="URL" target="TARGET">NAME</a>`, URL and NAME HTML-escaped, TARGET `_blank` when omitted. A `javascript:` URL is a runtime error. The app shows a link for http, https, mailto and relative URLs only, and only for a field whose formula's top-level call is HYPERLINK; a target other than `_blank`, `_self`, `_parent` or `_top` opens a new tab. | documented (S4) for no JavaScript; the format assumed (G64-03) |
| D64-09 | IMAGE | Returns text `<img src="URL" alt="ALT" height="H" width="W" border="0"/>`, height and width omitted when not given. The app shows an image for http, https and relative URLs only, and only for a field whose formula's top-level call is IMAGE. | documented (S5) for the context; the format assumed (G64-03) |
| D64-10 | VLOOKUP | The first matching record by Id, read without sharing, within the tenant; no match or a blank value reads blank. The returned field is one of S1's types and has a stored value (no formula field). The rule's two `$ObjectType` fields count as references, so deleting either field or the object is refused while a rule names them. The dry run skips such a rule, as one that reads a global. | documented (S1) for the contexts, the types, "first record" and deletion; the order assumed (G64-05); the comparison and currency assumed (G64-18) |
| D64-11 | CURRENCYRATE | The stored conversion rate; an unknown code 1.0; every code 1.0 in a single-currency org. | documented (S6) for unknown codes; inactive codes keep their rate, assumed (G64-09) |
| D64-12 | Default types | Checkbox (true/false), Currency, Date, DateTime, Email, Number, Percent, Phone, Picklist, Text, TextArea, URL. | documented (S9) for Checkbox; Time out (G64-14) |
| D64-13 | Storage | The field definition's optional `defaultValueFormula`; no migration. A deploy's `defaultValue` is a formula on every type that takes one (D64-12); retrieve returns it. On other types it stays a plain default, as before this plan. Forward-only: an older server can't read a definition that carries it. | design |
| D64-14 | When | On create, for fields the request does not name. A request that sends the field, null included, keeps what it sent. Never on update. | documented (S9) for create only; explicit null assumed (G64-06) |
| D64-15 | Where | Every create path (REST, Collections, Composite, Bulk, the app). Not setup objects, system writes or the data load. | documented (S9: lead conversion runs none) for the load by analogy; assumed (G64-15) |
| D64-16 | Field-level security | A hidden field is still available to the formula, and the target field is set even when the user can't edit it. | documented (S9) for hidden fields; the target assumed (G64-07) |
| D64-17 | Result | A runtime error, a Text result longer than the field, or an Email or URL result the field would refuse leaves the field blank. A picklist result that is not an active value falls back to the value list's default, else blank. A Percent default stores the number the formula yields. | documented (S9) for the picklist fallback; the rest assumed (G64-08, G64-04) |
| D64-18 | Describe | `defaultValueFormula` holds the formula text and `defaultedOnCreate` is true; other fields omit `defaultValueFormula`, as D61-03 omits `calculatedFormula`. | documented (S11) |
| D64-19 | The app | The new-record form pre-fills the caller's defaults from `GET candidate/sobjects/{object}/defaultValues`; the user can change or clear them, and a cleared value is saved as null. | documented (S8) for the pre-fill |
| D64-20 | Dry run | A default the engine accepts is supported; one refused for an out-of-scope feature is `formula-not-live`, a blocker. | design, as D61-12 |

## Gaps

| ID | Gap | What would settle it |
|---|---|---|
| G64-01 | Closed: the describe properties of a default (D64-18) were read in a browser on 2026-12-16 (S11). | Settled. |
| G64-02 | REGEX accepts a subset of Java's syntax, bounded at save. | An org run of the refused constructs. |
| G64-03 | The exact text HYPERLINK and IMAGE return over the API. | An org read of such a formula field. |
| G64-04 | A Percent default stores the number the formula yields, as a client's value is stored. | An org run. |
| G64-05 | Which record VLOOKUP returns when several match. | An org run with duplicates. |
| G64-06 | A create that sends a defaulted field as null keeps null. | An org run. |
| G64-07 | A default is set on a field the user can't edit. | An org run with field-level security. |
| G64-08 | A default's runtime error, or a result the field refuses, leaves the field blank. | An org run. |
| G64-09 | CURRENCYRATE of an inactive currency. | An org run with multi-currency. |
| G64-10 | Migration reconcile treats a formula default as not predictable. | Plan 46 review. |
| G64-11 | INCLUDES, HYPERLINK and CURRENCYRATE in every context. | Each function's page per context, or an org run. |
| G64-12 | GEOLOCATION and DISTANCE: Geolocation fields are stored, not enforced. | A plan for compound location fields. |
| G64-13 | `$UserRole` without a role, and paths below a global (`$User.Manager.Name`), refused. | An org run; a later plan for paths. |
| G64-14 | TIMEVALUE and Time defaults: the engine has no Time type. | A plan adding Time. |
| G64-15 | The data load applies no defaults. | An org data load run. |
| G64-16 | `$Setup` and `$Label`: custom settings and custom labels are stored only as XML. | Plans that store them. |
| G64-17 | `$Permission`, `$Api` and `$ObjectType` outside VLOOKUP. | Later plans. |
| G64-18 | VLOOKUP compares Name exactly (case and spaces count), and refuses a currency roll-up in a multi-currency tenant, as a parent's currency field is refused. | An org run. |
| G64-19 | The dry run tests a validation rule against the raw CSV cell (`ruleCell` in `internal/dryrun/validation.go`). The value check trims each part of a multi-select cell, so `A; B` passes it, but the rule then reads `A; B` as is: `INCLUDES(ms, "B")` sees ` B` and is false. A write stores the canonical `A;B`, where it is true. The dry run can report a rejected row the load would not, or miss one. | Canonicalise a multi-select cell in the dry run as the write path does (a later fix). |

## Deviations from the plan and the spec

1. **Property name.** The spec named the stored property `defaultFormula`.
   The definition and describe share `defaultValueFormula` instead, as
   `calculatedFormula` serves both (D61-03). A definition without the key
   reads as before, so no migration runs (D64-13). The `salescompel schema`
   input keeps `defaultFormula` and `--default-formula`.
2. **Compiled per tenant, not stored compiled.** The catalog keeps only the
   formula's source. The create path compiles each object's defaults once
   per request and caches the result per tenant; the catalog check keeps
   only the reason a default stays stored.
3. **The tenant comes from the snapshot.** A default has no row, so
   `CURRENCYRATE`, `VLOOKUP` and the globals filter on the snapshot's
   tenant, bound as an argument, not on a row's `tenant_id`. Only the
   running user is a new input.
4. **REGEX is bounded at save, not by a timeout.** The spec's risk section
   relied on the statement timeout. Instead a pattern is refused at save
   when it is longer than 1,000 characters, nests groups more than 20 deep,
   repeats a repeated part (`(a+)+`), counts more than 255 (PostgreSQL's
   limit, not the plan's 1,000), or expands past 4,000 characters (D64-07,
   G64-02).
5. **Deploy reads `defaultValue` as a formula on every type that takes one**
   (D64-12), not on every type but Checkbox. A Checkbox's or multi-select
   picklist's `defaultValue` stays a plain default, as before this plan. A
   picklist's value-list default stays on its value set, so an existing
   picklist deploy keeps working. On an existing standard field, or one
   records can't set on create, a `defaultValue` is not applied and the
   deploy reports an Info message instead of failing. Redeploying an
   existing field of another type (for example Long Text Area) with a
   `defaultValue` fails, as creating one does.
6. **The link and image component** lives in `web/src/records/`, beside the
   value renderer, with its parsing in a plain `.ts` module that the Node
   test runner covers.
7. **Context refusals use `function-context`.** The plan named
   `unsupported-function` for a function called outside its contexts. That
   code marks a feature a later plan adds, so the formula would be stored
   and not applied. `function-context` is used instead, so the save is
   refused: the documentation refuses these contexts for good (D64-01).

## Operator guide

- A default is deployed as a CustomField's `defaultValue`, which holds a
  formula on every type but Checkbox; retrieve returns it. `salescompel
  schema field create --default-formula` sets one too. A redeploy that changes or
  drops `defaultValue` changes or drops the default.
- A default with a syntax or type error fails its component. One refused
  only for a feature a later plan adds is stored with an Info message
  that says it is not applied and why, and the dry run reports it as `formula-not-live`.
  A function the context refuses (D64-01) fails the component.
- In the dry run, `CURRENCYRATE` reads the conversion rates of the dry-run
  database's tenant, as it reads the stored rates on a live server (D64-11).
- `GET /services/data/v65.0/candidate/sobjects/{object}/defaultValues`
  returns the caller's evaluated defaults for the fields they can read. It
  needs create permission on the object. A field whose formula gives blank
  or an error is left out.
- Defaults apply on create only, for fields the request does not name. The
  data load, setup objects, system writes and lead conversion apply none.
- **Forward-only.** An older server can't read a field definition that
  carries `defaultValueFormula`. Don't roll back past this plan once a
  default is stored.

## Evidence

Go tests unless marked. Commits on branch `plan-64-formula-functions-defaults`.

| Task | Commit | Tests |
|---|---|---|
| 1 Record and OpenSpec change | `689ab928`, `3ecbc103` | none (docs) |
| 2 Globals, default context, function contexts | `10c1b2ce` | `internal/formula`: `TestParseGlobalReferences`, `TestGlobalRefusals`, `TestGlobalTypesAndReads`, `TestDefaultContextRefusesFields`, `TestGlobalUnboundUser`, `TestGlobalEvalSeeded`, `TestGlobalEvalOtherTenant`, `TestFunctionContexts`; `internal/dryrun`: `TestDryRunGlobalRuleSkipped`; `internal/platform`: `TestFormulaFieldGlobalsRead`; `internal/metadeploy`: `TestDeployGlobalUserLive` |
| 3 INCLUDES, REGEX, HYPERLINK, IMAGE, CURRENCYRATE | `36fdfc1d` | `internal/formula`: `TestIncludesCheck`, `TestIncludesStoredRows`, `TestIncludesEval`, `TestMoreFunctionChecks`, `TestMoreFunctionsSQL`, `TestMarkupEval`, `TestCurrencyRateEval`, `TestRegexRefusals`, `TestRegexAccepted`, `TestRegexBounds`, `TestRegexWalkAllowlist`, `TestRegexCompileRefusals`, `TestRegexEval`; `internal/soql`: `TestCurrencyRateMatchesSOQL` |
| 4 VLOOKUP | `722891ad` | `internal/formula`: `TestVlookupCheck`, `TestVlookupRefusals`, `TestVlookupSQL`, `TestVlookupEval`; `internal/validation`: `TestValidationVlookupReferences` |
| 5 Bind the running user | `6d7b316a` | `internal/platform`: `TestGlobalFieldPerReader`, `TestGlobalTenantIsolation`, `TestGlobalProfileRuleRefusesProfile`, `TestRegexRuleOnWritePaths`, `TestGlobalRuleTestPerCaller` |
| 6 Catalog, deploy, retrieve, describe | `2097a2a2` | `internal/metadata`: `TestDefinitionWithoutDefaultFormula`, `TestDefinitionDefaultFormulaRoundTrip`, `TestDescribeOmitsDefaultFormula`, `TestBuildFieldDefaultFormula`, `TestDefaultFormulaCatalogTx`; `internal/formula`: `TestCompileDefault`, `TestLiveDefaultReasons`; `internal/metadeploy`: `TestDeployDefaultFormulas`, `TestDeployDefaultFormulaRefusedFields`, `TestRetrieveStaleDefaultValue`, `TestDeployPicklistValueSetDefault`, `TestDeployDefaultFormulaProblems`; `cmd/salescompel`: `TestSchemaDefaultFormula` |
| 7 Defaults on create | `3867b41f` | `internal/records`: `TestDefaultOnlyWhenOmitted`, `TestDefaultPicklistFallback`, `TestDefaultBlankOnBadResult`, `TestDefaultNumberScale`, `TestDefaultUserEmail`, `TestDefaultTodayInUserZone`, `TestDefaultOneNowPerRequest`, `TestDefaultCompileOncePerRequest`, `TestDefaultHiddenField`, `TestDefaultNotInLoadSetupOrSystem`, `TestDefaultOnHookedObject`, `TestDefaultNotInLeadConversion`, `TestDefaultHiddenOnHookedObject` |
| 8 defaultValues endpoint and create paths | `7effc360` | `internal/records`: `TestDefaultValuesRead`, `TestDefaultValuesAccess`; `internal/platform`: `TestDefaultValuesEndpoint`, `TestCreateDefaultEveryPath`, `TestOpenAPIDefaultValues` |
| 9 Dry run | `91675457` | `internal/dryrun`: `TestDryRunDefaultFormulas`, `TestStoredDefaultOnlyForDefaultInfo` |
| 10 Web app | `1d2d0f28` | Web, Node test runner: `web/test/formula-markup.test.ts`, `web/test/form-state-defaults.test.ts` |
| 11 Acceptance step | `797abd6c` | Node: `compat/clients/node/test/candidate-formula-defaults.test.ts`; acceptance step `formula/default-values` in the oauth gate ([candidate-formula-defaults.ts](../../compat/clients/node/src/candidate-formula-defaults.ts)): deploys two defaulted fields and a REGEX rule on Account, checks describe and `defaultValues`, creates with JSforce and simple-salesforce, and checks that the rule refuses a name. Playwright: the pre-fill test in `web/test/form.spec.ts`. The step and Playwright run in CI only. |
| 12 Final review fixes | `d046c317` | `internal/formula`: `TestContextRefusalNotDeferred`, `TestInlinedFieldUsesFieldContext`; `internal/metadeploy`: `TestDeployDefaultValueOnStandardField`, `TestDeployMultiselectDefaultValue`; Web: `web/test/formula-markup.test.ts` (top-level call, link targets) |
| 12 Records and compatibility page | this commit | none (docs) |

## Sources

Salesforce Help pages, read in a browser on 2026-12-16 (article ids as noted then):
S1–S7 `platform.customize_functions_<name>` (vlookup, regex, includes, hyperlink, image,
currencyrate, distance); S8 `fields_about_default_field_values`; S9
`fields_default_field_value_considerations`; S10 `dev_understanding_global_variables`.
S11 SOAP API Developer Guide, read in a browser on 2026-12-16:
`developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_calls_describesobjects_describesobjectresult.htm`.
