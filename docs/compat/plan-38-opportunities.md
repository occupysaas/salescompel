# Plan 38 — Opportunities: observations and decisions

Status: implementation record finalized 2026-12-02 after Tasks 1–7.
Candidate behavior is implemented; the D38 classifications below describe
reference evidence, not implementation test results. No live Salesforce
observation or compatibility certification was obtained. Acceptance steps
and browser coverage are added; first run in CI on plan-38-opportunities.
They have not run yet and are not recorded as passed.

Design: [approved Plan 38 spec](../superpowers/specs/2026-12-02-plan-38-opportunities-design.md).
Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). Only public Salesforce
documentation was consulted; descriptions are independently written.

## Reference review (2026-12-02)

All reference-org CLI authorizations have expired. No login, org request,
Setup inspection, fixture creation or client capture was attempted. There
is no observed API version, profile or client version to report. Public
Object Reference pages are rolling documentation, not a pinned org describe.

- `documented`: the fetched public source supports the stated fact.
- `assumed`: a concrete candidate choice, inference, or unverified detail;
  its reason accompanies the row. An inaccessible source is never treated
  as verification. Nothing in this record is `observed`.

Object Reference pages and two Help articles yielded substantive content.
Some other Help URLs yielded only a loading/CSS-error shell. Search results
helped locate sources; successful full-page reads are distinguished below.
G38-03 covers every unobserved D38 contract, including documented rows.

### Changelog review

Review window: since Plan 36's 2026-12-01 review through 2026-12-02, with
Plan 34's 2026-11-17 review as the earlier baseline. Consulted Winter ’27's
[Release Note Changes][changes], the [object changes index][objects-changes]
and [Sales Fundamentals index][sales-changes]; searched for Opportunity,
OpportunityContactRole, OpportunityHistory and Path.

| Area | Finding and impact | Status | Source / limit |
| --- | --- | --- | --- |
| Opportunity | The readable November sales change log mentions pipeline AI, deal-risk and scoring features. These do not supply replacement stage or picklist seeds for this plan. | documented | [Release Note Changes][changes]; the visible entries are dated before the review window. |
| OpportunityContactRole | No change in the review window was identified; this is not proof of no change. | assumed | [Object changes index][objects-changes] returned only a shell; G38-04. |
| OpportunityHistory | No change in the review window was identified. Current Object Reference includes prior amount/date fields from API 50.0; those are outside this plan's snapshot subset. | assumed | [Object changes index][objects-changes] unreadable; [OpportunityHistory][history] is readable but is not a dated changelog. |
| Path | No relevant change in the review window was identified. Record-type paths and guidance remain outside scope. | assumed | No Path match in the readable [change log][changes]; [Sales Fundamentals][sales-changes] returned only a shell. G38-04. |

No newly verified change alters the approved scope. This is a partial review;
the inaccessible indexes remain a gap, rather than a declaration of parity.

## Decisions

### D38-01 Stage table.

The fixed seed below uses the ten stages, probabilities and open/won/lost
classification in Help's [default standard picklists][defaults]. Forecast
categories follow Help's [stage mapping example][mapping]. All are active
(`IsActive=true`). The candidate uses the displayed label as `ApiName` and
1-based consecutive `SortOrder`. Actual org API names/order are unconfirmed.

Each whole row is `assumed`: the documented label/probability/classification
does not establish its API name, numeric order or new-org forecast mapping.
This explicit baseline lets later tasks copy values without claiming an
observed org default. In particular, use `ID Decision Makers` exactly as in
the defaults article; the mapping example spells it `Id Decision Makers`.

