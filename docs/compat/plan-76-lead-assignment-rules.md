# Plan 76 — Lead assignment rules: sources and decisions

Status: 2026-12-17, implemented (Tasks 1–11) on branch
`plan-76-lead-assignment-rules`; this record is ready for review (Task 12 of
[Plan 76](../superpowers/plans/2026-12-17-plan-76-lead-assignment-rules.md)).
Plan 76 is a Short plan without a spec; the plan holds the design. Builds on
[Plan 65](plan-65-order-of-execution.md) (the order of execution) and
[Plan 66](plan-66-flow-storage-activation.md) (never active without running).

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
| S6 | Metadata API Developer Guide, [`Layout`](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-layout.html) | `showRunAssignmentRulesCheckbox` (boolean; Case, Lead and Account layouts) shows the assignment checkbox on the edit page; `runAssignmentRulesDefault` (boolean) is its default value, described as relevant only when the first is set; S9 says more (D76-12). | documented |
| S7 | Bulk API 2.0 Developer Guide, [Create a Job](https://developer.salesforce.com/docs/platform/api-asynch/guide/create-job.html) | `assignmentRuleId` (API 49.0 and later) names a Case or Lead rule, active or inactive. It is not supported for the `refresh` and `consentImport` operations. | documented |
| S8 | Salesforce Help, article 000385203, [Salesforce Entity Key Prefix Decoder](https://help.salesforce.com/s/articleView?id=000385203&type=1) | Lists key prefixes; `01Q` is not among them. | documented (absence) |
| S9 | Salesforce Help, [*Standard Object Record Page Save Options on Page Layouts*](https://help.salesforce.com/s/articleView?id=platform.layouts_standard_object_checkboxes.htm&type=5), read 2026-12-18 | For Lead: the option displays the assignment checkbox on the edit page, and lead assignment rules run automatically when its Default option is selected. With both the checkbox shown and the default set, users can clear the box. | documented |
| O1 | [Plan 32 record](plan-32-bulk-api.md), reference org | A Bulk ingest job with an invalid `assignmentRuleId` fails with `400 INVALIDJOB`, "InvalidJob : Invalid assignment rule id: <value>" (G32-03; fixture `internal/platform/testdata/bulk/errors.json`, case `bad-assignment-rule`). | observed (Plan 32) |

Release-notes review (Task 1 Step 1), 2026-12-17: the contents pages of the
Salesforce release notes for Spring '26, Summer '26 and Winter '27 (Salesforce
Help, `release-notes.salesforce_release_notes.htm`, releases 260, 262 and 264;
Plan 60 covered the releases up to Winter '26) were read in a browser, page
text only, for "assign", "assignment rule", "Sforce-Auto-Assign" and
"Web-to-Lead". None found on Lead assignment rules, the
`AssignmentRules` metadata type, the `Sforce-Auto-Assign` header or Bulk
`assignmentRuleId`. The items that name assignment rules belong to other
products, judged by their titles and sections: Spring '26, two Agentforce IT
Service items on assignment rules for service requests and rule templates;
Summer '26, referral assignment rules (Financial Services Cloud), assignment
rule mappings (Agentforce IT Service) and community cases with standard
assignment rules (Case, outside D76-01); Winter '27, assignment rule changes in
Territory Planning. Nothing in this record changes.

## Decisions

| ID | Decision | Mark | Source or reason |
|---|---|---|---|
| D76-01 | Lead only: only `Lead.assignmentRules` is parsed and can run; every other object's file (Case) stays stored as today. | assumed | A SalesCompel scope choice: plan brief; roadmap item 14 |
| D76-02 | The file's bytes stay in `sc_setup.metadata_components`; the parsed rules go to `sc_setup.assignment_rules` and `sc_setup.assignment_rule_entries`. Retrieve returns the stored bytes with each rule's `<active>` set to its real state, and the bytes unchanged when the states agree. | assumed | Plan 66's rule that nothing shows active without running |
| D76-03 | A deployed `Lead.assignmentRules` is Lead's whole set: a rule missing from it is removed; a rule whose name matches in any case keeps its ID, so header and Bulk IDs survive a redeploy. | assumed | S1 does not say |
| D76-04 | At most one active rule per object, enforced by a partial unique index. A file declaring two active rules fails as a component ("Only one assignment rule can be active for Lead."). Activating one in Setup deactivates the other. | documented; message assumed | S3 |
| D76-05 | A declared-active rule becomes active only when the support check passes; otherwise it is stored inactive and the deploy adds one `Warning` per refused rule that names each of its reasons with its code, joined: `queue-unsupported`, `user-not-found`, `user-inactive`, `user-cannot-read`, `criteria-unsupported`, `formula-invalid`, `boolean-filter-invalid`. A database error during the user lookup (`user-lookup-failed`) is not a reason to store the rule inactive: the deploy fails. | assumed | Plan 66 pattern |
| D76-06 | Entries are tried in order; the first match wins and ends the evaluation. | documented | S3 |
| D76-07 | No matching entry keeps the owner on an API or app create and update. | assumed | S3 covers only Web-to-Lead and import defaults, which SalesCompel lacks |
| D76-08 | After the after triggers (stage `assignment-rules`), a matching entry with another owner resaves the Lead in system mode with only `OwnerId` (`maskAssignmentResave`: before and after update triggers and hooks, `validate` without custom rules, `save`, `sharing`). Only its transfer check runs with the caller's principal plus Modify All Data, so record access can't refuse the owner change; its stages, and the automation of its trigger stages, run as the caller. `checkOwner` still applies; `LastModifiedById` stays the running user; a before trigger in the resave may set another owner, which the outer save then sees. Manual shares go as on an owner transfer. It does not run `assignment-rules` again, counts against no limit (D65-03) and is not an after-save re-entry. The outer save's later stages see the new owner. | step documented; the rest assumed | S5 for the step; update triggers firing again, skipped custom rules and the stamps are our choice, as on a workflow resave. Limiting Modify All Data to the transfer check was found in the Task 5 review (`reassign` in `internal/records/assignment.go`; `TestAssignmentResavePrincipal`) |
| D76-09 | The header is read once per request on every REST-family write: sObject create, update and upsert, Composite, Collections, Tree, Graph and Batch. The value is trimmed of surrounding spaces; absent, empty (also after trimming) or `TRUE` runs the active rule, `FALSE` none, both in any case. Any other value is an `AssignmentRule` ID, applied on create and update; a 15-character ID is widened to 18. The ID must name the tenant's active Lead rule (Director, 2026-12-17): one that names no Lead rule, or an inactive one, fails each Lead write with 400 `INVALID_CROSS_REFERENCE_KEY`, "Invalid assignment rule ID". Other objects ignore the header. | values, default and `TRUE`/`FALSE` on update documented; the ID on update, the invalid-value error, an empty value counting as absent and the trimming assumed; refusing an inactive rule is a deviation (see Deviations) | S2 words `TRUE`/`FALSE` for created or updated records but the ID form for created records only, and says nothing on an invalid value |
| D76-10 | Bulk API 2.0: `assignmentRuleId` is validated at job creation (O1's error, also for a non-Lead job and for an inactive rule, D76-09) and kept in the job's `options`; a rule deactivated before the rows run fails each row with D76-09's error; it applies to the rows of Lead `insert` and `upsert` jobs; a job without it assigns nothing. The value is trimmed, and a blank one (empty or only spaces) counts as no ID; a 15-character ID is widened to 18. | an active or inactive rule documented (S7), an inactive one refused (deviation); the error observed (O1); limiting it to insert and upsert, and a blank value counting as no ID, assumed | S4 names create and upsert; S7 excludes only `refresh` and `consentImport` |
| D76-11 | No assignment in data load (`p.Load`), lead conversion, the other system writes or a master save. | assumed | Load replays the source org's owners; the masks of D65-12 exclude the stage |
| D76-12 | The Lead create and edit forms show the checkbox when an active Lead rule exists and the user's Lead layout does not hide it, starting at the layout's default, or unchecked when the layout sets none. A layout that hides the box but defaults it on (either flag alone counts; an absent one is false) runs the rule on every save from the app, as Salesforce Help documents for the page layout's "Default" option (S9). The app sends `Sforce-Auto-Assign: FALSE` on every write (`api()` in `web/src/api.ts`, unless the caller names the header), and `TRUE` from a Lead form whose box is shown and checked, or hidden and defaulted on (`web/src/records/form-state.ts`). The box's label is our own wording, locale key `record.assignRule` in every catalog. | layout fields and the rule running by default documented; that this holds while the box is hidden, the fallback and the app's `FALSE` default assumed | S6, S9 |
| D76-13 | `assignedTo` is a username or a `005` ID, resolved without regard to case at activation and at evaluation. An assignee who is no longer an active Lead reader at evaluation fails the write with `INVALID_CROSS_REFERENCE_KEY` on `OwnerId` (`checkOwner`). | assumed | Fail closed; S1's sample uses a username and S3 requires an active reader |
| D76-14 | Criteria behave like list-view filters, through the roll-up filter builder; formula entries run in the formula engine's validation context (`ISNEW`, `ISCHANGED`, `PRIORVALUE`). On text and picklist fields `equals ""` matches no blank field and `notEqual ""` matches every record; on other field types an empty value is not supported (activation refuses the rule). A formula entry whose evaluation fails for a record does not match it. A rule named by ID with an item, filter or formula that can't be evaluated fails the write with "Invalid assignment rule ID". | criteria and formulas documented; value semantics, the empty value, the evaluation error and the refusal assumed | S3; the roll-up filter builder's existing value forms; fail closed for a rule activation would refuse |
| D76-15 | `template` and `notifyCcRecipients` are stored and never sent. The deploy gives a `Warning` for them only on the rule declared active; Setup shows a note for both; the dry run gives `assignment-email-not-sent` only for a `template` on the declared-active Lead rule. | assumed | Director's choice: a gap until Plan 79 (G76-02) |
| D76-16 | Upgrades never activate: migration 0035 parses each tenant's stored Lead file into the tables with every rule inactive and its declared state kept. | assumed | Plan 66 precedent: only activation activates |
| D76-17 | Setup's endpoints (list, detail, activate, deactivate) need Modify All Data, as `candidate/flows` and `candidate/validationRules` do; View All Data alone gets 403. SOQL, describe and REST reads of `AssignmentRule` follow the setup-object rule (Modify All Data, View All Data or Manage Users, else `INVALID_TYPE`). The checkbox endpoint does not refuse: a caller without Lead create or edit gets 200 with `show` false. This deviates from S3, which gates both on "View Setup and Configuration"; SalesCompel has neither of S3's permissions, so SOQL is wider (Manage Users) and Setup narrower (View All Data refused). | assumed | Existing SalesCompel precedents; recorded as a deviation |
| D76-18 | `AssignmentRule` is a read-only setup object over `sc_setup.assignment_rules` with `Id`, `Name`, `Active`, `SobjectType`, key prefix `01Q`. | fields documented; prefix assumed | S4 for the fields; `01Q` is not in S8, and the only evidence is the rule ID in Plan 32's observed Bulk error fixture (`errors.json`, case `bad-assignment-rule`) |
| D76-19 | An `Automation.Save` (Plan 65) inherits the request's choice, so a record-triggered flow (Plans 68–69) that creates or updates another Lead runs the rule as the request chose. A save of a Lead already saved in the same unit is a recursive save and skips the stage with the others of G65-11 (G76-14). | the inherited choice documented; the skip documented for a recursive save; that a later save in the unit is recursive assumed (G76-14, G69-08) | S2 (indirect writes); Plan 65's S1 for the skip |
| D76-20 | Activate and Deactivate in Setup run as a metadata worker job of kind `assignment-activation` (`internal/metadeploy/assignment_activation.go`), as flow activations do (Plan 66, Q66-05). The request checks read-only that the rule exists, queues the job and waits up to 30 seconds; on timeout it answers 503 `SERVER_UNAVAILABLE` and the job may still finish later. The worker runs the support check, the user assignee check included, in the job's own owner transaction (`metadata.OwnerTx`), the one that then writes the new state, so a refused activation writes nothing. | assumed | The runtime login can't take the owner role (Plan 66, Q66-05) |
| D76-21 | The dry run (Task 10) reports a Lead file's declared-active rule by what the deploy check does with it. The deploy check runs with users against the target tenant; when it applied the rule, the item is the applied `Info`. Otherwise the support check runs again without users: a reason it finds gives the `Blocker` `automation-inactive` naming the first three reasons and how many more; none, with a user assignee, gives the `Warning` `assignment-users-missing` (the load creates users later, so the rule is activated in Setup afterwards). An entry with a `template` adds the `Warning` `assignment-email-not-sent`. Without a target catalog, criteria and formulas count as refused. Case files and a file `assignment.Parse` refuses keep their earlier item. | assumed | Plan 66's `flowReasons` pattern; Decisions for the Director, 3 |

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
| G76-14 | A Composite request, and each graph of a Composite Graph request, is one save unit, so a later save of a Lead already saved in it counts as recursive and runs no assignment rule, whatever the header says (G69-08, which applies the recursive-save skip across subrequests; Salesforce's rule may be narrower). Assumed. `TestAutoAssignCompositeSecondSave` covers a Composite request without the header; Composite Graph and a header that is set are read from the code. |

## Decisions for the Director

All three decided as recommended (Director, 2026-12-17: "Yes all 3").

1. **A rule editor in the app** (decided). Setup lists, shows, activates and
   deactivates rules but cannot create or edit entries; S4 says rules are
   built in the UI. Decided: a later item, not this plan (G76-10).
2. **Guarding assignees** (decided). S3 says a user's Read on Lead can't be
   removed while a rule assigns to them. Enforcing that changes user and
   permission-set writes, beyond the brief. This plan fails the Lead write
   instead (D76-13). Decided: it stays a gap (G76-12).
3. **The dry-run fixture's expectation** (decided).
   `compat/fixtures/plan-44/types/AssignmentRules/expected.json` expected a
   `Blocker` (`automation-inactive`) for a Lead rule without entries. Such a
   rule now runs, so Task 10 changed the expectation to the applied `Info`
   item (D76-21). The `Blocker` stays covered by
   `TestDryRunAssignmentQueueBlocker`.

## Deviations met while building

- The owner resave's rights were narrowed in the Task 5 review: only its
  transfer check runs with the caller plus Modify All Data; its stages run as
  the caller (D76-08).
- Setup's Activate and Deactivate run as a worker job of kind
  `assignment-activation`, not in the request (D76-20).
- The header and Bulk values are trimmed, and an empty or blank value counts
  as absent (D76-09, D76-10).
- A named rule must be the active Lead rule, on the header and in Bulk
  (Director, 2026-12-17; D76-09, D76-10). S7 documents an inactive rule for
  Bulk. The rule's entries may name any Lead reader, and the owner resave
  moves the Lead without the caller's transfer right, so an inactive rule
  would let any Lead editor choose the new owner.
- The dry run judges users against the target only through the deploy
  check, and reports a rule stopped only by missing users as a `Warning`, not
  a `Blocker` (D76-21).

## Operator note: a deployed active rule may be stored inactive

A deployed active rule may be stored inactive: read the deploy Warning, load
the users, then activate it in Setup → Assignment rules.

The deploy succeeds either way; its Warning names each reason the rule can't
run (D76-05). In an import, assignees usually don't exist yet when the
metadata is deployed, so the rule arrives inactive and the dry run says so
(`assignment-users-missing`). Activate and Deactivate need the metadata
worker running ([Deployment](../deployment.md#metadata-worker)). While a
Lead rule is active, integrations that must keep a lead's owner send
`Sforce-Auto-Assign: FALSE` on every create and update (D76-09, G76-05).

## Tests

Go (database tests need `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and
`TEST_IDENTITY_URL` on a throwaway PostgreSQL 17):

- `internal/migration`: `TestAssignmentRulesMigration`, `TestAssignmentRulesIsolation`, `TestAssignmentRuleObjectUpgrade`, `TestAssignmentRulesOneActive`, `TestAssignmentRulesBadFileKeepsCatalog`, `TestAssignmentRulePrefixClash`, `TestAssignmentRulesUpgradeEqualsFresh`, `TestAssignmentActivationJobKind`.
- `internal/assignment`: `TestParseAssignmentRules`, `TestParseAssignmentRefusals`, `TestBooleanFilter`, `TestRewriteActive`, `TestAssignmentReplaceKeepsIDs`, `TestAssignmentSetActiveSwitches`, `TestAssignmentActiveFollowsRevision`, `TestAssignmentStoreIsolation`.
- `internal/metadeploy`: `TestDeployAssignmentRulesActivates`, `TestDeployAssignmentQueueStaysInactive`, `TestDeployAssignmentUserReasons`, `TestDeployAssignmentCriteriaReasons`, `TestDeployAssignmentTemplateWarns`, `TestDeployAssignmentTwoActiveFails`, `TestDeployAssignmentReplaces`, `TestDeployCaseAssignmentRulesStored`, `TestDestructiveAssignmentRules`, `TestDeployAssignmentFieldDeletedAfter`, `TestCheckAssignmentMatchesCheckOwner`, `TestCheckAssignmentWithoutUsers`, `TestRetrieveAssignmentRulesBytes`, `TestDescribeListsAssignmentRules`, `TestLayoutAssignmentCheckboxFlags`, `TestAssignmentActivationJob`.
- `internal/records`: `TestAssignmentAssignsOnCreate`, `TestAssignmentNoneKeepsOwner`, `TestAssignmentNamedRule`, `TestAssignmentStageOrder`, `TestAssignmentResaveSkipsAccess`, `TestAssignmentInactiveAssigneeFails`, `TestAssignmentReassignRemovesManualShares`, `TestAssignmentSkipsLoadConvertAndMasterSave`, `TestAssignmentCountsNoLimits`, `TestAssignmentResavePrincipal`, `TestAssignmentTenantIsolation`, `TestAutoAssignReachesAutomationSave`, `TestAssignmentResaveTriggerOwner`, `TestAssignmentFirstMatchWins`, `TestAssignmentNoMatchKeepsOwner`, `TestAssignmentOnUpdate`, `TestAssignmentCriteriaOperations`.
- `internal/platform`: `TestAutoAssignHeaderParse`, `TestRESTCreateLeadAssigns`, `TestRESTCreateLeadHeaderFalse`, `TestRESTCreateLeadHeaderRuleID`, `TestRESTPatchLeadReassigns`, `TestRESTInvalidAssignmentRuleID`, `TestAutoAssignEveryRESTPath`, `TestAutoAssignCompositeSecondSave`, `TestAfterSaveFlowSeesAssignedOwner`, `TestAssignmentRuleObjectReadOnly`, `TestBulkAssignmentRuleID`, `TestBulkAssignmentRuleDeactivated`, `TestBulkAssignmentRuleIDInvalid`, `TestBulkRefusesAssignmentRuleWrites`, `TestCandidateAssignmentRulesList`, `TestCandidateAssignmentRuleDetail`, `TestCandidateAssignmentRuleActivateRefused`, `TestCandidateAssignmentRuleActivateSwitches`, `TestCandidateAssignmentRuleDeactivate`, `TestCandidateAssignmentRulesNeedModifyAll`, `TestCandidateAssignmentRulesOtherTenant`, `TestCandidateAssignmentRuleUnknown`, `TestCandidateAssignmentCheckbox`, `TestOpenAPIDescribesAssignmentRules`.
- `internal/dryrun`: `TestDryRunAssignmentRuleRuns`, `TestDryRunAssignmentQueueBlocker`, `TestDryRunAssignmentUsersMissing`, `TestDryRunAssignmentTemplateWarning`, `TestDryRunCaseAssignmentUnchanged`, `TestDryRunAssignmentUnparsedUnchanged`, `TestDryRunAssignmentCriteriaNoCatalog`, and `TestKnownTypesCovered` with the fixture `compat/fixtures/plan-44/types/AssignmentRules/`.
- Exclusions: `TestExtractSkipsAssignmentRule` (extract), `TestLoadPlanSkipsAssignmentRule` (load), `TestReconcileSkipsAssignmentRule` (reconcile).

Clients and browser:

- Node acceptance steps (`compat/clients/node/src/candidate-assignment-steps.ts`, fixtures in `compat/fixtures/plan-76/`): `assignment/deploy-retrieve`, `assignment/rest-header`, `assignment/bulk-rule-id`, `assignment/queue-warning`. Unit tests in `test/candidate-assignment-steps.test.ts`; step names in `test/candidate-acceptance-contract.test.ts`.
- Python probe: `probe.py --assign-header-false` creates a Lead through simple-salesforce with `Sforce-Auto-Assign: FALSE` and reads its owner (run from `assignment/rest-header`).
- Playwright (CI only): "assignment rules journey en_US" in `web/test/assignment-rules.spec.ts`.
- Web unit tests: `web/test/assignment-rules.test.ts` (the client's encoded ids; the list; a failed list load; criteria as text; the full-page detail modal and its closing rules; Activate disabled with its reasons; activation, a refused activation (409) and other failures; Deactivate only for the active rule; the modal's fallback page) and `web/test/assign-checkbox.test.ts` (`api()` sends `FALSE` on every write and nothing on a read, keeps a caller's header in any case of its name, and resends the headers after a 401; the Lead create and edit forms send `TRUE` only when the box is checked; the layout default; a hidden box or a failed checkbox read; no box on Account; a stale checkbox read is dropped; the rendered checkbox).

Acceptance and Playwright run in CI only; this record claims no result for them.
