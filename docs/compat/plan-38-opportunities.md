# Plan 38 — Opportunities: observations and decisions

Status: implementation record finalized 2026-12-02 after Tasks 1–7.
Candidate behavior is implemented; the D38 classifications below describe
reference evidence, not implementation test results. No live Salesforce
observation or compatibility certification was obtained. Acceptance steps
and browser coverage are added; first run in CI on plan-38-opportunities.
They have not run yet and are not recorded as passed.

Design: [approved Plan 38 spec](../superpowers/specs/2026-12-02-plan-38-opportunities-design.md).
Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). Public Salesforce API observations and documentation inform this record;
descriptions are independently written.

## Reference review (2026-12-02)

At the initial documentation review, all reference-org CLI authorizations had expired. No login, org request,
Setup inspection, fixture creation or client capture was attempted. At that initial review there
was no observed API version, profile or client version to report. Public
Object Reference pages are rolling documentation, not a pinned org describe.

- `documented`: the fetched public source supports the stated fact.
- `assumed`: a concrete candidate choice, inference, or unverified detail;
  its reason accompanies the row. An inaccessible source is never treated
  as verification.
- `observed`: supplied public API captures establish the stated behavior in the trial org.

Object Reference pages and two Help articles yielded substantive content.
Some other Help URLs yielded only a loading/CSS-error shell. Search results
helped locate sources; successful full-page reads are distinguished below.
G38-03 now covers the remaining unobserved details.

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

The 2026-12-02 trial observation replaces the earlier assumed Classic ten-stage default. Each row is `observed`; ApiName equals MasterLabel.

| API name / label | SortOrder | DefaultProbability | IsClosed | IsWon | IsActive | ForecastCategoryName |
| --- | --- | --- | --- | --- | --- | --- |
| Qualify | 1 | 10 | false | false | true | Pipeline |
| Meet & Present | 2 | 25 | false | false | true | Pipeline |
| Propose | 3 | 50 | false | false | true | Pipeline |
| Negotiate | 4 | 75 | false | false | true | Pipeline |
| Closed Won | 5 | 100 | true | true | true | Closed |
| Closed Lost | 6 | 0 | true | false | true | Omitted |
| Prospecting | null | null | false | false | false | Closed |
| Qualification | null | null | false | false | false | Closed |
| Needs Analysis | null | null | false | false | false | Closed |
| Value Proposition | null | null | false | false | false | Closed |
| Id. Decision Makers | null | null | false | false | false | Closed |
| Perception Analysis | null | null | false | false | false | Closed |
| Proposal/Price Quote | null | null | false | false | false | Closed |
| Negotiation/Review | null | null | false | false | false | Closed |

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

Rows were `assumed` at the initial review and are now `observed` against the
trial describe (see Trial observation); the Name label and forecast write flags
are recorded differences. [Opportunity][opportunity] supplies types and
write capabilities and [Opportunity Fields][fields] supplies several limits;
the trial describe confirms the label/length/flags tuples. Picklist length 255
is the candidate describe/storage width, not a claim about Help's 40-character
configured-value limit. The table does not add fields outside the spec.