| API name | label | sort order | DefaultProbability | IsClosed | IsWon | ForecastCategoryName | Status | Source / reason |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Prospecting | Prospecting | 1 | 10 | false | false | Pipeline | assumed | [Defaults][defaults], [mapping][mapping]; API name/order/mapping baseline as above. |
| Qualification | Qualification | 2 | 10 | false | false | Pipeline | assumed | [Defaults][defaults], [mapping][mapping]; same reason. |
| Needs Analysis | Needs Analysis | 3 | 20 | false | false | Pipeline | assumed | [Defaults][defaults], [mapping][mapping]; same reason. |
| Value Proposition | Value Proposition | 4 | 50 | false | false | Pipeline | assumed | [Defaults][defaults], [mapping][mapping]; same reason. |
| ID Decision Makers | ID Decision Makers | 5 | 60 | false | false | Pipeline | assumed | [Defaults][defaults], [mapping][mapping]; spelling/API name/order need org confirmation. |
| Perception Analysis | Perception Analysis | 6 | 70 | false | false | Best Case | assumed | [Defaults][defaults], [mapping][mapping]; API name/order/mapping baseline as above. |
| Proposal/Price Quote | Proposal/Price Quote | 7 | 75 | false | false | Best Case | assumed | [Defaults][defaults], [mapping][mapping]; same reason. |
| Negotiation/Review | Negotiation/Review | 8 | 90 | false | false | Commit | assumed | [Defaults][defaults], [mapping][mapping]; same reason. |
| Closed Won | Closed Won | 9 | 100 | true | true | Closed | assumed | [Defaults][defaults], [mapping][mapping]; same reason. |
| Closed Lost | Closed Lost | 10 | 0 | true | false | Omitted | assumed | [Defaults][defaults], [mapping][mapping]; same reason. |

[OpportunityStage][stages] documents read/query/describe operations and the
stage flags, probability, API name and order fields. The stage object is
read-only in the candidate. Its `ForecastCategoryName` uses names with spaces;
do not store `BestCase` or `Forecast` in that field (see D38-06).

### D38-02 Opportunity fields.

This is the approved Opportunity subset, before caller-specific field and
object permissions. `required` means the caller must supply a value on
create; OwnerId is defaulted, and derived fields are system-supplied.
An update can omit required fields. References accept Salesforce IDs (18
characters served; standard 15-character input handling remains shared).
Precision uses total digits, scale. `—` means not applicable.

All whole rows are `assumed`: [Opportunity][opportunity] supplies types and
write capabilities and [Opportunity Fields][fields] supplies several limits,
but no authenticated describe confirms the complete label/length/flags
tuple. These are concrete candidate metadata inputs. Picklist length 255
is the candidate describe/storage width, not a claim about Help's 40-character
configured-value limit. The table does not add fields outside the spec.

| API name | label | type | length/precision | required | createable | updateable | Status | Source / reason |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Name | Opportunity Name | string | 120 | true | true | true | assumed | [Opportunity][opportunity], [fields][fields] (120); complete describe tuple pending. |
| AccountId | Account ID | reference(Account) | 18 | false | true | true | assumed | [Opportunity][opportunity] marks lookup nullable; API rules take precedence over page-layout requirements in Help. Label/width unobserved. |
| OwnerId | Owner ID | reference(User) | 18 | false | true | true | assumed | [Opportunity][opportunity]; existing Plan 34 owner/default conventions, no org describe. |
| CloseDate | Close Date | date | — | true | true | true | assumed | [Opportunity][opportunity]; required by approved spec; tuple unobserved. |
| Amount | Amount | currency | 18,2 | false | true | true | assumed | [Opportunity][opportunity]; single-currency candidate precision chosen without describe. |
| StageName | Stage | picklist (restricted) | 255 | true | true | true | assumed | [Opportunity][opportunity], [fields][fields]; restricted fixed stages required by spec, width unobserved. |
| Probability | Probability (%) | percent | 3,0 | false | true | true | assumed | [Opportunity][opportunity], [fields][fields]; integer percentage precision unobserved. |
| Type | Opportunity Type | picklist | 255 | false | true | true | assumed | [Opportunity][opportunity], [fields][fields]; width/label unobserved. |
| LeadSource | Lead Source | picklist | 255 | false | true | true | assumed | [Opportunity][opportunity], [fields][fields]; width unobserved. |
| NextStep | Next Step | string | 255 | false | true | true | assumed | [Opportunity][opportunity], [fields][fields] (255); tuple unobserved. |
| Description | Description | textarea | 32000 | false | true | true | assumed | [Opportunity][opportunity], [fields][fields] (32 KB); exact character limit pending describe. |
| IsClosed | Closed | boolean | — | false | false | false | assumed | [Opportunity][opportunity]; derived by spec, label/flags pending describe. |
| IsWon | Won | boolean | — | false | false | false | assumed | [Opportunity][opportunity]; derived by spec, label/flags pending describe. |
| ForecastCategoryName | Forecast Category | picklist | 255 | false | false | false | assumed | Candidate deliberately makes it derived/read-only; [Opportunity][opportunity] and [mapping][mapping] allow Salesforce edits. G38-05. |

