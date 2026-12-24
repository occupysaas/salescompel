# Plan 77 — Duplicate and matching rules: compatibility record

Status: 2026-12-19. Design in the
[spec](../superpowers/specs/2026-12-19-plan-77-duplicate-rules-design.md), tasks
in the [plan](../superpowers/plans/2026-12-19-plan-77-duplicate-rules.md).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). Public pages were read in a
browser on 2026-12-17 and are paraphrased. No Salesforce org was used: the
contributor has no access to the reference org (G77-01). The matching code is
SalesCompel's own: it follows what the pages say a method compares and the
examples they give, and does not reproduce Salesforce's algorithms or
dictionaries.

- `documented`: a public Salesforce page states it.
- `assumed`: a candidate choice. A gap says what would settle it.
- `design`: SalesCompel's own choice where the pages leave room.

## Reference review

| Source | What it states |
|---|---|
| S1, REST API Developer Guide, Duplicate Rule Header | `Sforce-Duplicate-Rule-Header` takes `allowSave`, `includeRecordDetails` and `runAsCurrentUser`, each false unless given as true, on create, update and upsert. `allowSave=true` accepts an alert and saves. `includeRecordDetails=true` returns the duplicate's fields, not only its ID. `runAsCurrentUser=true` uses the current user's sharing. |
| S2, SOAP API Developer Guide, DuplicateError, DuplicateResult, MatchResult, MatchRecord, FieldDiff, DuplicateRuleHeader | The error of a refused save carries a `duplicateResult`: `allowSave`, `duplicateRule`, `duplicateRuleEntityType`, `errorMessage` (the rule's alert text) and `matchResults`. A match result has `entityType`, `errors`, `matchEngine`, `matchRecords`, `rule` (the matching rule's developer name), `size` and `success`. A match record has `additionalInformation`, `fieldDiffs`, `matchConfidence` and `record`. A field diff is `Same`, `Different` or `Null` (both blank). |
| S3, Metadata API Developer Guide, DuplicateRule | Files are `duplicateRules/<Object>.<Name>.duplicateRule`. `actionOnInsert` and `actionOnUpdate` are `Allow` or `Block`. With `Allow`, the operations list decides: with `Alert` the user is asked and an API caller gets an error until it resends with `allowSave`; without it the save goes through silently. `Block` refuses. `securityOption` is `EnforceSharingRules` (a duplicate the user can't see doesn't stop the save, with no message) or `BypassSharingRules`. `sortOrder` orders the rules. `duplicateRuleMatchRules` name a matching rule, its object (which may differ from the rule's) and a field mapping. `duplicateRuleFilter` limits the rule to records that meet conditions. |
| S4, Metadata API Developer Guide, MatchingRule | One file per object, `matchingRules/<Object>.matchingRule`, with a `matchingRules` element per rule. The manifest names `MatchingRule` members as `Object.Rule`, or `MatchingRules` with `*`. An item has `fieldName`, `matchingMethod` (Exact, FirstName, LastName, CompanyName, Phone, City, Street, Zip, Title) and `blankValueBehavior` (`MatchBlanks` or `NullNotAllowed`, the default). `booleanFilter` holds the filter logic. Only `Active` and `Inactive` can be deployed as `ruleStatus`. |
| S5, Help, "Matching Methods Used in Matching Rules" | The threshold of each fuzzy method (First Name 85, Last Name 90, Company Name 70, Phone 80, City 85, Street 80, ZIP 80, Title 50), the sections a phone number, street and ZIP are scored by with their weights, and worked examples. |
| S6, Help, "Things to Know About Duplicate Rules" | A rule runs on an edit only when the edit changes a field of its matching rule. Records saved together are compared with stored records, not with each other. When records are saved through the API, an alert can't be shown, so the save is refused. Rules don't run on lead conversion, undelete or merge. A user who can't read a field of the matching rule gets no duplicates from it. Limits: five active duplicate rules per object, three matching rules per duplicate rule. The Report option builds duplicate record sets. |
| S7, Help, "Duplicate Detection and Handling Process" | A matching rule compares records of one object, or of one other object. Only records that share a match key are compared. The dotted I of Turkish is not folded: "iTest" and "İTest" are not duplicates. |
| S8, S9, Help, standard matching rules | The fields, the matching equation and the criteria of the standard account, contact and lead matching rules. The contact and lead rules also compare first and last name swapped, and ignore a blank name in a group that includes Email. All are active by default. |
| S10, Help, standard duplicate rules | Standard Account, Contact and Lead Duplicate Rule: active by default, enforce sharing, alert on create ("Use one of these records?"), report only on edit. The contact and lead rules each include the other object's matching rule. |
| S11, Help, "Matching Algorithms Used with Matching Methods" | Comparison ignores case. What each algorithm compares, with example scores: edit distance ("VP Sales", "VP of Sales": 73), Jaro-Winkler ("Johnny", "Johny": 97), initials, acronym, name variant (Bob and Robert), sound (Joseph and Josef), word overlap ("Director of Engineering", "Engineering Director": 65), syllables ("Department of Energy", "Department of Labor": 59). |
| S12, Help, "Matching Criteria in Matching Rules" | Two blank values match only with Match Blank Fields; one blank value never matches. The criteria of a standard rule are predefined. |
| S13, Help, "Normalization Criteria for Match Keys" | What is removed before values are compared: company suffixes and filler words, salutations, name suffixes, punctuation, the scheme and `www.` of a website. |
| S14, Help, "Things to Know Before You Customize Matching Rules" | Limits (five active matching rules per object, 100 in all). In Salesforce, filter logic that repeats a fuzzy field across OR groups evaluates only the last group, and mixing exact and fuzzy methods in one rule misses duplicates. Fuzzy methods support Latin characters only. |
| S15, Help, "Customize Duplicate Rules" | When the first duplicate rule finds a match for a record, later rules skip it, so blocking rules go first. A rule activates only if its matching rules are active. |

## Decisions

| ID | Question | Decision | Basis |
|---|---|---|---|
| D77-01 | Where rules are kept | A deployed `DuplicateRule` or matching rules file stays in the metadata component store, as before this plan, and is read from there when a record is saved. No table and no migration. Rules that were stored before the upgrade start to run with it. | design |
| D77-02 | Standard rules | The three standard matching rules and three standard duplicate rules of S8 to S10 exist in every tenant, active, without being stored. A deployed duplicate rule with a standard rule's full name replaces it. A deployed matching rule with a standard rule's name only sets whether it is active: its criteria stay the documented ones. | documented (S8, S9, S10, S12); developer names of the matching rules assumed (G77-03) |
| D77-03 | When rules run | In the order of execution's duplicate-rule step: after validation rules, before the record is written. On create and update through REST, Collections, Composite, Composite Graph, Composite Tree, upsert, Bulk API and saves made by automation. | documented (Plan 65, step 5) |
| D77-04 | When rules don't run | Lead conversion, undelete, the master save after a roll-up, system writes and the data load. | documented for conversion and undelete (S6); the others design (G77-06, G77-07) |
| D77-05 | Edits | A matching rule is compared on an edit only when the edit changes one of the fields it reads (for a parent's field, the lookup). | documented (S6) |
| D77-06 | Action | `Block` refuses the save. `Allow` with `Alert` refuses it unless the request sends `allowSave=true`. `Allow` without `Alert` changes nothing. | documented (S3, S6) |
| D77-07 | Error | HTTP 400, `DUPLICATES_DETECTED`, the rule's alert text as the message and a `duplicateResult` member with the fields of S2. A rule without alert text uses "You're creating a duplicate record. We recommend you use an existing record instead." Collections and Composite Tree put the member on the record's error. Bulk API reports the code and message in the failed-records file. | code and fields documented (S2); HTTP status, JSON spelling, default text and `matchEngine` values assumed (G77-02) |
| D77-08 | Header | `Sforce-Duplicate-Rule-Header` on the request applies to every save the request makes. Without `includeRecordDetails` a match record holds `attributes` and `Id`; with it, also the record's name and the matching rule's fields, when the search ran as the saving user. A search without sharing (D77-09) returns `attributes` and `Id` only and an empty `fieldDiffs`, so it can't show a field of a record the user may not read. | documented (S1); "all fields" narrowed to those fields (G77-08) |
| D77-09 | Sharing | A rule that enforces sharing looks for duplicates as the saving user, so a record or field the user can't read finds nothing and the save goes through. A rule that bypasses sharing looks without sharing and field permissions, unless the request sends `runAsCurrentUser=true`. A parent the saved record points to (`Account.Name`) is read the same way as the search. | documented (S3, S6); the header's interplay with the rule's setting assumed (G77-09) |
| D77-10 | Rule order | Rules run by `sortOrder`, then name. The first rule that finds a match decides. When the caller accepted that rule's alert, later alerts are skipped for the record, but a later rule that blocks is still checked, so accepting an alert is never a way past a block. | first match documented (S15); the block after an accepted alert is design |
| D77-11 | Matching rule logic | `booleanFilter` with AND, OR and parentheses over the item numbers; blank means all items. Every OR group is evaluated. | documented (S4); Salesforce's skipped groups (S14) not copied (G77-10) |
| D77-12 | Blank values | Two blank values match only with `MatchBlanks`. One blank value never matches. In a standard person rule, a blank first or last name is ignored in a group that includes Email. | documented (S9, S12) |
| D77-13 | Matching methods | Exact compares the text ignoring case and outer spaces; accents and the dotted I count. Each fuzzy method takes the highest score of its comparisons and matches at the documented threshold. Phone, Street and Zip score their sections with the documented weights. Two streets that are the same once split match even without a suffix or suite. | thresholds, weights and examples documented (S5, S11); the comparisons are SalesCompel's own (G77-04) |
| D77-14 | Candidates | The records compared with the saved one are found with one query per matching rule, narrowed by what a duplicate must at least share: the same text for an exact field, the first letters for a name, city or postal code, part of the first word for a company. Each OR group of the rule is searched on its own, 200 records at a time, until 100 duplicates are found or the group is read through; a group stops after 10,000 records, with a warning in the server log. Converted leads are left out. | design; stands in for match keys (G77-05) |
| D77-15 | Cross-object rules | A duplicate rule can use a matching rule of another object. `objectMapping` says which field of the saved record stands for each field of the matching rule; a field without a mapping is read by its own name. `Account.Name` on a contact reads the account's name. | documented (S3, S10) |
| D77-16 | Deploy | `DuplicateRule`, `MatchingRule` and `MatchingRules` are applied components. Field names are matched whatever their case. A rule that names a field the catalog no longer has is skipped when a record is saved. A deploy fails on an unknown action, security option, matching method, blank behavior, field (of a matching rule or a mapping) or object, on filter logic that can't be read, and on a `ruleStatus` other than Active or Inactive. A duplicate rule with conditions (`duplicateRuleFilter` items) or without a matching rule is kept with an Info message that it doesn't run. An object has one matching rules file, under either type name. | design; ruleStatus documented (S4) |
| D77-17 | Retrieve and list | `listMetadata` and retrieve return the deployed rules and the standard ones. A matching rules file holds the object's deployed rules followed by its standard rules. A `MatchingRule` member `Object.Rule` selects the object's file. | design |
| D77-18 | Deleting | A destructive change removes a deployed duplicate rule, an object's matching rules file (member `Account`) or one deployed rule of it (member `Account.My_Rule`). Removing the deployed copy of a standard rule brings the standard rule back. A standard rule is switched off by deploying it with `isActive` false, or its matching rule with `ruleStatus` Inactive. | design (G77-11) |
| D77-19 | Dry run | A duplicate or matching rule the deploy check applies is reported as supported. `duplicate-rule-inactive` remains for an active rule that is kept but doesn't run, with the reason. | design |
| D77-20 | App | A refused save opens a dialog with the rule's message and links to the existing records. For an alert it offers "Save anyway", which sends the record again with `allowSave=true`; for a block it only goes back. | documented behavior (S3); the dialog is SalesCompel's own |

## Gaps

| ID | Gap | Status |
|---|---|---|
| G77-01 | Nothing was observed on a Salesforce org. | open |
| G77-02 | The REST status code, the JSON spelling of `duplicateResult`, the `matchEngine` values (`ExactMatchEngine`, `FuzzyMatchEngine`), `matchConfidence` (the mean score of the best matching group) and the default alert text are not on a page that was read. | open |
| G77-03 | The developer names of the standard matching rules (`Standard_Account_Match_Rule`, `Standard_Contact_Match_Rule`, `Standard_Lead_Match_Rule`) are SalesCompel's. An org's retrieved files may use other names; a duplicate rule that names one would then find no matching rule. | open |
| G77-04 | Fuzzy results differ from Salesforce's where its dictionaries and algorithms decide: name variants come from a short list, sound is a simple key and not Metaphone 3, company names are not expanded from abbreviations (an acronym of the words still matches), and scores between the documented examples can differ by a few points. The documented examples are tests. | open |
| G77-05 | There is no match-key index. Finding candidates scans the object's records, once per matching rule per save. Candidate narrowing can miss a fuzzy match whose first letters differ: a typo in the first letter of a last name, "Philip" and "Filip", or text that differs only by an accent or punctuation in its first letters ("Zurich" does not find "Zürich"; "Zürich" finds "Zürich"). | open |
| G77-06 | The data load does not run duplicate rules, where Salesforce's import tools do (S6). The dry run says so. | open |
| G77-07 | Salesforce runs duplicate rules when a roll-up summary changes a record (S6). SalesCompel does not. | open |
| G77-12 | `Sforce-Duplicate-Rule-Header` applies to the request that carries it. Bulk API rows are saved later by a worker, which does not get the header: a job created with `allowSave=true` still fails its look-alike rows with `DUPLICATES_DETECTED`. | store the options on the job |
| G77-08 | `includeRecordDetails` returns the name and the matching rule's fields, not every field. | open |
| G77-09 | The Report option is accepted and ignored: no duplicate record sets, duplicate jobs or reports. A rule that only reports is not evaluated, so it doesn't make later rules skip a record. | open |
| G77-10 | Rule conditions (`duplicateRuleFilter` items) are not evaluated; a rule that has them is kept and doesn't run. | open |
| G77-11 | The limits on the number of rules (S6, S14) are not enforced. Whether Salesforce lets a standard rule be deleted was not read. | open |
| G77-12 | A record is compared with every record already written in its transaction, so a later record of a Collections or Composite request can match an earlier one of the same request. Salesforce compares only with records stored before the request (S6). | open |
| G77-13 | A Composite subrequest can't carry its own `Sforce-Duplicate-Rule-Header`; the request's header applies to all of them. The SOAP `DuplicateRuleHeader` is not read, because the partner API has no create or update. | open |
| G77-14 | Alert text is not translated, as in Salesforce (S6). Person accounts (Plan 78) have no standard rule. | open |

## Operator guide

- **Standard rules are on after the upgrade.** Creating an account, contact
  or lead that matches an existing one through the API now fails with
  `DUPLICATES_DETECTED` until the caller sends
  `Sforce-Duplicate-Rule-Header: allowSave=true`. In the app the user is
  asked and can save anyway. Integrations that create look-alike records
  need the header, or the rule switched off.
- To switch a standard rule off, deploy it with `isActive` false (retrieve
  it first: `DuplicateRule` member `Account.Standard_Account_Duplicate_Rule`,
  and the same for Contact and Lead).
- Duplicate rules that were deployed before the upgrade, and were only
  stored, run after it. Check them with a retrieve before upgrading.
- A rule with conditions does not run. The deploy says so, and the dry run
  reports `duplicate-rule-inactive` with the reason.
- The data load never runs duplicate rules. Check for duplicates before or
  after a load.
- Each save of an object with an active rule searches that object's records
  (G77-05). On very large objects, prefer rules with an exact field in every
  group, or switch the rule off during bulk work.

## Evidence

- Go: `internal/duplicates/methods_test.go` (the documented example scores and
  each method), `internal/platform/duplicate_rules_test.go` (standard rules
  on Account, Contact and Lead, cross-object matches, the header, edits,
  block and alert, inactive rules, access, Collections, Composite and Tree),
  `internal/platform/duplicate_rules_openapi_test.go` (contract),
  `internal/metadeploy/duplicate_rules_test.go` (deploy checks, list,
  retrieve, standard rules), `internal/dryrun` and the
  `compat/fixtures/plan-44/duplicate-rule*` fixtures.
- Web: `web/test/duplicate-warning.test.ts`, `web/test/form.test.ts`.
- Acceptance step `duplicates/jsforce-duplicate-rule`
  ([candidate-duplicate-rules.ts](../../compat/clients/node/src/candidate-duplicate-rules.ts)), CI only.

## Sources

Read 2026-12-17 in a browser.

| ID | Page |
|---|---|
| S1 | `developer.salesforce.com/docs/atlas.en-us.api_rest.meta/api_rest/headers_duplicaterules.htm` |
| S2 | `developer.salesforce.com/docs/platform/api/guide/sforce-api-objects-duplicateerror.html` and the pages for `duplicateresult`, `matchresult`, `matchrecord`, `fielddiff`; `developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_header_duplicateruleheader.htm` |
| S3 | `developer.salesforce.com/docs/atlas.en-us.api_meta.meta/api_meta/meta_duplicaterule.htm` |
| S4 | `developer.salesforce.com/docs/atlas.en-us.api_meta.meta/api_meta/meta_matchingrule.htm` |
| S5 | `help.salesforce.com/s/articleView?id=sales.matching_rules_matching_methods.htm&type=5` |
| S6 | `help.salesforce.com/s/articleView?id=sales.duplicate_rules_overview.htm&type=5` |
| S7 | `help.salesforce.com/s/articleView?id=sales.duplicate_detection_and_handling.htm&type=5` |
| S8 | `help.salesforce.com/s/articleView?id=sales.matching_rules_standard_account_rule.htm&type=5` |
| S9 | `help.salesforce.com/s/articleView?id=sales.matching_rules_standard_contact_rule.htm&type=5` |
| S10 | `help.salesforce.com/s/articleView?id=sales.duplicate_rules_standard_account_rule.htm&type=5` and the `_contact_rule` and `_lead_rule` pages |
| S11 | `help.salesforce.com/s/articleView?id=sales.matching_rules_matching_algorithms.htm&type=5` |
| S12 | `help.salesforce.com/s/articleView?id=sales.matching_rule_matching_criteria.htm&type=5` |
| S13 | `help.salesforce.com/s/articleView?id=sales.matching_rules_normalization_for_match_keys.htm&type=5` |
| S14 | `help.salesforce.com/s/articleView?id=sales.matching_rules_considerations.htm&type=5` |
| S15 | `help.salesforce.com/s/articleView?id=sales.duplicate_rules_create.htm&type=5` |
