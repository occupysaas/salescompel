# Parallel work paths

Several people work on SalesCompel at once. This page splits the rest of the
[first-release roadmap](../superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md)
(Plans 30–50), the optional Plans 51–59, the declarative-logic Plans 60–77 the sales and cutover Plans 78–85 the integration Plans 88–105 and the Apex Plans 106–123 into items you can claim, so two people never build the same
thing or start something before what it needs has merged.

Each item has a one-page brief in this folder and an open GitHub issue labeled
`path`. The design behind these rules is
[2026-11-14-salescompel-parallel-paths-design.md](../superpowers/specs/2026-11-14-salescompel-parallel-paths-design.md).

Open briefs have a "Keeping tests fast" section. It applies
[AGENTS.md](../../AGENTS.md#keeping-tests-fast) to that plan's own risks.

## Free today

Plans 106–123 (roadmap §5 item 6, Apex) were added on 2026-12-21 by maintainer decision, as track X, ahead of the first release, which they never hold up. Plan 106 (the parser and runtime architecture) needs nothing open; the core runs 106 → 108 → 109 → 110 → 111, and the other Apex plans fan out from it. Plan 19's experiment is the starting point. Voting closed for item 6. [Design](../superpowers/specs/2026-12-21-apex-paths-design.md).

Plans 88–105 (roadmap §5 items 7–9: SOAP, Bulk API 1.0 and Data Loader; the event bus, Pub/Sub, Change Data Capture, Streaming and outbound messages; UI API, GraphQL, the Reports API, Chatter and Connect, Named Credentials and External Services) were added on 2026-12-21 by maintainer decision, ahead of the first release, which they never hold up. They form three new tracks, L, V and I. Plans 88, 91, 93, 98, 99, 102, 103 and 104 need nothing open and can start in parallel. Voting closed for items 7–9. [Design](../superpowers/specs/2026-12-21-integration-paths-design.md).

Plan 86 (Custom Error elements in record-triggered flows, independent in track
G) merged on 2026-12-21 ([#183](https://github.com/occupysaas/salescompel/pull/183),
closing [#158](https://github.com/occupysaas/salescompel/issues/158)). Before-save
and after-save flows that hold the element now activate, and the element fails
the record with its messages. Before-delete flows still refuse it. No plan in
the Needs table needs it.
[Decisions, gaps and tests](../compat/plan-86-flow-custom-errors.md).

Plan 74 (Process Builder, independent in track H) is implemented on branch
`plan-74-process-builder` and awaits review. Active processes run on saves,
launch flows and queue scheduled actions, and a process that can't run says
why. It closes [#122](https://github.com/occupysaas/salescompel/issues/122)
when it merges.
[Decisions, gaps and tests](../compat/plan-74-process-builder.md).

Plan 78 (Person Accounts, track C) is in progress on branch
`plan-78-person-accounts`. A PR will follow
([#140](https://github.com/occupysaas/salescompel/issues/140)). It adds
tenant enablement, linked Contacts, lead conversion, migration and app support.
[Decisions and gaps](../compat/plan-78-person-accounts.md).

Plan 79 (email templates and attachments, track C) is implemented on branch
`plan-79-email-templates`, awaiting review and CI
([#141](https://github.com/occupysaas/salescompel/issues/141)). Classic email
templates deploy through the Metadata API and merge as the sender in
`emailSimple` and the app's email dialog, and emails carry file attachments.
It frees nothing new until it merges: Plan 80 needs it merged and #141 closed.
[Decisions and gaps](../compat/plan-79-email-templates.md).

Plan 80 (email deliverability and list email, track C) is implemented on
branch `plan-80-email-deliverability` and awaits review. Each org has an
email access level that every message passes, bounces mark the logged email
and the Contact or Lead, and a user sends one template to up to 200 people
chosen in a list view. It closes
[#142](https://github.com/occupysaas/salescompel/issues/142) when it merges
and frees nothing new.
[Decisions, gaps and tests](../compat/plan-80-email-deliverability.md).

Plan 72 (screen flows, independent in track H) merged on 2026-12-19
([#176](https://github.com/occupysaas/salescompel/pull/176), closing
[#120](https://github.com/occupysaas/salescompel/issues/120)). An active screen
flow runs in a window over the page, with record choices, lookups, validation,
Pause and Resume. A record page has a Run flow menu, and Paused flows lists a
person's saved runs.
[Decisions, gaps and tests](../compat/plan-72-screen-flows.md).

Plan 73 (Workflow Rules, independent in track H) merged on 2026-12-19
([#168](https://github.com/occupysaas/salescompel/pull/168), closing
[#121](https://github.com/occupysaas/salescompel/issues/121)). Active rules
update fields, create tasks and queue time-dependent actions. Email alerts
wait for email templates
([#141](https://github.com/occupysaas/salescompel/issues/141)).
[Decisions, gaps and tests](../compat/plan-73-workflow-rules.md).

Plan 71 (subflows, Send Email and flow errors, independent in track G) merged
on 2026-12-18 ([#163](https://github.com/occupysaas/salescompel/pull/163),
closing [#119](https://github.com/occupysaas/salescompel/issues/119)). Flows can
call subflows and send email, and failed flow runs are listed in Setup and
reported by email. Other core actions stay refused.
[Decisions, gaps and tests](../compat/plan-71-subflows-actions.md).

Plan 82 (Enterprise Territory Management, track C) merged on 2026-12-22
([#174](https://github.com/occupysaas/salescompel/pull/174), closing
[#144](https://github.com/occupysaas/salescompel/issues/144)). It was built
without an org to observe.
[Design](../superpowers/specs/2026-12-19-plan-82-territories-design.md),
[decisions and gaps](../compat/plan-82-territories.md).

Plan 81 (Collaborative forecasting, track C) is implemented on branch
`plan-81-forecasting` and awaits review. It was built without an org to
observe and with a design the maintainer has not reviewed yet.
[Design](../superpowers/specs/2026-12-20-plan-81-forecasting-design.md),
[decisions and gaps](../compat/plan-81-forecasting.md).

Plan 83 (delta extraction, track D) merged on 2026-12-22
([#172](https://github.com/occupysaas/salescompel/pull/172)).
`extract --since` writes a delta bundle with the changed and deleted records,
`--resume` continues an interrupted run, and the dry run reports a delta
against its base. [Decisions and gaps](../compat/plan-83-delta-extraction.md).

Plan 84 (delta load, track D) is in review on branch `plan-84-delta-load`
([#146](https://github.com/occupysaas/salescompel/issues/146)).
`import load` applies a delta to the tenant that holds its base, keeps local
edits by default and sends deletions to the recycle bin. `import reconcile
--base` checks the combined result.
[Decisions, gaps and tests](../compat/plan-84-delta-load.md).

Plan 87 (delete-triggered flows, independent in track G) is implemented on
branch `plan-87-delete-triggered-flows` and awaits review. Active
before-delete flows run in the `before-delete-flows` stage. No plan in the
Needs table needs it. [Decisions and gaps](../compat/plan-87-delete-triggered-flows.md).

Plan 76 (Lead assignment rules, track H) merged on 2026-12-18
([#162](https://github.com/occupysaas/salescompel/pull/162), closing
[#124](https://github.com/occupysaas/salescompel/issues/124)).
[Decisions and gaps](../compat/plan-76-lead-assignment-rules.md).

Plan 70 (scheduled paths and schedule-triggered flows, track G) merged on
2026-12-18 ([#161](https://github.com/occupysaas/salescompel/pull/161),
closing [#118](https://github.com/occupysaas/salescompel/issues/118)).
[Decisions and gaps](../compat/plan-70-scheduled-flows.md).

Plan 69 (after-save record-triggered flows, track G) merged on 2026-12-18
([#160](https://github.com/occupysaas/salescompel/pull/160), closing
[#117](https://github.com/occupysaas/salescompel/issues/117)). Active after-save
flows run on every create and update path. The independent Plans 71, 86 and 87
are unblocked.
[Decisions and gaps](../compat/plan-69-after-save-flows.md).

Plans 86 (Custom Error elements in record-triggered flows, [#158](https://github.com/occupysaas/salescompel/issues/158)) and 87 (delete-triggered flows, [#159](https://github.com/occupysaas/salescompel/issues/159)) were added to track G on 2026-12-17 by maintainer decision, as independent items. Both need Plan 69. They never hold up the first release.

Plan 68 (before-save record-triggered flows, track G) merged on 2026-12-17
([#157](https://github.com/occupysaas/salescompel/pull/157), closing
[#116](https://github.com/occupysaas/salescompel/issues/116)). Active fast
field update flows run before save on every write path. Plan 69
([#117](https://github.com/occupysaas/salescompel/issues/117)) is now
unblocked. The roll-up master save gap is
[#156](https://github.com/occupysaas/salescompel/issues/156).
[Decisions and gaps](../compat/plan-68-before-save-flows.md).

Plan 65 (order of execution, track G) is implemented and in review on
`plan-65-order-of-execution` ([#113](https://github.com/occupysaas/salescompel/issues/113)).
Reference-org observation is pending. [Decisions and gaps](../compat/plan-65-order-of-execution.md).

Plans 78–85 (roadmap §5 items 4 and 5: Person Accounts, email templates and deliverability, forecasting, territories; delta extraction, delta load and cutover rehearsal) were added on 2026-12-15 by maintainer decision, ahead of the first release, which they never hold up. Plans 78, 79, 81, 82 and 83 need nothing open and can start in parallel. Voting closed for scheduled roadmap items. [Design](../superpowers/specs/2026-12-15-sales-cutover-paths-design.md).

Plans 60–77 (roadmap §5 items 1–3: formulas, validation rules and roll-ups; common Flow and the order of execution; the remaining declarative automation) were added on 2026-12-12 by maintainer decision, ahead of the first release. They never hold up the release. Plans 60, 63 and 66 need nothing open and can start in parallel. Escalation rules moved to roadmap item 14, because they need Case. [Design](../superpowers/specs/2026-12-12-declarative-logic-paths-design.md).

Plan 49 (two-tier CI and release pipeline) merged on 2026-12-12 ([#104](https://github.com/occupysaas/salescompel/pull/104), closing [#39](https://github.com/occupysaas/salescompel/issues/39); CI run [48980882932](https://github.com/occupysaas/salescompel/actions/runs/48980882932)). Code now reaches `main` only through a pull request that passes `gate`. The maintainer may still push docs-only changes directly. The first release
waits for Plans 48 and 50. See the [pipeline record](../compat/plan-49-release-pipeline.md).

Plans 31, 33, 34 and 36 have landed. Plan 30 has landed (merged in [#67](https://github.com/occupysaas/salescompel/pull/67), closing [#20](https://github.com/occupysaas/salescompel/issues/20)); its [compatibility record](../compat/plan-30-record-lifecycle.md) holds the decisions, gaps and operator guide. Plan 32 (Bulk API 2.0) has landed (merged in [#68](https://github.com/occupysaas/salescompel/pull/68), closing [#22](https://github.com/occupysaas/salescompel/issues/22)); its [compatibility record](../compat/plan-32-bulk-api.md) holds the decisions, gaps and operator guide. Plans 45 and 46 follow Plan 32 and the dry run in track D; this note does not change any claim. Plan 35 is claimed by the maintainer and in progress on branch `plan-35-metadata-subset`; its [compatibility record](../compat/plan-35-metadata-subset.md) holds the observation. Plan 44 is implemented on branch `plan-44-dry-run-report`, pending CI and maintainer merge; its [compatibility record](../compat/plan-44-dry-run-report.md) holds the decisions and gaps.
Plans **37**, **38**, **40** and **42** become unblocked by Plan 36 once
[#26](https://github.com/occupysaas/salescompel/issues/26) closes, as shown in
the Needs table below and required by the issue-closure rule under Free items.
Plans 37, 38 and 40 are independent track C items; Plan 42 follows 36 in
track A. All remain subject to the live claim rules below. Plan 39 still
needs 38, Plan 41 needs 37 and 38, and Plan 43 needs 42.

[Plan 42's implementation record](../compat/plan-42-list-views-search.md)
documents saved list views, search and recent records. Plan 43 becomes
unblocked once Plan 42 merges and [#32](https://github.com/occupysaas/salescompel/issues/32)
closes, subject to live claims and track A rules. Full Plan 42 CI verification
is pending; this record does not declare Plan 43 free before that merge.

Plan 47 (connected extraction, independent in track D) has landed (PR #66):
`salescompel extract` writes a
SalesCompel bundle from an org for the dry run. Its
[compatibility record](../compat/plan-47-connected-extraction.md) holds the
decisions and gaps, and the [extract guide](../migration/extract.md) the usage.
It frees nothing new.

[Plan 36's implementation record](../compat/plan-36-application-shell.md)
tracks the parallel acceptance tasks and pending maintainer visual review;
Plan 13's visual acceptance item remains open. This documentation update
does not change issue claims or closure state.

Plan 54 (multi-currency, independent in track O) merged on 2026-12-11
(#70), contributed by @product-manager2. Its
[compatibility record](../compat/plan-54-multi-currency.md) holds the
documentation review, decisions and open gaps.

Plan 40 (activities and notes, track C) merged on 2026-12-12
([#84](https://github.com/occupysaas/salescompel/pull/84), closing [#30](https://github.com/occupysaas/salescompel/issues/30); CI run
[48955833253](https://github.com/occupysaas/salescompel/actions/runs/48955833253)). Plan 52
([#59](https://github.com/occupysaas/salescompel/issues/59)) is now unblocked. [Decisions, gaps and evidence](../compat/plan-40-activities-notes.md).

Plan 62 (validation rules, track F) merged on 2026-12-13
([#132](https://github.com/occupysaas/salescompel/pull/132), closing [#110](https://github.com/occupysaas/salescompel/issues/110); CI run
[49168263287](https://github.com/occupysaas/salescompel/actions/runs/49168263287)). Active rules run on every user write; the
web app has its first Setup page. [Decisions, gaps and deviations](../compat/plan-62-validation-rules.md).

Plan 60 (formula engine, track F) merged on 2026-12-13
([#126](https://github.com/occupysaas/salescompel/pull/126), closing [#108](https://github.com/occupysaas/salescompel/issues/108); CI run
[49114913317](https://github.com/occupysaas/salescompel/actions/runs/49114913317)). Plans 61
([#109](https://github.com/occupysaas/salescompel/issues/109)) and 62
([#110](https://github.com/occupysaas/salescompel/issues/110)) are now unblocked; they consume
`formula.Compile`, `NewTableResolver(snap, root, now, zone, firstArg)` and `Eval`. [Decisions, gaps,
unobserved assumptions and deviations from the plan](../compat/plan-60-formula-engine.md).

Plan 61 (formula fields calculated, independent in track F) is implemented on
branch `plan-61-formula-fields` and awaits review. A formula field the engine
accepts is calculated on every read; the others stay stored with a reason.
Plan 64 ([#112](https://github.com/occupysaas/salescompel/issues/112)) needs
it to merge and [#109](https://github.com/occupysaas/salescompel/issues/109)
to close. [Decisions and gaps](../compat/plan-61-formula-fields.md).

Plan 64 (default-value formulas, globals and remaining functions, track F)
merged on 2026-12-17 ([#154](https://github.com/occupysaas/salescompel/pull/154),
closing [#112](https://github.com/occupysaas/salescompel/issues/112)).
Default-value formulas fill omitted fields on create and pre-fill the app's
new-record form; formulas read `$User`, `$Profile`, `$UserRole`,
`$Organization` and `$System.OriginDateTime`; and `INCLUDES`, `REGEX`,
`HYPERLINK`, `IMAGE`, `VLOOKUP` and `CURRENCYRATE` work.
[Decisions, gaps and deviations](../compat/plan-64-formula-functions-defaults.md).

Plan 67 (flow runtime core, track G) merged on 2026-12-17
([#153](https://github.com/occupysaas/salescompel/pull/153), closing
[#115](https://github.com/occupysaas/salescompel/issues/115)). Active
autolaunched flows run through the actions API. Plans 68
([#116](https://github.com/occupysaas/salescompel/issues/116)) and 72
([#120](https://github.com/occupysaas/salescompel/issues/120)) are now
unblocked. [Decisions, gaps and operator
guide](../compat/plan-67-flow-runtime.md).

Plan 66 (flow storage, versions and activation, independent in track G)
merged ([#149](https://github.com/occupysaas/salescompel/pull/149), closing
[#114](https://github.com/occupysaas/salescompel/issues/114)). Flows deploy
and retrieve with numbered versions and show their real state in Setup →
Flows, `FlowDefinitionView`, `FlowVersionView` and the dry run.
[Decisions, deviations and gaps](../compat/plan-66-flow-storage-activation.md).

Plan 75 (approval processes, independent in track H) is implemented on
branch `plan-75-approval-processes` and awaits review. Deployed approval
processes that SalesCompel can run accept requests through REST
`process/approvals`, lock their records, run their field updates and tasks,
and show in the app's Approval History panel and Home's Items to Approve. No
plan in the Needs table needs it, so it frees nothing; it closes
[#123](https://github.com/occupysaas/salescompel/issues/123) when it merges.
[Decisions, gaps and tests](../compat/plan-75-approval-processes.md).

Plan 76 (Lead assignment rules, independent in track H) is implemented on
branch `plan-76-lead-assignment-rules` and awaits review. A deployed Lead
rule that SalesCompel can run activates and sets the owner after the after
triggers, on REST writes as `Sforce-Auto-Assign` says, on Bulk jobs with
`assignmentRuleId` and from the app's Lead form checkbox; Setup →
Assignment rules shows and switches the active rule. No plan in the Needs
table needs it, so it frees nothing; it closes
[#124](https://github.com/occupysaas/salescompel/issues/124) when it merges.
[Decisions, gaps and tests](../compat/plan-76-lead-assignment-rules.md).

Plan 77 (duplicate and matching rules, independent in track H) is implemented
on branch `plan-77-duplicate-rules` and awaits review. Duplicate rules run on
create and edit, with the standard account, contact and lead rules active in
every tenant. [Decisions and gaps](../compat/plan-77-duplicate-rules.md).

Plan 56 (Composite Tree, independent in track W) merged on 2026-12-11
([#77](https://github.com/occupysaas/salescompel/pull/77)): atomic creation of
related records. [CI run](https://github.com/occupysaas/salescompel/actions/runs/48730053843). The [compatibility record](../compat/plan-56-composite-tree.md)
lists the Go tests, CLI import steps and open questions.

Plan 58 (recently viewed, independent in track O) is implemented on branch
`plan-58-recently-viewed` and awaits review. Its
[compatibility record](../compat/plan-58-recently-viewed.md) holds the
observation, decisions and gaps.

Plan 52 (outbound email from activities, independent in track C) is implemented on
`plan-52-activity-email` and awaits review and CI. Its
[compatibility record](../compat/plan-52-activity-email.md) holds the observation,
decisions, gaps and the operator guide for the SMTP settings.

Plan 57 (account hierarchy, independent in track C) merged in #81. Its
[compatibility record](../compat/plan-57-account-hierarchy.md) holds the
observation, decisions and gaps.

Plan 59 (localized error messages, independent in track O) merged in #80. Its
[record](../compat/plan-59-localized-errors.md) lists the codes, the places
changed, decisions and gaps.

Plan 55 (complete translations, independent in track O) merged on
2026-12-11 (#69): the de, fr, pt_BR and iw catalogs now match en_US. Its
[compatibility record](../compat/plan-55-translations.md) holds the decisions
and gaps. It frees nothing new.

Plan 51 (Composite Graph and Batch, independent in track W) merged on
2026-12-11 (#72), contributed by @dneidig. Its
[compatibility record](../compat/plan-51-composite-graph-batch.md) holds the
decisions and gaps. It frees nothing new.

Plan 48 (security review and hardening, track E) is implemented on branch
`plan-48-security-review`, pending CI and maintainer merge; its
[record](../compat/plan-48-security-review.md) holds the findings, decisions,
gaps and the operator guide for the throttles and allowances. Plan 49 needs
it to merge and [#38](https://github.com/occupysaas/salescompel/issues/38) to close.

The live status is always the issue list:
`gh issue list --label path --state open`.

## Tracks

Every item belongs to a track. A track fixes the order of its items and the
part of the code they touch. Only one item per track is in progress at a time,
except for items marked *independent*.

| Track | Items, in order | Code area |
|---|---|---|
| R — Records API | Plan 30 Record lifecycle → Plan 32 Bulk API 2.0 | record write path, `/limits`, headers, bulk jobs and worker |
| W — Composite (independent) | Plan 31 Composite II and sObject Collections; Plan 51 Composite Graph and Batch; Plan 56 Composite Tree | composite and collections endpoints |
| S — Security model | Plan 33 Users, profiles, permission sets → Plan 34 Sharing | users, permissions, access checks in every API path |
| A — Application | Plan 36 Live application shell (maintainer-only) → Plan 42 List views and search → Plan 43 Reports and dashboards | `web/`, UI-facing APIs, search |
| C — CRM objects (each item independent) | Plan 37 Leads and conversion; Plan 38 Opportunities; Plan 39 Products and price books; Plan 40 Activities and notes; Plan 41 Campaigns; Plan 52 Outbound email from activities; Plan 53 Quotes; Plan 57 Account hierarchy; Plan 78 Person Accounts; Plan 79 Email templates; Plan 80 Email deliverability; Plan 81 Forecasting; Plan 82 Territories | standard sales objects and their pages |
| D — Data in and out | Plan 35 Metadata subset → Plan 44 Dry-run report → Plan 45 Data load → Plan 46 Reconciliation and export → Plan 83 Delta extraction → Plan 84 Delta load → Plan 85 Cutover rehearsal; Plan 47 Connected extraction (independent) | Metadata API, bundles, import and export |
| E — Release (maintainer-only) | Plan 48 Security review → Plan 49 Release pipeline → Plan 50 First-run docs | whole repository, release tooling |
| F — Formulas | Plan 60 Formula engine → Plan 64 Default values, globals and remaining functions; Plans 61 Formula fields, 62 Validation rules and 63 Roll-up summary fields (independent) | `internal/formula`, field reads, write-path validation, roll-ups |
| G — Order of execution and Flow | Plan 65 Order of execution → Plan 67 Flow runtime → Plan 68 Before-save flows → Plan 69 After-save flows → Plan 70 Scheduled flows; Plans 66 Flow storage, 71 Subflows and actions, 86 Flow custom errors and 87 Delete-triggered flows (independent) | the save pipeline in `internal/records`, `internal/flow` |
| H — Other automation (each item independent) | Plan 72 Screen flows; Plan 73 Workflow Rules; Plan 74 Process Builder; Plan 75 Approval processes; Plan 76 Lead assignment rules; Plan 77 Duplicate and matching rules | varies; see each brief |
| L — SOAP and Data Loader | Plan 88 SOAP login, describe and queries → Plan 89 SOAP writes → Plan 92 Data Loader; Plans 90 Enterprise WSDL and 91 Bulk API 1.0 (independent) | SOAP endpoints, `/services/async`, `compat/clients/` |
| V — Events | Plan 93 Event bus and platform events; then Plans 94 Pub/Sub API, 95 Change Data Capture, 96 Streaming API, 97 Event-triggered automation and 98 Outbound messages (independent) | `internal/events`, the write path's outbox, delivery protocols |
| I — Integration surfaces (each item independent) | Plan 99 UI API records; Plan 100 UI API lists; Plan 101 GraphQL; Plan 102 Reports API; Plan 103 Chatter and Connect; Plan 104 Named Credentials and callouts; Plan 105 External Services | varies; see each brief |
| X — Apex | Plan 106 Parser and architecture → Plan 108 Type checking → Plan 109 Execution core → Plan 110 SOQL, SOSL and DML → Plan 111 Triggers; Plans 107 and 112–123 (independent) | `internal/apex`, the save pipeline, Tooling API |
| O — Optional (each item independent) | Plan 54 Multi-currency; Plan 55 Complete translations; Plan 58 Recently viewed; Plan 59 Localized error messages in the app | varies; see each brief |

| Plan | Track | Needs | Brief | Issue |
|---|---|---|---|---|
| 30 Record lifecycle | R | 27, 29 | [brief](plan-30-record-lifecycle.md) | [#20](https://github.com/occupysaas/salescompel/issues/20) |
| 31 Composite II and Collections | W | 29 | [brief](plan-31-composite-collections.md) | [#21](https://github.com/occupysaas/salescompel/issues/21) |
| 32 Bulk API 2.0 | R | 29, 30 | [brief](plan-32-bulk-api.md) | [#22](https://github.com/occupysaas/salescompel/issues/22) |
| 33 Users, profiles, permission sets | S | 26, 27, 29 | [brief](plan-33-users-profiles-permissions.md) | [#23](https://github.com/occupysaas/salescompel/issues/23) |
| 34 Sharing | S | 33 | [brief](plan-34-sharing.md) | [#24](https://github.com/occupysaas/salescompel/issues/24) |
| 35 Metadata subset | D | 28, 33 | [brief](plan-35-metadata-subset.md) | [#25](https://github.com/occupysaas/salescompel/issues/25) |
| 36 Live application shell | A (maintainer-only) | 26, 28, 33 | [brief](plan-36-application-shell.md) | [#26](https://github.com/occupysaas/salescompel/issues/26) |
| 37 Leads and conversion | C | 34, 36 | [brief](plan-37-leads-conversion.md) | [#27](https://github.com/occupysaas/salescompel/issues/27) |
| 38 Opportunities | C | 34, 36 | [brief](plan-38-opportunities.md) | [#28](https://github.com/occupysaas/salescompel/issues/28) |
| 39 Products and price books | C | 38 | [brief](plan-39-products-price-books.md) | [#29](https://github.com/occupysaas/salescompel/issues/29) |
| 40 Activities and notes | C | 36 | [brief](plan-40-activities-notes.md) | [#30](https://github.com/occupysaas/salescompel/issues/30) |
| 41 Campaigns | C | 37, 38 | [brief](plan-41-campaigns.md) | [#31](https://github.com/occupysaas/salescompel/issues/31) |
| 42 List views and search | A | 29, 36 | [brief](plan-42-list-views-search.md) | [#32](https://github.com/occupysaas/salescompel/issues/32) |
| 43 Reports and dashboards | A | 29, 34, 42 | [brief](plan-43-reports-dashboards.md) | [#33](https://github.com/occupysaas/salescompel/issues/33) |
| 44 Dry-run report | D | 35 | [brief](plan-44-dry-run-report.md) | [#34](https://github.com/occupysaas/salescompel/issues/34) |
| 45 Data load | D | 32, 44 | [brief](plan-45-data-load.md) | [#35](https://github.com/occupysaas/salescompel/issues/35) |
| 46 Reconciliation and export | D | 45 | [brief](plan-46-reconciliation-export.md) | [#36](https://github.com/occupysaas/salescompel/issues/36) |
| 47 Connected extraction | D (independent) | 44 | [brief](plan-47-connected-extraction.md) | [#37](https://github.com/occupysaas/salescompel/issues/37) |
| 48 Security review and hardening | E (maintainer-only) | all above | [brief](plan-48-security-review.md) | [#38](https://github.com/occupysaas/salescompel/issues/38) |
| 49 Release pipeline | E (maintainer-only) | 48 | [brief](plan-49-release-pipeline.md) | [#39](https://github.com/occupysaas/salescompel/issues/39) |
| 50 First-run docs | E (maintainer-only) | 49 | [brief](plan-50-first-run-docs.md) | [#40](https://github.com/occupysaas/salescompel/issues/40) |
| 51 Composite Graph and Batch | W (independent) | 31 | [brief](plan-51-composite-graph-batch.md) | [#58](https://github.com/occupysaas/salescompel/issues/58) |
| 52 Outbound email from activities | C | 40 | [brief](plan-52-activity-email.md) | [#59](https://github.com/occupysaas/salescompel/issues/59) |
| 53 Quotes | C | 39 | [brief](plan-53-quotes.md) | [#60](https://github.com/occupysaas/salescompel/issues/60) |
| 54 Multi-currency | O | 38, 43 | [brief](plan-54-multi-currency.md) | [#61](https://github.com/occupysaas/salescompel/issues/61) |
| 55 Complete translations | O | — | [brief](plan-55-translations.md) | [#62](https://github.com/occupysaas/salescompel/issues/62) |
| 56 Composite Tree | W (independent) | 51 | [brief](plan-56-composite-tree.md) | [#73](https://github.com/occupysaas/salescompel/issues/73) |
| 57 Account hierarchy | C | 38, 45 | [brief](plan-57-account-hierarchy.md) | [#74](https://github.com/occupysaas/salescompel/issues/74) |
| 58 Recently viewed | O | 30, 42 | [brief](plan-58-recently-viewed.md) | [#75](https://github.com/occupysaas/salescompel/issues/75) |
| 59 Localized error messages in the app | O | 36, 55 | [brief](plan-59-localized-errors.md) | [#76](https://github.com/occupysaas/salescompel/issues/76) |
| 60 Formula engine | F | — | [brief](plan-60-formula-engine.md) | [#108](https://github.com/occupysaas/salescompel/issues/108) |
| 61 Formula fields calculated | F (independent) | 60 | [brief](plan-61-formula-fields.md) | [#109](https://github.com/occupysaas/salescompel/issues/109) |
| 62 Validation rules enforced | F (independent) | 60 | [brief](plan-62-validation-rules.md) | [#110](https://github.com/occupysaas/salescompel/issues/110) |
| 63 Roll-up summary fields | F (independent) | — | [brief](plan-63-rollup-summary-fields.md) | [#111](https://github.com/occupysaas/salescompel/issues/111) |
| 64 Default-value formulas, globals and remaining functions | F | 61 | [brief](plan-64-formula-functions-defaults.md) | [#112](https://github.com/occupysaas/salescompel/issues/112) |
| 65 Order of execution | G | 62, 63 | [brief](plan-65-order-of-execution.md) | [#113](https://github.com/occupysaas/salescompel/issues/113) |
| 66 Flow storage, versions and activation | G (independent) | — | [brief](plan-66-flow-storage-activation.md) | [#114](https://github.com/occupysaas/salescompel/issues/114) |
| 67 Flow runtime core | G | 60, 66 | [brief](plan-67-flow-runtime.md) | [#115](https://github.com/occupysaas/salescompel/issues/115) |
| 68 Before-save record-triggered flows | G | 65, 67 | [brief](plan-68-before-save-flows.md) | [#116](https://github.com/occupysaas/salescompel/issues/116) |
| 69 After-save record-triggered flows | G | 68 | [brief](plan-69-after-save-flows.md) | [#117](https://github.com/occupysaas/salescompel/issues/117) |
| 70 Scheduled paths and schedule-triggered flows | G | 69 | [brief](plan-70-scheduled-flows.md) | [#118](https://github.com/occupysaas/salescompel/issues/118) |
| 71 Subflows, core actions and flow errors | G (independent) | 69 | [brief](plan-71-subflows-actions.md) | [#119](https://github.com/occupysaas/salescompel/issues/119) |
| 72 Screen flows | H (independent) | 67 | [brief](plan-72-screen-flows.md) | [#120](https://github.com/occupysaas/salescompel/issues/120) |
| 73 Workflow Rules | H (independent) | 65, 70 | [brief](plan-73-workflow-rules.md) | [#121](https://github.com/occupysaas/salescompel/issues/121) |
| 74 Process Builder | H (independent) | 69 | [brief](plan-74-process-builder.md) | [#122](https://github.com/occupysaas/salescompel/issues/122) |
| 75 Approval processes | H (independent) | 65 | [brief](plan-75-approval-processes.md) | [#123](https://github.com/occupysaas/salescompel/issues/123) |
| 76 Lead assignment rules | H (independent) | 65 | [brief](plan-76-lead-assignment-rules.md) | [#124](https://github.com/occupysaas/salescompel/issues/124) |
| 77 Duplicate and matching rules | H (independent) | 65 | [brief](plan-77-duplicate-rules.md) | [#125](https://github.com/occupysaas/salescompel/issues/125) |
| 78 Person Accounts | C | — | [brief](plan-78-person-accounts.md) | [#140](https://github.com/occupysaas/salescompel/issues/140) |
| 79 Email templates and attachments | C | 52 | [brief](plan-79-email-templates.md) | [#141](https://github.com/occupysaas/salescompel/issues/141) |
| 80 Email deliverability and list email | C | 79 | [brief](plan-80-email-deliverability.md) | [#142](https://github.com/occupysaas/salescompel/issues/142) |
| 81 Collaborative forecasting | C | 38 | [brief](plan-81-forecasting.md) | [#143](https://github.com/occupysaas/salescompel/issues/143) |
| 82 Enterprise Territory Management | C | 34 | [brief](plan-82-territories.md) | [#144](https://github.com/occupysaas/salescompel/issues/144) |
| 83 Delta extraction | D | 47 | [brief](plan-83-delta-extraction.md) | [#145](https://github.com/occupysaas/salescompel/issues/145) |
| 84 Delta load | D | 46, 83 | [brief](plan-84-delta-load.md) | [#146](https://github.com/occupysaas/salescompel/issues/146) |
| 85 Cutover rehearsal | D | 84 | [brief](plan-85-cutover-rehearsal.md) | [#147](https://github.com/occupysaas/salescompel/issues/147) |
| 86 Custom Error elements in record-triggered flows | G (independent) | 69 | [brief](plan-86-flow-custom-errors.md) | [#158](https://github.com/occupysaas/salescompel/issues/158) |
| 87 Delete-triggered flows | G (independent) | 69 | [brief](plan-87-delete-triggered-flows.md) | [#159](https://github.com/occupysaas/salescompel/issues/159) |
| 88 SOAP login, describe and queries | L | — | [brief](plan-88-soap-login-describe-query.md) | [#184](https://github.com/occupysaas/salescompel/issues/184) |
| 89 SOAP writes | L | 88 | [brief](plan-89-soap-writes.md) | [#185](https://github.com/occupysaas/salescompel/issues/185) |
| 90 Enterprise WSDL and endpoint | L (independent) | 89 | [brief](plan-90-enterprise-wsdl.md) | [#186](https://github.com/occupysaas/salescompel/issues/186) |
| 91 Bulk API 1.0 | L (independent) | — | [brief](plan-91-bulk-api-1.md) | [#187](https://github.com/occupysaas/salescompel/issues/187) |
| 92 Data Loader as an acceptance client | L | 89, 91 | [brief](plan-92-data-loader.md) | [#188](https://github.com/occupysaas/salescompel/issues/188) |
| 93 Event bus and platform events | V | — | [brief](plan-93-event-bus-platform-events.md) | [#189](https://github.com/occupysaas/salescompel/issues/189) |
| 94 Pub/Sub API | V (independent) | 93 | [brief](plan-94-pubsub-api.md) | [#190](https://github.com/occupysaas/salescompel/issues/190) |
| 95 Change Data Capture | V (independent) | 93 | [brief](plan-95-change-data-capture.md) | [#191](https://github.com/occupysaas/salescompel/issues/191) |
| 96 Streaming API (CometD) | V (independent) | 93 | [brief](plan-96-streaming-api.md) | [#192](https://github.com/occupysaas/salescompel/issues/192) |
| 97 Platform-event-triggered flows and processes | V (independent) | 93 | [brief](plan-97-event-triggered-automation.md) | [#193](https://github.com/occupysaas/salescompel/issues/193) |
| 98 Outbound messages | V (independent) | — | [brief](plan-98-outbound-messages.md) | [#194](https://github.com/occupysaas/salescompel/issues/194) |
| 99 UI API object info and records | I (independent) | — | [brief](plan-99-ui-api-records.md) | [#195](https://github.com/occupysaas/salescompel/issues/195) |
| 100 UI API lists, related lists and lookups | I (independent) | 99 | [brief](plan-100-ui-api-lists.md) | [#196](https://github.com/occupysaas/salescompel/issues/196) |
| 101 GraphQL API | I (independent) | 99 | [brief](plan-101-graphql-api.md) | [#197](https://github.com/occupysaas/salescompel/issues/197) |
| 102 Reports and Dashboards REST API | I (independent) | — | [brief](plan-102-reports-api.md) | [#198](https://github.com/occupysaas/salescompel/issues/198) |
| 103 Chatter feeds and Connect REST | I (independent) | — | [brief](plan-103-chatter-connect.md) | [#199](https://github.com/occupysaas/salescompel/issues/199) |
| 104 Named and External Credentials and HTTP callouts | I (independent) | — | [brief](plan-104-named-credentials-callouts.md) | [#200](https://github.com/occupysaas/salescompel/issues/200) |
| 105 External Services | I (independent) | 104 | [brief](plan-105-external-services.md) | [#201](https://github.com/occupysaas/salescompel/issues/201) |
| 106 Apex parser and runtime architecture | X | — | [brief](plan-106-apex-parser.md) | [#202](https://github.com/occupysaas/salescompel/issues/202) |
| 107 Apex classes and triggers: storage and deploy | X (independent) | 106 | [brief](plan-107-apex-storage-deploy.md) | [#203](https://github.com/occupysaas/salescompel/issues/203) |
| 108 Apex type checking and symbol resolution | X | 106 | [brief](plan-108-apex-type-checker.md) | [#204](https://github.com/occupysaas/salescompel/issues/204) |
| 109 Apex execution core | X | 108 | [brief](plan-109-apex-interpreter.md) | [#205](https://github.com/occupysaas/salescompel/issues/205) |
| 110 SOQL, SOSL and DML in Apex | X | 109 | [brief](plan-110-apex-database.md) | [#206](https://github.com/occupysaas/salescompel/issues/206) |
| 111 Apex triggers in the order of execution | X | 110 | [brief](plan-111-apex-triggers.md) | [#207](https://github.com/occupysaas/salescompel/issues/207) |
| 112 Apex standard library: core classes | X (independent) | 109 | [brief](plan-112-apex-system-library.md) | [#208](https://github.com/occupysaas/salescompel/issues/208) |
| 113 Dynamic Apex, Schema and JSON | X (independent) | 110 | [brief](plan-113-apex-dynamic-json.md) | [#209](https://github.com/occupysaas/salescompel/issues/209) |
| 114 Apex tests and code coverage | X (independent) | 110 | [brief](plan-114-apex-tests.md) | [#210](https://github.com/occupysaas/salescompel/issues/210) |
| 115 Anonymous Apex and debug logs | X (independent) | 110 | [brief](plan-115-apex-anonymous-logs.md) | [#211](https://github.com/occupysaas/salescompel/issues/211) |
| 116 Asynchronous Apex | X (independent) | 110 | [brief](plan-116-apex-async.md) | [#212](https://github.com/occupysaas/salescompel/issues/212) |
| 117 Apex REST and SOAP web services | X (independent) | 110 | [brief](plan-117-apex-web-services.md) | [#213](https://github.com/occupysaas/salescompel/issues/213) |
| 118 Invocable Apex and Apex actions | X (independent) | 110 | [brief](plan-118-apex-invocable.md) | [#214](https://github.com/occupysaas/salescompel/issues/214) |
| 119 Apex callouts | X (independent) | 110, 104 | [brief](plan-119-apex-callouts.md) | [#215](https://github.com/occupysaas/salescompel/issues/215) |
| 120 Email from Apex | X (independent) | 110 | [brief](plan-120-apex-email.md) | [#216](https://github.com/occupysaas/salescompel/issues/216) |
| 121 Platform events in Apex | X (independent) | 111, 93 | [brief](plan-121-apex-platform-events.md) | [#217](https://github.com/occupysaas/salescompel/issues/217) |
| 122 Apex resource limits and isolation | X (independent) | 109 | [brief](plan-122-apex-isolation.md) | [#218](https://github.com/occupysaas/salescompel/issues/218) |
| 123 Open-source Apex as acceptance workloads | X (independent) | 114 | [brief](plan-123-apex-acceptance-workloads.md) | [#219](https://github.com/occupysaas/salescompel/issues/219) |

Plans 25–29 have merged, so a dependency on them is already met.

Plans 51–59 are optional: the roadmap's "if ready, never waited for" items
(§4), and Plans 56–59 close gaps recorded by merged plans. They merge whenever they are ready and never hold up the first release.
Plans 60–77 are roadmap §5 items 1–3, scheduled early by maintainer decision on 2026-12-12, and Plans 78–85 are items 4 and 5, scheduled on 2026-12-15, Plans 88–105 are items 7–9 and Plans 106–123 are item 6 (Apex), all scheduled on 2026-12-21. Like the optional plans, they never hold up the first release. Items 10 onward come after it.

## Claiming

- **Claim:** comment `claiming` on the item's issue, then post the issue
  link in [Discord](https://discord.com/invite/jZYA3r27tG)
  `#contributing-coordination`, so the maintainer sees it. Only the
  maintainer can add labels today, so the maintainer confirms your claim by
  adding `claimed` and assigning you.
- **A claim request blocks like a claim.** An open issue with a comment
  starting with `claiming`, from someone other than the maintainer
  (`thomasmeadows`), and no `claimed` label is **claim requested**. It counts
  as taken, for that item and for its track, until the maintainer confirms it
  or declines it. This stops two people claiming the same thing before anyone
  has looked. If two people comment `claiming`, the first comment wins.
- **Only the latest claim comment counts.** A later comment starting with
  `released` (from the claimant or the maintainer) or `declined` (from the
  maintainer) cancels every earlier `claiming` comment, and the item is free
  again unless it still has the `claimed` label.
- **Release:** comment `released`. The maintainer also removes `claimed` and
  the assignee. When a claim goes quiet, the maintainer asks first, then
  comments `released` and removes the label.
- **Maintainer-only items** can't be claimed by contributors. A `claiming`
  comment on one is ignored.
- **Finish:** the pull request that completes the item says
  `Closes #<issue>`, so merging it closes the issue.

## Free items

An item is **free** when all of these hold:

- its issue is open, not `claimed` and not claim requested
- every plan it needs has merged (its issue is closed, or it is Plan 29 or
  earlier)
- no other item in its track is claimed or claim requested
- it is not `maintainer-only`, unless the maintainer is the one asking

Independent items (Plans 31, 51 and 56, every track C, H, I and O item, Plans
61, 62, 63, 66, 71, 86 and 87, Plans 90 and 91, Plans 94–98, Plans 107 and 112–123, and Plan 47) ignore the track
rule, and they don't count toward it. A claimed Plan 47 does not block 44, 45
or 46.

## Migrations

Several plans add database migrations. A new migration takes its number when
its branch merges: the next one after the latest on `main`. Never reserve
numbers. The `migrations` check in `.github/workflows/dco.yml` catches a pull
request whose new migration is numbered at or below `main`'s latest. It also
runs on every push to `main`, in case a pull request went stale after its
last check. See [CONTRIBUTING.md](../../CONTRIBUTING.md#workflow).

## Session protocol

Agent sessions follow [AGENTS.md](../../AGENTS.md):

1. Unless you name a task, the agent lists the items with their status (free,
   claimed, claim requested, blocked or maintainer-only) and asks which one to
   work on.
2. On the item you choose, it claims the item, reads the brief, then runs
   brainstorming → spec → plan → implementation.
3. When the pull request merges or work stops, it updates the issue and asks
   what is next.