Id and the shared system/audit fields retain the existing platform contract;
this table defines the new business fields, not a replacement for that base.

### D38-03 Picklists.

Literal values below come from the Opportunities section of [default
standard picklists][defaults] (article 000384457, published 2026-07-01).
They describe Salesforce Classic defaults, not every trial edition or
customized org. Candidate labels equal API values, retain this listed order,
and are active. No value is marked the default; omission means null for
these optional fields. `--None--` is a UI null option, never a stored value.
StageName takes D38-01 instead.

| Field | Values (in seed order) | Status | Source / note |
| --- | --- | --- | --- |
| Type | `Existing Business`; `New Business` | documented | [Defaults][defaults], Opportunities → Type; API-name equality/order/default flags are assumed as described above. |
| LeadSource | `Advertisement`; `Employee Referral`; `External Referral`; `Partner`; `Public Relations`; `Seminar Internal`; `Seminar Partner`; `Trade Show`; `Web`; `Word of mouth`; `Other` | documented | [Defaults][defaults], Opportunities → Lead Source; candidate metadata assumptions as above. |
| OpportunityContactRole.Role | `Business User`; `Decision Maker`; `Economic Buyer`; `Economic Decision Maker`; `Evaluator`; `Executive Sponsor`; `Influencer`; `Technical Buyer`; `Other` | documented | [Defaults][defaults], Opportunities → Contact Role; [contact-role reference][roles] identifies Role as optional and writable; candidate metadata assumptions as above. |

Do not substitute values from a Trailhead exercise or customized Developer
Edition sample. The documented Classic baseline is the plan's fixed list
until G38-03 supplies better evidence.

### D38-04 Opportunity new-org OWD.

| Question | Decision | Status | Source / reason |
| --- | --- | --- | --- |
| New and migrated tenants | `Edit` (Public Read/Write). Operator choices are `None`, `Read`, `Edit`. | assumed | [Sharing model fields][owd] returned only a shell; no org available. This is the approved spec's explicit fallback, not a verified Salesforce new-org default. |

### D38-05 Error codes.

These messages are independently written **candidate** messages. No exact
Salesforce wire response was captured. Each whole row stays `assumed` even
where the [SOAP StatusCode list][errors] documents the code generally.
HTTP codes refer to ordinary REST writes; Composite/Collections keep their
existing envelope and per-record error handling. Authorization/existence
checks can reject requests earlier under the existing security contract.

| Operation | HTTP | Code | Message | Status | Source / reason |
| --- | --- | --- | --- | --- | --- |
| Create/update with unknown StageName | 400 | `INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST` | `Invalid or inactive stage: <value>` | assumed | [StatusCode][errors] documents invalid restricted values; exact operation/message unobserved. Field: `StageName`. |
| Assign an inactive StageName | 400 | `INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST` | `Invalid or inactive stage: <value>` | assumed | [OpportunityStage][stages] excludes inactive choices; candidate rejects assignment. Fixed seed currently has none inactive. Field: `StageName`. |
| Create/update Probability outside 0..100 | 400 | `NUMBER_OUTSIDE_VALID_RANGE` | `Number is outside the field's valid range` | assumed | Reuses the existing numeric precision-overflow code and message; the candidate range and exact response are unobserved (G38-03). Field: `Probability`. |
| Write IsClosed | 400 | `INVALID_FIELD_FOR_INSERT_UPDATE` | `Field is not writable` | assumed | [Opportunity][opportunity], [StatusCode][errors]; read-only-field response unobserved. Field: `IsClosed`. |
| Write IsWon | 400 | `INVALID_FIELD_FOR_INSERT_UPDATE` | `Field is not writable` | assumed | [Opportunity][opportunity], [StatusCode][errors]; read-only-field response unobserved. Field: `IsWon`. |
| Write ForecastCategoryName | 400 | `INVALID_FIELD_FOR_INSERT_UPDATE` | `Field is not writable` | assumed | Approved candidate restriction; Salesforce permits edits ([mapping][mapping]). Field: `ForecastCategoryName`; G38-05. |
| Insert/update/delete OpportunityHistory | 400 | `INVALID_TYPE_FOR_OPERATION` | `OpportunityHistory does not support client writes` | assumed | [OpportunityHistory][history] lists no write operations; [StatusCode][errors] supplies code family. Exact refusal unobserved. No field. |
| Delete Account with any Opportunity | 400 | `DELETE_FAILED` | `Record is referenced by another record` | assumed | Candidate restriction from spec and existing `internal/records/write.go` foreign-key mapping. Salesforce normally cascades related records ([account deletion][delete-account]); G38-02. No field. |