| API name | label | type | length/precision | required | createable | updateable | Status | Source / reason |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Name | Opportunity Name | string | 120 | true | true | true | observed | Type, length and flags matched the trial describe, 2026-12-02; the trial label is `Name`, not `Opportunity Name` (recorded difference, not changed). |
| AccountId | Account ID | reference(Account) | 18 | false | true | true | observed | Matched the trial describe, 2026-12-02 (see Trial observation). |
| OwnerId | Owner ID | reference(User) | 18 | false | true | true | observed | Matched the trial describe, 2026-12-02 (see Trial observation). |
| CloseDate | Close Date | date | — | true | true | true | observed | Matched the trial describe, 2026-12-02 (see Trial observation). |
| Amount | Amount | currency | 18,2 | false | true | true | observed | Matched the trial describe, 2026-12-02 (see Trial observation). |
| StageName | Stage | picklist (unrestricted) | 255 | true | true | true | observed | Matched the trial describe, 2026-12-02 (see Trial observation). |
| Probability | Probability (%) | percent | 3,0 | false | true | true | observed | Matched the trial describe, 2026-12-02 (see Trial observation). |
| Type | Opportunity Type | picklist | 255 | false | true | true | observed | Matched the trial describe, 2026-12-02 (see Trial observation). |
| LeadSource | Lead Source | picklist | 255 | false | true | true | observed | Matched the trial describe, 2026-12-02 (see Trial observation). |
| NextStep | Next Step | string | 255 | false | true | true | observed | Matched the trial describe, 2026-12-02 (see Trial observation). |
| Description | Description | textarea | 32000 | false | true | true | observed | Matched the trial describe, 2026-12-02 (see Trial observation). |
| IsClosed | Closed | boolean | — | false | false | false | observed | Matched the trial describe, 2026-12-02 (see Trial observation). |
| IsWon | Won | boolean | — | false | false | false | observed | Matched the trial describe, 2026-12-02 (see Trial observation). |
| ForecastCategoryName | Forecast Category | picklist | 255 | false | false | false | observed | Candidate keeps it derived/read-only; the trial describe shows createable/updateable true and restricted (G38-05). |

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
| New and migrated tenants | `Edit` (Public Read/Write). Operator choices are `None`, `Read`, `Edit`. | observed | Trial DefaultOpportunityAccess was Edit. The same observation found DefaultContactAccess ControlledByParent. |

### D38-05 Error codes.

Public REST probes replace the earlier assumed responses. Composite/Collections retain their envelopes and per-record errors; authorization checks may reject requests earlier.

| Operation | HTTP | Code | Message | Fields | Evidence |
| --- | --- | --- | --- | --- | --- |
| Probability outside 0..100 | 400 | `FIELD_INTEGRITY_EXCEPTION` | `Probability must be between 0 and 100: Probability (%)` | `["Probability"]` | observed |
| Insert OpportunityHistory | 400 | `CANNOT_INSERT_UPDATE_ACTIVATE_ENTITY` | `entity type cannot be inserted: Opportunity History` | `[]` | observed |
| Update OpportunityHistory | 400 | `CANNOT_INSERT_UPDATE_ACTIVATE_ENTITY` | `entity type cannot be updated: Opportunity History` | `[]` | assumed by analogy |
| Delete OpportunityHistory | 400 | `CANNOT_INSERT_UPDATE_ACTIVATE_ENTITY` | `entity type cannot be deleted: Opportunity History` | `[]` | assumed by analogy |
| Write IsClosed | 400 | `INVALID_FIELD_FOR_INSERT_UPDATE` | `Unable to create/update fields: IsClosed. Please check the security settings of this field and verify that it is read/write for your profile or permission set.` | `["IsClosed"]` | observed |
| Write IsWon | 400 | `INVALID_FIELD_FOR_INSERT_UPDATE` | `Unable to create/update fields: IsWon. Please check the security settings of this field and verify that it is read/write for your profile or permission set.` | `["IsWon"]` | observed |

The candidate applies the same shared read-only-field message to every object, reporting the first field in existing sorted validation order when several are supplied (`assumed` candidate behavior). ForecastCategoryName remains read-only here (G38-05); this refusal is not Salesforce parity. Account deletion still returns the candidate's `DELETE_FAILED` while any opportunities exist (G38-02).

Unknown `No Such Stage` and inactive `Prospecting` updates both saved with HTTP 204 (`observed`). StageName is unrestricted. A matching stage, active or inactive, supplies flags/category and its probability (null becomes 0). An unknown stage supplies Probability 0, category Omitted and false closed/won flags. History is still recorded. Missing required StageName retains existing required-field validation. A same-stage update retains an explicit probability (`assumed` candidate rule retained).

### D38-06 History semantics.

The spec's "Stage History" related list is displayed as **Opportunity Histories**, the object's plural label.

