# Plan 40 activities and notes compatibility record

Implemented on `plan-40-activities-notes`. Candidate acceptance is pending CI.

## Reference capture, 2026-12-11

The capture used the reference Base Edition trial org as administrator through public v65.0 REST, SOQL and SOAP `convertLead` with the CLI's bundled JSforce. All probe records were deleted. No IDs, org IDs or instance names are published.

No restricted-user session was available. The capture did not establish what `What.Name` returns when the caller cannot read the target or how a non-owner accesses an activity.

## Changelog review

Pending. No release-note review was performed in this capture.

## Decisions

| ID | Basis | Observed behavior | Candidate evidence |
| --- | --- | --- | --- |
| D40-01 | observed | **Task** fields: `WhoId` (Contact\|Lead, relationship `Who`), `WhatId` (relationship `What`), `Subject` (combobox, 255), `ActivityDate`, `Status` (picklist, required, default `Not Started`; values Not Started, In Progress, Completed, Waiting on someone else, Deferred; **not restricted**), `Priority` (required, default Normal; High, Normal, Low), `IsHighPriority` (ro), `OwnerId` (User\|Group, required), `Description`, `AccountId` (ro), `IsClosed` (ro), `CompletedDateTime` (ro), `CallDurationInSeconds`, `CallType` (Internal, Inbound, Outbound), `CallDisposition`, `CallObject`, `ReminderDateTime`, `IsReminderSet`, recurrence fields, `TaskSubtype` (Task, Email, ListEmail, Cadence, Call, LinkedIn), `WhoCount`, `WhatCount`, `IsArchived`, audit fields. | [TestActivityDescribe](../../internal/metadata/seed_activity_test.go#L9), [TestActivityDescribeFieldTypes](../../internal/metadata/seed_activity_test.go#L64) |
| D40-02 | observed | **Event** fields: as Task for Who/What/Subject/Description/AccountId/Owner, plus `Location`, `IsAllDayEvent`, `ActivityDateTime`, `ActivityDate`, `DurationInMinutes`, `StartDateTime`, `EndDateTime`, `EndDate` (ro), `IsPrivate`, `ShowAs` (Busy*, OutOfOffice, Free), `IsChild`, `IsGroupEvent`, `GroupEventType` (ro), `EventSubtype` (Event), reminder and recurrence fields. | [TestActivityDescribe](../../internal/metadata/seed_activity_test.go#L9), [TestActivityDescribeFieldTypes](../../internal/metadata/seed_activity_test.go#L64) |
| D40-03 | observed | **Note** fields: `ParentId` (required, polymorphic, relationship `Parent`), `Title` (required), `IsPrivate`, `Body` (textarea), `OwnerId` (User), audit fields. `Account.Notes` and `Account.NotesAndAttachments` list it. | [TestActivityDescribeFieldTypes](../../internal/metadata/seed_activity_test.go#L64), [TestNoteNeedsTitle](../../internal/platform/note_rules_test.go#L12), [TestNoteParentAnyRecord](../../internal/platform/note_rules_test.go#L21) |
| D40-04 | observed | Lead in `WhoId` with any `WhatId`: `FIELD_INTEGRITY_EXCEPTION`, "field integrity exception: WhoId, WhatId (cannot specify whatID with lead whoID: 1)", fields `[WhoId, WhatId]`. | [TestTaskLeadWithWhatRefused](../../internal/platform/activity_rules_test.go#L35), [JSforce](../../compat/clients/node/src/candidate-activities.ts) |
| D40-05 | observed | `WhatId` of a non-target type: `FIELD_INTEGRITY_EXCEPTION`, "Related To ID: id value of incorrect type: `<id>`", field `WhatId`. `WhoId` likewise: "Name ID: id value of incorrect type: `<id>`", field `WhoId`. | [TestTaskWhatWrongType](../../internal/platform/activity_rules_test.go#L40), [TestTaskWhoWrongType](../../internal/platform/activity_rules_test.go#L46), [JSforce](../../compat/clients/node/src/candidate-activities.ts) |
| D40-06 | observed | Task with no Subject is accepted. Status `Completed` sets `IsClosed` and `CompletedDateTime` (now); an unknown status is stored, `IsClosed` false. | [TestTaskNoSubjectAccepted](../../internal/platform/activity_rules_test.go#L141), [TestTaskCompletedSetsClosed](../../internal/platform/activity_rules_test.go#L111), [TestTaskUnknownStatusOpen](../../internal/platform/activity_rules_test.go#L136), [JSforce](../../compat/clients/node/src/candidate-activities.ts), [browser](../../web/test/activities.spec.ts) |
| D40-07 | observed | `AccountId`: the What record's account when What is an Account (itself) or has an `AccountId` (Opportunity); otherwise the Who contact's account; null for a lead. A What account wins over the Who contact's account. | [TestTaskAccountFromWhatOpp](../../internal/platform/activity_rules_test.go#L85), [TestTaskAccountWhatBeatsWho](../../internal/platform/activity_rules_test.go#L94), [TestTaskAccountFromWhoContact](../../internal/platform/activity_rules_test.go#L100), [TestTaskLeadNoAccount](../../internal/platform/activity_rules_test.go#L106) |
| D40-08 | observed | Event with no times: two `REQUIRED_FIELD_MISSING` errors, `[DurationInMinutes]` and `[ActivityDateTime]`. `ActivityDateTime` alone: `[DurationInMinutes]` missing. Start plus duration, or start plus end, both work and fill the other. Start, end and a mismatched duration: `INVALID_FIELD_FOR_INSERT_UPDATE`, "Duration and EndDateTime must match.", field `DurationInMinutes`. End before start: `FIELD_INTEGRITY_EXCEPTION`, "Event duration cannot be negative", field `EndDateTime`. Over 14 days: `FIELD_INTEGRITY_EXCEPTION`, "An event can't last longer than 14 days.", field `EndDateTime`. All-day with `ActivityDate`: Start = End = that date at 00:00Z, duration 1440, `ActivityDateTime` null. | [TestEventRules](../../internal/platform/event_rules_test.go#L8), [TestEventTimes](../../internal/records/event_times_test.go#L9), [JSforce](../../compat/clients/node/src/candidate-activities.ts), [browser](../../web/test/activities.spec.ts) |
| D40-09 | observed | `ActivityDate` and `EndDate` follow `StartDateTime`/`EndDateTime` dates. | [TestEventTimes](../../internal/records/event_times_test.go#L9) |
| D40-10 | observed | Deleting the Who or the What record deletes its activities, even when the activity also has the other link. | [TestDeleteWhatBinsActivities](../../internal/platform/activity_cascade_test.go#L65), [TestDeleteWhoBinsActivitiesEvenWithWhat](../../internal/platform/activity_cascade_test.go#L76), [JSforce](../../compat/clients/node/src/candidate-activities.ts) |
| D40-11 | observed | SOQL: `Who.Name`, `Who.Type`, `What.Name`, `What.Type`, `Owner.Name`, `WHERE What.Type = 'Opportunity'`, `WHERE Who.Name = …`, `GROUP BY What.Name` all work. `Account.Tasks` lists only tasks whose `WhatId` is the account; `Contact.Tasks` lists tasks whose `WhoId` is the contact. | [TestWhoWhatNameAndType](../../internal/platform/activity_soql_test.go#L24), [TestWhereWhatType](../../internal/platform/activity_soql_test.go#L34), [TestWhereWhoName](../../internal/platform/activity_soql_test.go#L42), [TestGroupByWhatName](../../internal/platform/activity_soql_test.go#L50), [TestActivityRelationshipTargets](../../internal/metadata/seed_activity_test.go#L104), [JSforce](../../compat/clients/node/src/candidate-activities.ts) |
| D40-12 | observed | `Name` describes as a non-queryable object with Id, Name, FirstName, LastName, Type, Alias, Email, Phone, Title, Username, IsActive, and more. | [TestPolyUnknownFieldInvalid](../../internal/soql/poly_test.go#L46), [supported Name fields](../../internal/metadata/name_object.go) |
| D40-13 | observed | Lead conversion (SOAP `convertLead`): the lead's tasks and events get `WhoId` = the new contact, `WhatId` = the new opportunity (left null when no opportunity is created), `AccountId` = the new account. The lead's notes get `ParentId` = the new contact. | [TestConvertMovesActivities](../../internal/platform/lead_convert_activities_test.go#L31), [TestConvertNoOppLeavesWhatNull](../../internal/platform/lead_convert_activities_test.go#L32), [TestConvertMovesNotes](../../internal/platform/lead_convert_activities_test.go#L33) |
| D40-14 | observed | Changing a Contact's or an Opportunity's `AccountId` moves the `AccountId` of the activities linked to it. | [TestContactMoveMovesTaskAccount](../../internal/platform/activity_cascade_test.go#L138), [TestOpportunityMoveMovesTaskAccount](../../internal/platform/activity_cascade_test.go#L163) |
| D40-15 | observed | The admin's time zone was America/Los_Angeles. An event starting `2027-01-05T02:30Z` got `ActivityDate` 2027-01-04 (the user's local date) but `EndDate` 2027-01-05 (the UTC date of the end). All-day events store `StartDateTime` at 00:00Z of `ActivityDate` whatever the user's zone; a two-day all-day event has duration 2880 and `EndDate` the next day. A task created Completed keeps `ActivityDate` null. | [TestEventTimes](../../internal/records/event_times_test.go#L9), [TestTaskCompletedSetsClosed](../../internal/platform/activity_rules_test.go#L111) |
| D40-16 | observed | A recurring task (`IsRecurrence` with a recurrence pattern and `ActivityDate`) is refused with "You cannot insert or update ActivityDate for a recurring task."; recurrence itself is a Salesforce feature we leave out. | [TestTaskRecurrenceRefused](../../internal/platform/activity_rules_test.go#L146), [TestTaskLoadKeepsRecurrence](../../internal/platform/activity_rules_test.go#L151) |

## Known gaps

| ID | Gap | Plan 40 scope |
| --- | --- | --- |
| G40-01 | Recurrence | Recurrence fields describe and store. Ordinary writes refuse `IsRecurrence` true. An Event with only the newer recurrence flag (`IsRecurrence2: true`) is accepted and its recurrence pattern is silently ignored. Loads preserve recurrence data without expanding occurrences. A loaded Event series master without the required time fields still fails with `REQUIRED_FIELD_MISSING`. Refusal: `Recurring activities aren't supported yet.` [TestTaskRecurrenceRefused and TestTaskLoadKeepsRecurrence](../../internal/platform/activity_rules_test.go). |
| G40-02 | Invitees/shared activities | No `EventRelation`, `TaskRelation`, `TaskWhoRelation` or `EventWhoRelation`. Who and What counts are each 0 or 1. [Activity write rules](../../internal/records/activity.go). |
| G40-03 | Reminders | Reminder values are stored. Reminders never fire. [TestActivityDescribeFieldTypes](../../internal/metadata/seed_activity_test.go). |
| G40-04 | `TYPEOF` | The parser accepts the expression and the binder refuses it. [TestTypeofStillRefused](../../internal/platform/activity_soql_test.go). |
| G40-05 | `OpenActivities`/`ActivityHistories` subqueries | The UI queries Task and Event directly. [Record-page queries](../../web/src/records/activity-state.ts). |
| G40-06 | ContentNote object | Enhanced notes remain readable through ContentVersion and the app. [Notes list](../../web/src/records/notes-state.ts). |
| G40-07 | Archived activities and calendars | `IsArchived` is always false. Calendars, including Calendar event owners, are outside scope. [Activity metadata](../../internal/metadata/seed_activity.go). |
| G40-08 | Queue owners | Task ownership supports User. Loads map Group owners using the unknown-owner rule. [TestActivityDescribe](../../internal/metadata/seed_activity_test.go). |
| G40-09 | Admin-defined task statuses | Only Completed closes a task. Unknown status strings can be stored. On update, the previous closed state comes from stored Status, which can disagree with IsClosed on a loaded row. [TestTaskUnknownStatusOpen](../../internal/platform/activity_rules_test.go). |
| G40-10 | Multi-hop polymorphic traversal | Traversal supports one hop. `What.Owner.Name` returns `INVALID_FIELD`. [TestPolyTwoHopsInvalid](../../internal/soql/poly_test.go). |
| G40-11 | `NotesAndAttachments` relationship | Classic notes support the Notes child relationship and appear in the app's Notes & Attachments list. The combined SOQL relationship is outside scope. [Notes list](../../web/src/records/notes-state.ts). |
| G40-12 | Multiple Event validation errors | Bulk API 2.0, SOAP and load report the first error per write. REST, Composite and sObject Collections return all errors for that write. [REST error-array assertion](../../compat/clients/node/src/candidate-activities.ts). |
| G40-13 | Nested relationship URLs | Every nested relationship record in a SOQL result carries only `attributes.type`. Salesforce also returns `attributes.url` as `/services/data/v65.0/sobjects/<RealObject>/<id>` (observed 2026-12-12). [Result shaping](../../internal/soql/execute.go). |
| G40-14 | Duplicate Type projection | Salesforce refuses `SELECT What.Type, toLabel(What.Type) FROM Task` with `INVALID_FIELD`, “duplicate field selected: Type” (observed 2026-12-12). SalesCompel accepts it and assigns the unaliased function its own result key, `expr0`. [Select binder](../../internal/soql/bind_select.go). |
| G40-15 | Patching a timed Event's date | SalesCompel overwrites a patched `ActivityDate` with the start date in the writing user's time zone. This is candidate behavior. Reference behavior is unobserved. [TestEventTimes](../../internal/records/event_times_test.go). |
| G40-16 | SOQL join-count limit | Each Who, What or Parent relationship counts as one object toward the limit, even though its query reads one table per readable target. [TestPolyJoinOneBranchPerReadableTarget](../../internal/soql/poly_test.go). |
| G40-17 | Deep custom descendants of a deleted Contact | The Contact delete locks Opportunities reachable from its first cascade level and its restore links. It does not follow a custom grandchild of the Contact that also belongs to an Opportunity. Deeper SetNull chains also receive no pre-lock. If only such rows are shared, a Contact delete and an Opportunity delete can deadlock, and one request answers 500. [Opportunity reach](../../internal/records/contact_delete_locks.go). |
| G40-18 | Links created during a Contact delete | A link to the Contact committed while the delete waits for its Contact lock gets its Opportunity lock after the Contact. A concurrent delete of that Opportunity that rechecks an FK to the Contact can then deadlock. This needs three overlapping requests. [Contact delete hook](../../internal/records/campaign_people.go). |
| G40-21 | Activity role hierarchy | A manager's position in the role hierarchy alone grants no access to a subordinate's Tasks or Events. |
| G40-22 | Non-private Note ownership | The owner loses access to a non-private Note when its parent becomes unreadable. Reference behavior is unobserved. |
| G40-23 | Activity create during parent delete | Creating a Task on an Account, Campaign, custom record or Lead checks that the parent exists without locking it. A concurrent delete can leave the Task live with its parent in the recycle bin. |
| G40-24 | Task create during Lead conversion | Creating a Task takes no lock on its Lead. If conversion has already moved the existing Tasks, the new Task can stay on the converted Lead. |
| G40-25 | Event time inputs | Derived durations truncate sub-minute intervals. An explicit all-day end must fall at midnight UTC. When switching to all-day, an explicit null `EndDateTime` can retain the previous duration, and a supplied `ActivityDateTime` can be truncated to its UTC date. Reference behavior for these inputs is unobserved. |
| G40-26 | Note parent validation | The incorrect-type message uses the SalesCompel field label `Parent ID:`. Reference wording is unobserved. |

SalesCompel supplies the wording for these messages:

- Incorrect Note parent type: `Parent ID: id value of incorrect type: <id>`
- Recurrence refusal: `Recurring activities aren't supported yet.`
- Invalid all-day duration: `All-day event duration must be a positive multiple of 1440 minutes.`
- Missing all-day date: `Required fields are missing: [ActivityDate]`

Sending email belongs to Plan 52.

## Locking

The rule is Account before Opportunity before Contact, then parent root, Quote, Event, Task. Bulk locks within each set follow ascending ID. Keep this order when changing a cascade or adding a write hook.

| Write path | Order of first acquisition |
| --- | --- |
| Activity create or reference patch | Lock the effective Contact or Opportunity `FOR SHARE`. For a Quote, lock its Opportunity first and the Quote second. An Account supplies its own ID. Lead and empty references need no derived-account lock. Then insert or lock the activity. |
| Other activity update | Lock only the Event or Task `FOR NO KEY UPDATE`. |
| Activity upsert that names a parent | As the reference patch: the effective parent `FOR SHARE`, then the matched activity `FOR UPDATE`. A match or parent that changed in between answers 409 `UNABLE_TO_LOCK_ROW`. |
| Contact account move | Contact → Events → Tasks, all `FOR NO KEY UPDATE`. Skip activities whose What supplies the account. |
| Opportunity account move | Opportunity → Quotes → Events → Tasks, all `FOR NO KEY UPDATE`. |
| Contact delete | The Contact’s Account and Account references on SetNull rows, by ID `FOR KEY SHARE` → every Opportunity the delete can reach, found from the catalog (contact roles, Quotes, converted Leads, activity Whats, custom junctions and lookups), in one pass by ID: `FOR NO KEY UPDATE` when a SetNull lookup of the Opportunity will be cleared, `FOR KEY SHARE` otherwise → Contact `FOR UPDATE` → the same pass again for links created meanwhile → Quotes whose Contact link will be cleared `FOR NO KEY UPDATE` → CampaignMembers → child cascade in API-name order. |
| Opportunity delete | Opportunity `FOR UPDATE` → OpportunityLineItems → child cascade in API-name order. Plan 40's Quote, Event, OpportunityContactRole and Task pre-locks were removed: the Contact delete now serializes on the Opportunity first. |
| Contact undelete | Bin root → referenced live Accounts, by ID `FOR KEY SHARE` → live Opportunities requiring writes, by ID `FOR NO KEY UPDATE` → sorted live effective parents, including Opportunities of Quotes → live Quotes → restore inserts in dependency order. Lock Quotes whose links will change `FOR NO KEY UPDATE` and other effective Quotes `FOR SHARE`. |
| Quote create, edit or sync | Opportunity → Quote insert or lock. |
| EmailMessage delete (Plan 52) | Task before EmailMessage: the `RelatedToId` record `FOR KEY SHARE` → its Task `FOR UPDATE` → the message `FOR UPDATE`. A Contact or Lead delete takes no email lock; it keeps the person's email Tasks. [Plan 52 locking](plan-52-activity-email.md#locking). |
| Lead conversion | Lead and conversion targets → Events by ID → Tasks by ID → Notes. |

[Lock-order regression tests](../../internal/platform/activity_lock_order_test.go) and [shared-row tests](../../internal/platform/activity_lock_order_shared_test.go) run Contact delete against Opportunity move, Opportunity delete, contact role edit and Task reference patch, and Contact undelete against Opportunity move.

## Acceptance

The [JSforce activity flow](../../compat/clients/node/src/candidate-activities.ts) creates Task, Event and Note records, traverses Who and What, checks validation errors, completes a Task and verifies its deletion with queryAll. The [browser activity journey](../../web/test/activities.spec.ts) logs a call and creates an Event from an Account, then checks Activity History and Open Activities in English and Hebrew. Both journeys await CI.