For the three derived-field refusals, clients rely on the code and field;
the message retains the shared validation text. These responses remain assumed.

`<value>` is the supplied stage string, not a literal seed. Missing required
StageName uses the shared `REQUIRED_FIELD_MISSING` validation; this table
does not replace existing required-field validation or security checks.

### D38-06 History semantics.

The spec's "Stage History" related list is displayed as **Opportunity Histories**, the object's plural label.

| Question | Decision | Status | Source / reason |
| --- | --- | --- | --- |
| Tracked changes | StageName, Amount, Probability and CloseDate changes produce stage history. | documented | [OpportunityHistory][history] identifies these four fields; this is separate from configurable OpportunityFieldHistory. |
| Forecast category tracking | Also track changes to derived ForecastCategoryName. | assumed | Required by approved spec; [history][history] exposes ForecastCategory but does not establish a separate category-only trigger. |
| Row on create | Insert one row on successful Opportunity creation. | assumed | Approved spec; [history][history] does not explicitly settle the initial row. |
| Row contents | One snapshot after the write: OpportunityId, StageName, Amount, Probability, CloseDate, ForecastCategory, CreatedById and CreatedDate. Preserve null Amount; use the effective committed Probability. Actor/time are system-supplied. | assumed | [History][history] documents value fields; exact snapshot timing, create behavior and actor/time contract follow the spec without a capture. |
| Provisioned-token history actor | Attribute provisioned-token changes to the tenant default owner per [D34-31](plan-34-sharing.md); ordinary OAuth users retain their own ID. If no active default owner exists, store null CreatedById. Keep the actor foreign key. | assumed | Candidate provisioned-token behavior has no Salesforce equivalent; reuses the existing defaultOwner rule, including its active-user fallback. |
| No-op/nontracked update | No row if only Name, AccountId, OwnerId, Type, LeadSource, NextStep or Description changes, or all tracked values compare equal. | assumed | Candidate interpretation of [history][history] and explicit implementation-plan no-op requirement. |
| Atomicity and deletion | One row per successful write with tracked changes, even when several tracked fields change; same transaction as Opportunity. Rollback leaves no row. Deleting Opportunity cascades its history; no delete snapshot. | assumed | Approved spec; [history][history] alone does not prove these transaction details. |
| History category encoding | Map `Pipeline`→`Pipeline`, `Best Case`→`BestCase`, `Commit`→`Forecast`, `Closed`→`Closed`, `Omitted`→`Omitted`. | documented | [Stage][stages] distinguishes name values from category codes; [history][history] uses category codes. In particular, OpportunityHistory.ForecastCategory is not ForecastCategoryName. |
| Probability on stage change | On create or an actual stage change, use D38-01's probability unless the same write supplies Probability. Preserve an explicit probability and don't reset it on a same-stage update. | assumed | [Opportunity Fields][fields] documents stage defaults and manual override; same-request precedence/no-op behavior is the approved candidate contract pending observation. |

History reads must follow Opportunity record access and the corresponding
Opportunity field-level read permissions, as required by the implementation
plan; read-only history must not reveal hidden Amount or other values.
PreviousAmount, PreviousCloseDate, ExpectedRevenue and general field history
are outside the approved snapshot subset.

### D38-07 AccountShare.