| Question | Decision | Status | Source / reason |
| --- | --- | --- | --- |
| Tracked changes | StageName, Amount, Probability and CloseDate changes produce stage history. | documented | [OpportunityHistory][history] identifies these four fields; this is separate from configurable OpportunityFieldHistory. |
| Forecast category tracking | Also track changes to derived ForecastCategoryName. | observed | Trial forecast changes added rows. |
| Row on create | Insert one row on successful Opportunity creation. | observed | Trial creation added a history row. |
| Row contents | One snapshot after the write: OpportunityId, StageName, Amount, Probability, CloseDate, ForecastCategory, CreatedById and CreatedDate. Preserve null Amount; use the effective committed Probability. Actor/time are system-supplied. | assumed | [History][history] documents value fields; exact snapshot timing, create behavior and actor/time contract follow the spec without a capture. |
| Provisioned-token history actor | Attribute provisioned-token changes to the tenant default owner per [D34-31](plan-34-sharing.md); ordinary OAuth users retain their own ID. If no active default owner exists, store null CreatedById. Keep the actor foreign key. | assumed | Candidate provisioned-token behavior has no Salesforce equivalent; reuses the existing defaultOwner rule, including its active-user fallback. |
| No-op/nontracked update | No row if only Name, AccountId, OwnerId, Type, LeadSource, NextStep or Description changes, or all tracked values compare equal. | assumed | Candidate interpretation of [history][history] and explicit implementation-plan no-op requirement. |
| Atomicity and deletion | One row per successful write with tracked changes, even when several tracked fields change; same transaction as Opportunity. Rollback leaves no row. Deleting Opportunity cascades its history; no delete snapshot. | assumed | Approved spec; [history][history] alone does not prove these transaction details. |
| History category encoding | Map `Pipeline`→`Pipeline`, `Best Case`→`BestCase`, `Commit`→`Forecast`, `Closed`→`Closed`, `Omitted`→`Omitted`. | documented | [Stage][stages] distinguishes name values from category codes; [history][history] uses category codes. In particular, OpportunityHistory.ForecastCategory is not ForecastCategoryName. |
| Probability on stage change | On create or an actual stage change, use D38-01's probability unless the same write supplies Probability. Preserve an explicit probability and don't reset it on a same-stage update. | assumed | [Opportunity Fields][fields] documents stage defaults and manual override; same-request precedence/no-op behavior is the approved candidate contract pending observation. |

History reads must follow Opportunity record access and the corresponding
Opportunity field-level read permissions, as required by the implementation
plan; read-only history must not reveal hidden Amount or other values.
PrevAmount, PrevCloseDate, ExpectedRevenue and general field history
are outside the approved snapshot subset.

### D38-07 AccountShare.

| Question | Decision | Status | Source / reason |
| --- | --- | --- | --- |
| Must insert explicitly supply OpportunityAccessLevel? | Yes, despite describe's `defaultedOnCreate`. An insert that omits it, new or repeated, is `REQUIRED_FIELD_MISSING` `missing required field: [OpportunityAccessLevel]` with field `OpportunityAccessLevel`. CaseAccessLevel may be omitted. An update that omits it keeps the stored level. | observed | Trial observation, 2026-12-03. Supersedes the earlier `documented` reading of [AccountShare][accountshare]. |
| Legacy NULL / owner rules | Legacy NULL grants no opportunity access. New owner-rule opportunity access defaults to `None`. | assumed | Approved spec's fallback; owner rules are not written through the AccountShare API. |
| Values and Salesforce restrictions | `None`, `Read`, `Edit`; Salesforce describes a floor at Opportunity OWD and disallows changing the account owner's row via API. | documented | [AccountShare][accountshare]; these source restrictions do not make an omitted input required. Candidate visibility/enforcement follows the approved sharing design. |

### D38-08 Implicit Account read and ControlledByParent contacts.

| Question | Decision | Status | Source / reason |
| --- | --- | --- | --- |
| Does implicit Account read via an owned opportunity open that account's ControlledByParent contacts? | Yes. Ownership grants implicit Read on the Account; that Account Read also opens its ControlledByParent contacts. | observed | Trial observation, 2026-12-03 (G38-07). |

