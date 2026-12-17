# Plan 76 — Lead assignment rules: sources and decisions

Status: 2026-12-17, Task 1 of
[Plan 76](../superpowers/plans/2026-12-17-plan-76-lead-assignment-rules.md).
Plan 76 is a Short plan without a spec; the plan holds the design. Builds on
[Plan 65](plan-65-order-of-execution.md) (the order of execution) and
[Plan 66](plan-66-flow-storage-activation.md) (never active without running).
Later tasks add the deviations met while building and the test list.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The maintainer has authorized
no Salesforce org for this plan, so nothing here is newly observed. Behavior
comes from public documentation, read in a browser (page text only) on
2026-12-17, and from one earlier observation recorded by Plan 32. No CLI,
plugin or library source was read.

- `documented`: stated by the public source named.
- `observed`: captured from an authorized org; the record that holds it is named.
- `assumed`: a SalesCompel choice. Its reason is given; each is open to an observation.

## Sources

| Ref | Source (read 2026-12-17) | What it says, in our words | Mark |
|---|---|---|---|
| S1 | Metadata API Developer Guide (API 68.0), [`AssignmentRules`](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-assignmentrules.html) | A container per object, `<Object>.assignmentRules` in the folder `assignmentRules/`, members `*` or the object name; a single rule is the member type `AssignmentRule <Object>.<rule>`. Each `AssignmentRule` has `fullName`, `active` and a list of `ruleEntry`. A `RuleEntry` lists `assignedTo`, `assignedToType` (`User` or `Queue`), `booleanFilter`, `businessHours`, `businessHoursSource`, `criteriaItems`, `disableEscalationWhenModified`, `escalationAction`, `escalationStartTime`, `formula` (an entry has a formula or criteria items, not both), `notifyCcRecipients`, `overrideExistingTeams`, `replyToEmail`, `senderEmail`, `senderName`, `team` and `template`. The escalation, business-hours and team fields apply to Case. The page's sample names a user by username. No field covers "Do Not Reassign Owner"; `replyToEmail`, `senderEmail` and `senderName` have no description on the page. | documented |
| S2 | REST API Developer Guide, [Assignment Rule Header](https://developer.salesforce.com/docs/platform/api-rest/guide/headers-autoassign.html) | `Sforce-Auto-Assign` applies to Account, Case and Lead writes. `TRUE` runs the active rules and `FALSE` runs none, in any case, for created or updated records. An `AssignmentRule` ID runs that rule; the page words this form for created records only. Without the header REST behaves as `TRUE`. The choice also covers records written indirectly, for example by a trigger. Nothing is said about an invalid value. | documented |
| S3 | Salesforce Help, [Guidelines for Assignment Rules](https://help.salesforce.com/s/articleView?id=service.customize_leadrules.htm&type=5) and [Set Up Assignment Rules](https://help.salesforce.com/s/articleView?id=service.creating_assignment_rules.htm&type=5) | One rule per object is active at a time; others may exist inactive. Entries are tried in their order and the first match assigns and ends the evaluation. An entry matches on criteria (up to 25 filter items) or on a formula that is true. The assignee is a user (active, with Read on Lead, which can't be removed while the rule names them) or a queue. A "Do Not Reassign Owner" option keeps the owner on update. A notification is sent only when a template is set. Viewing rules needs "View Setup and Configuration", changing them "Customize Application". With no match, Web-to-Lead and import leads go to a default owner; API writes are not covered. | documented |
| S4 | Object Reference, [`AssignmentRule`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-assignmentrule.html) | A read-only object (describe, query, retrieve, search); rules are built in the UI. Fields `Active` (boolean, default false), `Name`, `SobjectType` (Case or Lead). Clients look up a rule's ID here for the header; Bulk accepts a rule on create and upsert of Case and Lead. | documented |
| S5 | Apex Developer Guide, [Triggers and Order of Execution](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_triggers_order_of_execution.htm) (Plan 65's S1) | Assignment rules are step 8, after the after triggers (step 7). | documented |
| S6 | Metadata API Developer Guide, [`Layout`](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-layout.html) | `showRunAssignmentRulesCheckbox` (boolean; Case, Lead and Account layouts) shows the assignment checkbox on the edit page; `runAssignmentRulesDefault` (boolean, used only when the first is set) is its starting value. | documented |
| S7 | Bulk API 2.0 Developer Guide, [Create a Job](https://developer.salesforce.com/docs/platform/api-asynch/guide/create-job.html) | `assignmentRuleId` (API 49.0 and later) names a Case or Lead rule, active or inactive. It is not supported for the `refresh` and `consentImport` operations. | documented |
| S8 | Salesforce Help, article 000385203, [Salesforce Entity Key Prefix Decoder](https://help.salesforce.com/s/articleView?id=000385203&type=1) | Lists key prefixes; `01Q` is not among them. | documented (absence) |
| O1 | [Plan 32 record](plan-32-bulk-api.md), reference org | A Bulk ingest job with an invalid `assignmentRuleId` fails with `400 INVALIDJOB`, "InvalidJob : Invalid assignment rule id: <value>" (G32-03; fixture `internal/platform/testdata/bulk/errors.json`, case `bad-assignment-rule`). | observed (Plan 32) |

Release-notes review: pending (Task 12 before the push). Nothing in this
record rests on release notes.

## Decisions

| ID | Decision | Mark | Source or reason |
|---|---|---|---|
| D76-01 | Lead only: only `Lead.assignmentRules` is parsed and can run; every other object's file (Case) stays stored as today. | documented | Plan brief; roadmap item 14 |
| D76-02 | The file's bytes stay in `sc_setup.metadata_components`; the parsed rules go to `sc_setup.assignment_rules` and `sc_setup.assignment_rule_entries`. Retrieve returns the stored bytes with each rule's `<active>` set to its real state, and the bytes unchanged when the states agree. | assumed | Plan 66's rule that nothing shows active without running |
| D76-03 | A deployed `Lead.assignmentRules` is Lead's whole set: a rule missing from it is removed; a rule whose name matches in any case keeps its ID, so header and Bulk IDs survive a redeploy. | assumed | S1 does not say |
| D76-04 | At most one active rule per object, enforced by a partial unique index. A file declaring two active rules fails as a component ("Only one assignment rule can be active for Lead."). Activating one in Setup deactivates the other. | documented; message assumed | S3 |
| D76-05 | A declared-active rule becomes active only when the support check passes; otherwise it is stored inactive and the deploy adds a `Warning` per reason: `queue-unsupported`, `user-not-found`, `user-inactive`, `user-cannot-read`, `criteria-unsupported`, `formula-invalid`, `boolean-filter-invalid`. | assumed | Plan 66 pattern |
| D76-06 | Entries are tried in order; the first match wins and ends the evaluation. | documented | S3 |
| D76-07 | No matching entry keeps the owner on an API or app create and update. | assumed | S3 covers only Web-to-Lead and import defaults, which SalesCompel lacks |
| D76-08 | After the after triggers (stage `assignment-rules`), a matching entry with another owner resaves the Lead in system mode with only `OwnerId` (`maskAssignmentResave`: before and after update triggers and hooks, `validate` without custom rules, `save`, `sharing`). Only its transfer check runs with the caller's principal plus Modify All Data, so record access can't refuse the owner change; its stages, and the automation of its trigger stages, run as the caller. `checkOwner` still applies; `LastModifiedById` stays the running user; a before trigger in the resave may set another owner, which the outer save then sees. Manual shares go as on an owner transfer. It does not run `assignment-rules` again, counts against no limit (D65-03) and is not an after-save re-entry. The outer save's later stages see the new owner. | step documented; the rest assumed | S5 for the step; update triggers firing again, skipped custom rules and the stamps are our choice, as on a workflow resave |
| D76-09 | The header is read once per request on every REST-family write: sObject create, update and upsert, Composite, Collections, Tree, Graph and Batch. Absent or `TRUE` runs the active rule, `FALSE` none. Any other value is an `AssignmentRule` ID, active or not, applied on create and update. An ID that names no Lead rule of the tenant fails each Lead write with 400 `INVALID_CROSS_REFERENCE_KEY`, "Invalid assignment rule ID". Other objects ignore the header. | values, default and `TRUE`/`FALSE` on update documented; the ID on update, an inactive named rule and the invalid-value error assumed | S2 words `TRUE`/`FALSE` for created or updated records but the ID form for created records only, and says nothing on an invalid value |
| D76-10 | Bulk API 2.0: `assignmentRuleId` is validated at job creation (O1's error, also for a non-Lead job) and kept in the job's `options`; it applies to the rows of Lead `insert` and `upsert` jobs; a job without it assigns nothing. | an active or inactive rule documented (S7); the error observed (O1); limiting it to insert and upsert assumed | S4 names create and upsert; S7 excludes only `refresh` and `consentImport` |
| D76-11 | No assignment in data load (`p.Load`), lead conversion, the other system writes or a master save. | assumed | Load replays the source org's owners; the masks of D65-12 exclude the stage |
| D76-12 | The Lead create and edit forms show the checkbox when an active Lead rule exists and the user's Lead layout does not hide it, starting at the layout's default, or unchecked when the layout sets none. The app sends `Sforce-Auto-Assign: FALSE` on every write, and `TRUE` from a form whose box is checked. | layout fields documented; the fallback assumed | S6 |
| D76-13 | `assignedTo` is a username or a `005` ID, resolved without regard to case at activation and at evaluation. An assignee who is no longer an active Lead reader at evaluation fails the write with `INVALID_CROSS_REFERENCE_KEY` on `OwnerId` (`checkOwner`). | assumed | Fail closed; S1's sample uses a username and S3 requires an active reader |
| D76-14 | Criteria behave like list-view filters, through the roll-up filter builder; formula entries run in the formula engine's validation context (`ISNEW`, `ISCHANGED`, `PRIORVALUE`). On text and picklist fields `equals ""` matches no blank field and `notEqual ""` matches every record; on other field types an empty value is not supported (activation refuses the rule). A formula entry whose evaluation fails for a record does not match it. A rule named by ID with an item, filter or formula that can't be evaluated fails the write with "Invalid assignment rule ID". | criteria and formulas documented; value semantics, the empty value, the evaluation error and the refusal assumed | S3; the roll-up filter builder's existing value forms; fail closed for a rule activation would refuse |
| D76-15 | `template` and `notifyCcRecipients` are stored and never sent; they give a `Warning` on deploy and a note in Setup and the dry run. | assumed | Director's choice: a gap until Plan 79 (G76-02) |
| D76-16 | Upgrades never activate: migration 0034 parses each tenant's stored Lead file into the tables with every rule inactive and its declared state kept. | assumed | Plan 66 precedent: only activation activates |
| D76-17 | Setup's endpoints (list, detail, activate, deactivate) need Modify All Data, as `candidate/flows` and `candidate/validationRules` do; View All Data alone gets 403. SOQL, describe and REST reads of `AssignmentRule` follow the setup-object rule (Modify All Data, View All Data or Manage Users, else `INVALID_TYPE`). The checkbox endpoint needs Lead create or edit. This deviates from S3, which gates both on "View Setup and Configuration"; SalesCompel has neither of S3's permissions, so SOQL is wider (Manage Users) and Setup narrower (View All Data refused). | assumed | Existing SalesCompel precedents; recorded as a deviation |
| D76-18 | `AssignmentRule` is a read-only setup object over `sc_setup.assignment_rules` with `Id`, `Name`, `Active`, `SobjectType`, key prefix `01Q`. | fields documented; prefix assumed | S4 for the fields; `01Q` is not in S8, and the only evidence is the rule ID in Plan 32's observed Bulk error fixture (`errors.json`, case `bad-assignment-rule`) |
| D76-19 | An `Automation.Save` (Plan 65) inherits the request's choice. G65-11's recursion skip for the other stages stays with Plans 68–69. | documented | S2 (indirect writes) |

## Gaps

| ID | Gap |
|---|---|
| G76-01 | Queue assignees (Director): a rule with a Queue entry can't activate; a rule named by ID whose matching entry is a queue fails the write. |
| G76-02 | No notification email (`template`) until Plan 79; `notifyCcRecipients` unused (no Web-to-Lead). `replyToEmail`, `senderEmail` and `senderName` are stored with the file and ignored (S1 does not describe them). |
| G76-03 | SOAP `AssignmentRuleHeader`: the partner endpoint serves only `undelete`, `emptyRecycleBin`, `getDeleted` and `getUpdated` (`internal/platform/http_soap_partner.go`); no SOAP create or update exists (roadmap item 7). |
| G76-04 | Case rules and escalation (roadmap item 14); the header on Account (territory rules) is ignored. |
| G76-05 | "Do Not Reassign Owner" is not supported: S1's `RuleEntry` lists no field for it (documented absence), so a matching entry reassigns on update. |
| G76-06 | The single-rule member type `AssignmentRule <Object>.<rule>` is not deployed or retrieved; only the container is. |
| G76-07 | `Sforce-Auto-Assign` in a Composite subrequest's `httpHeaders` stays unsupported, as every subrequest header is today. |
| G76-08 | Criteria the list-view filter forms don't cover (other objects' fields, `$User`, relative dates, multi-select picklists, `valueField`) refuse activation. |
| G76-09 | No Web-to-Lead, Data Import Wizard or default lead owner. |
| G76-10 | No rule editor in the app (Decisions for the Director, 1). |
| G76-11 | Nothing observed: no authorized org. |
| G76-12 | An assignee can be deactivated or lose Lead read while assigned; the write fails instead (Decisions for the Director, 2). |
| G76-13 | Layout checkbox flags exist only for layouts deployed after this plan; others use D76-12's fallback. |

## Decisions for the Director

1. **A rule editor in the app** (open). Setup lists, shows, activates and
   deactivates rules but cannot create or edit entries; S4 says rules are
   built in the UI. Recommendation: a later item, not this plan.
2. **Guarding assignees** (open). S3 says a user's Read on Lead can't be
   removed while a rule assigns to them. Enforcing that changes user and
   permission-set writes, beyond the brief. This plan fails the Lead write
   instead (D76-13, G76-12). Recommendation: keep it a gap.
3. **The dry-run fixture's expectation** (open).
   `compat/fixtures/plan-44/types/AssignmentRules/expected.json` expects a
   `Blocker` for a Lead rule without entries. Once such a rule runs (Task 10),
   the honest outcome is the applied `Info` item. Changing the expectation is
   a changed assertion and needs the Director's word. Recommendation: change
   it, and keep a `Blocker` covered by the queue test.

## Tests

Later tasks fill this section with the tests they add.