| Question | Decision | Status | Source / reason |
| --- | --- | --- | --- |
| Must insert explicitly supply OpportunityAccessLevel? | No. The field is defaulted on create; do not introduce a required-input check. | documented | [AccountShare][accountshare] marks it `Defaulted on create`, Create and Update; non-nullability alone does not mean caller-supplied. |
| Omitted new value / legacy NULL | Candidate stores/defaults `None`; legacy NULL grants no opportunity access. New owner-rule opportunity access also defaults to `None`. | assumed | Approved spec's fallback; [AccountShare][accountshare] does not identify the omitted-input default. Do not infer `Edit` from D38-04 for stored shares. |
| Values and Salesforce restrictions | `None`, `Read`, `Edit`; Salesforce describes a floor at Opportunity OWD and disallows changing the account owner's row via API. | documented | [AccountShare][accountshare]; these source restrictions do not make an omitted input required. Candidate visibility/enforcement follows the approved sharing design. |

### D38-08 Implicit Account read and ControlledByParent contacts.

| Question | Decision | Status | Source / reason |
| --- | --- | --- | --- |
| Does implicit Account read via an owned opportunity open that account's ControlledByParent contacts? | Yes. Ownership grants implicit Read on the Account; that Account Read also opens its ControlledByParent contacts. | assumed | Candidate sharing-predicate composition; pending trial observation (G38-07). |

## Implemented candidate behavior

The implementation history is `5955c7c..26db3e5` (Tasks 1–6); Task 7
finalizes this record. The source and tests below establish candidate scope;
they do not turn documented or assumed D38 values into observed Salesforce
behavior. Earlier focused-check results are recorded in the task reports;
this documentation task does not rerun or certify those implementation suites.

| Contract | Enforced candidate behavior | Implementation / focused test source |
| --- | --- | --- |
| D38-01–04 | Opportunity, read-only OpportunityStage, OpportunityContactRole and read-only OpportunityHistory are cataloged. New and upgraded tenants get fixed stages, picklists, permissions and layouts; Opportunity OWD starts at Edit. Edited default layouts are preserved. | [Catalog seeds](../../internal/metadata/seed_opportunity.go), [upgrade tests](../../internal/migration/opportunities_test.go), [catalog/API tests](../../internal/platform/opportunity_catalog_test.go). |
| D38-05–06 | Records-service hooks validate active stages, derive flags/category, default Probability on create or actual stage change, and preserve an explicit Probability. History snapshots are transactional; no-op/nontracked updates add none. History writes and derived-field writes are refused. Account deletion is restricted while opportunities exist. | [Hooks](../../internal/records/opportunity.go), [write tests](../../internal/platform/opportunity_write_test.go), [history/security tests](../../internal/platform/opportunity_history_test.go). G38-02/05/06 remain intentional limits. |
| Contact roles | Primary writes clear other primaries atomically, with parent-before-child locking. Writes require Opportunity Edit and Contact Read; hidden/missing requested parents return INVALID_CROSS_REFERENCE_KEY. Opportunity/Contact deletion cascades roles; Opportunity deletion also removes history and manual shares. | [Hooks](../../internal/records/opportunity.go), [concurrency tests](../../internal/platform/opportunity_concurrency_test.go), [lookup tests](../../internal/platform/opportunity_sharing_review_test.go), [deletion tests](../../internal/platform/opportunity_history_test.go). |
| D38-07–08 | Opportunity access follows its OWD, ownership, hierarchy, manual shares, AccountShare opportunity levels, account-owner role levels and owner rules. Legacy NULL share levels grant none; new omitted levels default to None, while re-sharing with an omitted level preserves the existing level. Delete requires owner-level access. Opportunity readers through ownership/hierarchy/shares/rules gain implicit Account Read; ownership also opens that Account's ControlledByParent contacts (D38-08, assumed; G38-07). | [Sharing predicates](../../internal/soql/sharing.go), [sharing tests](../../internal/platform/opportunity_sharing_test.go), [API/query-path tests](../../internal/platform/opportunity_sharing_paths_test.go), [sharing follow-ups](../../internal/platform/opportunity_sharing_review_test.go). |
| Child security | Contact-role and history reads follow the parent Opportunity. History values require corresponding Opportunity field read permissions, including queries, subqueries and aggregates. | [Permission mapping](../../internal/policy/permissions.go), [history tests](../../internal/platform/opportunity_history_test.go). |
| Application | The Opportunities tab opens the live list. Record pages show a metadata-driven sales path, a Won/Lost close dialog, Contact Roles and newest-first history; Account and Contact get their related lists. Path controls support localization, keyboard focus and RTL; path state stays outside layout JSON. | [Path](../../web/src/records/SalesPath.vue), [state tests](../../web/test/path-state.test.ts), [render tests](../../web/test/sales-path.test.ts). Browser interactions await CI below. |