## Implemented candidate behavior

The original implementation history is `5955c7c..26db3e5` (Tasks 1–6); Task 7
finalizes this record. The source and tests below establish candidate scope;
they do not turn documented or assumed D38 values into observed Salesforce
behavior. Earlier focused-check results are recorded in the task reports;
this documentation task does not rerun or certify those implementation suites.

| Contract | Enforced candidate behavior | Implementation / focused test source |
| --- | --- | --- |
| D38-01–04 | Opportunity, read-only OpportunityStage, OpportunityContactRole and read-only OpportunityHistory are cataloged. New and upgraded tenants get fixed stages, picklists, permissions and layouts; Opportunity OWD starts at Edit. Edited default layouts are preserved. | [Catalog seeds](../../internal/metadata/seed_opportunity.go), [upgrade tests](../../internal/migration/opportunities_test.go), [catalog/API tests](../../internal/platform/opportunity_catalog_test.go). |
| D38-05–06 | Records-service hooks accept unrestricted stages, derive flags/category, default Probability on create or actual stage change, and preserve an explicit Probability. History snapshots are transactional; no-op/nontracked updates add none. History writes and derived-field writes are refused. Account deletion is restricted while opportunities exist. | [Hooks](../../internal/records/opportunity.go), [write tests](../../internal/platform/opportunity_write_test.go), [history/security tests](../../internal/platform/opportunity_history_test.go). G38-02/05/06 remain intentional limits. |
| Contact roles | Primary writes clear other primaries atomically, with parent-before-child locking. Writes require Opportunity Edit and Contact Read; hidden/missing requested parents return INVALID_CROSS_REFERENCE_KEY. Opportunity/Contact deletion cascades roles; Opportunity deletion also removes history and manual shares. | [Hooks](../../internal/records/opportunity.go), [concurrency tests](../../internal/platform/opportunity_concurrency_test.go), [lookup tests](../../internal/platform/opportunity_sharing_review_test.go), [deletion tests](../../internal/platform/opportunity_history_test.go). |
| D38-07–08 | Opportunity access follows its OWD, ownership, hierarchy, manual shares, AccountShare opportunity levels, account-owner role levels and owner rules. Legacy NULL share levels grant none; an AccountShare insert without OpportunityAccessLevel is REQUIRED_FIELD_MISSING, and an update that omits it keeps the stored level. Delete requires owner-level access. Opportunity readers through ownership/hierarchy/shares/rules gain implicit Account Read; ownership also opens that Account's ControlledByParent contacts (D38-08, observed). | [Sharing predicates](../../internal/soql/sharing.go), [sharing tests](../../internal/platform/opportunity_sharing_test.go), [API/query-path tests](../../internal/platform/opportunity_sharing_paths_test.go), [sharing follow-ups](../../internal/platform/opportunity_sharing_review_test.go). |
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
| `opportunities/jsforce-path` | Create at Qualify; advance through Meet & Present, Propose and Closed Won; verify effective probabilities and closed/won flags. |
| `opportunities/jsforce-contact-roles` | Create two roles and switch the single primary. |
| `opportunities/python-history` | simple-salesforce reads four stage snapshots, parent IDs and newest-first timestamps. |
| `opportunities/cli-create` | Unmodified sf CLI creates and queries an Opportunity using API 65.0. |
| `opportunities/history-refused` | JSforce history insert returns CANNOT_INSERT_UPDATE_ACTIVATE_ENTITY. |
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

## Trial observation, 2026-12-02

The maintainer supplied captures from an authorized Salesforce trial reporting OrganizationType **Base Edition**, exercised through the public API with an admin user. The stage/describe/SOQL captures identify API **68.0**. REST write probes used API **65.0**. Exact CLI version and profile name were not recorded in the supplied brief. Raw captures remain private in the task workspace; no credentials, record IDs or org identifiers are published here. No new live requests were made for this follow-up.

| Contract | Finding | Evidence |
| --- | --- | --- |
| D38-01 | Replaced by the fourteen-row table above; six active stages with nullable inactive probability/order and spelling `Id. Decision Makers`. | observed |
| D38-02 | Field tuples matched except the Name label is `Name`, not the candidate's `Opportunity Name`. Record the difference without changing that label. StageName is unrestricted and describes only the six active values. ForecastCategoryName is createable, updateable and restricted in Salesforce (G38-05), unlike our intentional candidate restriction. | observed |
| D38-03 | Type, LeadSource and contact-role picklists matched. | observed |
| D38-04 | DefaultOpportunityAccess `Edit`; DefaultContactAccess `ControlledByParent`. | observed |
| D38-05 | Probability, history insert and read-only field responses are recorded above. Unknown and inactive stage writes returned 204; inactive Prospecting derived Probability 0, and unknown history stored `No Such Stage / 0 / Omitted`. | observed |
| D38-06 | A history row on create and every tracked change, newest first; probability and forecast changes add rows. | observed |
| D38-07 | AccountShare.OpportunityAccessLevel is not nillable and is defaultedOnCreate. | observed |
| D38-07 omission | Superseded on 2026-12-03: omission is refused, see below. | observed |

Findings retained for later plans, with no implementation in this follow-up:

- **G38-02, observed:** deleting an account deletes open opportunities; a closed-won opportunity prevents deletion. The observed refusal starts `Your attempt to delete <name> could not be completed because some opportunities in that account were closed won…`. The candidate always refuses while opportunities exist. Evidence: separate CLI probes on 2026-12-02 (delete refused with a closed-won opportunity; deleting an account with only an open opportunity left that opportunity `IsDeleted = true`), not part of the saved REST capture file.
- **Same stage resent on a record at a now-inactive classic stage:** the candidate re-derives ForecastCategoryName from the inactive stage row (for example `Commit` becomes `Closed`) and writes a history row, while Probability is kept. Salesforce behavior for this case was not observed (`assumed`). The web app sends only changed fields, so only API clients that resend StageName see it.
- **G38-05, observed:** ForecastCategoryName is createable, updateable and restricted; the candidate derives it and rejects client writes.
- **G38-06, observed:** winning moved CloseDate from `2027-06-30` to the current date; candidate date automation remains absent.
- **Observed:** the Name label differs, and OpportunityHistory exposes `PrevAmount`, `PrevCloseDate` and `ExpectedRevenue`, outside our subset.
- **Documented:** stages are admin-editable at Setup → Object Manager → Opportunity → Stage ([editing stages](https://help.salesforce.com/s/articleView?id=000384827&language=en_US&type=1)). Candidate stages remain fixed; a future plan could expose editing.
- The six-stage default is **observed only**. No Salesforce documentation found lists it. The earlier classic ten-stage baseline came from an article about Salesforce Classic defaults, not this trial's default.
- **G38-07** implicit contact access and the AccountShare omission behavior were observed on 2026-12-03, below. History update/delete error strings are still `assumed` by analogy, not captured.

## Trial observation, 2026-12-03

Same Base Edition trial, REST API **62.0**, an admin and a second user with
the Standard User profile and no role. The admin briefly set Account,
Opportunity and Case OWD to Private through the Metadata API, created two
admin-owned accounts with one contact each, and gave the second user an
opportunity on the first account only. Settings, the permission set
assignment and records were restored or deleted afterwards. No credentials,
record IDs or org identifiers are published here.

| Contract | Finding | Evidence |
| --- | --- | --- |
| D38-08 / G38-07 | The opportunity owner reads the first account (`UserRecordAccess` MaxAccessLevel `Read`) and its ControlledByParent contact (`Read`). The second account and its contact are invisible; GET returns 404 `NOT_FOUND` `The requested resource does not exist`. Salesforce stores an `ImplicitParent` AccountShare row: AccountAccessLevel `Read`, OpportunityAccessLevel `None`, ContactAccessLevel `None`. | observed |
| D38-07 | Insert without OpportunityAccessLevel: HTTP 400 `REQUIRED_FIELD_MISSING`, `missing required field: [OpportunityAccessLevel]`, fields `["OpportunityAccessLevel"]`, with or without CaseAccessLevel. Insert without CaseAccessLevel succeeded and stored `None`. A repeated insert for the same grantee also requires it, and when supplied updates the same row ID. PATCH with only AccountAccessLevel kept the stored opportunity level. A Manual share with OpportunityAccessLevel `None` still opened the account's ControlledByParent contact. | observed |
| ContactAccessLevel | With Contact OWD ControlledByParent, the Manual row's stored ContactAccessLevel followed AccountAccessLevel (`Read`, then `Edit`) without being supplied (G38-10). | observed |
| OWD coupling | Setting Account OWD to Private while Opportunity is Public Read/Write and Case is Public Read/Write/Transfer was refused: `ReadWrite is not a valid sharing model for Opportunity when Account sharing model is Private` and the matching Case message (G38-09). OWD changes applied asynchronously, about a minute after the deploy. | observed |

Confounder: the trial assigns new users a `GeneralUsers` permission set with
View All on Account and Contact. The visibility results above were taken
with that assignment removed; it was reassigned afterwards.

## Gaps

| ID | Gap | Status | Why and where to fix |
| --- | --- | --- | --- |
| G38-01 | Editable stages | assumed | Plan 38 fixes the D38-01 list. Plan 35 owns metadata deploy/retrieve for future stage/sales-process customization; [stage mapping][mapping] documents admin editing. Record types and guidance remain outside scope. |
| G38-02 | Account delete does not cascade | observed gap | Intentional candidate divergence: refuse Account delete while opportunities exist. Plan 30 owns access-checked cascading, share cleanup, recycle bin and undelete. [Salesforce account deletion][delete-account] documents related-record deletion. |
| G38-03 | Trial org observation partly resolved | observed / assumed | The 2026-12-02 and 2026-12-03 trial sessions establish stages, describe tuples, picklists, OWD, errors, history, AccountShare omission and implicit contact access. Update/delete history refusals remain assumed by analogy. |
| G38-04 | Changelog review incomplete | assumed | Readable [change log][changes] reviewed, but [object][objects-changes] and [Sales][sales-changes] indexes returned only shells. Maintainer browser review must finish the 2026-12-01–02 window for the three objects and Path. |
| G38-05 | Forecast category is read-only in the candidate | observed gap | [Salesforce permits owner edits][mapping]; approved Plan 38 derives the value from stage and refuses writes. Revisit with future forecasting scope; don't claim this refusal is Salesforce parity. |
| G38-06 | Closing-date automation outside the selected contract | observed gap | [Opportunity Fields][fields] describes moving a future CloseDate to the current UTC date when closing won. The approved hook only derives stage flags/category/probability. Record this compatibility limit for maintainer follow-up; do not silently add date automation in later tasks. |
| G38-07 | Implicit Account read opens ControlledByParent contacts | observed, resolved | Observed 2026-12-03; candidate behavior matches. |
| G38-08 | Path record-level edit visibility (G36-16) | assumed | UserRecordAccess is not implemented. Path actions use Opportunity and StageName describe updateable flags and can show for share-limited users. A refused save displays the localized edit-denied message and reloads the record. This deviates from spec Review Focus 4 ("sees no path actions") for share-limited editors. The maintainer accepted the deviation until UserRecordAccess exists. Task 5 and final-review rulings; see G36-16 in the [Plan 36 compatibility record](plan-36-application-shell.md). |
| G38-09 | OWD coupling not enforced | observed gap | Salesforce refuses a Private Account OWD while Opportunity or Case is more open. The candidate's OWD setter checks only the Contact combination (D34-16), not Opportunity or Case. Revisit with the sharing settings admin surface. |
| G38-10 | ControlledByParent ContactAccessLevel not mirrored | observed gap | Salesforce stores a Manual AccountShare's ContactAccessLevel equal to AccountAccessLevel when Contact OWD is ControlledByParent; the candidate stores the supplied or omitted value. Contact visibility is unaffected because ControlledByParent follows Account access; only the AccountShare field value differs. |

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