### Path action visibility ruling

Candidate behavior is `assumed` relative to Salesforce: actions depend on
Opportunity object and StageName field describe updateable flags. Users
without those permissions see no path actions. Users with those permissions
and only Read through sharing can see actions; the server refuses their
save, and the app displays a localized edit-denied message and refreshes.
This deviates from spec Review Focus 4 ("sees no path actions") for
share-limited editors. The maintainer accepted this deviation until
UserRecordAccess exists (G38-08 / G36-16); it does not establish effective
record-level action hiding.

### Fixture-journal extension

This is candidate harness behavior (`assumed`, with no Salesforce parity
claim). The [shared fixture journal](../../compat/clients/node/src/candidate-acceptance-fixtures.ts)
and [browser fixture helper](../../web/test/helpers/candidate-fixtures.ts)
now accept Opportunity, validated by Name. Cleanup deletes Opportunity
before Contact and Account. OpportunityContactRole and OpportunityHistory
are not journaled separately: they cascade with their parents, and cleanup
checks that neither remains for journaled opportunities. The client flow
removes temporary AccountShare rows, resets temporary user roles and removes
the role hierarchy, and restores Opportunity OWD to Edit in finally blocks.
See [fixture unit tests](../../compat/clients/node/test/candidate-opportunity-fixtures.test.ts).

## Acceptance evidence inventory

Every row has status **added; first run in CI on plan-38-opportunities**.
These steps and browser scenarios have not run yet; no acceptance pass,
Salesforce observation, artifact or run URL is claimed here. Definitions are
in [candidate-opportunities.ts](../../compat/clients/node/src/candidate-opportunities.ts)
and [browser coverage](../../compat/clients/node/src/candidate-acceptance-browser-coverage.ts).

| Step ID / coverage name | Added assertions |
| --- | --- |
| `opportunities/jsforce-describe` | Opportunity field presence/read-only derived flags, StageName order and read-only/queryable stage object; stage query order. |
| `opportunities/jsforce-path` | Create at Prospecting; advance through Qualification, Needs Analysis and Closed Won; verify effective probabilities and closed/won flags. |
| `opportunities/jsforce-contact-roles` | Create two roles and switch the single primary. |
| `opportunities/python-history` | simple-salesforce reads four stage snapshots, parent IDs and newest-first timestamps. |
| `opportunities/cli-create` | Unmodified sf CLI creates and queries an Opportunity using API 65.0. |
| `opportunities/history-refused` | JSforce history insert returns INVALID_TYPE_FOR_OPERATION. |
| `opportunities/jsforce-account-share` | Private OWD hides a peer's opportunity, an AccountShare Read grant reveals it, and a peer update is refused. |
| `opportunities/python-hierarchy` | simple-salesforce sees manager access with an unrelated peer hidden. |
| `opportunity journey en_US` | Browser create, stage advance, Won dialog/save, history and contact-role related list, with accessibility assertions. |
| `opportunity journey iw` | Same browser journey in Hebrew/RTL. |
| `opportunity read-only path` | Read Only profile sees the path and disabled steps, with no path actions or dialog. |

The [browser journey](../../web/test/opportunities.spec.ts) is included in
the [connected Playwright configuration](../../web/playwright.config.ts).
It does not prove action hiding for share-limited users (G38-08), a Lost
save, or every keyboard interaction. Focused unit tests cover additional
path-state, focus and denial rendering behavior; CI remains the first
browser/acceptance execution. Full candidate acceptance runs in CI only.

### Task 7 documentation checks

On 2026-12-02, `sh scripts/check-file-size.sh` and
`sh scripts/check-dco.sh main HEAD` passed. Relative links in all changed
Markdown files resolve; all four OpenSpec manifest SHA-256 digests match the
final file bytes. Filename searches in `web/test` and
`compat/clients/node/test` found no tests reading the changed documentation
or this OpenSpec package. This task changes no runtime code; no Go, web or
Node implementation suite, candidate acceptance or Playwright run is claimed.

## Gaps

| ID | Gap | Status | Why and where to fix |
| --- | --- | --- | --- |
| G38-01 | Editable stages | assumed | Plan 38 fixes the D38-01 list. Plan 35 owns metadata deploy/retrieve for future stage/sales-process customization; [stage mapping][mapping] documents admin editing. Record types and guidance remain outside scope. |
| G38-02 | Account delete does not cascade | assumed | Intentional candidate divergence: refuse Account delete while opportunities exist. Plan 30 owns access-checked cascading, share cleanup, recycle bin and undelete. [Salesforce account deletion][delete-account] documents related-record deletion. |
| G38-03 | Trial org observation pending | assumed | All reference auth expired. The maintainer re-authenticates and confirms the D38 rows later using authorized synthetic data and unmodified clients; prioritize API stage spelling/order, describe tuples, errors, OWD, history and omitted share level. This task does not block the plan. |
| G38-04 | Changelog review incomplete | assumed | Readable [change log][changes] reviewed, but [object][objects-changes] and [Sales][sales-changes] indexes returned only shells. Maintainer browser review must finish the 2026-12-01–02 window for the three objects and Path. |
| G38-05 | Forecast category is read-only in the candidate | assumed | [Salesforce permits owner edits][mapping]; approved Plan 38 derives the value from stage and refuses writes. Revisit with future forecasting scope; don't claim this refusal is Salesforce parity. |
| G38-06 | Closing-date automation outside the selected contract | assumed | [Opportunity Fields][fields] describes moving a future CloseDate to the current UTC date when closing won. The approved hook only derives stage flags/category/probability. Record this compatibility limit for maintainer follow-up; do not silently add date automation in later tasks. |
| G38-07 | Implicit Account read opens ControlledByParent contacts | assumed | Pending authorized trial observation of D38-08: own an opportunity on another user's private Account, then query that Account and its ControlledByParent contacts. Candidate tests prove implementation behavior, not Salesforce parity. |
| G38-08 | Path record-level edit visibility (G36-16) | assumed | UserRecordAccess is not implemented. Path actions use Opportunity and StageName describe updateable flags and can show for share-limited users. A refused save displays the localized edit-denied message and reloads the record. This deviates from spec Review Focus 4 ("sees no path actions") for share-limited editors. The maintainer accepted the deviation until UserRecordAccess exists. Task 5 and final-review rulings; see G36-16 in the [Plan 36 compatibility record](plan-36-application-shell.md). |

## Sources

Accessed 2026-12-02. No proprietary source, client implementation or UI asset
was inspected or reused. Field/value names are retained as API facts; prose
and candidate messages are independently written.

[opportunity]: https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-opportunity.html
[stages]: https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-opportunitystage.html
[roles]: https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-opportunitycontactrole.html
[history]: https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-opportunityhistory.html
[accountshare]: https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-accountshare.html
[defaults]: https://help.salesforce.com/s/articleView?id=000384457&language=en_US&type=1
[mapping]: https://help.salesforce.com/s/articleView?id=sf.faq_forecasts_category_mapping.htm&language=en_US&type=5
[fields]: https://help.salesforce.com/s/articleView?id=sales.opp_fields.htm&language=en_US&type=5
[owd]: https://help.salesforce.com/s/articleView?id=sf.sharing_model_fields.htm&language=en_US&type=5
[errors]: https://developer.salesforce.com/docs/platform/api/guide/sforce-api-calls-concepts-core-data-objects.html
[delete-account]: https://help.salesforce.com/s/articleView?id=account_del.htm&language=en_US&type=0
[changes]: https://help.salesforce.com/s/articleView?id=release-notes.rn_change_log.htm&language=en_US&type=5
[objects-changes]: https://help.salesforce.com/s/articleView?id=release-notes.rn_api_objects.htm&language=en_US&release=264&type=5
[sales-changes]: https://help.salesforce.com/s/articleView?id=release-notes.rn_sales_features_core.htm&language=en_US&release=264&type=5
